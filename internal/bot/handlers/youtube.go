package handlers

import (
	"fmt"
	"html"
	"strconv"
	"strings"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"
	"github.com/govdbot/govd/internal/core"
	"github.com/govdbot/govd/internal/extractors"
	"github.com/govdbot/govd/internal/extractors/youtube"
	"github.com/govdbot/govd/internal/localization"
	"github.com/govdbot/govd/internal/logger"
	"github.com/govdbot/govd/internal/models"
	"github.com/govdbot/govd/internal/util"
	"github.com/nicksnyder/go-i18n/v2/i18n"
)

// callback data: "yt:<video id>:<quality>:<user id>[:<trim>][:r]", where
// quality is one of youtube's (see quality.go) or ytCancel, trim is
// "<start>-<end>" in seconds, and r is there when the menu comes from
// /refresh. under the 64 bytes telegram allows.
const (
	ytCallbackPrefix = "yt:"
	ytCancel         = "x"
	ytRefresh        = "r"
)

const (
	badgeVideo = "▶️"
	badgeFile  = "📁"
	badgeAudio = "🎵"
)

// replies to a youtube link with the available qualities
// instead of downloading it straight away
func YoutubeQualityMenu(
	bot *gotgbot.Bot,
	ctx *ext.Context,
	extractorCtx *models.ExtractorContext,
) error {
	menu, err := youtube.ListQualities(extractorCtx)
	if err != nil {
		return err
	}

	localizer := localization.New(extractorCtx.Chat.Language)
	videoID, _ := youtube.ParseContentID(extractorCtx.ContentID)
	userID := ctx.EffectiveUser.Id

	data := func(quality string) string {
		s := ytCallbackPrefix + videoID + ":" + quality + ":" + strconv.FormatInt(userID, 10)
		if extractorCtx.Trim != nil {
			s += ":" + extractorCtx.Trim.String()
		}
		if extractorCtx.Refresh {
			s += ":" + ytRefresh
		}
		return s
	}
	// every button starts with a badge for what arrives:
	// a video that plays in the chat, a file, or audio
	label := func(badge string, name string, size int64) string {
		text := badge + " " + name
		if s := youtube.FormatSize(size); s != "" {
			text += " · " + s
		}
		return text
	}

	var rows [][]gotgbot.InlineKeyboardButton
	var row []gotgbot.InlineKeyboardButton
	var hasFiles bool

	// 4K / 1440p: one row per resolution, video and file side by side
	for i, opt := range menu.High {
		if i > 0 && menu.High[i-1].Label != opt.Label {
			rows = append(rows, row)
			row = nil
		}
		badge := badgeVideo
		if opt.Kind == youtube.KindFile {
			badge = badgeFile
			hasFiles = true
		}
		row = append(row, gotgbot.InlineKeyboardButton{
			Text:         label(badge, opt.Label, opt.Size),
			CallbackData: data(opt.Quality),
		})
	}
	if len(row) > 0 {
		rows = append(rows, row)
		row = nil
	}

	for _, opt := range menu.Video {
		row = append(row, gotgbot.InlineKeyboardButton{
			Text:         label(badgeVideo, opt.Label, opt.Size),
			CallbackData: data(opt.Quality),
		})
		if len(row) == 2 {
			rows = append(rows, row)
			row = nil
		}
	}
	if len(row) > 0 {
		rows = append(rows, row)
	}
	if menu.Audio != nil {
		audioText := localizer.T(&i18n.LocalizeConfig{
			MessageID: localization.YoutubeAudioButton.ID,
		})
		rows = append(rows, []gotgbot.InlineKeyboardButton{{
			Text:         label(badgeAudio, audioText, menu.Audio.Size),
			CallbackData: data(menu.Audio.Quality),
		}})
	}
	rows = append(rows, []gotgbot.InlineKeyboardButton{{
		Text: "✖️ " + localizer.T(&i18n.LocalizeConfig{
			MessageID: localization.YoutubeCancelButton.ID,
		}),
		CallbackData: data(ytCancel),
	}})

	text := localizer.T(&i18n.LocalizeConfig{
		MessageID: localization.YoutubeQualityMessage.ID,
	})
	if menu.Title != "" {
		text = "🎬 <b>" + html.EscapeString(menu.Title) + "</b>\n" + text
	}
	if extractorCtx.Trim != nil {
		text = "✂️ " + extractorCtx.Trim.Timestamps() + "\n" + text
	}
	// the legend only matters when there is something to tell apart
	if hasFiles {
		text += "\n\n" + localizer.T(&i18n.LocalizeConfig{
			MessageID: localization.YoutubeQualityLegend.ID,
			TemplateData: map[string]string{
				"Video": badgeVideo,
				"File":  badgeFile,
			},
		})
	}

	_, err = ctx.EffectiveMessage.Reply(bot, text, &gotgbot.SendMessageOpts{
		ParseMode:   gotgbot.ParseModeHTML,
		ReplyMarkup: gotgbot.InlineKeyboardMarkup{InlineKeyboard: rows},
		ReplyParameters: &gotgbot.ReplyParameters{
			MessageId:                ctx.EffectiveMessage.MessageId,
			AllowSendingWithoutReply: true,
		},
	})
	return err
}

