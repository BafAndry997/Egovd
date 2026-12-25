package ytdlp

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/govdbot/govd/internal/models"
	"github.com/govdbot/govd/internal/util"
)

func (r *Runner) run(
	ctx *models.ExtractorContext,
	args []string,
	progress *progressParser,
) ([]byte, error) {
	var stdout, stderr bytes.Buffer
	cmd := command(ctx, r.bin, args...)
	cmd.Stderr = &stderr
	if progress != nil {
		progress.rest = &stdout
		cmd.Stdout = progress
	} else {
		cmd.Stdout = &stdout
	}

	err := cmd.Run()
	if progress != nil {
		progress.flush()
	}
	if err == nil {
		ctx.SessionAccepted()
		return stdout.Bytes(), nil
	}
	if ctx.Context.Err() != nil {
		return nil, util.ErrTimeout
	}
	msg := errorMessage(stderr.String())
	ctx.Debugf("yt-dlp failed: %v: %s", err, msg)
	if mapped := mapError(msg); mapped != nil {
		if errors.Is(mapped, util.ErrAuthenticationNeeded) {
			ctx.SessionRefused()
		}
		return nil, mapped
	}
	if msg == "" {
		return nil, fmt.Errorf("yt-dlp failed: %w", err)
	}
	return nil, fmt.Errorf("yt-dlp: %s", msg)
}

// a command bound to the extractor's deadline. it's interrupted rather
// than killed: yt-dlp then stops the ffmpeg it started, which would
// otherwise go on alone. whoever doesn't listen is killed shortly after
func command(ctx *models.ExtractorContext, bin string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx.Context, bin, args...)
	cmd.Cancel = func() error {
		if err := cmd.Process.Signal(os.Interrupt); err != nil {
			return cmd.Process.Kill()
		}
		return nil
	}
	cmd.WaitDelay = 5 * time.Second
	return cmd
}

const (
	progressPrefix   = "govd-progress:"
	progressTemplate = progressPrefix +
		"%(progress.downloaded_bytes)s/%(progress.total_bytes)s/%(progress.total_bytes_estimate)s"
)

// sits on a command's stdout: turns the progress lines of yt-dlp and
// ffmpeg into reports, and passes everything else on
type progressParser struct {
	ctx   *models.ExtractorContext
	stage models.ProgressStage
	// length of the output, needed to read ffmpeg's progress
	seconds float64

	rest *bytes.Buffer
	line []byte
}

func (p *progressParser) Write(b []byte) (int, error) {
	n := len(b)
	for len(b) > 0 {
		i := bytes.IndexAny(b, "\r\n")
		if i < 0 {
			p.line = append(p.line, b...)
			break
		}
		p.line = append(p.line, b[:i]...)
		p.flush()
		b = b[i+1:]
	}
	return n, nil
}

func (p *progressParser) flush() {
	line := strings.TrimSpace(string(p.line))
	p.line = p.line[:0]
	if line == "" {
		return
	}
	if data, ok := strings.CutPrefix(line, progressPrefix); ok {
		if percent, ok := ytdlpPercent(data); ok {
			p.ctx.ReportProgress(p.stage, percent)
		}
		return
	}
	if key, value, ok := strings.Cut(line, "="); ok && ffmpegProgressKeys[key] {
		if key == "out_time_us" && p.seconds > 0 {
			if us, err := strconv.ParseFloat(value, 64); err == nil && us > 0 {
				p.ctx.ReportProgress(p.stage, clampPercent(us/1e6/p.seconds))
			}
		}
		return
	}
	if p.rest != nil {
		p.rest.WriteString(line + "\n")
	}
}

// what ffmpeg prints with "-progress", apart from the
// per-stream quality ("stream_0_0_q"), which nobody sees
// since the file path is always the last line
var ffmpegProgressKeys = map[string]bool{
	"frame": true, "fps": true, "bitrate": true, "total_size": true,
	"out_time_us": true, "out_time_ms": true, "out_time": true,
	"dup_frames": true, "drop_frames": true, "speed": true, "progress": true,
}

// "<downloaded>/<total>/<estimated total>", each possibly "NA"
func ytdlpPercent(data string) (int, bool) {
	parts := strings.Split(data, "/")
	if len(parts) != 3 {
		return 0, false
	}
	done, err := strconv.ParseFloat(parts[0], 64)
	if err != nil {
		return 0, false
	}
	for _, s := range parts[1:] {
		if total, err := strconv.ParseFloat(s, 64); err == nil && total > 0 {
			return clampPercent(done / total), true
		}
	}
	return 0, false
}

func clampPercent(ratio float64) int {
	return int(min(max(ratio, 0), 1) * 100)
}

// picks the most useful line out of yt-dlp's stderr
func errorMessage(stderr string) string {
	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if strings.HasPrefix(line, "ERROR:") {
			return strings.TrimSpace(strings.TrimPrefix(line, "ERROR:"))
		}
	}
	return lastLine([]byte(stderr))
}

func mapError(msg string) error {
	m := strings.ToLower(msg)
	switch {
	case strings.Contains(m, "confirm your age"),
		strings.Contains(m, "age-restricted"),
		strings.Contains(m, "inappropriate for some users"):
		return util.ErrAgeRestricted
	case strings.Contains(m, "not available in your country"),
		strings.Contains(m, "not available from your location"),
		strings.Contains(m, "geo restriction"),
		strings.Contains(m, "geo-restrict"):
		return util.ErrGeoRestrictedContent
	case strings.Contains(m, "members-only"),
		strings.Contains(m, "join this channel"),
		strings.Contains(m, "subscriber-only"),
		strings.Contains(m, "requires payment"):
		return util.ErrPaidContent
	case strings.Contains(m, "only works when logged-in"),
		// youtube, to who comes from a server without a good session
		strings.Contains(m, "not a bot"),
		strings.Contains(m, "login required"),
		strings.Contains(m, "only available for registered users"):
		return util.ErrAuthenticationNeeded
	case strings.Contains(m, "private video"),
		strings.Contains(m, "video unavailable"),
		strings.Contains(m, "video is unavailable"),
		strings.Contains(m, "has been removed"),
		strings.Contains(m, "no longer available"),
		strings.Contains(m, "does not exist"),
		strings.HasSuffix(m, ": not found."),
		strings.Contains(m, "http error 404"),
		strings.Contains(m, "this video is not available"):
		return util.ErrUnavailable
	}
	return nil
}

func lastLine(b []byte) string {
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}
