package handlers

import (
	"strings"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"
	"github.com/govdbot/govd/internal/core"
	"github.com/govdbot/govd/internal/localization"
	"github.com/govdbot/govd/internal/logger"
	"github.com/govdbot/govd/internal/util"
	"github.com/nicksnyder/go-i18n/v2/i18n"
)

// cancels everything the user is downloading in the
// chat, links still waiting for their turn included
func CancelHandler(bot *gotgbot.Bot, ctx *ext.Context) error {
	cancelled, tooLate := core.CancelAll(ctx.EffectiveChat.Id, userID(ctx))

	var lines []*i18n.Message
	if cancelled {
		lines = append(lines, localization.CancelledMessage)
	}
	if tooLate {
		lines = append(lines, localization.CancelTooLateMessage)
	}
	if len(lines) == 0 {
		if !isPrivate(ctx.EffectiveMessage) {
			// the command may be for another bot
			return ext.EndGroups
		}
		lines = append(lines, localization.CancelNothingMessage)
	}

	chat, err := util.ChatFromContext(ctx)
	if err != nil {
		logger.L.Errorf("failed to get settings from context: %v", err)
		return ext.EndGroups
	}
	localizer := localization.New(chat.Language)
	texts := make([]string, len(lines))
	for i, line := range lines {
		texts[i] = localizer.T(&i18n.LocalizeConfig{MessageID: line.ID})
	}
	ctx.EffectiveMessage.Reply(bot, strings.Join(texts, "\n"), nil)
	return ext.EndGroups
}

// the button under the progress of a download: cancels just that one.
// the message is removed by whoever is showing the progress
func CancelButtonHandler(bot *gotgbot.Bot, ctx *ext.Context) error {
	cq := ctx.CallbackQuery

	var message *i18n.Message
	var alert bool
	switch core.CancelTask(strings.TrimPrefix(cq.Data, core.CancelPrefix), cq.From.Id) {
	case core.CancelDone:
		message = localization.CancelledMessage
	case core.CancelTooLate:
		message = localization.CancelTooLateMessage
	case core.CancelNotYours:
		message = localization.CancelNotYoursMessage
		alert = true
	default:
		message = localization.CancelNothingMessage
	}

	chat, err := util.ChatFromContext(ctx)
	if err != nil {
		logger.L.Errorf("failed to get settings from context: %v", err)
		cq.Answer(bot, nil)
		return ext.EndGroups
	}
	cq.Answer(bot, &gotgbot.AnswerCallbackQueryOpts{
		Text: localization.New(chat.Language).T(&i18n.LocalizeConfig{
			MessageID: message.ID,
		}),
		ShowAlert: alert,
	})
	return ext.EndGroups
}

// 0 for messages with no user behind
func userID(ctx *ext.Context) int64 {
	if ctx.EffectiveUser == nil {
		return 0
	}
	return ctx.EffectiveUser.Id
}
