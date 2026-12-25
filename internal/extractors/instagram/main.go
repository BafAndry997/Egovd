package instagram

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"regexp"
	"strings"

	"github.com/bytedance/sonic"
	"github.com/govdbot/govd/internal/database"
	"github.com/govdbot/govd/internal/logger"
	"github.com/govdbot/govd/internal/models"
	"github.com/govdbot/govd/internal/networking"
	"github.com/govdbot/govd/internal/util"
)

var instagramHost = []string{"instagram", "ddinstagram"}

var Extractor = &models.Extractor{
	ID:          "instagram",
	DisplayName: "Instagram",

	URLPattern: regexp.MustCompile(`https:\/\/(www\.)?(?:dd)?instagram\.com\/(reels?|p|tv)\/(?P<id>[a-zA-Z0-9_-]+)`),
	Host:       instagramHost,
	Redirect:   false,

	GetFunc: func(ctx *models.ExtractorContext) (*models.ExtractorResponse, error) {
		// method 0: private api. needs a session, but it's the only one
		// that returns video urls, and it depends on no persisted query id
		var refused bool
		hasSession := HasSession(ctx)
		if hasSession {
			media, err := GetPrivateAPIMedia(ctx)
			if err == nil {
				ctx.Debugf("extracted via private api")
				return &models.ExtractorResponse{
					Media: media,
				}, nil
			}
			ctx.Debugf("private api failed: %v", err)
			refused = errors.Is(err, util.ErrAuthenticationNeeded)
		}
		// method 1: get media from GQL web API
		media, err1 := GetGQLMedia(ctx)
		if err1 == nil {
			ctx.Debugf("extracted via gql")
			return &models.ExtractorResponse{
				Media: media,
			}, nil
		}
		// method 2: get media from embed page
		media, err2 := GetEmbedMedia(ctx)
		if err2 == nil {
			ctx.Debugf("extracted via embed page")
			return &models.ExtractorResponse{
				Media: media,
			}, nil
		}
		// method 3: get media from 3rd party service (unlikely)
		media, err3 := GetIGramPost(ctx)
		if err3 == nil {
			ctx.Debugf("extracted via igram")
			return &models.ExtractorResponse{
				Media: media,
			}, nil
		}
		err := fmt.Errorf("all methods failed: %w; %w; %w", err1, err2, err3)
		if refused {
			ctx.Warnf("%v", err)
			return nil, util.ErrAuthenticationNeeded
		}
		if !hasSession {
			// the other methods rarely work without
			ctx.SessionRefused()
		}
		return nil, err
	},
}

var StoriesExtractor = &models.Extractor{
	ID:          "instagram",
	DisplayName: "Instagram Stories",

	URLPattern: regexp.MustCompile(`https:\/\/(www\.)?(?:dd)?instagram\.com\/stories\/[a-zA-Z0-9._]+\/(?P<id>\d+)`),
	Host:       instagramHost,
	Hidden:     true,

	GetFunc: func(ctx *models.ExtractorContext) (*models.ExtractorResponse, error) {
		// a story link carries the media id already. highlights have
		// one of their own, which the private api doesn't know
		if HasSession(ctx) && !strings.Contains(ctx.ContentURL, "/stories/highlights/") {
			media, err := GetPrivateAPIMediaByID(ctx, ctx.ContentID, "https://www.instagram.com/")
			if err == nil {
				ctx.Debugf("story extracted via private api")
				return &models.ExtractorResponse{
					Media: media,
				}, nil
			}
			ctx.Debugf("private api failed: %v", err)
		}
		media, err := GetIGramStory(ctx)
		return &models.ExtractorResponse{
			Media: media,
		}, err
	},
}

