package handlers

import (
	"slices"
	"strings"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"
	"github.com/PaulSonOfLars/gotgbot/v2/ext/handlers/filters/message"
	"github.com/govdbot/govd/internal/config"
	"github.com/govdbot/govd/internal/core"
	"github.com/govdbot/govd/internal/database"
	"github.com/govdbot/govd/internal/extractors"
	"github.com/govdbot/govd/internal/extractors/youtube"
	"github.com/govdbot/govd/internal/localization"
	"github.com/govdbot/govd/internal/logger"
	"github.com/govdbot/govd/internal/models"
	"github.com/govdbot/govd/internal/util"
)

func URLFilter(msg *gotgbot.Message) bool {
	return message.Text(msg) &&
		!message.Command(msg) &&
		message.Entity("url")(msg)
}

// a range like "1:20-1:45" right after the link: only that piece is
// wanted. anywhere else it could be a comment ("at 18:30-19:30")
func trimFromMessage(msg *gotgbot.Message, url string) (*models.Trim, error) {
	_, after, _ := strings.Cut(msg.Text, url)
	return models.ParseTrim(after)
}

func URLHandler(bot *gotgbot.Bot, ctx *ext.Context) error {
	message := ctx.EffectiveMessage

	url := util.URLFromMessage(message)
	if url == "" {
		return ext.EndGroups
	}

	if util.HasHashtagEntity(message, "skip") {
		return ext.EndGroups
	}

	extractorCtx := extractors.FromURL(url)
	if extractorCtx == nil || extractorCtx.Extractor == nil {
		return ext.EndGroups
	}

	defer extractorCtx.CancelFunc()

	chat, err := util.ChatFromContext(ctx)
	if err != nil {
		logger.L.Errorf("failed to get settings from context: %v", err)
		return ext.EndGroups
	}
	if chat != nil && slices.Contains(chat.DisabledExtractors, extractorCtx.Extractor.ID) {
		return ext.EndGroups
	}

	extractorCtx.Trim, err = trimFromMessage(message, url)
	startDownload(bot, ctx, extractorCtx, chat, err)
	return ext.EndGroups
}

// downloads and sends the media, or shows the youtube menu.
// trimErr is what came out of reading the range, if any
func startDownload(
	bot *gotgbot.Bot,
	ctx *ext.Context,
	extractorCtx *models.ExtractorContext,
	chat *database.GetOrCreateChatRow,
	trimErr error,
) {
	extractorCtx.SetChat(chat)

	err := util.SendTypingAction(bot, chat.ChatID)
	if err != nil {
		core.HandleError(bot, ctx, extractorCtx, err)
		return
	}
	if trimErr != nil {
		core.HandleError(bot, ctx, extractorCtx, util.ErrInvalidTrim)
		return
	}

	if extractorCtx.Extractor.ID == youtube.Extractor.ID {
		if extractorCtx.OriginalPhotos {
			core.HandleError(bot, ctx, extractorCtx, util.ErrNoPhotos)
			return
		}
		quality, fixed := youtube.QualityFromSetting(chat.YoutubeQuality)
		switch {
		case fixed:
			extractorCtx.ContentID = youtube.ContentIDWithQuality(extractorCtx.ContentID, quality)
		case config.Env.YoutubeAskQuality:
			err = YoutubeQualityMenu(bot, ctx, extractorCtx)
			if err != nil {
				core.HandleError(bot, ctx, extractorCtx, err)
			}
			return
		}
	}

	progress := core.NewProgressReply(bot, localization.New(chat.Language), ctx.EffectiveMessage)
	defer progress.Delete()
	extractorCtx.Progress = progress.Update

	err = core.HandleDownloadTask(bot, ctx, extractorCtx)
	if err != nil {
		core.HandleError(bot, ctx, extractorCtx, err)
	}
}
