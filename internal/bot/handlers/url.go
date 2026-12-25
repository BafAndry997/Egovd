package handlers

import (
	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"
	"github.com/PaulSonOfLars/gotgbot/v2/ext/handlers/filters/message"
	"github.com/govdbot/govd/internal/config"
	"github.com/govdbot/govd/internal/core"
	"github.com/govdbot/govd/internal/database"
	"github.com/govdbot/govd/internal/extractors/youtube"
	"github.com/govdbot/govd/internal/localization"
	"github.com/govdbot/govd/internal/logger"
	"github.com/govdbot/govd/internal/models"
	"github.com/govdbot/govd/internal/util"
)

func URLFilter(msg *gotgbot.Message) bool {
	return !message.Command(msg) && len(linksIn(msg, isPrivate(msg))) > 0
}

// what reaches the bot in private is meant for it, so links are looked for
// everywhere. in groups only the ones written in plain sight count, or it
// would answer to any post with some links at the bottom
func isPrivate(msg *gotgbot.Message) bool {
	return msg.Chat.Type == gotgbot.ChatTypePrivate
}

func URLHandler(bot *gotgbot.Bot, ctx *ext.Context) error {
	message := ctx.EffectiveMessage

	// its own media have a link in the caption: they aren't requests
	if isFromBot(message, bot) || util.HasHashtagEntity(message, "skip") {
		return ext.EndGroups
	}

	chat, err := util.ChatFromContext(ctx)
	if err != nil {
		logger.L.Errorf("failed to get settings from context: %v", err)
		return ext.EndGroups
	}
	downloadLinks(bot, ctx, chat, linksIn(message, isPrivate(message)), downloadOptions{})
	return ext.EndGroups
}

// downloads and sends the media, or shows the youtube menu.
// trimErr is what came out of reading the range, if any.
// tells whether the media was sent
func startDownload(
	bot *gotgbot.Bot,
	ctx *ext.Context,
	extractorCtx *models.ExtractorContext,
	chat *database.GetOrCreateChatRow,
	trimErr error,
) bool {
	extractorCtx.SetChat(chat)

	task := core.StartTask(ctx.EffectiveChat.Id, userID(ctx), extractorCtx.CancelFunc)
	defer task.End()
	extractorCtx.StartSending = task.StartSending

	err := util.SendTypingAction(bot, chat.ChatID)
	if err != nil {
		core.HandleError(bot, ctx, extractorCtx, err)
		return false
	}
	if trimErr != nil {
		core.HandleError(bot, ctx, extractorCtx, util.ErrInvalidTrim)
		return false
	}

	if extractorCtx.Extractor.ID == youtube.Extractor.ID {
		if extractorCtx.OriginalPhotos {
			core.HandleError(bot, ctx, extractorCtx, util.ErrNoPhotos)
			return false
		}
		quality, fixed := youtube.QualityFromSetting(chat.YoutubeQuality)
		switch {
		case extractorCtx.AudioOnly:
			// one of the qualities: same copy as the one from the menu
			extractorCtx.AudioOnly = false
			extractorCtx.ContentID = youtube.ContentIDWithQuality(extractorCtx.ContentID, youtube.QualityAudio)
		case fixed:
			extractorCtx.ContentID = youtube.ContentIDWithQuality(extractorCtx.ContentID, quality)
		case config.Env.YoutubeAskQuality:
			err = YoutubeQualityMenu(bot, ctx, extractorCtx)
			if err != nil && !task.Cancelled() {
				core.HandleError(bot, ctx, extractorCtx, err)
			}
			return false
		}
	}

	progress := core.NewProgressReply(
		bot, localization.New(chat.Language),
		ctx.EffectiveMessage, task.CancelData(),
	)
	defer progress.Delete()
	extractorCtx.Progress = progress.Update

	err = core.HandleDownloadTask(bot, ctx, extractorCtx)
	if task.Cancelled() {
		return false
	}
	if err != nil {
		core.HandleError(bot, ctx, extractorCtx, err)
		return false
	}
	return true
}
