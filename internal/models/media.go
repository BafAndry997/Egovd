package models

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/google/uuid"
	"github.com/govdbot/govd/internal/database"
)

type Media struct {
	ContentID   string
	ContentURL  string
	ExtractorID string
	Caption     string
	NSFW        bool

	Items []*MediaItem
}

func (m *Media) NewItem() *MediaItem {
	item := &MediaItem{
		Formats: make([]*MediaFormat, 0),
	}
	m.Items = append(m.Items, item)
	return item
}

func (m *Media) SetCaption(caption string) {
	if m.Caption != "" {
		return
	}
	m.Caption = caption
}

func (m *Media) SetNSFW() {
	m.NSFW = true
}

type MediaItem struct {
	Formats []*MediaFormat
}

type MediaFormat struct {
	FormatID         string
	FileID           string
	Type             database.MediaType
	AudioCodec       database.MediaCodec
	VideoCodec       database.MediaCodec
	FileSize         int64
	Duration         int32
	Title            string
	Artist           string
	Width            int32
	Height           int32
	Bitrate          int64
	URL              []string
	ThumbnailURL     []string
	DownloadSettings *DownloadSettings
	Plugins          []*Plugin
	InitSegment      string
	Segments         []string
	DecryptionKey    *DecryptionKey

	// when set, the format is fetched by this function instead of
	// the built-in downloader (e.g. by an external tool like yt-dlp).
	// it receives the suggested file name and returns the path of
	// the downloaded file, which it must add to the files tracker.
	CustomDownload func(ctx *ExtractorContext, fileName string) (string, error)

	// the downloaded file already holds just the piece asked
	// for with ExtractorContext.Trim, so the core must not cut it
	Trimmed bool

	// a photo to send as a file, just as the site has it
	Original bool

	// how the site has the photo, whatever it is converted to. width,
	// height and file size are those of the site's photo as well.
	// empty for media stored before this was recorded, whose
	// file size is that of telegram's copy
	ImageFormat ImageFormat
}

type DownloadedFormat struct {
	Format            *MediaFormat
	Index             int
	FilePath          string
	ThumbnailFilePath string
	Error             error
}

// telegram constraints on photos:
// - width + height must not exceed 10000
// - aspect ratio must not exceed 20:1
//
// the ones that don't fit go as files. unknown sizes do fit
func FitsPhoto(w int32, h int32) bool {
	if w <= 0 || h <= 0 {
		return true
	}
	return w+h <= 10000 && max(w, h) <= min(w, h)*20
}

// returns the file extension and the InputMedia type.
func (f *MediaFormat) GetInfo() (FileExtension, FileType) {
	if f.Type == database.MediaTypePhoto {
		if f.Original {
			// the real extension is only known after the download
			return FileExtensionJPEG, FileTypeDocument
		}
		if !FitsPhoto(f.Width, f.Height) {
			return FileExtensionJPEG, FileTypeDocument
		}
		return FileExtensionJPEG, FileTypePhoto
	}

	videoCodec := f.VideoCodec
	audioCodec := f.AudioCodec

	switch {
	case videoCodec == database.MediaCodecAvc && audioCodec == database.MediaCodecAac:
		return FileExtensionMP4, FileTypeVideo
	case videoCodec == database.MediaCodecAvc && audioCodec == database.MediaCodecMp3:
		return FileExtensionMP4, FileTypeVideo
	case videoCodec == database.MediaCodecHevc && audioCodec == database.MediaCodecAac:
		return FileExtensionMP4, FileTypeDocument
	case videoCodec == database.MediaCodecHevc && audioCodec == database.MediaCodecMp3:
		return FileExtensionMP4, FileTypeDocument
	case videoCodec == database.MediaCodecAvc && audioCodec == "":
		return FileExtensionMP4, FileTypeVideo
	case videoCodec == database.MediaCodecHevc && audioCodec == "":
		return FileExtensionMP4, FileTypeDocument
	case videoCodec == database.MediaCodecWebp && audioCodec == "":
		return FileExtensionWEBP, FileTypeVideo
	case videoCodec == "" && audioCodec == database.MediaCodecMp3:
		return FileExtensionMP3, FileTypeAudio
	case videoCodec == "" && audioCodec == database.MediaCodecAac:
		return FileExtensionM4A, FileTypeAudio
	case videoCodec == "" && audioCodec == database.MediaCodecFlac:
		return FileExtensionFLAC, FileTypeDocument
	case videoCodec == "" && audioCodec == database.MediaCodecVorbis:
		return FileExtensionOGG, FileTypeDocument
	default:
		// all other cases, we return webm as document
		return FileExtensionWEBM, FileTypeDocument
	}
}

