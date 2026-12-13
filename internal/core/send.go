package core

import (
	"fmt"
	"slices"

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

	var sentMessages []gotgbot.Message

	mediaGroupChunks := slices.Collect(slices.Chunk(formats, 10))

	for _, chunk := range mediaGroupChunks {
		var inputMediaList []gotgbot.InputMedia
		for i, f := range chunk {
			var caption string
			if i == 0 {
				caption = options.Caption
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

		util.SendMediaAction(bot, chatID, chunk[0].Format.Type)

		msgs, err := bot.SendMediaGroup(
			chatID,
			inputMediaList,
			messageOptions,
		)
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

		sentMessages = append(sentMessages, msgs...)
	}
	if len(sentMessages) == 0 {
		return nil, fmt.Errorf("no messages sent")
	}

	if link := linkMessage(ctx); extractorCtx.Chat.DeleteLinks && link != nil {
		go func(m *gotgbot.Message) {
			m.Delete(bot, nil)
		}(link)
	}

	if !options.IsStored && config.Env.Caching {
		err := StoreMedia(
			extractorCtx.Context,
			extractorCtx.Extractor,
			media, sentMessages,
			formats,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to cache formats: %w", err)
		}
	}
	return sentMessages, nil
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
			Caption:  options.Caption,
			IsStored: options.IsStored,
			Delete:   true,
		},
	)
	if err != nil {
		return err
	}

	msg := messages[0]
	format := formats[0]
	fileID := util.GetMessageFileID(&msg)
	format.Format.FileID = fileID

	inputMedia, err := format.Format.GetInputMedia(
		format.FilePath, format.ThumbnailFilePath,
		options.Caption, options.IsSpoiler,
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
