package handlers

import (
	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"
	"github.com/govdbot/govd/internal/localization"
	"github.com/govdbot/govd/internal/models"
)

// sends just the audio of a video. it is used like /refresh
func AudioHandler(bot *gotgbot.Bot, ctx *ext.Context) error {
	return repeatDownload(
		bot, ctx, localization.AudioUsageMessage.ID,
		func(extractorCtx *models.ExtractorContext) {
			extractorCtx.AudioOnly = true
		},
	)
}
