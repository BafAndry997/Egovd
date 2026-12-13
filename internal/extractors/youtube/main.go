package youtube

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"

	"github.com/govdbot/govd/internal/logger"
	"github.com/govdbot/govd/internal/models"
	"github.com/govdbot/govd/internal/util"
	"github.com/govdbot/govd/internal/ytdlp"

	"github.com/bytedance/sonic"
)

var Extractor = &models.Extractor{
	ID:          "youtube",
	DisplayName: "YouTube",

	URLPattern: regexp.MustCompile(`(?:https?:)?(?:\/\/)?(?:(?:www|m)\.)?(?:youtube(?:-nocookie)?\.com\/(?:(?:watch\?(?:.*&)?v=)|(?:embed\/)|(?:v\/)|(?:shorts\/))|youtu\.be\/)(?P<id>[\w-]{11})(?:[?&].*)?`),
	Host: []string{
		"youtube",
		"youtu",
		"youtube-nocookie",
	},

	GetFunc: func(ctx *models.ExtractorContext) (*models.ExtractorResponse, error) {
		video, err := GetVideo(ctx)
		if err != nil {
			return nil, err
		}
		return &models.ExtractorResponse{
			Media: video,
		}, nil
	},
}

// yt-dlp first, invidious instances (if configured) as a fallback
func GetVideo(ctx *models.ExtractorContext) (*models.Media, error) {
	if ctx.Config == nil {
		return nil, fmt.Errorf("youtube not configured")
	}
	hasInstances := len(ctx.Config.Instance) > 0

	media, err := GetVideoFromYtdlp(ctx)
	switch {
	case err == nil:
		return media, nil
	case errors.Is(err, ytdlp.ErrMissing) && !hasInstances:
		return nil, fmt.Errorf("youtube needs yt-dlp installed or an invidious instance configured")
	case ytdlp.IsContentError(err) || !hasInstances:
		return nil, err
	}
	if !errors.Is(err, ytdlp.ErrMissing) {
		ctx.Warnf("yt-dlp failed, trying invidious: %v", err)
	}
	return GetVideoFromInv(ctx)
}

func GetVideoFromInv(ctx *models.ExtractorContext) (*models.Media, error) {
	if ctx.Config == nil {
		return nil, fmt.Errorf("youtube not configured")
	}
	err := fmt.Errorf("no youtube instance configured")
	for i := range ctx.Config.Instance {
		var instance string
		instance, err = GetInvInstance(ctx, i)
		if err != nil {
			continue
		}
		var media *models.Media
		media, err = GetFromInstance(ctx, instance)
		if err == nil {
			return media, nil
		}
		ctx.Debugf("invidious instance %s failed: %v", instance, err)
	}
	return nil, err
}

func GetFromInstance(ctx *models.ExtractorContext, instance string) (*models.Media, error) {
	videoID, _ := ParseContentID(ctx.ContentID)
	reqURL := instance +
		invEndpoint +
		videoID +
		"?local=true" // proxied CDN

	ctx.Debugf("proxied invidious api: %s", reqURL)

	resp, err := ctx.Fetch(
		http.MethodGet,
		reqURL, nil,
	)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	logger.WriteFile("inv_youtube_response", resp)

	var data *InvResponse
	decoder := sonic.ConfigFastest.NewDecoder(resp.Body)
	err = decoder.Decode(&data)
	if err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}

	switch data.Error {
	case "This video may be inappropriate for some users.":
		return nil, util.ErrAgeRestricted
	default:
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("bad response: %s", resp.Status)
		}
	}

	formats := ParseInvFormats(data, instance)
	if len(formats) == 0 {
		return nil, fmt.Errorf("no formats found")
	}

	media := ctx.NewMedia()
	item := media.NewItem()
	item.AddFormats(formats...)

	return media, nil
}
