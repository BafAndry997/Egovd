package ytdlp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/govdbot/govd/internal/config"
	"github.com/govdbot/govd/internal/database"
	"github.com/govdbot/govd/internal/models"
	"github.com/govdbot/govd/internal/util"
)

// encodes src, described by format, to h264.
// its audio is kept when telegram can play it
func Reencode(
	ctx *models.ExtractorContext,
	format *models.MediaFormat,
	srcPath string,
	outPath string,
	maxrate int64,
) error {
	args := []string{"-i", srcPath, "-map", "0:v:0", "-map", "0:a:0?"}
	args = append(args, h264Args(maxrate)...)
	switch format.AudioCodec {
	case database.MediaCodecAac, database.MediaCodecMp3, "":
		args = append(args, "-c:a", "copy")
	default:
		args = append(args, "-c:a", "aac", "-b:a", "160k")
	}
	return runFFmpeg(ctx, args, outPath, format.Duration)
}

// cuts the piece in ctx.Trim out of a local file. with a maxrate the
// video is re-encoded and cut where asked, with 0 the streams are
// copied, and the video starts at the closest keyframe before that
func Cut(
	ctx *models.ExtractorContext,
	srcPath string,
	outPath string,
	maxrate int64,
) error {
	seconds := ctx.Trim.Seconds()
	args := []string{
		"-ss", strconv.Itoa(int(ctx.Trim.Start)),
		"-t", strconv.Itoa(int(seconds)),
		"-i", srcPath,
		// no cover art: it's a video stream of its own
		"-map", "0:V:0?", "-map", "0:a:0?",
	}
	if maxrate > 0 {
		args = append(args, h264Args(maxrate)...)
		args = append(args, "-c:a", "aac", "-b:a", "160k")
	} else {
		args = append(args, "-c", "copy")
	}
	return runFFmpeg(ctx, args, outPath, seconds)
}

// pieces up to this long are cut exactly where asked, which takes a
// re-encode. longer ones are copied, and can start a few seconds early
const MaxExactTrim = 3 * time.Minute

// the peak bitrate to re-encode a piece this long,
// 0 when it's too long and should be copied instead
func TrimMaxrate(seconds int32) int64 {
	if seconds <= 0 || float64(seconds) > MaxExactTrim.Seconds() {
		return 0
	}
	// 10% under the size limit, minus the audio
	budget := float64(config.Env.MaxFileSize)*8*0.9/float64(seconds) - 160_000
	return int64(max(min(budget, 15_000_000), 300_000))
}

func runFFmpeg(
	ctx *models.ExtractorContext,
	args []string,
	outPath string,
	seconds int32,
) error {
	ctx.FilesTracker.Add(outPath)

	all := append([]string{"-hide_banner", "-v", "error", "-nostdin", "-y"}, args...)
	all = append(all, "-movflags", "+faststart", "-progress", "pipe:1", outPath)

	var stderr bytes.Buffer
	cmd := command(ctx, "ffmpeg", all...)
	cmd.Stderr = &stderr
	cmd.Stdout = &progressParser{
		ctx:     ctx,
		stage:   models.StageConvert,
		seconds: float64(seconds),
	}
	if err := cmd.Run(); err != nil {
		// a half-written output must not pass for a finished one
		os.Remove(outPath)
		return fmt.Errorf("ffmpeg: %w: %s", err, lastLine(stderr.Bytes()))
	}
	return nil
}

// the file holds a video codec the bot can't name, see MakePlayable
var ErrUnknownCodec = errors.New("unsupported video codec in the downloaded file")

