package handlers

import (
	"slices"
	"unicode/utf16"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"
	"github.com/govdbot/govd/internal/core"
	"github.com/govdbot/govd/internal/database"
	"github.com/govdbot/govd/internal/extractors"
	"github.com/govdbot/govd/internal/models"
)

type link struct {
	url string
	// the range written right after the link, if any
	trim    *models.Trim
	trimErr error
}

// the links in a message, in order. everywhere also takes
// the ones in captions, and the ones hidden behind some words
func linksIn(msg *gotgbot.Message, everywhere bool) []link {
	if msg.Text == "" && !everywhere {
		return nil
	}
	text := msg.GetText()
	// offsets of entities count utf-16 units
	units := utf16.Encode([]rune(text))

	var links []link
	for _, entity := range msg.GetEntities() {
		var l link
		switch {
		case entity.Type == "url":
			l.url = gotgbot.ParseEntity(text, entity).Text
		case entity.Type == "text_link" && everywhere:
			l.url = entity.Url
		default:
			continue
		}
		// a range like "1:20-1:45" right after the link: only that piece is
		// wanted. anywhere else it could be a comment ("at 18:30-19:30")
		end := min(int(entity.Offset+entity.Length), len(units))
		l.trim, l.trimErr = models.ParseTrim(string(utf16.Decode(units[end:])))
		links = append(links, l)
	}
	return links
}

// whether the message is the bot's work, no matter who posted it:
// sent by it, sent through it with inline mode, or forwarded from it
func isFromBot(msg *gotgbot.Message, bot *gotgbot.Bot) bool {
	if msg.From != nil && msg.From.Id == bot.Id {
		return true
	}
	if msg.ViaBot != nil && msg.ViaBot.Id == bot.Id {
		return true
	}
	if msg.ForwardOrigin == nil {
		return false
	}
	sender := msg.ForwardOrigin.MergeMessageOrigin().SenderUser
	return sender != nil && sender.Id == bot.Id
}

type downloadOptions struct {
	// how these downloads differ from the normal ones, can be nil
	setup func(*models.ExtractorContext)
	// stop at the first link of a supported site
	onlyFirst bool
}

// downloads the links one after the other, so that the media arrive in
// order. tells whether there was any link of a supported site
func downloadLinks(
	bot *gotgbot.Bot,
	ctx *ext.Context,
	chat *database.GetOrCreateChatRow,
	links []link,
	options downloadOptions,
) bool {
	manyLinks := len(links) > 1 && !options.onlyFirst
	done := make(map[string]bool)
	allSent := true

	// the links still to come can be cancelled too
	rest := core.StartTask(ctx.EffectiveChat.Id, userID(ctx), nil)
	defer rest.End()

	for i, l := range links {
		// not all at once: the time limit starts here
		extractorCtx := extractors.FromURL(l.url)
		if extractorCtx == nil || extractorCtx.Extractor == nil {
			continue
		}
		// after following redirects, which can take a while
		if rest.Cancelled() {
			extractorCtx.CancelFunc()
			break
		}
		extractorCtx.Trim = l.trim
		extractorCtx.ManyLinks = manyLinks
		if options.setup != nil {
			options.setup(extractorCtx)
		}
		key := extractorCtx.Key()
		if done[key] || slices.Contains(chat.DisabledExtractors, extractorCtx.Extractor.ID) {
			extractorCtx.CancelFunc()
			done[key] = true
			continue
		}
		done[key] = true

		trimErr := l.trimErr
		if extractorCtx.OriginalPhotos {
			trimErr = nil // there is nothing to cut
		}
		if i == len(links)-1 || options.onlyFirst {
			// from here on there's only this one
			rest.End()
		}
		sent := startDownload(bot, ctx, extractorCtx, chat, trimErr)
		extractorCtx.CancelFunc()
		allSent = allSent && sent

		if options.onlyFirst {
			break
		}
	}

	// with a single link it's done when sending the media
	if manyLinks && len(done) > 0 && allSent && !rest.Cancelled() && chat.DeleteLinks {
		ctx.EffectiveMessage.Delete(bot, nil)
	}
	return len(done) > 0 || rest.Cancelled()
}