func YoutubeQualityHandler(bot *gotgbot.Bot, ctx *ext.Context) error {
	cq := ctx.CallbackQuery
	parts := strings.Split(strings.TrimPrefix(cq.Data, ytCallbackPrefix), ":")
	refresh := len(parts) > 3 && parts[len(parts)-1] == ytRefresh
	if refresh {
		parts = parts[:len(parts)-1]
	}
	if len(parts) != 3 && len(parts) != 4 {
		cq.Answer(bot, nil)
		return ext.EndGroups
	}
	videoID, quality := parts[0], parts[1]
	ownerID, _ := strconv.ParseInt(parts[2], 10, 64)

	chat, err := util.ChatFromContext(ctx)
	if err != nil {
		logger.L.Errorf("failed to get settings from context: %v", err)
		return ext.EndGroups
	}
	localizer := localization.New(chat.Language)

	// in groups the menu belongs to whoever sent the link
	if cq.From.Id != ownerID {
		cq.Answer(bot, &gotgbot.AnswerCallbackQueryOpts{
			Text: localizer.T(&i18n.LocalizeConfig{
				MessageID: localization.YoutubeNotYourChoice.ID,
			}),
			ShowAlert: true,
		})
		return ext.EndGroups
	}

	menuMessage := ctx.EffectiveMessage
	if quality == ytCancel {
		cq.Answer(bot, nil)
		menuMessage.Delete(bot, nil)
		return ext.EndGroups
	}

	extractorCtx := extractors.FromURL("https://www.youtube.com/watch?v=" + videoID)
	if extractorCtx == nil || extractorCtx.Extractor == nil {
		cq.Answer(bot, nil)
		return ext.EndGroups
	}
	defer extractorCtx.CancelFunc()
	extractorCtx.ContentID = youtube.ContentIDWithQuality(videoID, quality)
	extractorCtx.SetChat(chat)
	extractorCtx.Refresh = refresh
	if len(parts) == 4 {
		extractorCtx.Trim, err = models.TrimFromString(parts[3])
		if err != nil {
			cq.Answer(bot, nil)
			return ext.EndGroups
		}
	}

	// the download can take longer than telegram waits for an answer,
	// so the callback is answered now and progress shows in the menu
	cq.Answer(bot, nil)
	task := core.StartTask(ctx.EffectiveChat.Id, cq.From.Id, extractorCtx.CancelFunc)
	defer task.End()
	extractorCtx.StartSending = task.StartSending
	progress := core.NewProgressInMessage(
		bot, localizer, menuMessage,
		qualityName(quality, localizer), task.CancelData(),
	)
	extractorCtx.Progress = progress.Update

	err = core.HandleDownloadTask(bot, ctx, extractorCtx)
	// before touching the menu again, or an update could land on top
	progress.Stop()
	if err != nil && !task.Cancelled() {
		// with the callback already answered, the error
		// replaces the menu text (see core.sendErrorMessage)
		core.HandleError(bot, ctx, extractorCtx, err)
		return ext.EndGroups
	}

	menuMessage.Delete(bot, nil)
	return ext.EndGroups
}

func qualityName(quality string, localizer *localization.Localizer) string {
	switch {
	case quality == youtube.QualityAudio:
		return localizer.T(&i18n.LocalizeConfig{
			MessageID: localization.YoutubeAudioButton.ID,
		})
	case strings.HasPrefix(quality, "f"):
		return string(youtube.KindFile)
	case strings.HasPrefix(quality, "v"):
		quality = quality[1:]
	}
	w, h, ok := strings.Cut(quality, "x")
	if !ok {
		return quality
	}
	wi, _ := strconv.Atoi(w)
	hi, _ := strconv.Atoi(h)
	short := min(wi, hi)
	if short >= 2160 {
		return "4K"
	}
	return fmt.Sprintf("%dp", short)
}
