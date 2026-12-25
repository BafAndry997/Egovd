package core

import (
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/govdbot/govd/internal/localization"
	"github.com/govdbot/govd/internal/models"
	"github.com/nicksnyder/go-i18n/v2/i18n"
)

// telegram allows about 20 messages per minute in a group, edits included
const progressInterval = 4 * time.Second

// a message in the chat that follows a download. either one that was
// already there (the youtube menu), or a new one, which only shows up
// when the download takes long enough to wonder what's going on
type ProgressMessage struct {
	bot       *gotgbot.Bot
	localizer *localization.Localizer
	// what is being downloaded ("1080p"), can be empty
	name string
	// the user's message to reply to when a new one is needed
	link *gotgbot.Message
	// callback data of the button to cancel, can be empty
	cancelData string

	mu      sync.Mutex
	started bool
	stage   models.ProgressStage
	percent int

	// only touched by the goroutine in run, and after it ends
	message  *gotgbot.Message
	lastText string

	stop chan struct{}
	done chan struct{}
	once sync.Once
}

// shows the progress in a message of the bot that already exists
func NewProgressInMessage(
	bot *gotgbot.Bot,
	localizer *localization.Localizer,
	message *gotgbot.Message,
	name string,
	cancelData string,
) *ProgressMessage {
	p := newProgress(bot, localizer)
	p.cancelData = cancelData
	p.message = message
	p.name = name
	p.started = true
	p.refresh()
	go p.run()
	return p
}

// shows the progress in a new reply to link, if it ever gets to that
func NewProgressReply(
	bot *gotgbot.Bot,
	localizer *localization.Localizer,
	link *gotgbot.Message,
	cancelData string,
) *ProgressMessage {
	p := newProgress(bot, localizer)
	p.link = link
	p.cancelData = cancelData
	// counts from now: finding the media can take long too
	p.started = true
	go p.run()
	return p
}

func newProgress(bot *gotgbot.Bot, localizer *localization.Localizer) *ProgressMessage {
	return &ProgressMessage{
		bot:       bot,
		localizer: localizer,
		percent:   models.ProgressUnknown,
		stop:      make(chan struct{}),
		done:      make(chan struct{}),
	}
}

// meant for ExtractorContext.Progress. only takes
// note: the message is updated at its own pace
func (p *ProgressMessage) Update(stage models.ProgressStage, percent int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.started && stage == p.stage && percent < p.percent {
		// audio comes after video and starts again from zero
		return
	}
	p.started = true
	p.stage = stage
	p.percent = percent
}

// no more updates after this. the message stays
func (p *ProgressMessage) Stop() {
	p.once.Do(func() { close(p.stop) })
	<-p.done
}

// stops and removes the message, if there is one
func (p *ProgressMessage) Delete() {
	p.Stop()
	if p.message != nil {
		p.message.Delete(p.bot, nil)
	}
}

func (p *ProgressMessage) run() {
	defer close(p.done)
	ticker := time.NewTicker(progressInterval)
	defer ticker.Stop()
	for {
		select {
		case <-p.stop:
			return
		case <-ticker.C:
			p.refresh()
		}
	}
}

func (p *ProgressMessage) refresh() {
	p.mu.Lock()
	started, stage, percent := p.started, p.stage, p.percent
	p.mu.Unlock()

	if !started {
		return
	}
	text := p.text(stage, percent)
	if text == p.lastText {
		return
	}
	keyboard := p.keyboard(stage)
	if p.message != nil {
		p.message.EditText(p.bot, text, &gotgbot.EditMessageTextOpts{
			ReplyMarkup: keyboard,
		})
		p.lastText = text
		return
	}
	if stage == models.StageUpload {
		// almost there, not worth a new message
		return
	}
	opts := &gotgbot.SendMessageOpts{
		DisableNotification: true,
	}
	if len(keyboard.InlineKeyboard) > 0 {
		opts.ReplyMarkup = keyboard
	}
	message, err := p.link.Reply(p.bot, text, opts)
	if err != nil {
		return
	}
	p.message = message
	p.lastText = text
}

// empty when there's nothing to cancel, or it's too late
func (p *ProgressMessage) keyboard(stage models.ProgressStage) gotgbot.InlineKeyboardMarkup {
	if p.cancelData == "" || stage == models.StageUpload {
		return gotgbot.InlineKeyboardMarkup{}
	}
	return gotgbot.InlineKeyboardMarkup{
		InlineKeyboard: [][]gotgbot.InlineKeyboardButton{{{
			Text: "✖️ " + p.localizer.T(&i18n.LocalizeConfig{
				MessageID: localization.YoutubeCancelButton.ID,
			}),
			CallbackData: p.cancelData,
		}}},
	}
}

func (p *ProgressMessage) text(stage models.ProgressStage, percent int) string {
	var message *i18n.Message
	switch stage {
	case models.StageConvert:
		message = localization.ProgressConvertMessage
	case models.StageUpload:
		message = localization.ProgressUploadMessage
	default:
		message = localization.ProgressDownloadMessage
	}
	text := "⏳ "
	if p.name != "" {
		text += p.name + " · "
	}
	text += p.localizer.T(&i18n.LocalizeConfig{MessageID: message.ID})
	if percent < 0 {
		return text
	}
	full := min(percent/10, 10)
	return text + " " + strconv.Itoa(percent) + "%\n" +
		strings.Repeat("▰", full) + strings.Repeat("▱", 10-full)
}
