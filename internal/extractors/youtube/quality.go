package youtube

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/govdbot/govd/internal/config"
	"github.com/govdbot/govd/internal/models"
	"github.com/govdbot/govd/internal/util"
	"github.com/govdbot/govd/internal/ytdlp"
)

// a quality the user picked from the menu travels in the content id,
// as "<video id>@<quality>": that keeps each quality apart in the
// cache and in the download queue without touching the core.
// quality is one of:
//
//	"<w>x<h>"   youtube's h264 inside that box (re-encoded when short)
//	"v<w>x<h>"  vp9/av1 inside that box re-encoded to h264 (1440p, 4k)
//	"f<id>"     youtube format <id> sent as it is, as a file (vp9/av1)
//	QualityAudio
const QualityAudio = "a"

type planMode int

const (
	// youtube's h264, re-encoded from vp9/av1 for short videos
	planAuto planMode = iota
	// the selected streams exactly as youtube serves them
	planOriginal
	// vp9/av1 above 1080p, always re-encoded to h264
	planHires
)

type downloadPlan struct {
	selector string
	// the box the vp9/av1 source must fit in when re-encoding
	box  string
	mode planMode
	// short side of the box, sets the bitrate of a hires re-encode
	short int
}

func planFor(quality string) (downloadPlan, error) {
	invalid := fmt.Errorf("invalid youtube quality %q", quality)
	switch {
	case quality == "":
		return downloadPlan{selector: config.Env.YtdlpFormat, box: defaultBox}, nil
	case quality == QualityAudio:
		return downloadPlan{selector: audioSelector, mode: planOriginal}, nil
	case strings.HasPrefix(quality, "f"):
		// the id comes from callback data, which a client can forge
		id := quality[1:]
		if id == "" || strings.Trim(id, "0123456789") != "" {
			return downloadPlan{}, invalid
		}
		return downloadPlan{
			selector: id + "+ba[acodec^=mp4a][audio_channels<=?2]/" + id + "+ba",
			mode:     planOriginal,
		}, nil
	case strings.HasPrefix(quality, "v"):
		w, h, ok := parseDimensions(quality[1:])
		if !ok {
			return downloadPlan{}, invalid
		}
		box := fmt.Sprintf("[width<=%d][height<=%d]", w, h)
		// the h264 selection is only the fallback if the re-encode fails
		return downloadPlan{selector: videoSelector(box), box: box, mode: planHires, short: min(w, h)}, nil
	default:
		w, h, ok := parseDimensions(quality)
		if !ok {
			return downloadPlan{}, invalid
		}
		box := fmt.Sprintf("[width<=%d][height<=%d]", w, h)
		return downloadPlan{selector: videoSelector(box), box: box}, nil
	}
}

// the box used when no quality was picked: 1080p in either orientation
const defaultBox = "[width<=1920][height<=1920]"

// what a chat can set as its quality: to be asked,
// one of these heights, or audio only
const (
	SettingAsk   = "ask"
	SettingAudio = "audio"
)

var SettingHeights = []string{"1080", "720", "480"}

func ValidSetting(setting string) bool {
	return setting == SettingAsk || setting == SettingAudio ||
		slices.Contains(SettingHeights, setting)
}

// the quality to download for a chat's setting,
// false when the setting leaves the choice open
func QualityFromSetting(setting string) (string, bool) {
	if setting == SettingAudio {
		return QualityAudio, true
	}
	if !slices.Contains(SettingHeights, setting) {
		return "", false
	}
	short, err := strconv.Atoi(setting)
	if err != nil {
		return "", false
	}
	// a square box as wide as a 16:9 video that high, so it takes
	// both orientations. rounded up to let 854x480 in
	long := (short*16 + 8) / 9
	return fmt.Sprintf("%dx%d", long, long), true
}

const audioSelector = "ba[acodec^=mp4a][audio_channels<=?2]/ba[acodec^=mp4a]/ba"

// how many video qualities the menu offers at most
const maxMenuOptions = 4

func ParseContentID(contentID string) (videoID string, quality string) {
	videoID, quality, _ = strings.Cut(contentID, "@")
	return videoID, quality
}

func ContentIDWithQuality(videoID string, quality string) string {
	return videoID + "@" + quality
}

func watchURL(videoID string) string {
	return "https://www.youtube.com/watch?v=" + videoID
}

func parseDimensions(quality string) (int, int, bool) {
	ws, hs, ok := strings.Cut(quality, "x")
	if !ok {
		return 0, 0, false
	}
	w, err1 := strconv.Atoi(ws)
	h, err2 := strconv.Atoi(hs)
	if err1 != nil || err2 != nil || w <= 0 || h <= 0 {
		return 0, 0, false
	}
	return w, h, true
}

