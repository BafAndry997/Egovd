package soundcloud

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/govdbot/govd/internal/logger"
	"github.com/govdbot/govd/internal/models"
	"github.com/govdbot/govd/internal/util"
)

// the mobile page and the desktop one write it differently
var clientIDPattern = regexp.MustCompile(
	`(?:"clientId"\s*:|"apiClient"\s*,\s*"data"\s*:\s*\{\s*"id"\s*:)\s*"([0-9a-zA-Z]{32})"`)

func ResolveURL(targetURL string) string {
	return apiHostname +
		"resolve?url=" +
		url.PathEscape(targetURL)
}

// from the best to the smallest, not all of them always exist
func GetThumbnailURLs(artworkURL string) []string {
	if artworkURL == "" {
		return nil
	}
	return []string{
		strings.Replace(artworkURL, "-large", "-original", 1),
		strings.Replace(artworkURL, "-large", "-t500x500", 1),
		artworkURL,
	}
}

// recent tracks only come as aac in pieces (hls), some
// of the older ones only as mp3, whole or in pieces
func pickTranscoding(transcodings []*Transcoding) (*Transcoding, error) {
	var best *Transcoding
	var bestScore int
	var encrypted, snipped bool

	for _, t := range transcodings {
		if t.Snipped {
			snipped = true
			continue
		}
		if strings.Contains(t.Format.Protocol, "encrypted") {
			encrypted = true
			continue
		}
		var score int
		switch {
		case t.Preset == "aac_160k" && t.Format.Protocol == "hls":
			score = 4
		case t.isMP3() && t.Format.Protocol == "progressive":
			score = 3
		case t.isMP3() && t.Format.Protocol == "hls":
			score = 2
		case strings.HasPrefix(t.Preset, "aac") && t.Format.Protocol == "hls":
			score = 1
		}
		if score > bestScore {
			best, bestScore = t, score
		}
	}

	switch {
	case best != nil:
		return best, nil
	case snipped:
		return nil, util.ErrPaidContent
	case encrypted:
		return nil, util.ErrProtected
	}
	return nil, fmt.Errorf("no suitable format found")
}

func (t *Transcoding) isMP3() bool {
	return strings.HasPrefix(t.Preset, "mp3")
}

func GetClientID(ctx *models.ExtractorContext) (string, error) {
	resp, err := ctx.Fetch(
		http.MethodGet,
		baseURL, nil,
	)
	if err != nil {
		return "", fmt.Errorf("failed to get main page: %w", err)
	}
	defer resp.Body.Close()

	logger.WriteFile("soundcloud_main_page", resp)

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("failed to read response body: %w", err)
	}

	clientMatch := clientIDPattern.FindSubmatch(body)
	if clientMatch != nil {
		clientID := string(clientMatch[1])
		return clientID, nil
	}

	return "", fmt.Errorf("client ID not found")
}