func (f *MediaFormat) ToString() string {
	parts := make([]string, 0)

	parts = append(parts, fmt.Sprintf("id: %s", f.FormatID))
	parts = append(parts, fmt.Sprintf("type: %s", f.Type))
	if f.Width != 0 && f.Height != 0 {
		parts = append(parts, fmt.Sprintf("resolution: %dx%d", f.Width, f.Height))
	}
	if duration := f.formatDuration(); duration != "" {
		parts = append(parts, fmt.Sprintf("duration: %s", duration))
	}
	if f.VideoCodec != "" {
		parts = append(parts, fmt.Sprintf("video: %s", f.VideoCodec))
	}
	if f.AudioCodec != "" {
		parts = append(parts, fmt.Sprintf("audio: %s", f.AudioCodec))
	}
	if bitrate := f.formatBitrate(); bitrate != "" {
		parts = append(parts, fmt.Sprintf("bitrate: %s", bitrate))
	}
	if fileSize := f.formatFileSize(); fileSize != "" {
		parts = append(parts, fmt.Sprintf("size: %s", fileSize))
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// describes the photos in a line for the caption: resolution, size and
// format for one, just the resolutions for more. empty if nothing is known
func PhotoInfo(photos []*MediaFormat) string {
	var parts []string
	if len(photos) == 1 {
		photo := photos[0]
		if resolution := photo.formatResolution(); resolution != "" {
			parts = append(parts, resolution)
		}
		if photo.ImageFormat != "" {
			parts = append(parts,
				photo.formatFileSize(),
				strings.ToUpper(string(photo.ImageFormat)),
			)
		}
		if len(parts) == 0 {
			return ""
		}
		return "📐 " + strings.Join(parts, " · ")
	}
	for _, photo := range photos {
		resolution := photo.formatResolution()
		if resolution == "" {
			return ""
		}
		parts = append(parts, resolution)
	}
	if len(parts) == 0 {
		return ""
	}
	// in the order of the album, or once if they are all the same
	if len(slices.Compact(slices.Clone(parts))) == 1 {
		parts = parts[:1]
	}
	return "📐 " + strings.Join(parts, ", ")
}

func (f *MediaFormat) formatResolution() string {
	if f.Width <= 0 || f.Height <= 0 {
		return ""
	}
	return fmt.Sprintf("%d×%d", f.Width, f.Height)
}

func (f *MediaFormat) GetFileName() string {
	ext, _ := f.GetInfo()
	if f.Type == database.MediaTypeAudio && f.Title != "" && f.Artist != "" {
		// file names can't go over 255 bytes, whatever is added later included
		artist := cutBytes(strings.ReplaceAll(f.Artist, "/", " "), 60)
		title := cutBytes(strings.ReplaceAll(f.Title, "/", " "), 120)
		uid := strings.ToUpper(uuid.NewString()[:8])

		return fmt.Sprintf("%s - %s [%s].%s", artist, title, uid, ext)
	}
	name := uuid.New().String()
	name = strings.ReplaceAll(name, "-", "")

	return fmt.Sprintf("%s.%s", name, ext)
}

// without splitting a character in half
func cutBytes(s string, limit int) string {
	for i, r := range s {
		if i+utf8.RuneLen(r) > limit {
			return strings.TrimSpace(s[:i])
		}
	}
	return s
}

func (mi *MediaItem) AddFormats(formats ...*MediaFormat) {
	mi.Formats = append(mi.Formats, formats...)
}

func (mi *MediaItem) GetFormatByID(formatID string) *MediaFormat {
	for _, format := range mi.Formats {
		if format.FormatID == formatID {
			return format
		}
	}
	return nil
}

func (mi *MediaItem) GetDefaultFormat() *MediaFormat {
	format := mi.GetDefaultVideoFormat()
	if format != nil {
		return format
	}
	format = mi.GetDefaultAudioFormat()
	if format != nil {
		return format
	}
	format = mi.GetDefaultPhotoFormat()
	if format != nil {
		return format
	}
	return nil
}

func (mi *MediaItem) GetDefaultVideoFormat() *MediaFormat {
	filtered := mi.FilterFormats(func(format *MediaFormat) bool {
		return format.VideoCodec == database.MediaCodecAvc
	})
	if len(filtered) == 0 {
		filtered = mi.FilterFormats(func(format *MediaFormat) bool {
			return format.VideoCodec != ""
		})
	}
	if len(filtered) == 0 {
		return nil
	}
	slices.SortFunc(filtered, func(a, b *MediaFormat) int {
		if a.Bitrate != b.Bitrate {
			if a.Bitrate > b.Bitrate {
				return -1
			}
			return 1
		}
		if a.Height > b.Height {
			return -1
		} else if a.Height < b.Height {
			return 1
		}
		return 0
	})
	bestFormat := filtered[0]
	return bestFormat
}

func (mi *MediaItem) GetDefaultAudioFormat() *MediaFormat {
	filtered := mi.FilterFormats(func(format *MediaFormat) bool {
		return format.VideoCodec == "" &&
			(format.AudioCodec == database.MediaCodecAac ||
				format.AudioCodec == database.MediaCodecMp3)
	})
	if len(filtered) == 0 {
		filtered = mi.FilterFormats(func(format *MediaFormat) bool {
			return format.VideoCodec == "" && format.AudioCodec != ""
		})
	}
	if len(filtered) == 0 {
		return nil
	}
	bestFormat := filtered[0]
	for _, format := range filtered {
		if format.Bitrate > bestFormat.Bitrate {
			bestFormat = format
		}
	}
	return bestFormat
}

func (mi *MediaItem) GetDefaultPhotoFormat() *MediaFormat {
	filtered := mi.FilterFormats(func(format *MediaFormat) bool {
		return format.Type == database.MediaTypePhoto
	})
	if len(filtered) == 0 {
		return nil
	}
	return filtered[0]
}

func (mi *MediaItem) FilterFormats(
	condition func(*MediaFormat) bool,
) []*MediaFormat {
	filtered := make([]*MediaFormat, 0, len(mi.Formats))
	for _, format := range mi.Formats {
		if condition(format) {
			filtered = append(filtered, format)
		}
	}
	return filtered
}

func (format *MediaFormat) GetInputMedia(
	filePath string,
	thumbnailFilePath string,
	messageCaption string,
	spoiler bool,
) (gotgbot.InputMedia, error) {
	if format.FileID != "" {
		return format.GetInputMediaWithFileID(messageCaption, spoiler)
	}

	_, inputMediaType := format.GetInfo()

	fileObj, err := os.Open(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to open file: %w", err)
	}

	fileInputMedia := gotgbot.InputFileByReader(
		filepath.Base(filePath),
		fileObj,
	)

	var thumbnailFileInputMedia gotgbot.InputFile
	if thumbnailFilePath != "" {
		thumbnailFileObj, err := os.Open(thumbnailFilePath)
		if err != nil {
			return nil, fmt.Errorf("failed to open file: %w", err)
		}
		thumbnailFileInputMedia = gotgbot.InputFileByReader(
			filepath.Base(thumbnailFilePath),
			thumbnailFileObj,
		)
	}

	switch inputMediaType {
	case FileTypeVideo:
		return &gotgbot.InputMediaVideo{
			Media:             fileInputMedia,
			Thumbnail:         thumbnailFileInputMedia,
			Width:             int64(format.Width),
			Height:            int64(format.Height),
			Duration:          int64(format.Duration),
			Caption:           messageCaption,
			SupportsStreaming: true,
			ParseMode:         gotgbot.ParseModeHTML,
			HasSpoiler:        spoiler,
		}, nil
	case FileTypeAudio:
		return &gotgbot.InputMediaAudio{
			Media:     fileInputMedia,
			Thumbnail: thumbnailFileInputMedia,
			Duration:  int64(format.Duration),
			Performer: format.Artist,
			Title:     format.Title,
			Caption:   messageCaption,
			ParseMode: gotgbot.ParseModeHTML,
		}, nil
	case FileTypePhoto:
		return &gotgbot.InputMediaPhoto{
			Media:      fileInputMedia,
			Caption:    messageCaption,
			ParseMode:  gotgbot.ParseModeHTML,
			HasSpoiler: spoiler,
		}, nil
	case FileTypeDocument:
		return &gotgbot.InputMediaDocument{
			Media:     fileInputMedia,
			Thumbnail: thumbnailFileInputMedia,
			Caption:   messageCaption,
			ParseMode: gotgbot.ParseModeHTML,
			// or a webp would turn into a sticker and a gif into a video
			DisableContentTypeDetection: format.Type == database.MediaTypePhoto,
		}, nil
	default:
		return nil, fmt.Errorf("unknown input type: %s", inputMediaType)
	}
}

func (format *MediaFormat) GetInputMediaWithFileID(
	messageCaption string,
	spoiler bool,
) (gotgbot.InputMedia, error) {
	_, inputMediaType := format.GetInfo()

	fileInputMedia := gotgbot.InputFileByID(format.FileID)
	switch inputMediaType {
	case FileTypeVideo:
		return &gotgbot.InputMediaVideo{
			Media:      fileInputMedia,
			Caption:    messageCaption,
			ParseMode:  gotgbot.ParseModeHTML,
			HasSpoiler: spoiler,
		}, nil
	case FileTypeAudio:
		return &gotgbot.InputMediaAudio{
			Media:     fileInputMedia,
			Caption:   messageCaption,
			ParseMode: gotgbot.ParseModeHTML,
		}, nil
	case FileTypePhoto:
		return &gotgbot.InputMediaPhoto{
			Media:      fileInputMedia,
			Caption:    messageCaption,
			ParseMode:  gotgbot.ParseModeHTML,
			HasSpoiler: spoiler,
		}, nil
	case FileTypeDocument:
		return &gotgbot.InputMediaDocument{
			Media:     fileInputMedia,
			Caption:   messageCaption,
			ParseMode: gotgbot.ParseModeHTML,
		}, nil
	default:
		return nil, fmt.Errorf("unknown input type: %s", inputMediaType)
	}
}

func (f *MediaFormat) MissingMetadata() bool {
	if f.Type == database.MediaTypeVideo {
		return f.Width == 0 || f.Height == 0 || f.Duration == 0
	}
	return false
}

func (f *MediaFormat) formatDuration() string {
	seconds := f.Duration

	if seconds == 0 {
		return ""
	}
	hours := seconds / 3600
	minutes := (seconds % 3600) / 60
	secs := seconds % 60

	switch {
	case hours > 0:
		return fmt.Sprintf("%d:%02d:%02d", hours, minutes, secs)
	case minutes > 0:
		return fmt.Sprintf("%d:%02d", minutes, secs)
	default:
		return fmt.Sprintf("%ds", secs)
	}
}

func (f *MediaFormat) formatBitrate() string {
	bps := f.Bitrate

	if bps == 0 {
		return ""
	}
	kbps := float64(bps) / 1000
	if kbps >= 1000 {
		mbps := kbps / 1000
		return fmt.Sprintf("%.1fMbps", mbps)
	}
	return fmt.Sprintf("%.0fkbps", kbps)
}

func (f *MediaFormat) formatFileSize() string {
	bytes := f.FileSize

	if bytes == 0 {
		return ""
	}

	const (
		KB = 1024
		MB = KB * 1024
		GB = MB * 1024
	)

	size := float64(bytes)

	switch {
	case size >= GB:
		return fmt.Sprintf("%.2fGB", size/GB)
	case size >= MB:
		return fmt.Sprintf("%.1fMB", size/MB)
	case size >= KB:
		return fmt.Sprintf("%.0fKB", size/KB)
	default:
		return fmt.Sprintf("%dB", bytes)
	}
}
