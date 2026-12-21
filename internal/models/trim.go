package models

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// a piece of a video or audio track, in seconds from its start
type Trim struct {
	Start int32
	End   int32
}

var ErrInvalidTrim = errors.New("invalid trim range")

// "1:20-1:45", "1:02:03 - 1:02:30". both ends need the
// colon, so that "2020-2021" isn't taken for a range
var trimPattern = regexp.MustCompile(
	`^\s*((?:\d{1,2}:)?\d{1,3}:\d{2})\s*[-–—]\s*((?:\d{1,2}:)?\d{1,3}:\d{2})(?:\s|$)`)

// reads a range at the start of the text; nil when there is none,
// ErrInvalidTrim when there is one that makes no sense
func ParseTrim(text string) (*Trim, error) {
	match := trimPattern.FindStringSubmatch(text)
	if match == nil {
		return nil, nil
	}
	start, okStart := parseTimestamp(match[1])
	end, okEnd := parseTimestamp(match[2])
	if !okStart || !okEnd {
		return nil, ErrInvalidTrim
	}
	return NewTrim(start, end)
}

func NewTrim(start int32, end int32) (*Trim, error) {
	if start < 0 || end <= start {
		return nil, ErrInvalidTrim
	}
	return &Trim{Start: start, End: end}, nil
}

func parseTimestamp(s string) (int32, bool) {
	var total int
	for i, part := range strings.Split(s, ":") {
		n, err := strconv.Atoi(part)
		if err != nil || (i > 0 && n > 59) {
			return 0, false
		}
		total = total*60 + n
	}
	return int32(total), true
}

func (t *Trim) Seconds() int32 {
	return t.End - t.Start
}

// compact form ("80-105"), for cache keys and callback data
func (t *Trim) String() string {
	return fmt.Sprintf("%d-%d", t.Start, t.End)
}

// reads back what String wrote
func TrimFromString(s string) (*Trim, error) {
	start, end, _ := strings.Cut(s, "-")
	startSeconds, err1 := strconv.ParseInt(start, 10, 32)
	endSeconds, err2 := strconv.ParseInt(end, 10, 32)
	if err1 != nil || err2 != nil {
		return nil, ErrInvalidTrim
	}
	return NewTrim(int32(startSeconds), int32(endSeconds))
}

// a media fragment, the standard way to link to a piece ("#t=80,105").
// sites that don't know about it ignore it
const trimFragment = "#t="

func (t *Trim) AddToURL(url string) string {
	return fmt.Sprintf("%s%s%d,%d", url, trimFragment, t.Start, t.End)
}

// reads back what AddToURL wrote: the url alone,
// and the range or nil when there is none
func TrimFromURL(url string) (string, *Trim) {
	base, fragment, found := strings.Cut(url, trimFragment)
	if !found {
		return url, nil
	}
	trim, err := TrimFromString(strings.Replace(fragment, ",", "-", 1))
	if err != nil {
		return url, nil
	}
	return base, trim
}

// for people: "1:20-1:45"
func (t *Trim) Timestamps() string {
	return timestamp(t.Start) + "-" + timestamp(t.End)
}

func timestamp(seconds int32) string {
	if seconds >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
	}
	return fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
}

// fits the range in media of the given length: an end past the last
// second is moved back, a start past it is an error.
// an unknown length (0) leaves the range as it is
func (t *Trim) Within(duration int32) (*Trim, error) {
	if duration <= 0 {
		return t, nil
	}
	return NewTrim(t.Start, min(t.End, duration))
}
