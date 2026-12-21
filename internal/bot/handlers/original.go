package handlers

import (
	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"
	"github.com/govdbot/govd/internal/localization"
	"github.com/govdbot/govd/internal/models"
)

// sends the photos of a post as files, just as the site has them.
// it is used like /refresh
func OriginalHandler(bot *gotgbot.Bot, ctx *ext.Context) error {
	return repeatDownload(
		bot, ctx, localization.OriginalUsageMessage.ID,
		func(extractorCtx *models.ExtractorContext) {
			extractorCtx.OriginalPhotos = true
			// there is no piece to cut out of a photo
			extractorCtx.Trim = nil
		},
	)
}
