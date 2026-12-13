package youtube

import (
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"time"

	"github.com/govdbot/govd/internal/config"
	"github.com/govdbot/govd/internal/database"
	"github.com/govdbot/govd/internal/models"
	"github.com/govdbot/govd/internal/util"
	"github.com/govdbot/govd/internal/ytdlp"
)

// resolves the format with yt-dlp and leaves the actual download
// to yt-dlp as well, since it handles youtube's signatures,
// po tokens and throttling, which the built-in downloader can't
func GetVideoFromYtdlp(ctx *models.ExtractorContext) (*models.Media, error) {
	runner, err := ytdlp.New("youtube")
	if err != nil {
		return nil, err
	}

	videoID, quality := ParseContentID(ctx.ContentID)
	plan, err := planFor(quality)
	if err != nil {
		return nil, err
	}

	info, infoJSON, err := runner.Resolve(ctx, watchURL(videoID), "-f", plan.selector)
	if err != nil {
		return nil, err
	}
	if info.Live() {
		return nil, util.ErrUnavailable
	}
	if info.FormatID == "" {
		return nil, fmt.Errorf("yt-dlp selected no format")
	}

	seconds, share, err := wantedLength(ctx, info)
	if err != nil {
		return nil, err
	}

	format := &models.MediaFormat{
		Type:       database.MediaTypeVideo,
		FormatID:   info.FormatID,
		VideoCodec: util.ParseVideoCodec(info.VCodec),
		AudioCodec: util.ParseAudioCodec(info.ACodec),
		Width:      int32(info.Width),
		Height:     int32(info.Height),
		Duration:   seconds,
		Bitrate:    int64(info.TBR * 1000),
		FileSize:   int64(float64(info.EstimatedSize()) * share),
		Title:      info.Title,
		Artist:     info.Artist(),
		// no ThumbnailURL on purpose: youtube thumbnails have black
		// bars on some videos, and the downloader would overwrite the
		// video size with the thumbnail's. a frame is extracted instead.
	}
	if format.VideoCodec == "" {
		format.Type = database.MediaTypeAudio
		// cover art for the audio player. hqdefault always exists
		// and is a plain jpeg, unlike the thumbnail yt-dlp reports
		format.ThumbnailURL = []string{"https://i.ytimg.com/vi/" + videoID + "/hqdefault.jpg"}
	}
	format.CustomDownload = func(ctx *models.ExtractorContext, _ string) (string, error) {
		return downloadWithYtdlp(ctx, runner, info, infoJSON, format, plan)
	}

	ctx.Debugf("yt-dlp: selected format %s (%s + %s)", info.FormatID, info.VCodec, info.ACodec)

	media := ctx.NewMedia()
	media.SetCaption(info.Title)
	media.NewItem().AddFormats(format)

	return media, nil
}

// how many seconds of the video are wanted,
// and what share of the whole video that is
func wantedLength(ctx *models.ExtractorContext, info *ytdlp.Info) (int32, float64, error) {
	total := int32(math.Round(info.Duration))
	if ctx.Trim == nil {
		return total, 1, nil
	}
	piece, err := ctx.Trim.Within(total)
	if err != nil {
		return 0, 0, util.ErrInvalidTrim
	}
	if total <= 0 {
		return piece.Seconds(), 1, nil
	}
	return piece.Seconds(), float64(piece.Seconds()) / float64(total), nil
}

func downloadWithYtdlp(
	ctx *models.ExtractorContext,
	runner *ytdlp.Runner,
	info *ytdlp.Info,
	infoJSON []byte,
	format *models.MediaFormat,
	plan downloadPlan,
) (string, error) {
	dl, err := runner.NewDownload(ctx, infoJSON)
	if err != nil {
		return "", err
	}
	defer dl.Close(ctx)

	if ctx.Trim != nil {
		filePath, err := downloadPiece(ctx, dl, format, plan)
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
		return downloadOriginal(ctx, dl, format)
	}

	var maxrate int64
	timeout := reencodeTimeout
	switch plan.mode {
	case planAuto:
		maxrate = reencodeBitrate(format)
	case planHires:
		maxrate = hiresRate(format.Duration, plan.short)
		timeout = hiresReencodeTimeout
		if maxrate == 0 {
			ctx.Warnf("yt-dlp: no room to re-encode at %dp, using youtube's h264", plan.short)
		}
	}

	if maxrate > 0 {
		subCtx, cancel := context.WithTimeout(ctx.Context, timeout)
		sub := *ctx
		sub.Context = subCtx
		filePath, err := downloadReencoded(&sub, dl, format, plan, maxrate)
		cancel()
		if err == nil {
			return filePath, nil
		}
		if ctx.Context.Err() != nil {
			return "", util.ErrTimeout
		}
		ctx.Warnf("yt-dlp: re-encoding failed, using youtube's h264: %v", err)
	}
	return downloadOriginal(ctx, dl, format)
}

