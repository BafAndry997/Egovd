package handlers

import (
	"context"
	"path/filepath"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/govdbot/govd/internal/config"
	"github.com/govdbot/govd/internal/database"
	"github.com/govdbot/govd/internal/extractors"
	"github.com/govdbot/govd/internal/localization"
	"github.com/govdbot/govd/internal/logger"
	"github.com/govdbot/govd/internal/session"
	"github.com/nicksnyder/go-i18n/v2/i18n"
)

// where to export the cookies from
var cookieDomains = map[string]string{
	"instagram": "www.instagram.com",
	"twitter":   "x.com",
	"facebook":  "www.facebook.com",
	"youtube":   "www.youtube.com",
	"tiktok":    "www.tiktok.com",
}

// tells the admins about cookies to renew, for session.OnNotice
func SessionNotifier(bot *gotgbot.Bot) func(session.Notice) {
	return func(notice session.Notice) {
		recipients := sessionRecipients()
		if len(recipients) == 0 {
			logger.L.Warnf("no one to tell about the cookies of %s: ADMINS is not set", notice.ExtractorID)
			return
		}

		var message *i18n.Message
		switch notice.Status {
		case session.Missing:
			message = localization.CookiesMissingMessage
		case session.Restored:
			message = localization.CookiesRestoredMessage
		default:
			message = localization.CookiesRejectedMessage
		}
		site := siteName(notice.ExtractorID)
		domain := cookieDomains[notice.ExtractorID]
		if domain == "" {
			domain = site
		}
		data := map[string]string{
			"Site":   site,
			"Domain": domain,
			"File":   filepath.ToSlash(session.CookieFile(notice.ExtractorID)),
		}

		for _, userID := range recipients {
			text := localization.New(userLanguage(userID)).T(&i18n.LocalizeConfig{
				MessageID:    message.ID,
				TemplateData: data,
			})
			_, err := bot.SendMessage(userID, text, &gotgbot.SendMessageOpts{
				LinkPreviewOptions: &gotgbot.LinkPreviewOptions{
					IsDisabled: true,
				},
			})
			if err != nil {
				// bots can't write first: they must have started it
				logger.L.Warnf("failed to tell %d about the cookies of %s: %v", userID, notice.ExtractorID, err)
			}
		}
	}
}

// the admins or, without any, the users the bot is reserved
// to. groups in the whitelist (negative ids) don't care
func sessionRecipients() []int64 {
	if len(config.Env.Admins) > 0 {
		return config.Env.Admins
	}
	var users []int64
	for _, id := range config.Env.Whitelist {
		if id > 0 {
			users = append(users, id)
		}
	}
	return users
}

func siteName(extractorID string) string {
	for _, extractor := range extractors.Extractors {
		if extractor.ID == extractorID && !extractor.Redirect && !extractor.Hidden {
			return extractor.DisplayName
		}
	}
	return extractorID
}

// what the database holds for a language not chosen yet
const unknownLanguage = "XX"

func userLanguage(userID int64) string {
	chat, err := database.Q().GetOrCreateChat(
		context.Background(),
		database.GetOrCreateChatParams{
			ChatID:          userID,
			Type:            database.ChatTypePrivate,
			Language:        unknownLanguage,
			Captions:        config.Env.DefaultCaptions,
			Silent:          config.Env.DefaultSilent,
			Nsfw:            config.Env.DefaultNSFW,
			MediaAlbumLimit: config.Env.DefaultMediaAlbumLimit,
			DeleteLinks:     config.Env.DefaultDeleteLinks,
		},
	)
	if err != nil || chat.Language == unknownLanguage {
		return config.Env.DefaultLanguage
	}
	return chat.Language
}
