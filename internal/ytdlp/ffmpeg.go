package ytdlp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strconv"
	"time"

	"github.com/govdbot/govd/internal/config"
	"github.com/govdbot/govd/internal/database"
	"github.com/govdbot/govd/internal/models"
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
	if video && format.VideoCodec == "" {
		return fmt.Errorf("unsupported video codec in the downloaded file")
	}
	if !audio {
		format.AudioCodec = ""
	}
	if seconds, err := strconv.ParseFloat(probe.Format.Duration, 64); err == nil && seconds > 0 {
		format.Duration = int32(max(math.Round(seconds), 1))
		format.Bitrate = int64(float64(format.FileSize) * 8 / seconds)
	}
	return nil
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
