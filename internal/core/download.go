package core

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	"github.com/google/uuid"
	"github.com/govdbot/govd/internal/database"
	"github.com/govdbot/govd/internal/models"
	"github.com/govdbot/govd/internal/util"
	"github.com/govdbot/govd/internal/util/download"
)

func downloadMediaFormats(
	ctx *models.ExtractorContext,
	media *models.Media,
) ([]*models.DownloadedFormat, error) {
	var wg sync.WaitGroup

	ctx.DownloadFunc = downloadFormat

	numItems := len(media.Items)
	formats := make(chan *models.DownloadedFormat, numItems)
	semaphore := make(chan struct{}, 3)

	wg.Add(numItems)
	for i := range numItems {
		go func(index int) {
			defer wg.Done()
			semaphore <- struct{}{}        // acquire
			defer func() { <-semaphore }() // release
			downloadItem(ctx, formats, media.Items[index], index)
		}(i)
	}

	// close chunks channel when all downloads complete
	go func() {
		wg.Wait()
		close(formats)
	}()

	return collectDownloadedFormats(formats, numItems)
}

func downloadItem(
	ctx *models.ExtractorContext,
	formats chan<- *models.DownloadedFormat,
	item *models.MediaItem,
	index int,
) {
	var format *models.MediaFormat

	switch len(item.Formats) {
	case 0:
		formats <- &models.DownloadedFormat{
			Index: index,
			Error: fmt.Errorf("no formats found for media item at index %d", index),
		}
		return
	case 1:
		format = item.Formats[0]
	default:
		format = item.GetDefaultFormat()
	}

	if format == nil {
		formats <- &models.DownloadedFormat{
			Index: index,
			Error: fmt.Errorf("no default format found for media item at index %d", index),
		}
		return
	}

	ctx.Debugf("selected format: %s", format.ToString())

	// validate format before download
	// to avoid downloading large files
	// or unsupported formats
	err := validateFormat(format)
	if err != nil {
		formats <- &models.DownloadedFormat{
			Index: index,
			Error: err,
		}
		return
	}

	downloadedFormat, err := downloadFormat(ctx, index, format)
	if err != nil {
		formats <- &models.DownloadedFormat{
			Index: index,
			Error: err,
		}
		return
	}

	// validate format again after download
	// in case metadata extraction is done
	// after download
	err = validateFormat(format)
	if err != nil {
		formats <- &models.DownloadedFormat{
			Index: index,
			Error: err,
		}
		return
	}

	// merge audio into video if needed
	mergeFormats(item, downloadedFormat)

	for _, plugin := range format.Plugins {
		if plugin != nil {
			ctx.Debugf("running plugin: %s", plugin.ID)
			err := plugin.RunFunc(ctx, item, downloadedFormat)
			if err != nil {
				formats <- &models.DownloadedFormat{
					Index: index,
					Error: fmt.Errorf("plugin %s failed: %w", plugin.ID, err),
				}
				return
			}
		}
	}

	if ctx.AudioOnly {
		if err := extractAudio(ctx, downloadedFormat); err != nil {
			formats <- &models.DownloadedFormat{
				Index: index,
				Error: fmt.Errorf("failed to extract audio: %w", err),
			}
			return
		}
	}

	if format.Type == database.MediaTypeAudio && downloadedFormat.ThumbnailFilePath != "" {
		shrinkCover(ctx, downloadedFormat)
	}

	if ctx.Trim != nil && !format.Trimmed {
		if err := trimFormat(ctx, downloadedFormat); err != nil {
			formats <- &models.DownloadedFormat{
				Index: index,
				Error: fmt.Errorf("failed to trim: %w", err),
			}
			return
		}
	}

	formats <- downloadedFormat
}

