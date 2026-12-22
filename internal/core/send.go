package core

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"
	"github.com/govdbot/govd/internal/config"
	"github.com/govdbot/govd/internal/database"
	"github.com/govdbot/govd/internal/models"
	"github.com/govdbot/govd/internal/util"
)

func SendFormats(
	bot *gotgbot.Bot,
	ctx *ext.Context,
	extractorCtx *models.ExtractorContext,
	media *models.Media,
	formats []*models.DownloadedFormat,
	options *models.SendFormatsOptions,
) ([]gotgbot.Message, error) {
	var chatID int64
	var messageOptions *gotgbot.SendMediaGroupOpts

	chat := extractorCtx.Chat

	if chat.Type == database.ChatTypeGroup {
		if len(formats) > int(chat.MediaAlbumLimit) {
			return nil, util.ErrMediaAlbumLimitExceeded
		}
		if !chat.Nsfw && media.NSFW {
			return nil, util.ErrNSFWNotAllowed
		}
	}

	switch {
	case ctx.Message != nil:
		chatID = ctx.EffectiveMessage.Chat.Id
		messageOptions = &gotgbot.SendMediaGroupOpts{
			ReplyParameters: &gotgbot.ReplyParameters{
				MessageId:                ctx.EffectiveMessage.MessageId,
				AllowSendingWithoutReply: true,
			},
		}
	case ctx.CallbackQuery != nil:
		chatID = ctx.CallbackQuery.Message.GetChat().Id
		// a menu (e.g. youtube quality) replying to the link:
		// the media goes in reply to the link itself
		if link := linkMessage(ctx); link != nil {
			messageOptions = &gotgbot.SendMediaGroupOpts{
				ReplyParameters: &gotgbot.ReplyParameters{
					MessageId:                link.MessageId,
					AllowSendingWithoutReply: true,
				},
			}
		}
	case ctx.InlineQuery != nil:
		chatID = ctx.InlineQuery.From.Id
	case ctx.ChosenInlineResult != nil:
		chatID = ctx.ChosenInlineResult.From.Id
		messageOptions = &gotgbot.SendMediaGroupOpts{
			DisableNotification: true,
		}
	default:
		return nil, fmt.Errorf("failed to get chat id")
	}

	// kept in the order of formats, whatever the order they are sent in
	sentMessages := make([]gotgbot.Message, len(formats))

	for _, chunk := range albums(formats) {
		util.SendMediaAction(bot, chatID, formats[chunk[0]].Format.Type)

		msgs, err := sendAlbum(bot, chatID, formats, chunk, options, messageOptions)
		// nothing was sent: it's all of the album or none of it
		if isBadRequest(err) && convertPhotos(extractorCtx, formats, chunk) {
			extractorCtx.Warnf("telegram refused the photos, sent again as jpeg: %v", err)
			msgs, err = sendAlbum(bot, chatID, formats, chunk, options, messageOptions)
		}
		if err != nil {
			return nil, fmt.Errorf("failed to send media group: %w", err)
		}

		// delete original messages if needed
		if options.Delete {
			go func(messages []gotgbot.Message) {
				for _, m := range messages {
					m.Delete(bot, nil)
				}
			}(msgs)
		}

		if len(msgs) != len(chunk) {
			return nil, fmt.Errorf("sent %d media, telegram answered with %d", len(chunk), len(msgs))
		}
		for i, index := range chunk {
			sentMessages[index] = msgs[i]
		}
	}
	if len(sentMessages) == 0 {
		return nil, fmt.Errorf("no messages sent")
	}

	if link := linkMessage(ctx); extractorCtx.Chat.DeleteLinks && !extractorCtx.ManyLinks && link != nil {
		go func(m *gotgbot.Message) {
			m.Delete(bot, nil)
		}(link)
	}

	if !options.IsStored && config.Env.Caching {
		err := StoreMedia(
			extractorCtx.Context,
			extractorCtx.Extractor,
			media, sentMessages,
			formats, extractorCtx.Refresh,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to cache formats: %w", err)
		}
	}
	return sentMessages, nil
}

// sends the formats with the given indexes
func sendAlbum(
	bot *gotgbot.Bot,
	chatID int64,
	formats []*models.DownloadedFormat,
	indexes []int,
	options *models.SendFormatsOptions,
	messageOptions *gotgbot.SendMediaGroupOpts,
) ([]gotgbot.Message, error) {
	inputMediaList := make([]gotgbot.InputMedia, 0, len(indexes))
	for i, index := range indexes {
		f := formats[index]
		var caption string
		described := []int{index}
		if i == 0 {
			caption = options.Caption
		}
		// files show a caption each, anything else one for the whole album
		if _, kind := f.Format.GetInfo(); kind != models.FileTypeDocument {
			described = nil
			if i == 0 {
				described = indexes
			}
		}
		if options.PhotoInfo {
			caption = withPhotoInfo(caption, formats, described)
		}
		inputMedia, err := f.Format.GetInputMedia(
			f.FilePath, f.ThumbnailFilePath,
			caption, options.IsSpoiler,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to get input media: %w", err)
		}
		inputMediaList = append(inputMediaList, inputMedia)
	}
	return bot.SendMediaGroup(chatID, inputMediaList, messageOptions)
}

