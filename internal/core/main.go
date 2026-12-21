package core

import (
	"errors"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"
	"github.com/govdbot/govd/internal/config"
	"github.com/govdbot/govd/internal/database"
	"github.com/govdbot/govd/internal/models"
	"github.com/govdbot/govd/internal/util"
)

func HandleDownloadTask(
	bot *gotgbot.Bot,
	ctx *ext.Context,
	extractorCtx *models.ExtractorContext,
) error {
	defer extractorCtx.FilesTracker.Cleanup()

	key := extractorCtx.Key()

	acquireQueue(key)
	defer releaseQueue(key)

	var isSpoiler bool
	if message := linkMessage(ctx); message != nil {
		isSpoiler = util.HasHashtagEntity(message, "spoiler") ||
			util.HasHashtagEntity(message, "nsfw")
		// /refresh replies to the link, or to the media it sent
		if source := message.ReplyToMessage; extractorCtx.Refresh && source != nil {
			isSpoiler = isSpoiler || source.HasMediaSpoiler ||
				util.HasHashtagEntity(source, "spoiler") ||
				util.HasHashtagEntity(source, "nsfw")
		}
	}

	taskResult, err := executeDownload(extractorCtx, false)
	if err != nil {
		return err
	}

	caption := formatCaption(
		taskResult.Media,
		bot.Username,
		extractorCtx.Chat.Captions,
	)

	extractorCtx.ReportProgress(models.StageUpload, models.ProgressUnknown)

	_, err = SendFormats(
		bot, ctx, extractorCtx,
		taskResult.Media, taskResult.Formats,
		&models.SendFormatsOptions{
			Caption:   caption,
			IsSpoiler: isSpoiler,
			IsStored:  taskResult.IsStored,
		},
	)
	if err != nil {
		return err
	}
	return nil
}

// performs the actual download operation
// this function is wrapped by singleflight
// to prevent duplicate downloads
func executeDownload(extractorCtx *models.ExtractorContext, isInline bool) (*models.TaskResult, error) {
	if config.Env.Caching && !extractorCtx.Refresh {
		task, err := taskFromDatabase(extractorCtx)
		if err == nil {
			if isInline && len(task.Media.Items) > 1 {
				return nil, util.ErrInlineMediaAlbum
			}
			err = checkAlbumLimit(
				len(task.Media.Items),
				extractorCtx.Chat,
			)
			if err != nil {
				return nil, err
			}
			extractorCtx.Debugf("media found in database")
			return task, nil
		}
	}
	resp, err := extractorCtx.Extractor.GetFunc(extractorCtx)
	if err != nil {
		return nil, err
	}
	if resp.Media == nil || len(resp.Media.Items) == 0 {
		// no media extracted (e.g. text only post)
		return nil, ErrNoMedia
	}

	if isInline && len(resp.Media.Items) > 1 {
		return nil, util.ErrInlineMediaAlbum
	}
	err = checkAlbumLimit(
		len(resp.Media.Items),
		extractorCtx.Chat,
	)
	if err != nil {
		return nil, err
	}

	if extractorCtx.OriginalPhotos() && hasPhotos(resp.Media) {
		resp.Media.ContentID = extractorCtx.OriginalsCacheID()
	}

	formats, err := downloadMediaFormats(extractorCtx, resp.Media)
	if err != nil {
		return nil, err
	}

	return &models.TaskResult{
		Media:   resp.Media,
		Formats: formats,
	}, nil
}

func taskFromDatabase(ctx *models.ExtractorContext) (*models.TaskResult, error) {
	media, err := storedMedia(ctx)
	if err != nil {
		return nil, err
	}

	formats := make([]*models.DownloadedFormat, 0, len(media.Items))
	for i, item := range media.Items {
		formats = append(formats, &models.DownloadedFormat{
			Format: item.Formats[0],
			Index:  i,
		})
	}

	return &models.TaskResult{
		Media:    media,
		Formats:  formats,
		IsStored: true,
	}, nil
}

func storedMedia(ctx *models.ExtractorContext) (*models.Media, error) {
	find := func(contentID string) (*models.Media, error) {
		mediaRow, err := database.Q().GetMediaByContentID(
			ctx.Context,
			database.GetMediaByContentIDParams{
				ExtractorID: ctx.Extractor.ID,
				ContentID:   contentID,
			},
		)
		if err != nil {
			return nil, err
		}
		return ParseStoredMedia(ctx.Context, ctx.Extractor, &mediaRow)
	}

	if !ctx.OriginalPhotos() {
		return find(ctx.CacheID())
	}
	media, err := find(ctx.OriginalsCacheID())
	if err == nil {
		for _, item := range media.Items {
			for _, format := range item.Formats {
				format.Original = format.Type == database.MediaTypePhoto
			}
		}
		return media, nil
	}
	media, err = find(ctx.CacheID())
	if err == nil && hasPhotos(media) {
		return nil, errOnlyCompressed
	}
	return media, err
}

var errOnlyCompressed = errors.New("the stored photos are not the originals")

func hasPhotos(media *models.Media) bool {
	for _, item := range media.Items {
		for _, format := range item.Formats {
			if format.Type == database.MediaTypePhoto {
				return true
			}
		}
	}
	return false
}

func checkAlbumLimit(n int, chat *database.GetOrCreateChatRow) error {
	if chat.Type == database.ChatTypeGroup {
		if n > int(chat.MediaAlbumLimit) {
			return util.ErrMediaAlbumLimitExceeded
		}
	}
	// global limit
	// TODO: make this configurable
	if n > 30 {
		return util.ErrMediaAlbumGlobalLimitExceeded
	}
	return nil
}

func validateFormat(fmt *models.MediaFormat) error {
	if util.ExceedsMaxFileSize(fmt.FileSize) {
		return util.ErrFileTooLarge
	}
	if util.ExceedsMaxDuration(fmt.Duration) {
		return util.ErrDurationTooLong
	}
	return nil
}
