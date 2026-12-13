package config

import (
	"time"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"
	"github.com/joho/godotenv"
	"go.uber.org/zap"
)

var Env = GetDefaultConfig()

func loadFromEnv() {
	godotenv.Load()
	parseEnvString("DB_HOST", &Env.DBHost, false)
	parseEnvInt("DB_PORT", &Env.DBPort, false)
	parseEnvString("DB_NAME", &Env.DBName, false)
	parseEnvString("DB_USER", &Env.DBUser, false)
	parseEnvString("DB_PASSWORD", &Env.DBPassword, false)
	parseEnvString("BOT_TOKEN", &Env.BotToken, true)
	parseEnvString("BOT_API_URL", &Env.BotAPIURL, false)
	parseEnvInt("CONCURRENT_UPDATES", &Env.ConcurrentUpdates, false)
	parseEnvString("DOWNLOADS_DIR", &Env.DownloadsDirectory, false)
	parseEnvString("PROXY", &Env.Proxy, false)
	parseEnvString("YTDLP_PATH", &Env.YtdlpPath, false)
	parseEnvString("YTDLP_FORMAT", &Env.YtdlpFormat, false)
	parseEnvString("YTDLP_ARGS", &Env.YtdlpArgs, false)
	parseEnvDuration("YTDLP_REENCODE_MAX_DURATION", &Env.YtdlpReencodeMax, false)
	parseEnvBool("YOUTUBE_ASK_QUALITY", &Env.YoutubeAskQuality, false)
	parseEnvDuration("MAX_DURATION", &Env.MaxDuration, false)
	// MAX_FILE_SIZE is documented in MB, the config holds bytes
	var maxFileSizeMB int64
	parseEnvInt64("MAX_FILE_SIZE", &maxFileSizeMB, false)
	if maxFileSizeMB > 0 {
		Env.MaxFileSize = maxFileSizeMB * 1024 * 1024
	}
	parseEnvString("REPO_URL", &Env.RepoURL, false)
	parseEnvInt("PROFILER_PORT", &Env.ProfilerPort, false)
	parseEnvInt("METRICS_PORT", &Env.MetricsPort, false)
	parseEnvLevel("LOG_LEVEL", &Env.LogLevel, false)
	parseEnvInt64Slice("WHITELIST", &Env.Whitelist, false)
	parseEnvInt64Slice("ADMINS", &Env.Admins, false)
	parseEnvBool("CACHING", &Env.Caching, false)
	parseEnvString("CAPTIONS_HEADER", &Env.CaptionsHeader, false)
	parseEnvString("CAPTIONS_DESCRIPTION", &Env.CaptionsDescription, false)
	parseEnvBool("DEFAULT_ENABLE_CAPTIONS", &Env.DefaultCaptions, false)
	parseEnvBool("DEFAULT_ENABLE_SILENT", &Env.DefaultSilent, false)
	parseEnvBool("DEFAULT_ENABLE_NSFW", &Env.DefaultNSFW, false)
	parseEnvInt32Range("DEFAULT_MEDIA_ALBUM_LIMIT", &Env.DefaultMediaAlbumLimit, 1, 20, false)
	parseEnvLanguage("DEFAULT_LANGUAGE", &Env.DefaultLanguage, false)
	parseEnvBool("DEFAULT_DELETE_LINKS", &Env.DefaultDeleteLinks, false)
	parseEnvBool("AUTOMATIC_LANGUAGE_DETECTION", &Env.AutomaticLanguageDetection, false)
}

func GetDefaultConfig() *EnvConfig {
	return &EnvConfig{
		DBHost: "db",
		DBPort: 5432,
		DBName: "govd",
		DBUser: "govd",

		BotAPIURL:         gotgbot.DefaultAPIURL,
		ConcurrentUpdates: ext.DefaultMaxRoutines,

		DownloadsDirectory: "downloads",

		YtdlpPath: "yt-dlp",
		// h264 + stereo aac first so telegram plays the video inline,
		// capped at 1080p to keep files a sensible size. the cap is on
		// the long side (1920) so vertical videos (shorts) keep 1080x1920
		YtdlpFormat: "bv[vcodec^=avc1][width<=1920][height<=1920]+ba[acodec^=mp4a][audio_channels<=?2]" +
			"/bv[vcodec^=avc1][width<=1920][height<=1920]+ba[acodec^=mp4a]" +
			"/b[vcodec^=avc1][acodec^=mp4a][width<=1920][height<=1920]" +
			"/bv*[width<=1920][height<=1920]+ba/b[width<=1920][height<=1920]/bv*+ba/b",
		YtdlpReencodeMax:  3 * time.Minute,
		YoutubeAskQuality: true,

		MaxDuration: time.Hour,
		MaxFileSize: 1000 * 1024 * 1024, // 1GB
		RepoURL:     "https://github.com/govdbot/govd",
		LogLevel:    zap.InfoLevel,
		Caching:     true,

		CaptionsHeader:      "<a href='{{url}}'>source</a> - @{{username}}",
		CaptionsDescription: "<blockquote expandable>{{text}}</blockquote>",

		DefaultCaptions:        true,
		DefaultSilent:          false,
		DefaultNSFW:            false,
		DefaultMediaAlbumLimit: 10,
		DefaultLanguage:        "en",
		DefaultDeleteLinks:     false,

		AutomaticLanguageDetection: true,
	}
}