// h264 + stereo aac inside the box, so telegram plays it inline
func videoSelector(box string) string {
	return "bv[vcodec^=avc1]" + box + "+ba[acodec^=mp4a][audio_channels<=?2]" +
		"/bv[vcodec^=avc1]" + box + "+ba[acodec^=mp4a]" +
		"/b[vcodec^=avc1][acodec^=mp4a]" + box +
		"/bv*" + box + "+ba/b" + box + "/bv*+ba/b"
}

// vp9 first (highest bitrate), then av1. both hold up in scenes
// where youtube's h264 turns into blocks (stage lights, glitter)
func sourceSelector(box string) string {
	return "bv[vcodec^=vp9]" + box + "+ba[acodec^=mp4a][audio_channels<=?2]" +
		"/bv[vcodec^=av01]" + box + "+ba[acodec^=mp4a][audio_channels<=?2]"
}

// the streams to take a piece from. they have to be hls, made of small
// segments: youtube throttles the plain files unless they are asked for
// in chunks, which ffmpeg doesn't do. hls has no av1, and
// doesn't declare the audio codec (it's aac)
func pieceSelector(box string, anyCodec bool) string {
	const hls = "[protocol^=m3u8]"
	h264 := "bv[vcodec^=avc1]" + hls + box + "+ba" + hls
	if !anyCodec {
		return h264
	}
	return "bv[vcodec^=vp09]" + hls + box + "+ba" + hls + "/" + h264
}

type QualityKind string

const (
	// plays in the chat (h264)
	KindVideo QualityKind = "video"
	// youtube's own vp9/av1, sent as a file
	KindFile QualityKind = "file"
)

type QualityOption struct {
	// "1080p", "4K"..., or empty for audio
	Label string
	// only set for the options above 1080p, which come in both kinds
	Kind QualityKind
	// what goes after "@" in the content id
	Quality string
	// estimated size in bytes, 0 when unknown
	Size int64
}

type QualityMenu struct {
	Title string
	// above 1080p, highest first, file and video of the same
	// resolution next to each other
	High    []*QualityOption
	Video   []*QualityOption
	Audio   *QualityOption
	Seconds int32
}

