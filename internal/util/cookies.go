package util

import (
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/aki237/nscjar"
	"github.com/govdbot/govd/internal/logger"
)

type cachedCookieFile struct {
	modTime time.Time
	cookies []*http.Cookie
}

// cookie files are rewritten in place by cookie-refresher, so an entry is
// only reused while the file's modification time is unchanged
var (
	cookiesCache = make(map[string]cachedCookieFile)
	cookiesMu    sync.Mutex
)

func GetExtractorCookies(extractorID string) []*http.Cookie {
	if extractorID == "" {
		return nil
	}
	cookieFile := extractorID + ".txt"
	return ParseCookieFile(cookieFile)
}

func ParseCookieFile(fileName string) []*http.Cookie {
	cookiePath := filepath.Join("private/cookies", fileName)

	info, err := os.Stat(cookiePath)
	if err != nil {
		return nil
	}

	cookiesMu.Lock()
	defer cookiesMu.Unlock()

	cached, ok := cookiesCache[fileName]
	if ok && cached.modTime.Equal(info.ModTime()) {
		return cached.cookies
	}

	cookieFile, err := os.Open(cookiePath)
	if err != nil {
		return nil
	}
	defer cookieFile.Close()

	var parser nscjar.Parser
	cookies, err := parser.Unmarshal(cookieFile)
	if err != nil {
		logger.L.Warnf("failed parsing cookie file %s: %v", fileName, err)
		return nil
	}
	cookiesCache[fileName] = cachedCookieFile{modTime: info.ModTime(), cookies: cookies}

	logger.L.Debugf("parsed cookie file: %s", fileName)
	return cookies
}
