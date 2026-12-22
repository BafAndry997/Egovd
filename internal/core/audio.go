package core

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/govdbot/govd/internal/database"
	"github.com/govdbot/govd/internal/models"
	"github.com/govdbot/govd/internal/util"
	"github.com/govdbot/govd/internal/ytdlp"
)

// leaves only what can have audio, and tells whether there is any.
// where the audio is on its own there's no need for the video
func keepAudio(media *models.Media) bool {
	items := media.Items[:0]
	for _, item := range media.Items {
		format := item.GetDefaultAudioFormat()
		for _, kind := range []database.MediaType{database.MediaTypeAudio, database.MediaTypeVideo} {
			if format != nil {
				break
			}
			ofKind := &models.MediaItem{Formats: item.FilterFormats(func(f *models.MediaFormat) bool {
				return f.Type == kind
			})}
			format = ofKind.GetDefaultFormat()
			if format == nil && len(ofKind.Formats) > 0 {
				// codecs not known yet
				format = ofKind.Formats[0]
			}
		}
		if format != nil {
			item.Formats = []*models.MediaFormat{format}
			items = append(items, item)
		}
	}
	media.Items = items
	return len(items) > 0
}

// replaces a downloaded video with its audio
func extractAudio(ctx *models.ExtractorContext, df *models.DownloadedFormat) error {
	outBase := strings.TrimSuffix(df.FilePath, filepath.Ext(df.FilePath))
	filePath, err := ytdlp.ExtractAudio(ctx, df.Format, df.FilePath, outBase)
	if err != nil {
		return err
	}
	df.FilePath = filePath
	return nil
}

// telegram wants the covers of audio small,
// unlike the ones embedded in the file
func shrinkCover(ctx *models.ExtractorContext, df *models.DownloadedFormat) {
	cover := strings.TrimSuffix(df.FilePath, filepath.Ext(df.FilePath)) + ".cover.jpeg"
	ctx.FilesTracker.Add(cover)
	if err := shrinkImage(df.ThumbnailFilePath, cover); err != nil {
		ctx.Warnf("no cover for the audio: %v", err)
		cover = ""
	}
	df.ThumbnailFilePath = cover
}

func shrinkImage(path string, outPath string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	_, err = util.ImgThumbnail(file, outPath)
	return err
}

// telegram counts on these to show a track
const maxTrackTitle = 64

// drops the videos that turned out to be silent, unless they all
// are, and gives a name to the tracks that don't have one
func finishAudio(
	ctx *models.ExtractorContext,
	media *models.Media,
	formats []*models.DownloadedFormat,
	err error,
) ([]*models.DownloadedFormat, error) {
	var items []*models.MediaItem
	var tracks []*models.DownloadedFormat
	for i, df := range formats {
		if errors.Is(df.Error, util.ErrNoAudio) {
			continue
		}
		if df.Error != nil {
			return nil, df.Error
		}
		df.Index = len(tracks)
		tracks = append(tracks, df)
		items = append(items, media.Items[i])
	}
	if len(tracks) == 0 {
		return nil, err
	}
	media.Items = items

	title, _, _ := strings.Cut(strings.TrimSpace(media.Caption), "\n")
	if short := util.Truncate(title, maxTrackTitle); short != title {
		title = strings.TrimSpace(short) + "…"
	}
	if title == "" {
		title = media.ExtractorID + " " + ctx.ContentID
	}
	for _, df := range tracks {
		if df.Format.Title == "" {
			df.Format.Title = title
		}
		if df.Format.Artist == "" {
			df.Format.Artist = ctx.Extractor.DisplayName
		}
	}
	return tracks, nil
}
