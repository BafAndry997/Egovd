// Package discord downloads attachments from their cdn links.
// links to messages can't work: reading a channel takes an
// account or a bot that is a member of that server.
package discord

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/govdbot/govd/internal/database"
	"github.com/govdbot/govd/internal/models"
	"github.com/govdbot/govd/internal/networking"
	"github.com/govdbot/govd/internal/util"
	"github.com/govdbot/govd/internal/util/download"
	"github.com/govdbot/govd/internal/ytdlp"
)

var Extractor = &models.Extractor{
	ID:          "discord",
	DisplayName: "Discord",

	// the query holds the signature without which discord refuses the
	// file, so it is part of the match. the id is the attachment's own
	URLPattern: regexp.MustCompile(
		`^https?://(?:cdn\.discordapp\.com|media\.discordapp\.net|cdn\.discord\.com)/(?:ephemeral-)?attachments/\d+/(?P<id>\d+)/(?P<name>[^/?#\s]+)(?:\?[^#\s]*)?`),
	Host: []string{"discordapp", "discord"},

	GetFunc: func(ctx *models.ExtractorContext) (*models.ExtractorResponse, error) {
		media, err := getAttachment(ctx)
		if err != nil {
			return nil, err
		}
		return &models.ExtractorResponse{Media: media}, nil
	},
}

var (
	photos = []string{"jpg", "jpeg", "png", "webp"}
	videos = []string{"mp4", "mov", "m4v", "webm", "mkv", "gif"}
	audios = []string{"mp3", "m4a", "aac", "ogg", "opus", "wav", "flac"}
)

func getAttachment(ctx *models.ExtractorContext) (*models.Media, error) {
	link, err := url.Parse(ctx.ContentURL)
	if err != nil {
		return nil, err
	}
	// since 2023 attachment links are signed and last about a day.
	// "ex" is when, in hex: no point in asking discord after that
	if ex, err := strconv.ParseInt(link.Query().Get("ex"), 16, 64); err == nil {
		if time.Now().After(time.Unix(ex, 0)) {
			return nil, util.ErrLinkExpired
		}
	}
	name, _ := url.PathUnescape(ctx.MatchGroups["name"])
	ext := strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))

	original := originalURL(link)
	format := &models.MediaFormat{
		FormatID: "attachment",
		URL:      []string{original},
	}
	switch {
	case contains(photos, ext):
		format.Type = database.MediaTypePhoto
	case contains(videos, ext):
		format.Type = database.MediaTypeVideo
	case contains(audios, ext):
		format.Type = database.MediaTypeAudio
		format.Title = util.Truncate(strings.TrimSuffix(name, path.Ext(name)), 200)
	default:
		return nil, util.ErrUnsupportedFile
	}

	// checked before downloading, also to tell an expired link apart
	size, err := remoteSize(ctx, original)
	if err != nil {
		return nil, err
	}
	format.FileSize = size
	if format.Type != database.MediaTypePhoto {
		format.CustomDownload = func(ctx *models.ExtractorContext, _ string) (string, error) {
			return downloadFile(ctx, format, ext)
		}
	}

	media := ctx.NewMedia()
	media.NewItem().AddFormats(format)
	return media, nil
}

// asks for the first byte only: the answer says if the link
// still works and, in Content-Range, how big the file is
func remoteSize(ctx *models.ExtractorContext, fileURL string) (int64, error) {
	resp, err := ctx.Fetch(http.MethodGet, fileURL, &networking.RequestParams{
		Headers: map[string]string{"Range": "bytes=0-0"},
	})
	if err != nil {
		return 0, fmt.Errorf("failed to reach discord: %w", err)
	}
	resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		return resp.ContentLength, nil
	case http.StatusPartialContent:
		_, total, _ := strings.Cut(resp.Header.Get("Content-Range"), "/")
		size, _ := strconv.ParseInt(total, 10, 64)
		return size, nil
	case http.StatusNotFound, http.StatusForbidden:
		// what discord answers to an expired or altered signature
		return 0, util.ErrLinkExpired
	}
	return 0, fmt.Errorf("discord answered %s", resp.Status)
}

func downloadFile(ctx *models.ExtractorContext, format *models.MediaFormat, ext string) (string, error) {
	base := strings.ReplaceAll(uuid.NewString(), "-", "")
	filePath, err := download.DownloadFile(ctx, format.URL, base+"."+ext, nil)
	if err != nil {
		return "", err
	}
	err = ytdlp.UpdateFormat(ctx, format, filePath)
	unknown := errors.Is(err, ytdlp.ErrUnknownCodec)
	if err != nil && !unknown {
		return "", err
	}
	filePath, err = ytdlp.MakePlayable(ctx, format, filePath, download.ToPath(base), unknown)
	if err != nil {
		if errors.Is(err, ytdlp.ErrUnknownCodec) {
			return "", util.ErrUnsupportedFile
		}
		return "", err
	}
	return filePath, nil
}

// media.discordapp.net is the proxy the app shows previews with: given
// format=webp&width=... it sends a smaller copy. the file as it was
// uploaded comes from the cdn, with only the signature
func originalURL(link *url.URL) string {
	// in the order discord writes them
	var query []string
	for _, key := range []string{"ex", "is", "hm"} {
		if v := link.Query().Get(key); v != "" {
			query = append(query, key+"="+url.QueryEscape(v))
		}
	}
	original := url.URL{Scheme: "https", Host: "cdn.discordapp.com", Path: link.Path, RawPath: link.RawPath}
	if link.Host != "media.discordapp.net" {
		original.Host = link.Host
	}
	if len(query) > 0 {
		original.RawQuery = strings.Join(query, "&")
	}
	return original.String()
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