var ShareURLExtractor = &models.Extractor{
	ID:          "instagram",
	DisplayName: "Instagram (Share)",

	URLPattern: regexp.MustCompile(`https?:\/\/(www\.)?(?:dd)?instagram\.com\/share\/((reels?|video|s|p)\/)?(?P<id>[^\/\?]+)`),
	Host:       instagramHost,

	Redirect: true,

	GetFunc: func(ctx *models.ExtractorContext) (*models.ExtractorResponse, error) {
		redirectURL, err := ctx.FetchLocation(ctx.ContentURL, nil)
		if err != nil {
			return nil, fmt.Errorf("failed to get url location: %w", err)
		}
		return &models.ExtractorResponse{URL: redirectURL}, nil
	},
}

func GetGQLMedia(ctx *models.ExtractorContext) (*models.Media, error) {
	graphData, err := GetGQLData(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get graph data: %w", err)
	}
	return ParseGQLMedia(ctx, graphData.ShortcodeMedia)
}

func GetPrivateAPIMedia(ctx *models.ExtractorContext) (*models.Media, error) {
	mediaID, err := ShortcodeToMediaID(ctx.ContentID)
	if err != nil {
		return nil, fmt.Errorf("failed to build media id: %w", err)
	}
	return GetPrivateAPIMediaByID(ctx, mediaID, "https://www.instagram.com/p/"+ctx.ContentID+"/")
}

// works for anything with a media id: posts, reels and stories
func GetPrivateAPIMediaByID(
	ctx *models.ExtractorContext,
	mediaID string,
	referer string,
) (*models.Media, error) {
	csrf, _ := InstagramSession(ctx.HTTPClient.Cookies)

	// instagram keeps moving the web api between hosts and answers a request
	// shaped for the wrong one with a generic "something went wrong", so the
	// known variants are tried in order until one returns the media
	var errs []string
	var refused bool
	for i, variant := range privateAPIVariants(referer, csrf) {
		item, err := fetchPrivateMedia(ctx, variant, mediaID)
		if err == nil {
			ctx.Debugf("private api answered on %s", variant.name)
			ctx.SessionAccepted()
			return ParsePrivateMedia(ctx, item)
		}
		errs = append(errs, variant.name+": "+err.Error())
		if i == 0 {
			// the one made for the cookies of a browser. the others
			// can ask to log in even when the session is fine
			refused = errors.Is(err, util.ErrAuthenticationNeeded)
		}
	}
	if refused {
		ctx.SessionRefused()
		return nil, fmt.Errorf("%w: %s", util.ErrAuthenticationNeeded, strings.Join(errs, "; "))
	}
	return nil, errors.New(strings.Join(errs, "; "))
}

type privateAPIVariant struct {
	name     string
	endpoint string
	headers  map[string]string
}

func privateAPIVariants(referer string, csrf string) []privateAPIVariant {
	web := func(site string) map[string]string {
		headers := map[string]string{
			"X-IG-App-ID":      instagramAppID,
			"X-ASBD-ID":        "129477",
			"X-IG-WWW-Claim":   "0",
			"X-Requested-With": "XMLHttpRequest",
			"Accept":           "*/*",
			"Accept-Language":  "en-US,en;q=0.9",
			"Referer":          referer,
			"Sec-Fetch-Dest":   "empty",
			"Sec-Fetch-Mode":   "cors",
			"Sec-Fetch-Site":   site,
			"User-Agent":       privateAPIUserAgent,
		}
		if site != "same-origin" {
			headers["Origin"] = "https://www.instagram.com"
		}
		if csrf != "" {
			headers["X-CSRFToken"] = csrf
		}
		return headers
	}
	return []privateAPIVariant{
		{name: "www", endpoint: privateAPIWebEndpoint, headers: web("same-origin")},
		{name: "i", endpoint: privateAPIEndpoint, headers: web("same-site")},
		{name: "app", endpoint: privateAPIEndpoint, headers: map[string]string{
			"X-IG-App-ID":     instagramAndroidAppID,
			"Accept":          "*/*",
			"Accept-Language": "en-US",
			"User-Agent":      instagramAndroidUserAgent,
		}},
	}
}

// what instagram says when the session is over,
// or when the account has to be verified first
var sessionRefusedMessages = map[string]bool{
	"login_required":      true,
	"user_has_logged_out": true,
	"checkpoint_required": true,
	"challenge_required":  true,
}