// the selected streams exactly as youtube serves them
func downloadOriginal(
	ctx *models.ExtractorContext,
	dl *ytdlp.Download,
	format *models.MediaFormat,
) (string, error) {
	ctx.Debugf("yt-dlp: downloading format %s", format.FormatID)
	filePath, err := dl.Fetch(ctx, format.FormatID, dl.Base)
	if err != nil {
		return "", err
	}

	// the size from the info json is often an estimate,
	// the real one is needed for the size limit check
	if err := ytdlp.UpdateFormat(ctx, format, filePath); err != nil {
		return "", err
	}
	return filePath, nil
}

// only the piece in ctx.Trim, whatever the length of the video
func downloadPiece(
	ctx *models.ExtractorContext,
	dl *ytdlp.Download,
	format *models.MediaFormat,
	plan downloadPlan,
) (string, error) {
	selector := plan.selector
	var maxrate int64
	if format.Type == database.MediaTypeVideo {
		box := plan.box
		if plan.mode == planOriginal {
			box = fmt.Sprintf("[width<=%d][height<=%d]", format.Width, format.Height)
		}
		// long pieces are copied, so they must be h264 already
		maxrate = ytdlp.TrimMaxrate(format.Duration)
		selector = pieceSelector(box, maxrate > 0 || plan.mode == planOriginal)
		if plan.mode == planOriginal {
			maxrate = 0
		}
	}
	ctx.Debugf("yt-dlp: downloading %s only (maxrate %d)", ctx.Trim.Timestamps(), maxrate)
	return dl.FetchTrimmed(ctx, format, selector, dl.Base, maxrate)
}

func downloadReencoded(
	ctx *models.ExtractorContext,
	dl *ytdlp.Download,
	format *models.MediaFormat,
	plan downloadPlan,
	maxrate int64,
) (string, error) {
	ctx.Debugf("yt-dlp: downloading vp9/av1 source to re-encode (maxrate %d)", maxrate)
	// mp4 rather than mkv: mkv rounds timestamps to the millisecond,
	// which turns 59.94 fps into an irregular frame rate
	srcPath, err := dl.Fetch(ctx, sourceSelector(plan.box), dl.Base+".src")
	if err != nil {
		return "", err
	}
	defer os.Remove(srcPath)

	outPath := dl.Base + ".mp4"
	err = ytdlp.Reencode(ctx, srcPath, outPath, maxrate, format.Duration)
	if err == nil {
		err = ytdlp.UpdateFormat(ctx, format, outPath)
	}
	if err != nil {
		// a half-written output would make the fallback download
		// see it as "already downloaded" and skip it
		os.Remove(outPath)
		return "", err
	}
	return outPath, nil
}

// returns the peak bitrate for the h264 re-encode, or 0 when the video
// should be sent with youtube's own h264 (too long, or too little room
// under the size limit for re-encoding to be worth it)
func reencodeBitrate(format *models.MediaFormat) int64 {
	if format.Type != database.MediaTypeVideo {
		return 0
	}
	return reencodeRate(format.Duration, format.Bitrate)
}

// the peak bitrate for re-encoding a video of the given length whose
// youtube h264 runs at the given bitrate; 0 means no re-encode
func reencodeRate(seconds int32, youtubeBitrate int64) int64 {
	maxDuration := config.Env.YtdlpReencodeMax
	if maxDuration <= 0 || seconds <= 0 || float64(seconds) > maxDuration.Seconds() {
		return 0
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return 0
	}
	// stay ~10% under the size limit, leaving room for the audio
	budget := float64(config.Env.MaxFileSize)*8*0.9/float64(seconds) - 192_000
	maxrate := min(budget, 15_000_000)
	// 2.5x what youtube spends is plenty to get rid of the blocks;
	// more only makes the file bigger
	if youtubeBitrate > 0 {
		maxrate = min(maxrate, 2.5*float64(youtubeBitrate))
	}
	// with fewer bits than youtube's own h264 the re-encode
	// would come out worse than what it is meant to replace
	if maxrate < 1_500_000 || int64(maxrate) < youtubeBitrate {
		return 0
	}
	return int64(maxrate)
}

// the re-encode gets at most this long, so that if it hangs
// there is still time to fall back to youtube's own h264.
// 1440p/4k takes several times longer to encode.
const (
	reencodeTimeout      = 2 * time.Minute
	hiresReencodeTimeout = 4 * time.Minute
)

// the peak bitrate for an h264 re-encode above 1080p (short side
// 1440 or 2160), or 0 when the size limit leaves too few bits for it
// to look better than youtube's 1080p h264
func hiresRate(seconds int32, short int) int64 {
	maxDuration := config.Env.YtdlpReencodeMax
	if maxDuration <= 0 || seconds <= 0 || float64(seconds) > maxDuration.Seconds() {
		return 0
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return 0
	}
	ceiling, floor := 25_000_000.0, 6_000_000.0
	if short >= 2160 {
		ceiling, floor = 40_000_000.0, 10_000_000.0
	}
	budget := float64(config.Env.MaxFileSize)*8*0.9/float64(seconds) - 192_000
	rate := min(budget, ceiling)
	if rate < floor {
		return 0
	}
	return int64(rate)
}
