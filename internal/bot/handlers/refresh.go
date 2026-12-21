package handlers

import (
	"strings"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"
	"github.com/govdbot/govd/internal/extractors"
	"github.com/govdbot/govd/internal/localization"
	"github.com/govdbot/govd/internal/logger"
	"github.com/govdbot/govd/internal/models"
	"github.com/govdbot/govd/internal/util"
	"github.com/nicksnyder/go-i18n/v2/i18n"
)

// downloads a media again, replacing the copy in the database. it works
// in reply to a link or to what the bot sent for it, or with the link
// after the command. a range after the command goes over the source's
func RefreshHandler(bot *gotgbot.Bot, ctx *ext.Context) error {
	return repeatDownload(
		bot, ctx, localization.RefreshUsageMessage.ID,
		func(extractorCtx *models.ExtractorContext) {
			extractorCtx.Refresh = true
		},
	)
}

// what the commands about an earlier download have in common.
// setup tells how this one differs from sending the link again
func repeatDownload(
	bot *gotgbot.Bot,
	ctx *ext.Context,
	usageID string,
	setup func(*models.ExtractorContext),
) error {
	message := ctx.EffectiveMessage

	chat, err := util.ChatFromContext(ctx)
	if err != nil {
		logger.L.Errorf("failed to get settings from context: %v", err)
		return ext.EndGroups
	}

	extractorCtx, err := contextToRepeat(message)
	if extractorCtx == nil {
		message.Reply(bot, localization.New(chat.Language).T(&i18n.LocalizeConfig{
			MessageID: usageID,
		}), nil)
		return ext.EndGroups
	}
	defer extractorCtx.CancelFunc()

	setup(extractorCtx)
	if extractorCtx.OriginalPhotos {
		err = nil // about the range, which doesn't matter
	}
	startDownload(bot, ctx, extractorCtx, chat, err)
	return ext.EndGroups
}

// nil when no link is found. the error is about the range
func contextToRepeat(message *gotgbot.Message) (*models.ExtractorContext, error) {
	if url := util.URLFromMessage(message); url != "" {
		extractorCtx := extractors.FromURL(url)
		if extractorCtx == nil {
			return nil, nil
		}
		var err error
		extractorCtx.Trim, err = trimFromMessage(message, url)
		return extractorCtx, err
	}

	source := message.ReplyToMessage
	if source == nil {
		return nil, nil
	}
	extractorCtx, err := contextFromSource(source)
	if extractorCtx == nil {
		return nil, nil
	}
	_, args, _ := strings.Cut(message.Text, " ")
	if trim, argsErr := models.ParseTrim(args); trim != nil || argsErr != nil {
		extractorCtx.Trim = trim
		return extractorCtx, argsErr
	}
	return extractorCtx, err
}

func contextFromSource(source *gotgbot.Message) (*models.ExtractorContext, error) {
	// the message with the link
	if url := util.URLFromMessage(source); url != "" {
		extractorCtx := extractors.FromURL(url)
		if extractorCtx == nil {
			return nil, nil
		}
		var err error
		extractorCtx.Trim, err = trimFromMessage(source, url)
		return extractorCtx, err
	}
	// a media of the bot: the link is in the caption's header, which
	// comes first. in an album only the first media has the caption
	for _, entity := range source.CaptionEntities {
		var url string
		switch entity.Type {
		case "text_link":
			url = entity.Url
		case "url":
			url = gotgbot.ParseEntity(source.Caption, entity).Text
		default:
			continue
		}
		url, trim := models.TrimFromURL(url)
		if extractorCtx := extractors.FromURL(url); extractorCtx != nil {
			extractorCtx.Trim = trim
			return extractorCtx, nil
		}
	}
	return nil, nil
}
