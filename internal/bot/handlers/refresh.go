package handlers

import (
	"strings"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"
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

	links, onlyFirst := linksToRepeat(message, bot)
	found := downloadLinks(bot, ctx, chat, links, downloadOptions{
		setup:     setup,
		onlyFirst: onlyFirst,
	})
	if !found {
		message.Reply(bot, localization.New(chat.Language).T(&i18n.LocalizeConfig{
			MessageID: usageID,
		}), nil)
	}
	return ext.EndGroups
}

// the links after the command, or the ones in the message it replies to.
// onlyFirst says that the ones after the first are not for downloading
func linksToRepeat(message *gotgbot.Message, bot *gotgbot.Bot) (links []link, onlyFirst bool) {
	if links := linksIn(message, true); len(links) > 0 {
		return links, false
	}
	source := message.ReplyToMessage
	if source == nil {
		return nil, false
	}
	links = linksIn(source, true)

	if isFromBot(source, bot) {
		// the link is in the caption's header, which comes first. others can
		// follow, in the text of the post. in an album only the first media
		// has the caption
		onlyFirst = true
		for i := range links {
			links[i].url, links[i].trim = models.TrimFromURL(links[i].url)
			links[i].trimErr = nil
		}
	}

	_, args, _ := strings.Cut(message.GetText(), " ")
	if trim, err := models.ParseTrim(args); trim != nil || err != nil {
		for i := range links {
			links[i].trim, links[i].trimErr = trim, err
		}
	}
	return links, onlyFirst
}
