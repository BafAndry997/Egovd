package plugins

import (
	"path/filepath"
	"strings"

	"github.com/govdbot/govd/internal/models"
	"github.com/govdbot/govd/internal/ytdlp"
)

// what ID3 is for mp3, for m4a
var MP4Tags = &models.Plugin{
	ID: "mp4_tags",
	RunFunc: func(ctx *models.ExtractorContext, item *models.MediaItem, format *models.DownloadedFormat) error {
		ext := filepath.Ext(format.FilePath)
		outPath := strings.TrimSuffix(format.FilePath, ext) + ".tagged" + ext
		err := ytdlp.TagAudio(ctx, format.Format, format.FilePath, format.ThumbnailFilePath, outPath)
		if err != nil {
			// it plays just as well without
			ctx.Warnf("failed to write tags: %v", err)
			return nil
		}
		format.FilePath = outPath
		return nil
	},
}
