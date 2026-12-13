// Package sites holds the extractors that are nothing
// more than a url pattern handed over to yt-dlp.
package sites

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"time"

	"github.com/govdbot/govd/internal/config"
	"github.com/govdbot/govd/internal/database"
	"github.com/govdbot/govd/internal/models"
	"github.com/govdbot/govd/internal/util"
	"github.com/govdbot/govd/internal/ytdlp"
)

// only links matching these patterns ever reach yt-dlp, which would
// otherwise open any address it's given, the local network included.
// hosts are matched without their suffix, so every
// pattern must be anchored and spell out the whole domain
var Extractors = []*models.Extractor{
	newExtractor("twitch", "Twitch",
		[]string{"twitch"},
		`^https?://(?:clips\.twitch\.tv/|(?:(?:www|m)\.)?twitch\.tv/(?:(?:\w+/)?clip/|videos/))(?P<id>[\w-]+)`,
	),
	newExtractor("vimeo", "Vimeo",
		[]string{"vimeo"},
		`^https?://(?:(?:www\.)?vimeo\.com/(?:channels/[\w-]+/)?|player\.vimeo\.com/video/)(?P<id>\d+(?:/[0-9a-f]+)?)(?:\?h=[0-9a-f]+)?`,
	),
	newExtractor("dailymotion", "Dailymotion",
		[]string{"dailymotion", "dai"},
		`^https?://(?:(?:www\.)?dailymotion\.com/video/|dai\.ly/)(?P<id>[a-zA-Z0-9]+)`,
	),
	newExtractor("bluesky", "Bluesky",
		[]string{"bsky"},
		`^https?://bsky\.app/profile/(?P<id>[\w.:%-]+/post/\w+)`,
	),
	newExtractor("bilibili", "Bilibili",
		[]string{"bilibili"},
		`^https?://(?:(?:www|m)\.)?bilibili\.com/video/(?P<id>(?:BV|bv|av)\w+(?:/?\?p=\d+)?)`,
	),
	newExtractor("streamable", "Streamable",
		[]string{"streamable"},
		`^https?://(?:www\.)?streamable\.com/(?P<id>[a-z0-9]+)`,
	),
}

func newExtractor(id string, name string, host []string, pattern string) *models.Extractor {
	return &models.Extractor{
		ID:          id,
		DisplayName: name,
		URLPattern:  regexp.MustCompile(pattern),
		Host:        host,
		GetFunc: func(ctx *models.ExtractorContext) (*models.ExtractorResponse, error) {
			media, err := getMedia(ctx)
			if err != nil {
				return nil, err
			}
			return &models.ExtractorResponse{Media: media}, nil
		},
	}
}

const (
	// 1080p in either orientation. "?" lets in
	// the sites that don't say how big a video is
	box  = "[width<=?1920][height<=?1920]"
	h264 = "[vcodec~='^(avc|h264)']"
	aac  = "[acodec~='^(mp4a|aac)']"

	// h264 + aac first, so telegram plays it in the chat
	selector = "bv" + h264 + box + "+ba" + aac +
		"/b" + h264 + box + "/b" + box + "/bv*" + box + "+ba/b"
)

