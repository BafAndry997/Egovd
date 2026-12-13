package config

import (
	"regexp"
	"time"

	"go.uber.org/zap/zapcore"
)

type EnvConfig struct {
	DBHost     string
	DBPort     int
	DBName     string
	DBUser     string
	DBPassword string

	BotAPIURL         string
	BotToken          string
	ConcurrentUpdates int

	DownloadsDirectory string

	Proxy string

	// yt-dlp, used by the youtube extractor
	YtdlpPath   string
	YtdlpFormat string
	YtdlpArgs   string
	// videos up to this length are fetched as vp9/av1 and re-encoded
	// to h264, since youtube's own h264 falls apart in busy scenes.
	// also the limit for re-encoding codecs telegram doesn't play
	YtdlpReencodeMax time.Duration
	// reply to youtube links with a quality menu instead of
	// downloading straight away (not for inline mode)
	YoutubeAskQuality bool

	MaxDuration  time.Duration
	MaxFileSize  int64
	RepoURL      string
	ProfilerPort int
	MetricsPort  int
	LogLevel     zapcore.Level
	Whitelist    []int64
	Caching      bool
	Admins       []int64

	CaptionsHeader      string
	CaptionsDescription string

	DefaultCaptions        bool
	DefaultSilent          bool
	DefaultNSFW            bool
	DefaultMediaAlbumLimit int32
	DefaultLanguage        string
	DefaultDeleteLinks     bool

	AutomaticLanguageDetection bool
}

type ExtractorConfig struct {
	Proxy         string           `yaml:"proxy"`
	DownloadProxy string           `yaml:"download_proxy"`
	EdgeProxy     string           `yaml:"edge_proxy"`
	DisableProxy  bool             `yaml:"disable_proxy"`
	IgnoreRegex   []*regexp.Regexp `yaml:"ignore_regex"`
	Impersonate   bool             `yaml:"impersonate"`
	IsDisabled    bool             `yaml:"disabled"`
	Instance      []string         `yaml:"instance"`
}
