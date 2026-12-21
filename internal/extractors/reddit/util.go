package reddit

import (
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"

	"github.com/govdbot/govd/internal/models"
	"github.com/govdbot/govd/internal/util/parser/m3u8"
)

const hlsURLFormat = "https://v.redd.it/%s/HLSPlaylist.m3u8"

var videoURLPattern = regexp.MustCompile(`https?://v\.redd\.it/([^/]+)`)

func GetHLSFormats(
	ctx *models.ExtractorContext,
	videoURL string,
	duration int32,
) ([]*models.MediaFormat, error) {
	matches := videoURLPattern.FindStringSubmatch(videoURL)
	if len(matches) < 2 {
		return nil, nil
	}

	videoID := matches[1]
	hlsURL := fmt.Sprintf(hlsURLFormat, videoID)

	formats, err := m3u8.ParseM3U8FromURL(ctx, hlsURL, nil)
	if err != nil {
		return nil, err
	}

	for _, format := range formats {
		format.Duration = duration
	}

	return formats, nil
}

// posts link to a re-encoded preview. the uploaded file has the same name
// on i.redd.it, minus the title that newer previews have in front:
// preview.redd.it/some-title-v0-abc123.png?... is i.redd.it/abc123.png.
// previews of other sites' images (external-preview) have no original
func photoURLs(ctx *models.ExtractorContext, previewURL string) []string {
	if !ctx.OriginalPhotos() {
		return []string{previewURL}
	}
	parsed, err := url.Parse(previewURL)
	if err != nil || parsed.Host != "preview.redd.it" {
		return []string{previewURL}
	}
	name := path.Base(parsed.Path)
	if i := strings.LastIndex(name, "-"); i >= 0 {
		name = name[i+1:]
	}
	return []string{"https://i.redd.it/" + name, previewURL}
}