// lists the qualities the user can pick for a video: one entry per
// h264 resolution (as the bot sends h264), plus audio only. entries
// that would go over the size limit are left out.
func ListQualities(ctx *models.ExtractorContext) (*QualityMenu, error) {
	runner, err := ytdlp.New("youtube")
	if err != nil {
		return nil, err
	}
	videoID, _ := ParseContentID(ctx.ContentID)

	info, _, err := runner.Resolve(ctx, watchURL(videoID))
	if err != nil {
		return nil, err
	}
	if info.Live() {
		return nil, util.ErrUnavailable
	}
	// with a trim everything is sized on the piece, not on the video
	seconds, share, err := wantedLength(ctx, info)
	if err != nil {
		return nil, err
	}
	if util.ExceedsMaxDuration(seconds) {
		return nil, util.ErrDurationTooLong
	}

	size := func(f *ytdlp.Format) int64 {
		switch {
		case f.Filesize > 0:
			return int64(f.Filesize * share)
		case f.FilesizeApprox > 0:
			return int64(f.FilesizeApprox * share)
		default:
			return int64(f.TBR * 1000 / 8 * info.Duration * share)
		}
	}
	fits := func(n int64) bool {
		return n == 0 || !util.ExceedsMaxFileSize(n)
	}

	// the audio that goes with every video option, and the audio option
	var audio *ytdlp.Format
	for _, f := range info.Formats {
		if f.VCodec != "none" || !strings.HasPrefix(f.ACodec, "mp4a") {
			continue
		}
		if f.AudioChannels > 2 || strings.Contains(f.FormatID, "drc") {
			continue
		}
		if audio == nil || f.TBR > audio.TBR {
			audio = f
		}
	}
	var audioSize int64
	var audioTBR float64
	if audio != nil {
		audioSize = size(audio)
		audioTBR = audio.TBR
	}

	// best h264 stream for each resolution, named after the short
	// side so that 1080x1920 shorts are "1080p" like landscape videos
	best := make(map[int]*ytdlp.Format)
	for _, f := range info.Formats {
		if !strings.HasPrefix(f.VCodec, "avc1") || f.ACodec != "none" {
			continue
		}
		short := int(min(f.Width, f.Height))
		if short <= 0 || short > 1080 {
			continue
		}
		cur, ok := best[short]
		if !ok || betterStream(f, cur) {
			best[short] = f
		}
	}
	shorts := make([]int, 0, len(best))
	for s := range best {
		shorts = append(shorts, s)
	}
	slices.SortFunc(shorts, func(a, b int) int { return b - a })

	menu := &QualityMenu{Title: info.Title, Seconds: seconds}
	for _, s := range shorts {
		f := best[s]
		total := size(f) + audioSize
		if !fits(total) {
			continue
		}
		// short videos get re-encoded, which is bigger than youtube's
		// h264: the label shows the most the re-encode can weigh
		shown := total
		if rate := reencodeRate(seconds, int64((f.TBR+audioTBR)*1000)); rate > 0 {
			shown = max(total, rate*int64(seconds)/8+audioSize)
		}
		menu.Video = append(menu.Video, &QualityOption{
			Label:   fmt.Sprintf("%dp", s),
			Quality: fmt.Sprintf("%dx%d", int(f.Width), int(f.Height)),
			Size:    shown,
		})
		if len(menu.Video) == maxMenuOptions {
			break
		}
	}
	if audio != nil && fits(audioSize) {
		menu.Audio = &QualityOption{Quality: QualityAudio, Size: audioSize}
	}

	// above 1080p youtube only has vp9 and av1
	bestVP9 := make(map[int]*ytdlp.Format)
	bestAV1 := make(map[int]*ytdlp.Format)
	for _, f := range info.Formats {
		if f.ACodec != "none" {
			continue
		}
		short := int(min(f.Width, f.Height))
		if short <= 1080 {
			continue
		}
		var m map[int]*ytdlp.Format
		switch {
		case strings.HasPrefix(f.VCodec, "vp9"), strings.HasPrefix(f.VCodec, "vp09"):
			m = bestVP9
		case strings.HasPrefix(f.VCodec, "av01"):
			m = bestAV1
		default:
			continue
		}
		if cur, ok := m[short]; !ok || betterStream(f, cur) {
			m[short] = f
		}
	}
	highShorts := make([]int, 0)
	for s := range bestVP9 {
		highShorts = append(highShorts, s)
	}
	for s := range bestAV1 {
		if _, ok := bestVP9[s]; !ok {
			highShorts = append(highShorts, s)
		}
	}
	slices.SortFunc(highShorts, func(a, b int) int { return b - a })

	for _, s := range highShorts {
		name := fmt.Sprintf("%dp", s)
		if s >= 2160 {
			name = "4K"
		}
		// as a file: vp9 plays on more devices, av1 is half the size
		var file *ytdlp.Format
		for _, f := range []*ytdlp.Format{bestVP9[s], bestAV1[s]} {
			if f != nil && f.Protocol == "https" && fits(size(f)+audioSize) {
				file = f
				break
			}
		}
		if file != nil {
			menu.High = append(menu.High, &QualityOption{
				Label:   name,
				Kind:    KindFile,
				Quality: "f" + file.FormatID,
				Size:    size(file) + audioSize,
			})
		}
		// re-encoded to h264
		src := bestVP9[s]
		if src == nil {
			src = bestAV1[s]
		}
		if rate := hiresRate(seconds, s); rate > 0 {
			menu.High = append(menu.High, &QualityOption{
				Label:   name,
				Kind:    KindVideo,
				Quality: fmt.Sprintf("v%dx%d", int(src.Width), int(src.Height)),
				Size:    rate*int64(seconds)/8 + audioSize,
			})
		}
	}

	if len(menu.Video) == 0 && len(menu.High) == 0 && menu.Audio == nil {
		if len(best) > 0 {
			return nil, util.ErrFileTooLarge
		}
		return nil, fmt.Errorf("no downloadable formats found")
	}
	return menu, nil
}

// plain https downloads over hls, then the higher bitrate
func betterStream(a, b *ytdlp.Format) bool {
	aHTTPS, bHTTPS := a.Protocol == "https", b.Protocol == "https"
	if aHTTPS != bHTTPS {
		return aHTTPS
	}
	return a.TBR > b.TBR
}

// a compact size for button labels: "850 KB", "8.4 MB", "34 MB"
func FormatSize(n int64) string {
	const mb = 1024 * 1024
	switch {
	case n <= 0:
		return ""
	case n < mb:
		return fmt.Sprintf("%d KB", max(n/1024, 1))
	case n < 10*mb:
		return fmt.Sprintf("%.1f MB", float64(n)/mb)
	default:
		return fmt.Sprintf("%d MB", (n+mb/2)/mb)
	}
}
