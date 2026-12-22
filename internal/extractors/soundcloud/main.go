package soundcloud

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/govdbot/govd/internal/database"
	"github.com/govdbot/govd/internal/logger"
	"github.com/govdbot/govd/internal/models"
	"github.com/govdbot/govd/internal/plugins"
	"github.com/govdbot/govd/internal/util"
	"github.com/govdbot/govd/internal/util/parser/m3u8"

	"github.com/bytedance/sonic"
	"go.uber.org/zap"
)

const (
	apiHostname = "https://api-v2.soundcloud.com/"
	baseURL     = "https://soundcloud.com/"
)

var ShortExtractor = &models.Extractor{
	ID:          "soundcloud",
	DisplayName: "SoundCloud (Short)",

	URLPattern: regexp.MustCompile(`https?:\/\/on\.soundcloud\.com\/(?P<id>\w+)`),
	Host:       []string{"soundcloud"},

	Redirect: true,

	GetFunc: func(ctx *models.ExtractorContext) (*models.ExtractorResponse, error) {
		redirectURL, err := ctx.FetchLocation(ctx.ContentURL, nil)
		if err != nil {
			return nil, fmt.Errorf("failed to get url location: %w", err)
		}
		return &models.ExtractorResponse{
			URL: redirectURL,
		}, nil
	},
}

var Extractor = &models.Extractor{
	ID:          "soundcloud",
	DisplayName: "SoundCloud",

	// the id holds the uploader too: tracks of different
	// people can end the same, and it's what the cache goes by
	URLPattern: regexp.MustCompile(`(?i)^(?:https?://)?(?:www\.|m\.|api\.|api-v2\.)?soundcloud\.com/(?P<id>tracks/(?P<track_id>\d+)|[\w-]+/[\w-]+)(?:/(?P<token>[^/?#]+))?/?(?:\?(?:secret_token=(?P<secret_token>[^&#]+))?.*)?(?:#.*)?$`),
	Host:       []string{"soundcloud"},

	GetFunc: func(ctx *models.ExtractorContext) (*models.ExtractorResponse, error) {
		media, err := GetTrackMedia(ctx)
		if err != nil {
			return nil, fmt.Errorf("failed to get media: %w", err)
		}
		return &models.ExtractorResponse{
			Media: media,
		}, nil
	},
}

func GetTrackMedia(ctx *models.ExtractorContext) (*models.Media, error) {
	var infoURL string
	var query = make(map[string]string)

	trackID := ctx.MatchGroups["track_id"]

	if trackID != "" {
		infoURL = apiHostname + "tracks/" + trackID + "?"
		token := ctx.MatchGroups["secret_token"]
		if token != "" {
			query["secret_token"] = token
		}
	} else {
		resolveTitle := ctx.ContentID
		token := ctx.MatchGroups["token"]
		if token != "" {
			resolveTitle += "/" + token
		}
		infoURL = ResolveURL(baseURL+resolveTitle) + "&"
	}

	clientID, err := GetClientID(ctx)
	if err != nil {
		return nil, err
	}

	manifest, err := GetTrackManifest(ctx, infoURL, query, clientID)
	if err != nil {
		return nil, err
	}

	if manifest.Media == nil {
		return nil, fmt.Errorf("no media found in manifest")
	}

	if manifest.User == nil {
		return nil, fmt.Errorf("no user info found in manifest")
	}

	if manifest.Policy == "BLOCK" {
		return nil, util.ErrGeoRestrictedContent
	}

	transcoding, err := pickTranscoding(manifest.Media.Transcodings)
	if err != nil {
		return nil, err
	}

	trackManifest, err := GetTrackURL(ctx, transcoding.URL, clientID)
	if err != nil {
		return nil, err
	}

	format := &models.MediaFormat{
		URL: []string{trackManifest.URL},
	}
	if transcoding.Format.Protocol == "hls" {
		formats, err := m3u8.ParseM3U8FromURL(ctx, trackManifest.URL, nil)
		if err != nil {
			return nil, fmt.Errorf("failed to get playlist: %w", err)
		}
		if len(formats) == 0 || len(formats[0].Segments) == 0 {
			return nil, fmt.Errorf("empty playlist")
		}
		format = formats[0]
	}
	format.FormatID = transcoding.Preset
	format.Type = database.MediaTypeAudio
	format.ThumbnailURL = GetThumbnailURLs(manifest.ArtworkURL)
	format.Duration = manifest.FullDuration / 1000
	format.Title = manifest.Title
	format.Artist = manifest.User.Username
	if transcoding.isMP3() {
		format.AudioCodec = database.MediaCodecMp3
		format.Plugins = []*models.Plugin{plugins.ID3}
	} else {
		format.AudioCodec = database.MediaCodecAac
		format.Plugins = []*models.Plugin{plugins.MP4Tags}
	}

	media := ctx.NewMedia()
	media.NewItem().AddFormats(format)

	return media, nil
}

func GetTrackManifest(
	ctx *models.ExtractorContext,
	trackURL string,
	query map[string]string,
	clientID string,
) (*Track, error) {
	queryParams := url.Values{}
	for k, v := range query {
		queryParams[k] = []string{v}
	}
	queryParams["client_id"] = []string{clientID}
	reqURL := trackURL + queryParams.Encode()

	zap.S().Debugf("manifest URL: %s", reqURL)

	resp, err := ctx.Fetch(
		http.MethodGet,
		reqURL, nil,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	logger.WriteFile("soundcloud_manifest_response", resp)

	if resp.StatusCode == http.StatusNotFound {
		return nil, util.ErrUnavailable
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("failed to get track info: %s", resp.Status)
	}

	var track Track
	decoder := sonic.ConfigFastest.NewDecoder(resp.Body)
	err = decoder.Decode(&track)
	if err != nil {
		return nil, fmt.Errorf("failed to parse response: %w", err)
	}

	return &track, nil
}

func GetTrackURL(
	ctx *models.ExtractorContext,
	trackURL string,
	clientID string,
) (*TrackManifest, error) {
	reqURL := trackURL + "?client_id=" + clientID

	resp, err := ctx.Fetch(
		http.MethodGet,
		reqURL, nil,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	logger.WriteFile("soundcloud_track_response", resp)

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("failed to get track URL: %s", resp.Status)
	}

	var manifest TrackManifest
	decoder := sonic.ConfigFastest.NewDecoder(resp.Body)
	err = decoder.Decode(&manifest)
	if err != nil {
		return nil, fmt.Errorf("failed to parse response: %w", err)
	}

	if strings.Contains(manifest.URL, "preview-media") {
		return nil, util.ErrPaidContent
	}

	return &manifest, nil
}