func sessionRefusedPath(path string) bool {
	for _, prefix := range []string{"/accounts/login", "/accounts/suspended", "/challenge", "/suspended"} {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}

func fetchPrivateMedia(
	ctx *models.ExtractorContext,
	variant privateAPIVariant,
	mediaID string,
) (*PrivateMediaItem, error) {
	resp, err := ctx.Fetch(
		http.MethodGet,
		fmt.Sprintf(variant.endpoint, mediaID),
		&networking.RequestParams{
			Headers: variant.headers,
		},
	)
	if err != nil {
		return nil, fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	logger.WriteFile("ig_private_api_response_"+variant.name, resp)

	// without a valid session instagram answers with the web app itself
	contentType := resp.Header.Get("Content-Type")
	if !strings.Contains(contentType, "json") {
		// the final url tells why: /accounts/login means the session was
		// rejected, /challenge or /suspended means the account is blocked
		finalURL := ""
		if resp.Request != nil && resp.Request.URL != nil {
			finalURL = resp.Request.URL.Path
		}
		err := fmt.Errorf("%s, got %q (ended at %q)", resp.Status, contentType, finalURL)
		if sessionRefusedPath(finalURL) {
			err = fmt.Errorf("%w: %w", util.ErrAuthenticationNeeded, err)
		}
		return nil, err
	}

	var response PrivateMediaResponse
	decoder := sonic.ConfigFastest.NewDecoder(resp.Body)
	if err := decoder.Decode(&response); err != nil {
		return nil, fmt.Errorf("%s, failed to parse response: %w", resp.Status, err)
	}
	if resp.StatusCode != http.StatusOK || len(response.Items) == 0 {
		message := response.Message
		if message == "" {
			message = "no items in response"
		}
		err := fmt.Errorf("%s, %q", resp.Status, message)
		if resp.StatusCode == http.StatusUnauthorized || sessionRefusedMessages[message] {
			err = fmt.Errorf("%w: %w", util.ErrAuthenticationNeeded, err)
		}
		return nil, err
	}
	return response.Items[0], nil
}

func GetEmbedMedia(ctx *models.ExtractorContext) (*models.Media, error) {
	embedURL := fmt.Sprintf(
		"https://www.instagram.com/p/%s/embed/captioned",
		ctx.ContentID,
	)
	resp, err := ctx.Fetch(
		http.MethodGet,
		embedURL,
		&networking.RequestParams{
			Headers: webHeaders,
		},
	)
	if err != nil {
		return nil, fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	logger.WriteFile("ig_embed_response", resp)

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("failed to get embed page: %s", resp.Status)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response body: %w", err)
	}
	graphData, err := ParseEmbedGQL(body)
	if err != nil {
		return nil, fmt.Errorf("failed to parse embed page: %w", err)
	}
	return ParseGQLMedia(ctx, graphData)
}

func GetIGramPost(ctx *models.ExtractorContext) (*models.Media, error) {
	details, err := GetPostFromIGram(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get post: %w", err)
	}

	media := ctx.NewMedia()
	for _, obj := range details.Items {
		urlObj, contentURL, err := GetIGramMediaURL(obj.URL)
		if err != nil {
			return nil, err
		}
		// the thumbnail is optional: if igram doesn't provide a usable
		// one, it gets extracted from the video itself later on
		var thumbnailURL string
		if obj.Thumb != "" {
			thumbnailURL, err = GetCDNURL(obj.Thumb)
			if err != nil {
				ctx.Debugf("failed to parse igram thumbnail URL: %v", err)
			}
		}
		fileExt := urlObj.Ext
		formatID := urlObj.Type
		switch fileExt {
		case "mp4":
			item := media.NewItem()
			item.AddFormats(&models.MediaFormat{
				FormatID:     formatID,
				Type:         database.MediaTypeVideo,
				URL:          []string{contentURL},
				VideoCodec:   database.MediaCodecAvc,
				AudioCodec:   database.MediaCodecAac,
				ThumbnailURL: optionalURL(thumbnailURL),
			},
			)
		case "jpg", "png", "webp", "heic", "jpeg":
			item := media.NewItem()
			item.AddFormats(&models.MediaFormat{
				Type:     database.MediaTypePhoto,
				FormatID: formatID,
				URL:      []string{contentURL},
			})
		default:
			return nil, fmt.Errorf("unknown format: %s", fileExt)
		}
	}

	if len(media.Items) == 0 {
		return nil, fmt.Errorf("no media found")
	}

	return media, nil
}

func GetIGramStory(ctx *models.ExtractorContext) (*models.Media, error) {
	details, err := GetStoryFromIGram(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get story: %w", err)
	}

	if len(details.Result) == 0 {
		return nil, util.ErrUnavailable
	}
	result := details.Result[0]
	isVideo := len(result.VideoVersions) > 0

	media := ctx.NewMedia()
	item := media.NewItem()
	if isVideo {
		video := GetBestVideoVersion(result.VideoVersions)
		if video == nil || video.URL == "" {
			return nil, fmt.Errorf("no video url found")
		}
		item.AddFormats(&models.MediaFormat{
			FormatID:   "video",
			Type:       database.MediaTypeVideo,
			URL:        []string{video.URL},
			VideoCodec: database.MediaCodecAvc,
			AudioCodec: database.MediaCodecAac,
		})
	} else {
		if result.ImageVersions == nil {
			return nil, fmt.Errorf("no image versions found")
		}
		image := GetBestCandidate(result.ImageVersions.Candidates)
		if image == nil || image.URL == "" {
			return nil, fmt.Errorf("no image url found")
		}
		item.AddFormats(&models.MediaFormat{
			Type:     database.MediaTypePhoto,
			FormatID: "photo",
			URL:      []string{image.URL},
		})
	}

	if len(media.Items) == 0 {
		return nil, fmt.Errorf("no media found")
	}

	return media, nil
}

func GetPostFromIGram(ctx *models.ExtractorContext) (*IGramResponse, error) {
	contentURL := "https://www.instagram.com/p/" + ctx.ContentID + "/"
	apiURL := fmt.Sprintf("https://%s/api/convert", igramHostname)
	payload, err := IGramBodyFromURL(contentURL)
	if err != nil {
		return nil, fmt.Errorf("failed to build signed payload: %w", err)
	}

	headers := map[string]string{
		"Content-Type": "application/json",
	}
	maps.Copy(headers, igramHeaders)

	resp, err := ctx.Fetch(
		http.MethodPost,
		apiURL,
		&networking.RequestParams{
			Body:    payload,
			Headers: headers,
		},
	)
	if err != nil {
		return nil, fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	logger.WriteFile("ig_3party_response", resp)

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("failed to get response: %s", resp.Status)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response body: %w", err)
	}
	response, err := ParseIGramResponse(body)
	if err != nil {
		return nil, fmt.Errorf("failed to parse response: %w", err)
	}
	return response, nil
}

func GetStoryFromIGram(ctx *models.ExtractorContext) (*IGramStoryResponse, error) {
	apiURL := fmt.Sprintf("https://%s/api/v1/instagram/story", igramHostname)
	payload, err := IGramBodyFromParams(map[string]string{
		"url": ctx.ContentURL,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to build signed payload: %w", err)
	}

	headers := map[string]string{
		"Content-Type": "application/json",
	}
	maps.Copy(headers, igramHeaders)

	resp, err := ctx.Fetch(
		http.MethodPost,
		apiURL,
		&networking.RequestParams{
			Body:    payload,
			Headers: headers,
		},
	)
	if err != nil {
		return nil, fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	logger.WriteFile("ig_story_3party_response", resp)

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("failed to get response: %s", resp.Status)
	}

	var story IGramStoryResponse
	decoder := sonic.ConfigFastest.NewDecoder(resp.Body)
	err = decoder.Decode(&story)
	if err != nil {
		return nil, fmt.Errorf("failed to parse response: %w", err)
	}

	return &story, nil
}
