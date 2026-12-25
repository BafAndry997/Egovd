package models

import (
	"context"
	"fmt"
	"net/http"
	"regexp"

	"github.com/govdbot/govd/internal/config"
	"github.com/govdbot/govd/internal/database"
	"github.com/govdbot/govd/internal/logger"
	"github.com/govdbot/govd/internal/networking"
	"github.com/govdbot/govd/internal/session"
)

type Extractor struct {
	ID          string
	DisplayName string

	URLPattern *regexp.Regexp
	Host       []string

	Hidden   bool
	Redirect bool

	GetFunc func(*ExtractorContext) (*ExtractorResponse, error)
}

type ExtractorContext struct {
	ContentURL  string
	ContentID   string
	MatchGroups map[string]string
	Extractor   *Extractor
	Chat        *database.GetOrCreateChatRow
	HTTPClient  *networking.HTTPClient
	Config      *config.ExtractorConfig

	// allow to track downloaded files
	FilesTracker *FilesTracker

	// context for HTTP requests and timeouts
	Context    context.Context
	CancelFunc context.CancelFunc

	// allows plugins to download additional formats
	DownloadFunc func(*ExtractorContext, int, *MediaFormat) (*DownloadedFormat, error)

	// when set, only this piece of the media is wanted
	Trim *Trim

	// download again even if the media is in the database,
	// and store the new copy in place of that one
	Refresh bool

	// only the photos are wanted, as files, just as the site has them
	OriginalPhotos bool

	// only the audio is wanted, also of videos
	AudioOnly bool

	// the message has other links too: errors must say which one
	// failed, and the message can't be deleted after this one
	ManyLinks bool

	// receives the progress of long downloads, can be nil.
	// may be called from several goroutines
	Progress func(stage ProgressStage, percent int)

	// called when everything is ready to be sent, can be nil.
	// false means that the user doesn't want it anymore
	StartSending func() bool
}

func (e *ExtractorContext) Debugf(format string, args ...interface{}) {
	if e.Chat != nil {
		logger.L.Debugf(fmt.Sprintf("[%s] [%d] %s: %s", e.ContentURL, e.Chat.ChatID, e.Extractor.ID, format), args...)
		return
	}
	logger.L.Debugf(fmt.Sprintf("[%s] %s: %s", e.ContentURL, e.Extractor.ID, format), args...)
}

func (e *ExtractorContext) Infof(format string, args ...interface{}) {
	if e.Chat != nil {
		logger.L.Infof(fmt.Sprintf("[%s] [%d] %s: %s", e.ContentURL, e.Chat.ChatID, e.Extractor.ID, format), args...)
		return
	}
	logger.L.Infof(fmt.Sprintf("[%s] %s: %s", e.ContentURL, e.Extractor.ID, format), args...)
}

func (e *ExtractorContext) Warnf(format string, args ...interface{}) {
	if e.Chat != nil {
		logger.L.Warnf(fmt.Sprintf("[%s] [%d] %s: %s", e.ContentURL, e.Chat.ChatID, e.Extractor.ID, format), args...)
		return
	}
	logger.L.Warnf(fmt.Sprintf("[%s] %s: %s", e.ContentURL, e.Extractor.ID, format), args...)
}

func (e *ExtractorContext) Errorf(format string, args ...interface{}) {
	if e.Chat != nil {
		logger.L.Errorf(fmt.Sprintf("[%s] [%d] %s: %s", e.ContentURL, e.Chat.ChatID, e.Extractor.ID, format), args...)
		return
	}
	logger.L.Errorf(fmt.Sprintf("[%s] %s: %s", e.ContentURL, e.Extractor.ID, format), args...)
}

func (e *ExtractorContext) Key() string {
	return e.Extractor.ID + "/" + e.CacheID()
}

// the id the result is stored under: a trimmed
// video must not be served to who wants all of it
func (e *ExtractorContext) CacheID() string {
	if e.Trim == nil {
		return e.ContentID
	}
	return e.ContentID + "~" + e.Trim.String()
}

// like CacheID, for the core: the original photos are kept apart from
// the ones telegram compressed, and the audio from its video
func (e *ExtractorContext) StoredID() string {
	switch {
	case e.OriginalPhotos:
		return e.CacheID() + "~orig"
	case e.AudioOnly:
		return e.CacheID() + "~audio"
	}
	return e.CacheID()
}

// the site asked to log in: the cookies are missing or no longer good
func (e *ExtractorContext) SessionRefused() {
	session.Refused(e.Extractor.ID)
}

// the site recognized the cookies
func (e *ExtractorContext) SessionAccepted() {
	session.Accepted(e.Extractor.ID)
}

func (e *ExtractorContext) SetChat(chat *database.GetOrCreateChatRow) {
	e.Chat = chat
}

func (e *ExtractorContext) NewMedia() *Media {
	contentURL := e.ContentURL
	if e.Trim != nil {
		// the link in the caption remembers the piece, for /refresh
		contentURL = e.Trim.AddToURL(contentURL)
	}
	return &Media{
		ContentID:   e.CacheID(),
		ContentURL:  contentURL,
		ExtractorID: e.Extractor.ID,
	}
}

type ExtractorResponse struct {
	URL   string
	Media *Media
}

// peforms an HTTP request with the given method,
// url and params, using the extractor's HTTP client
func (ctx *ExtractorContext) Fetch(
	method string,
	url string,
	params *networking.RequestParams,
) (*http.Response, error) {
	if params == nil {
		params = &networking.RequestParams{}
	}
	return ctx.HTTPClient.FetchWithContext(
		ctx.Context, method,
		url, params,
	)
}

func (ctx *ExtractorContext) FetchLocation(
	url string,
	params *networking.RequestParams,
) (string, error) {
	resp, err := ctx.Fetch(
		http.MethodGet,
		url, params,
	)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	redirectURL := resp.Request.URL.String()
	return redirectURL, nil
}