func downloadFormat(
	ctx *models.ExtractorContext,
	index int,
	format *models.MediaFormat,
) (*models.DownloadedFormat, error) {
	if format.CustomDownload == nil {
		if len(format.URL) == 0 {
			return nil, fmt.Errorf("no URL found for selected format")
		}
		for _, formatURL := range format.URL {
			if formatURL == "" {
				return nil, fmt.Errorf("empty URL found for selected format")
			}
		}
	}

	if format.Type == database.MediaTypePhoto && ctx.OriginalPhotos {
		return downloadOriginalPhoto(ctx, index, format)
	}

	fileName := format.GetFileName()
	var filePath string
	var thumbnailFilePath string

	// images are downloaded in memory
	if format.Type == database.MediaTypePhoto {
		file, err := download.DownloadFileInMemory(
			ctx, format.URL,
			format.DownloadSettings,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to download image: %w", err)
		}

		kind, err := util.DetectImageFormat(file)
		if err != nil {
			return nil, fmt.Errorf("failed to read image: %w", err)
		}
		format.ImageFormat = kind
		format.FileSize = file.Size()

		base := strings.TrimSuffix(fileName, filepath.Ext(fileName))
		filePath, bounds, err := util.SavePhoto(file, download.ToPath(base))
		if err != nil {
			return nil, fmt.Errorf("failed to save image: %w", err)
		}
		ctx.FilesTracker.Add(filePath)
		format.Width = bounds.W
		format.Height = bounds.H

		return &models.DownloadedFormat{
			Format:   format,
			Index:    index,
			FilePath: filePath,
		}, nil
	}

	// for video and audio, download to file
	var err error
	switch {
	case format.CustomDownload != nil:
		filePath, err = format.CustomDownload(ctx, fileName)
	case len(format.Segments) > 0:
		if format.DownloadSettings != nil {
			// add decryption key to download settings if present
			format.DownloadSettings.DecryptionKey = format.DecryptionKey
		}
		filePath, err = download.DownloadFileWithSegments(
			ctx, format.InitSegment,
			format.Segments,
			fileName,
			format.DownloadSettings,
		)
	default:
		filePath, err = download.DownloadFile(
			ctx, format.URL,
			fileName, format.DownloadSettings,
		)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to download file: %w", err)
	}

	thumbnailFilePath, err = getThumbnail(ctx, format, filePath)
	if err != nil && format.Type == database.MediaTypeAudio {
		ctx.Warnf("no cover for the audio: %v", err)
		thumbnailFilePath, err = "", nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get thumbnail: %w", err)
	}

	if format.MissingMetadata() {
		// extract video metadata if missing
		// width, height, duration
		// this is needed for Telegram video messages
		// and for validating the format
		insertVideoInfo(format, filePath)
	}

	return &models.DownloadedFormat{
		Format:            format,
		Index:             index,
		FilePath:          filePath,
		ThumbnailFilePath: thumbnailFilePath,
	}, nil
}

// saves the photo just as the site sends it, no conversion to jpeg
func downloadOriginalPhoto(
	ctx *models.ExtractorContext,
	index int,
	format *models.MediaFormat,
) (*models.DownloadedFormat, error) {
	file, err := download.DownloadFileInMemory(ctx, format.URL, format.DownloadSettings)
	if err != nil {
		return nil, fmt.Errorf("failed to download image: %w", err)
	}
	// also makes sure it is an image, and not an error page
	kind, err := util.DetectImageFormat(file)
	if err != nil {
		return nil, fmt.Errorf("failed to read image: %w", err)
	}
	format.Original = true
	format.ImageFormat = kind
	format.FileSize = file.Size()

	base := strings.ReplaceAll(uuid.NewString(), "-", "")
	filePath := download.ToPath(base + "." + util.ImageExtension(kind))
	ctx.FilesTracker.Add(filePath)
	if err := util.SaveFile(file, filePath); err != nil {
		return nil, fmt.Errorf("failed to save image: %w", err)
	}

	// telegram doesn't always make a preview for files.
	// going without one is no reason to fail
	thumbnailPath := download.ToPath(base + ".thumb.jpeg")
	ctx.FilesTracker.Add(thumbnailPath)
	bounds, err := util.ImgThumbnail(file, thumbnailPath)
	if err != nil {
		ctx.Debugf("no preview for the original photo: %v", err)
		thumbnailPath = ""
	} else {
		format.Width = bounds.W
		format.Height = bounds.H
	}

	return &models.DownloadedFormat{
		Format:            format,
		Index:             index,
		FilePath:          filePath,
		ThumbnailFilePath: thumbnailPath,
	}, nil
}

func collectDownloadedFormats(
	formats chan *models.DownloadedFormat,
	numItems int,
) ([]*models.DownloadedFormat, error) {
	downloadedFormats := make([]*models.DownloadedFormat, numItems)

	var firstErr error
	formatsReceived := 0

	for df := range formats {
		formatsReceived++
		downloadedFormats[df.Index] = df
		if df.Error != nil && firstErr == nil {
			firstErr = df.Error
		}
		if formatsReceived == numItems {
			break
		}
	}

	return downloadedFormats, firstErr
}
