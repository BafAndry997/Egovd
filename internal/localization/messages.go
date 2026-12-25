package localization

import "github.com/nicksnyder/go-i18n/v2/i18n"

var (
	Language = &i18n.Message{
		ID:    "Language",
		Other: "english",
	}
	StartMessage = &i18n.Message{
		ID:    "StartMessage",
		Other: "welcome {{.Name}} to govd, an open-source telegram bot for downloading content from various social platforms",
	}
	AddButton = &i18n.Message{
		ID:    "AddButton",
		Other: "add to a group",
	}
	ErrorMessage = &i18n.Message{
		ID:    "ErrorMessage",
		Other: "an error occurred, please try again later",
	}
	AddedToGroupMessage = &i18n.Message{
		ID:    "AddedToGroupMessage",
		Other: "thank you for adding me! use /settings command to configure the bot for this group",
	}
	SettingsButton = &i18n.Message{
		ID:    "SettingsButton",
		Other: "settings",
	}
	LanguageButton = &i18n.Message{
		ID:    "LanguageButton",
		Other: "language",
	}
	PrivateSettingsMessage = &i18n.Message{
		ID:    "PrivateSettingsMessage",
		Other: "use the buttons below to change your personal bot settings",
	}
	GroupSettingsMessage = &i18n.Message{
		ID:    "GroupSettingsMessage",
		Other: "use the buttons below to change this group's bot settings",
	}
	BackButton = &i18n.Message{
		ID:    "BackButton",
		Other: "back",
	}
	SelectLanguageMessage = &i18n.Message{
		ID:    "SelectLanguageMessage",
		Other: "select your preferred language",
	}
	CaptionsSettingsMessage = &i18n.Message{
		ID:    "CaptionsSettingsMessage",
		Other: "when enabled, adds original description to downloaded content, if available",
	}
	NsfwSettingsMessage = &i18n.Message{
		ID:    "NsfwSettingsMessage",
		Other: "when enabled, allows downloading nsfw content in this chat\n\nwarning: such content may violate telegram's terms of service and result in group restrictions",
	}
	SilentModeSettingsMessage = &i18n.Message{
		ID:    "SilentModeSettingsMessage",
		Other: "when enabled, the bot will not send error messages",
	}
	MediaAlbumSettingsMessage = &i18n.Message{
		ID:    "MediaAlbumSettingsMessage",
		Other: "select maximum number of files allowed in a single media album",
	}
	InlineLoadingMessage = &i18n.Message{
		ID:    "InlineLoadingMessage",
		Other: "loading... please wait",
	}
	InlineProcessingMessage = &i18n.Message{
		ID:    "InlineProcessingMessage",
		Other: "shared a media! processing download... please wait",
	}
	InlineShareMessage = &i18n.Message{
		ID:    "InlineShareMessage",
		Other: "share this media",
	}
	NoPermission = &i18n.Message{
		ID:    "NoPermission",
		Other: "you don't have permissions to perform this action",
	}
	CloseButton = &i18n.Message{
		ID:    "CloseButton",
		Other: "close",
	}
	MediaAlbumButton = &i18n.Message{
		ID:    "MediaAlbumButton",
		Other: "media album",
	}
	SilentModeButton = &i18n.Message{
		ID:    "SilentModeButton",
		Other: "silent mode",
	}
	CaptionsButton = &i18n.Message{
		ID:    "CaptionsButton",
		Other: "captions",
	}
	NsfwButton = &i18n.Message{
		ID:    "NsfwButton",
		Other: "nsfw",
	}
	ExtractorsButton = &i18n.Message{
		ID:    "ExtractorsButton",
		Other: "extractors",
	}
	DisabledExtractorsSettingsMessage = &i18n.Message{
		ID:    "DisabledExtractorsSettingsMessage",
		Other: "select which extractors should be disabled. links from disabled extractors will be ignored by the bot",
	}
	DeleteLinksButton = &i18n.Message{
		ID:    "DeleteProcessedButton",
		Other: "links",
	}
	DeleteLinksSettingsMessage = &i18n.Message{
		ID:    "DeleteProcessedSettingsMessage",
		Other: "when enabled, deletes the user's original message after successfully processing the link",
	}
	SupportedExtractorsMessage = &i18n.Message{
		ID:    "SupportedExtractorsMessage",
		Other: "list of supported extractors by the bot",
	}
	EnabledButton = &i18n.Message{
		ID:    "EnabledButton",
		Other: "enabled",
	}
	DisabledButton = &i18n.Message{
		ID:    "DisabledButton",
		Other: "disabled",
	}
	ErrorUnavailable = &i18n.Message{
		ID:    "ErrorUnavailable",
		Other: "this content is unavailable",
	}
	ErrorTimeout = &i18n.Message{
		ID:    "ErrorTimeout",
		Other: "timeout error when downloading. try again later",
	}
	ErrorUnsupportedImageFormat = &i18n.Message{
		ID:    "ErrorUnsupportedImageFormat",
		Other: "unsupported image format",
	}
	ErrorUnsupportedExtractorType = &i18n.Message{
		ID:    "ErrorUnsupportedExtractorType",
		Other: "unsupported extractor type",
	}
	ErrorMediaAlbumLimitExceeded = &i18n.Message{
		ID:    "ErrorMediaAlbumLimitExceeded",
		Other: "media album limit exceeds the maximum allowed for this group. change /settings to increase the limit",
	}
	ErrorMediaAlbumGlobalLimitExceeded = &i18n.Message{
		ID:    "ErrorMediaAlbumGlobalLimitExceeded",
		Other: "media album limit exceeds the maximum allowed for this instance",
	}
	ErrorGeoRestrictedContent = &i18n.Message{
		ID:    "ErrorGeoRestrictedContent",
		Other: "this content has geo-restrictions and cannot be accessed from the server's location",
	}
	ErrorNSFWNotAllowed = &i18n.Message{
		ID:    "ErrorNSFWNotAllowed",
		Other: "this content is marked as nsfw and can't be downloaded in this group. change /settings to allow nsfw content or use the bot privately",
	}
	ErrorInlineMediaAlbum = &i18n.Message{
		ID:    "ErrorInlineMediaAlbum",
		Other: "you can't download media albums in inline mode. use the bot in a group or private chat",
	}
	ErrorAuthenticationNeeded = &i18n.Message{
		ID:    "ErrorAuthenticationNeeded",
		Other: "this instance is not authenticated with this service",
	}
	ErrorFileTooLarge = &i18n.Message{
		ID:    "ErrorFileTooLarge",
		Other: "this file is too large and exceeds the maximum allowed size for this instance",
	}
	ErrorTelegramFileTooLarge = &i18n.Message{
		ID:    "ErrorTelegramFileTooLarge",
		Other: "this file is too large for telegram and exceeds the maximum allowed size",
	}
	ErrorDurationTooLong = &i18n.Message{
		ID:    "ErrorDurationTooLong",
		Other: "this video is too long and exceeds the maximum allowed duration for this instance",
	}
	ErrorPaidContent = &i18n.Message{
		ID:    "ErrorPaidContent",
		Other: "this content is paid and requires a subscription to access",
	}
	ErrorAgeRestricted = &i18n.Message{
		ID:    "ErrorAgeRestricted",
		Other: "this content is age-restricted and cannot be accessed",
	}
	ErrorPermissionDenied = &i18n.Message{
		ID:    "ErrorPermissionDenied",
		Other: "the bot does not have sufficient permissions to send this media. please grant the necessary permissions and try again",
	}
	YoutubeQualityMessage = &i18n.Message{
		ID:    "YoutubeQualityMessage",
		Other: "choose the download quality",
	}
	YoutubeQualityLegend = &i18n.Message{
		ID:    "YoutubeQualityLegend",
		Other: "{{.Video}} video: plays in the chat\n{{.File}} file: original quality, to download",
	}
	YoutubeAudioButton = &i18n.Message{
		ID:    "YoutubeAudioButton",
		Other: "audio only",
	}
	YoutubeCancelButton = &i18n.Message{
		ID:    "YoutubeCancelButton",
		Other: "cancel",
	}
	YoutubeQualityButton = &i18n.Message{
		ID:    "YoutubeQualityButton",
		Other: "youtube quality",
	}
	YoutubeQualitySettingsMessage = &i18n.Message{
		ID:    "YoutubeQualitySettingsMessage",
		Other: "select the quality for youtube videos. with a fixed one they are downloaded right away, without asking; if a video doesn't have it, the closest lower one is used",
	}
	YoutubeAskOption = &i18n.Message{
		ID:    "YoutubeAskOption",
		Other: "always ask",
	}
	ProgressDownloadMessage = &i18n.Message{
		ID:    "ProgressDownloadMessage",
		Other: "downloading…",
	}
	ProgressConvertMessage = &i18n.Message{
		ID:    "ProgressConvertMessage",
		Other: "converting…",
	}
	ProgressUploadMessage = &i18n.Message{
		ID:    "ProgressUploadMessage",
		Other: "sending…",
	}
	ErrorLinkExpired = &i18n.Message{
		ID:    "ErrorLinkExpired",
		Other: "this link has expired: copy it again from the app and send the new one",
	}
	ErrorUnsupportedFile = &i18n.Message{
		ID:    "ErrorUnsupportedFile",
		Other: "only photos, videos and audio can be downloaded",
	}
	ErrorNoPhotos = &i18n.Message{
		ID:    "ErrorNoPhotos",
		Other: "there are no photos here: /original is only for those",
	}
	ErrorNoAudio = &i18n.Message{
		ID:    "ErrorNoAudio",
		Other: "there is no audio here",
	}
	ErrorProtected = &i18n.Message{
		ID:    "ErrorProtected",
		Other: "this content is encrypted (drm) and can't be downloaded",
	}
	AudioUsageMessage = &i18n.Message{
		ID:    "AudioUsageMessage",
		Other: "reply with /audio to a video i sent you, or to its link, to get just the audio. for a piece of it write /audio 1:20-1:45. you can also write /audio followed by the link",
	}
	OriginalUsageMessage = &i18n.Message{
		ID:    "OriginalUsageMessage",
		Other: "reply with /original to a photo i sent you, or to its link, to get the file just as the site has it, without telegram's compression. in an album, reply to the first media. you can also write /original followed by the link",
	}
	PhotoInfoButton = &i18n.Message{
		ID:    "PhotoInfoButton",
		Other: "photo info",
	}
	PhotoInfoSettingsMessage = &i18n.Message{
		ID:    "PhotoInfoSettingsMessage",
		Other: "when enabled, resolution, size and format of photos are shown below them",
	}
	RefreshUsageMessage = &i18n.Message{
		ID:    "RefreshUsageMessage",
		Other: "reply with /refresh to a link, or to the media i sent for it, to download it again. in an album, reply to the first media. you can also write /refresh followed by the link",
	}
	ErrorInvalidTrim = &i18n.Message{
		ID:    "ErrorInvalidTrim",
		Other: "invalid time range: write it right after the link as 1:20-1:45, within the length of the video",
	}
	CancelledMessage = &i18n.Message{
		ID:    "CancelledMessage",
		Other: "cancelled",
	}
	CancelTooLateMessage = &i18n.Message{
		ID:    "CancelTooLateMessage",
		Other: "i'm already sending it, it can't be stopped anymore",
	}
	CancelNothingMessage = &i18n.Message{
		ID:    "CancelNothingMessage",
		Other: "there is nothing to cancel",
	}
	CancelNotYoursMessage = &i18n.Message{
		ID:    "CancelNotYoursMessage",
		Other: "only who sent the link can cancel",
	}
	CookiesRejectedMessage = &i18n.Message{
		ID:    "CookiesRejectedMessage",
		Other: "🍪 <b>{{.Site}}</b> no longer accepts the cookies: they expired, or the account has to be verified.\n\nopen {{.Domain}} in the browser and check that you are logged in, then export the cookies again and replace <code>{{.File}}</code>. no need to restart the bot",
	}
	CookiesMissingMessage = &i18n.Message{
		ID:    "CookiesMissingMessage",
		Other: "🍪 <b>{{.Site}}</b> asks to log in, but there are no cookies for it.\n\nexport them from {{.Domain}} while logged in, and save them as <code>{{.File}}</code>. no need to restart the bot",
	}
	CookiesRestoredMessage = &i18n.Message{
		ID:    "CookiesRestoredMessage",
		Other: "✅ <b>{{.Site}}</b>: the new cookies work",
	}
	YoutubeNotYourChoice = &i18n.Message{
		ID:    "YoutubeNotYourChoice",
		Other: "only who sent the link can choose",
	}
)