// adds resolution, size and format of the photos with the given indexes
func withPhotoInfo(
	caption string,
	formats []*models.DownloadedFormat,
	indexes []int,
) string {
	var photos []*models.MediaFormat
	for _, index := range indexes {
		if f := formats[index].Format; f.Type == database.MediaTypePhoto {
			photos = append(photos, f)
		}
	}
	info := models.PhotoInfo(photos)
	if info == "" {
		return caption
	}
	return strings.TrimLeft(strings.TrimRight(caption, "\n")+"\n"+info, "\n")
}

func isBadRequest(err error) bool {
	var tgErr *gotgbot.TelegramError
	return errors.As(err, &tgErr) && tgErr.Code == http.StatusBadRequest
}

// turns the photos that aren't already into jpeg, in case telegram
// can't read them. tells whether there is something new to send
func convertPhotos(
	ctx *models.ExtractorContext,
	formats []*models.DownloadedFormat,
	indexes []int,
) bool {
	var converted bool
	for _, index := range indexes {
		f := formats[index]
		ext := filepath.Ext(f.FilePath)
		if _, kind := f.Format.GetInfo(); kind != models.FileTypePhoto ||
			(ext != ".png" && ext != ".webp") {
			continue
		}
		file, err := os.Open(f.FilePath)
		if err != nil {
			return false
		}
		outPath := strings.TrimSuffix(f.FilePath, ext) + ".jpeg"
		ctx.FilesTracker.Add(outPath)
		_, err = util.PhotoToJPEG(file, outPath)
		file.Close()
		if err != nil {
			ctx.Warnf("failed to convert %s photo: %v", ext, err)
			return false
		}
		f.FilePath = outPath
		converted = true
	}
	return converted
}

// splits the formats, by index, in albums telegram accepts: ten media at
// most, and files and audio only together with others of the same kind
func albums(formats []*models.DownloadedFormat) [][]int {
	var visual, files, audio []int
	for i, f := range formats {
		switch _, kind := f.Format.GetInfo(); kind {
		case models.FileTypeDocument:
			files = append(files, i)
		case models.FileTypeAudio:
			audio = append(audio, i)
		default:
			visual = append(visual, i)
		}
	}
	var result [][]int
	for _, group := range [][]int{visual, files, audio} {
		result = slices.AppendSeq(result, slices.Chunk(group, 10))
	}
	return result
}

// the user's message holding the link: the message itself, or the one
// a bot menu replies to when the download starts from a button
func linkMessage(ctx *ext.Context) *gotgbot.Message {
	switch {
	case ctx.Message != nil:
		return ctx.EffectiveMessage
	case ctx.CallbackQuery != nil && ctx.EffectiveMessage != nil:
		return ctx.EffectiveMessage.ReplyToMessage
	}
	return nil
}

func SendInlineFormats(
	bot *gotgbot.Bot,
	ctx *ext.Context,
	extractorCtx *models.ExtractorContext,
	media *models.Media,
	formats []*models.DownloadedFormat,
	options *models.SendFormatsOptions,
) error {
	messages, err := SendFormats(
		bot, ctx, extractorCtx,
		media, formats,
		&models.SendFormatsOptions{
			Caption:   options.Caption,
			IsStored:  options.IsStored,
			Delete:    true,
			PhotoInfo: options.PhotoInfo,
		},
	)
	if err != nil {
		return err
	}

	msg := messages[0]
	format := formats[0]
	fileID := util.GetMessageFileID(&msg)
	format.Format.FileID = fileID

	caption := options.Caption
	if options.PhotoInfo {
		caption = withPhotoInfo(caption, formats, []int{0})
	}
	inputMedia, err := format.Format.GetInputMedia(
		format.FilePath, format.ThumbnailFilePath,
		caption, options.IsSpoiler,
	)
	if err != nil {
		return err
	}

	_, _, err = bot.EditMessageMedia(
		inputMedia,
		&gotgbot.EditMessageMediaOpts{
			InlineMessageId: ctx.ChosenInlineResult.InlineMessageId,
		},
	)
	if err != nil {
		return err
	}

	return nil
}