// replaces what the site declared about
// a format with what's really in the file
func UpdateFormat(ctx *models.ExtractorContext, format *models.MediaFormat, filePath string) error {
	stat, err := os.Stat(filePath)
	if err != nil {
		return err
	}
	format.FileSize = stat.Size()

	out, err := command(ctx, "ffprobe",
		"-v", "error",
		"-show_entries", "format=duration:stream=codec_type,codec_name,width,height:stream_disposition=attached_pic",
		"-of", "json",
		filePath,
	).Output()
	if err != nil {
		return fmt.Errorf("ffprobe: %w", err)
	}
	var probe struct {
		Streams []struct {
			CodecType   string `json:"codec_type"`
			CodecName   string `json:"codec_name"`
			Width       int32  `json:"width"`
			Height      int32  `json:"height"`
			Disposition struct {
				AttachedPic int `json:"attached_pic"`
			} `json:"disposition"`
		} `json:"streams"`
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if err := json.Unmarshal(out, &probe); err != nil {
		return fmt.Errorf("ffprobe: %w", err)
	}

	var video, audio bool
	for _, s := range probe.Streams {
		switch {
		case s.CodecType == "video" && s.Disposition.AttachedPic == 0 && !video:
			video = true
			format.VideoCodec = codecs[s.CodecName]
			format.Width = s.Width
			format.Height = s.Height
		case s.CodecType == "audio" && !audio:
			audio = true
			format.AudioCodec = codecs[s.CodecName]
		}
	}
	if !video && !audio {
		return fmt.Errorf("no video or audio in the downloaded file")
	}
	if !audio {
		format.AudioCodec = ""
	}
	if !video {
		format.Type = database.MediaTypeAudio
		format.VideoCodec = ""
		format.Width, format.Height = 0, 0
	}
	if seconds, err := strconv.ParseFloat(probe.Format.Duration, 64); err == nil && seconds > 0 {
		format.Duration = int32(max(math.Round(seconds), 1))
		format.Bitrate = int64(float64(format.FileSize) * 8 / seconds)
	}
	if video && format.VideoCodec == "" {
		return ErrUnknownCodec
	}
	return nil
}

// short videos in codecs telegram doesn't play in the chat (twitch clips
// are all hevc, discord has plenty of webm and gif) are re-encoded to
// h264, the longer ones go as a file, as they are. audio telegram doesn't
// play becomes aac. returns the path of the file to send.
// unknownCodec says UpdateFormat couldn't name the video codec
func MakePlayable(
	ctx *models.ExtractorContext,
	format *models.MediaFormat,
	filePath string,
	outBase string,
	unknownCodec bool,
) (string, error) {
	if format.Type == database.MediaTypeAudio {
		return playableAudio(ctx, format, filePath, outBase)
	}
	if ctx.AudioOnly {
		// the video is about to be thrown away
		return filePath, nil
	}
	if _, kind := format.GetInfo(); kind == models.FileTypeVideo && !unknownCodec {
		if strings.EqualFold(filepath.Ext(filePath), ".mp4") {
			return filePath, nil
		}
		// .mov and the like: same streams, in the box telegram expects
		outPath := outBase + ".mp4"
		args := []string{"-i", filePath, "-map", "0:v:0", "-map", "0:a:0?", "-c", "copy"}
		if err := runFFmpeg(ctx, args, outPath, format.Duration); err != nil {
			return "", err
		}
		if err := UpdateFormat(ctx, format, outPath); err != nil {
			return "", err
		}
		return outPath, nil
	}
	maxrate := TrimMaxrate(format.Duration)
	if float64(format.Duration) > config.Env.YtdlpReencodeMax.Seconds() || maxrate == 0 {
		if unknownCodec {
			return "", ErrUnknownCodec
		}
		return filePath, nil
	}
	if format.Bitrate > 0 && !unknownCodec {
		// h264 needs more than newer codecs, but not any amount
		maxrate = min(maxrate, max(format.Bitrate*5/2, 1_500_000))
	}
	ctx.Debugf("re-encoding %q to h264 (maxrate %d)", format.VideoCodec, maxrate)

	subCtx, cancel := context.WithTimeout(ctx.Context, reencodeTimeout)
	defer cancel()
	sub := *ctx
	sub.Context = subCtx
	outPath := outBase + ".h264.mp4"
	encoded := *format
	err := Reencode(&sub, format, filePath, outPath, maxrate)
	if err == nil {
		err = UpdateFormat(&sub, &encoded, outPath)
	}
	if err != nil {
		if ctx.Context.Err() != nil {
			return "", util.ErrTimeout
		}
		if unknownCodec {
			return "", err
		}
		ctx.Warnf("re-encoding failed, sending the original: %v", err)
		return filePath, nil
	}
	*format = encoded
	return outPath, nil
}

// leaves time to send the original if the encode takes too long
const reencodeTimeout = 3 * time.Minute

func playableAudio(
	ctx *models.ExtractorContext,
	format *models.MediaFormat,
	filePath string,
	outBase string,
) (string, error) {
	switch format.AudioCodec {
	case database.MediaCodecAac, database.MediaCodecMp3:
		// the extension decides how telegram shows it
		ext, _ := format.GetInfo()
		if strings.EqualFold(filepath.Ext(filePath), "."+string(ext)) {
			return filePath, nil
		}
		outPath := outBase + "." + string(ext)
		if err := runFFmpeg(ctx, []string{"-i", filePath, "-map", "0:a:0", "-c", "copy"}, outPath, format.Duration); err != nil {
			return "", err
		}
		return outPath, nil
	case database.MediaCodecFlac:
		// lossless, people want it as it is
		return filePath, nil
	}
	outPath := outBase + ".m4a"
	err := runFFmpeg(ctx, []string{"-i", filePath, "-map", "0:a:0", "-c:a", "aac", "-b:a", "192k"}, outPath, format.Duration)
	if err != nil {
		return "", err
	}
	if err := UpdateFormat(ctx, format, outPath); err != nil {
		return "", err
	}
	return outPath, nil
}

// takes the audio out of a file, without converting it when telegram
// can play it. returns the path of the file to send, and updates the
// format to describe it
func ExtractAudio(
	ctx *models.ExtractorContext,
	format *models.MediaFormat,
	filePath string,
	outBase string,
) (string, error) {
	err := UpdateFormat(ctx, format, filePath)
	if err != nil && !errors.Is(err, ErrUnknownCodec) {
		return "", err
	}
	codec := format.AudioCodec
	if format.Type == database.MediaTypeAudio &&
		(codec == database.MediaCodecMp3 || codec == database.MediaCodecFlac) {
		// already just audio, maybe with its tags and cover
		return playableAudio(ctx, format, filePath, outBase)
	}

	outPath := outBase + ".audio.m4a"
	encoder := []string{"-c:a", "aac", "-b:a", "192k"}
	switch codec {
	case database.MediaCodecAac:
		encoder = []string{"-c:a", "copy"}
	case database.MediaCodecMp3:
		outPath = outBase + ".audio.mp3"
		encoder = []string{"-c:a", "copy"}
	}
	args := append([]string{"-i", filePath, "-map", "0:a:0"}, encoder...)
	if err := runFFmpeg(ctx, args, outPath, format.Duration); err != nil {
		switch {
		case ctx.Context.Err() != nil:
			return "", util.ErrTimeout
		case codec == "":
			// no audio at all, or in a codec nobody knows
			ctx.Debugf("no audio to extract: %v", err)
			return "", util.ErrNoAudio
		}
		return "", err
	}
	return outPath, UpdateFormat(ctx, format, outPath)
}

// writes title, artist and cover, if any, in an audio file
func TagAudio(
	ctx *models.ExtractorContext,
	format *models.MediaFormat,
	filePath string,
	coverPath string,
	outPath string,
) error {
	args := []string{"-i", filePath}
	if coverPath != "" {
		args = append(args, "-i", coverPath, "-map", "1:v:0", "-disposition:v:0", "attached_pic")
	}
	args = append(args,
		"-map", "0:a:0", "-c", "copy",
		"-metadata", "title="+format.Title,
		"-metadata", "artist="+format.Artist,
	)
	return runFFmpeg(ctx, args, outPath, format.Duration)
}

// by ffprobe's names
var codecs = map[string]database.MediaCodec{
	"h264":   database.MediaCodecAvc,
	"hevc":   database.MediaCodecHevc,
	"vp9":    database.MediaCodecVp9,
	"vp8":    database.MediaCodecVp8,
	"av1":    database.MediaCodecAv1,
	"aac":    database.MediaCodecAac,
	"mp3":    database.MediaCodecMp3,
	"opus":   database.MediaCodecOpus,
	"flac":   database.MediaCodecFlac,
	"vorbis": database.MediaCodecVorbis,
}
