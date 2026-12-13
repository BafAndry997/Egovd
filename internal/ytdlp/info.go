package ytdlp

import (
	"encoding/json"
	"fmt"

	"github.com/bytedance/sonic"
	"github.com/govdbot/govd/internal/util"
)

type Info struct {
	ID             string    `json:"id"`
	Title          string    `json:"title"`
	Description    string    `json:"description"`
	Uploader       string    `json:"uploader"`
	Channel        string    `json:"channel"`
	Duration       float64   `json:"duration"`
	Width          float64   `json:"width"`
	Height         float64   `json:"height"`
	VCodec         string    `json:"vcodec"`
	ACodec         string    `json:"acodec"`
	FormatID       string    `json:"format_id"`
	Filesize       float64   `json:"filesize"`
	FilesizeApprox float64   `json:"filesize_approx"`
	TBR            float64   `json:"tbr"`
	LiveStatus     string    `json:"live_status"`
	IsLive         bool      `json:"is_live"`
	AgeLimit       float64   `json:"age_limit"`
	Requested      []*Format `json:"requested_formats"`
	Formats        []*Format `json:"formats"`

	// set instead of everything else when the page holds several videos
	Entries []json.RawMessage `json:"entries"`
}

// the first video of a playlist, with its own json
func (info *Info) FirstEntry() (*Info, []byte, error) {
	if len(info.Entries) == 0 {
		return nil, nil, util.ErrUnavailable
	}
	entry := &Info{}
	if err := sonic.Unmarshal(info.Entries[0], entry); err != nil {
		return nil, nil, fmt.Errorf("failed to decode yt-dlp entry: %w", err)
	}
	return entry, info.Entries[0], nil
}

type Format struct {
	FormatID       string  `json:"format_id"`
	VCodec         string  `json:"vcodec"`
	ACodec         string  `json:"acodec"`
	Width          float64 `json:"width"`
	Height         float64 `json:"height"`
	AudioChannels  float64 `json:"audio_channels"`
	Protocol       string  `json:"protocol"`
	TBR            float64 `json:"tbr"`
	Filesize       float64 `json:"filesize"`
	FilesizeApprox float64 `json:"filesize_approx"`
}

// live streams have no fixed file to download
func (info *Info) Live() bool {
	switch info.LiveStatus {
	case "is_live", "is_upcoming", "post_live":
		return true
	}
	return info.IsLive
}

func (info *Info) Artist() string {
	if info.Uploader != "" {
		return info.Uploader
	}
	return info.Channel
}

// size of the selected formats in bytes, 0 when unknown
func (info *Info) EstimatedSize() int64 {
	if info.Filesize > 0 {
		return int64(info.Filesize)
	}
	if info.FilesizeApprox > 0 {
		return int64(info.FilesizeApprox)
	}
	var total float64
	for _, f := range info.Requested {
		switch {
		case f.Filesize > 0:
			total += f.Filesize
		case f.FilesizeApprox > 0:
			total += f.FilesizeApprox
		}
	}
	return int64(total)
}