func getMedia(ctx *models.ExtractorContext) (*models.Media, error) {
	runner, err := ytdlp.New(ctx.Extractor.ID)
	if err != nil {
		return nil, err
	}
	info, infoJSON, err := runner.Resolve(ctx, ctx.ContentURL,
		"-f", selector,
		// for the sites that only tell the height, which
		// the box above can't keep from going over 1080p
		"-S", "lang,quality,res:1080",
		// a post can hold several videos: the first one
		"--playlist-items", "1",
	)
	if err != nil {
		return nil, err
	}
	if len(info.Entries) > 0 {
		// yt-dlp can't load a playlist back, only its videos
		info, infoJSON, err = info.FirstEntry()
		if err != nil {
			return nil, err
		}
	}
	if info.Live() {
		return nil, util.ErrUnavailable
	}
	if info.FormatID == "" {
		return nil, fmt.Errorf("yt-dlp selected no format")
	}

	seconds := int32(math.Round(info.Duration))
	size := info.EstimatedSize()
	if ctx.Trim != nil {
		piece, err := ctx.Trim.Within(seconds)
		if err != nil {
			return nil, util.ErrInvalidTrim
		}
		if seconds > 0 {
			size = size * int64(piece.Seconds()) / int64(seconds)
		}
		seconds = piece.Seconds()
	}

	// the real codecs and size are read from the file once it's
	// there: many sites don't declare them, or get them wrong
	format := &models.MediaFormat{
		Type:       database.MediaTypeVideo,
		FormatID:   util.Truncate(info.FormatID, 100),
		VideoCodec: database.MediaCodecAvc,
		AudioCodec: database.MediaCodecAac,
		Width:      int32(info.Width),
		Height:     int32(info.Height),
		Duration:   seconds,
		FileSize:   size,
		Title:      util.Truncate(info.Title, 200),
		Artist:     util.Truncate(info.Artist(), 200),
	}
	format.CustomDownload = func(ctx *models.ExtractorContext, _ string) (string, error) {
		return download(ctx, runner, info, infoJSON, format)
	}

	media := ctx.NewMedia()
	media.SetCaption(info.Title)
	if info.AgeLimit >= 18 {
		media.SetNSFW()
	}
	media.NewItem().AddFormats(format)
	return media, nil
}

func download(
	ctx *models.ExtractorContext,
	runner *ytdlp.Runner,
	info *ytdlp.Info,
	infoJSON []byte,
	format *models.MediaFormat,
) (string, error) {
	dl, err := runner.NewDownload(ctx, infoJSON)
	if err != nil {
		return "", err
	}
	defer dl.Close(ctx)

	if ctx.Trim != nil {
		filePath, err := dl.FetchTrimmed(ctx, format, info.FormatID, dl.Base, ytdlp.TrimMaxrate(format.Duration))
		if err == nil {
			return filePath, nil
		}
		if ctx.Context.Err() != nil {
			return "", util.ErrTimeout
		}
		if !info.CanFetchWhole() {
			return "", err
		}
		// the core then cuts it
		ctx.Warnf("yt-dlp: failed to fetch just the piece, downloading the whole video: %v", err)
	}
	filePath, err := dl.Fetch(ctx, info.FormatID, dl.Base)
	if err != nil {
		return "", err
	}
	if err := ytdlp.UpdateFormat(ctx, format, filePath); err != nil {
		return "", err
	}
	return makePlayable(ctx, format, filePath, dl.Base+".h264.mp4")
}

// leaves time to send the original if the encode takes too long
const reencodeTimeout = 3 * time.Minute

// some sites only have codecs telegram doesn't play in the chat (twitch
// clips are all hevc). short videos are re-encoded to h264,
// the others go as a file, as they are
func makePlayable(
	ctx *models.ExtractorContext,
	format *models.MediaFormat,
	filePath string,
	outPath string,
) (string, error) {
	if _, kind := format.GetInfo(); kind != models.FileTypeDocument {
		return filePath, nil
	}
	if float64(format.Duration) > config.Env.YtdlpReencodeMax.Seconds() {
		return filePath, nil
	}
	maxrate := ytdlp.TrimMaxrate(format.Duration)
	if maxrate == 0 {
		return filePath, nil
	}
	if format.Bitrate > 0 {
		// h264 needs more than newer codecs, but not any amount
		maxrate = min(maxrate, max(format.Bitrate*5/2, 1_500_000))
	}
	ctx.Debugf("re-encoding %s to h264 (maxrate %d)", format.VideoCodec, maxrate)

	subCtx, cancel := context.WithTimeout(ctx.Context, reencodeTimeout)
	defer cancel()
	sub := *ctx
	sub.Context = subCtx
	encoded := *format
	err := ytdlp.Reencode(&sub, format, filePath, outPath, maxrate)
	if err == nil {
		err = ytdlp.UpdateFormat(&sub, &encoded, outPath)
	}
	if err != nil {
		if ctx.Context.Err() != nil {
			return "", util.ErrTimeout
		}
		ctx.Warnf("re-encoding failed, sending the original: %v", err)
		return filePath, nil
	}
	*format = encoded
	return outPath, nil
}
