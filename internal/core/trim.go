package core

import (
	"context"
	"path/filepath"
	"strings"
	"time"

	"github.com/govdbot/govd/internal/database"
	"github.com/govdbot/govd/internal/models"
	"github.com/govdbot/govd/internal/util"
	"github.com/govdbot/govd/internal/util/libav"
	"github.com/govdbot/govd/internal/ytdlp"
)

// an exact cut gets at most this long before settling for a copy
const exactTrimTimeout = 2 * time.Minute

// cuts ctx.Trim out of a file downloaded whole,
// for the extractors that can't fetch just a piece
func trimFormat(ctx *models.ExtractorContext, df *models.DownloadedFormat) error {
	format := df.Format
	if format.Type == database.MediaTypePhoto {
		return nil
	}
	if err := ytdlp.UpdateFormat(ctx, format, df.FilePath); err != nil {
		return err
	}
	piece, err := ctx.Trim.Within(format.Duration)
	if err != nil {
		return util.ErrInvalidTrim
	}

	ext := filepath.Ext(df.FilePath)
	outPath := strings.TrimSuffix(df.FilePath, ext) + ".trim" + ext

	// codecs telegram doesn't play stay as they are: those
	// are files people want in their original quality
	var maxrate int64
	if format.Type == database.MediaTypeVideo && format.VideoCodec == database.MediaCodecAvc {
		maxrate = ytdlp.TrimMaxrate(piece.Seconds())
	}
	if maxrate > 0 {
		subCtx, cancel := context.WithTimeout(ctx.Context, exactTrimTimeout)
		sub := *ctx
		sub.Context = subCtx
		err = ytdlp.Cut(&sub, df.FilePath, outPath, maxrate)
		cancel()
		if err != nil {
			ctx.Warnf("exact trim failed, copying the streams: %v", err)
		}
	}
	if maxrate == 0 || err != nil {
		if err := ytdlp.Cut(ctx, df.FilePath, outPath, 0); err != nil {
			if ctx.Context.Err() != nil {
				return util.ErrTimeout
			}
			return err
		}
	}

	df.FilePath = outPath
	format.Trimmed = true
	if err := ytdlp.UpdateFormat(ctx, format, outPath); err != nil {
		return err
	}
	if format.Type == database.MediaTypeVideo && df.ThumbnailFilePath != "" {
		// the old one shows the start of the whole video
		if _, err := libav.ExtractVideoThumbnail(outPath, df.ThumbnailFilePath); err != nil {
			df.ThumbnailFilePath = ""
		}
	}
	return nil
}
