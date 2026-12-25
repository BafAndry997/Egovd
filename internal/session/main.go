// Package session keeps track of the sites that refuse the cookies in
// private/cookies, so that whoever runs the bot hears about it once,
// rather than finding out from downloads that fail.
package session

import (
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/govdbot/govd/internal/logger"
)

type Status int

const (
	// the site doesn't accept the cookies: expired,
	// or the account has to be verified
	Rejected Status = iota
	// the site wants cookies and there are none
	Missing
	// the cookies were replaced, and the new ones work
	Restored
)

type Notice struct {
	ExtractorID string
	Status      Status
}

var (
	mu     sync.Mutex
	notify func(Notice)
	// what has been reported already, with the modification
	// time the cookie file had, zero when there was none
	reported = make(map[string]time.Time)
)

// f is called, in a goroutine of its own, when there's something to tell
func OnNotice(f func(Notice)) {
	mu.Lock()
	defer mu.Unlock()
	notify = f
}

func CookieFile(extractorID string) string {
	return filepath.Join("private/cookies", extractorID+".txt")
}

// the site asked to log in. reported once for each version of the
// cookie file: until someone replaces it there is nothing new to say
func Refused(extractorID string) {
	modified := fileTime(extractorID)

	mu.Lock()
	defer mu.Unlock()
	if last, ok := reported[extractorID]; ok && last.Equal(modified) {
		return
	}
	reported[extractorID] = modified

	status := Rejected
	if modified.IsZero() {
		status = Missing
	}
	logger.L.Warnf("[%s] the site wants a login (cookie file present: %v)", extractorID, status == Rejected)
	send(Notice{ExtractorID: extractorID, Status: status})
}

// the site answered as it does to who is logged in. with the same
// cookies reported before it's taken for luck, and stays reported
func Accepted(extractorID string) {
	mu.Lock()
	last, ok := reported[extractorID]
	mu.Unlock()
	if !ok {
		return
	}
	modified := fileTime(extractorID)
	if modified.IsZero() || last.Equal(modified) {
		return
	}

	mu.Lock()
	defer mu.Unlock()
	if _, ok := reported[extractorID]; !ok {
		return
	}
	delete(reported, extractorID)
	logger.L.Infof("[%s] the new cookies work", extractorID)
	send(Notice{ExtractorID: extractorID, Status: Restored})
}

func send(notice Notice) {
	if notify != nil {
		go notify(notice)
	}
}

func fileTime(extractorID string) time.Time {
	info, err := os.Stat(CookieFile(extractorID))
	if err != nil {
		return time.Time{}
	}
	return info.ModTime()
}
