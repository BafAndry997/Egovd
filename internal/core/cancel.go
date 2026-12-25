package core

import (
	"errors"
	"sync"

	"github.com/google/uuid"
)

// callback data of the button that cancels a download: this and its id
const CancelPrefix = "cancel:"

var ErrCancelled = errors.New("cancelled by the user")

type CancelResult int

const (
	// it had already ended
	CancelNothing CancelResult = iota
	CancelDone
	// telegram is getting the file: it would arrive anyway
	CancelTooLate
	// someone else started it
	CancelNotYours
)

// something a user started and can cancel: a download,
// or the rest of a message with several links
type Task struct {
	id     string
	chatID int64
	userID int64
	stop   func()

	mu        sync.Mutex
	cancelled bool
	sending   bool
}

var (
	runningMu sync.Mutex
	running   = make(map[string]*Task)
)

// stop is called, once at most, when the task is cancelled. can be nil.
// End must be called when the task is over
func StartTask(chatID int64, userID int64, stop func()) *Task {
	t := &Task{
		id:     uuid.NewString()[:8],
		chatID: chatID,
		userID: userID,
		stop:   stop,
	}
	runningMu.Lock()
	defer runningMu.Unlock()
	running[t.id] = t
	return t
}

func (t *Task) End() {
	runningMu.Lock()
	defer runningMu.Unlock()
	delete(running, t.id)
}

func (t *Task) CancelData() string {
	return CancelPrefix + t.id
}

func (t *Task) Cancelled() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.cancelled
}

// from here on it can't be cancelled. false when it already was
func (t *Task) StartSending() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.cancelled {
		return false
	}
	t.sending = true
	return true
}

func (t *Task) cancel() CancelResult {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.sending {
		return CancelTooLate
	}
	if !t.cancelled {
		t.cancelled = true
		if t.stop != nil {
			t.stop()
		}
	}
	return CancelDone
}

// cancels the download with the given id, for the button
func CancelTask(id string, userID int64) CancelResult {
	runningMu.Lock()
	t := running[id]
	runningMu.Unlock()
	switch {
	case t == nil:
		return CancelNothing
	case t.userID != userID:
		return CancelNotYours
	}
	return t.cancel()
}

// cancels all that the user has going on in the chat.
// tells whether something was cancelled, and whether
// something else is on its way and will arrive
func CancelAll(chatID int64, userID int64) (cancelled bool, tooLate bool) {
	runningMu.Lock()
	var tasks []*Task
	for _, t := range running {
		if t.chatID == chatID && t.userID == userID {
			tasks = append(tasks, t)
		}
	}
	runningMu.Unlock()

	for _, t := range tasks {
		switch t.cancel() {
		case CancelDone:
			cancelled = true
		case CancelTooLate:
			tooLate = true
		}
	}
	return cancelled, tooLate
}
