// Package ytdlp runs yt-dlp on behalf of the extractors that rely on it.
package ytdlp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/bytedance/sonic"
	"github.com/google/uuid"
	"github.com/govdbot/govd/internal/config"
	"github.com/govdbot/govd/internal/models"
	"github.com/govdbot/govd/internal/util"
)

var ErrMissing = errors.New("yt-dlp not found")

type Runner struct {
	bin        string
	cookieFile string
}

// cookies are read from private/cookies/<extractor id>.txt, if present
func New(extractorID string) (*Runner, error) {
	bin, err := exec.LookPath(config.Env.YtdlpPath)
	if err != nil {
		return nil, ErrMissing
	}
	return &Runner{
		bin:        bin,
		cookieFile: filepath.Join("private/cookies", extractorID+".txt"),
	}, nil
}

// resolves a page without downloading it. the raw json
// can later be handed to NewDownload
func (r *Runner) Resolve(
	ctx *models.ExtractorContext,
	url string,
	extraArgs ...string,
) (*Info, []byte, error) {
	args, cleanup, err := r.baseArgs(ctx, ctx.Config.Proxy)
	if err != nil {
		return nil, nil, err
	}
	defer cleanup()
	args = append(args, "--dump-single-json", "--no-playlist")
	args = append(args, extraArgs...)
	args = append(args, "--", url)

	ctx.Debugf("yt-dlp: resolving %s", url)
	out, err := r.run(ctx, args, nil)
	if err != nil {
		return nil, nil, err
	}
	info := &Info{}
	if err := sonic.Unmarshal(out, info); err != nil {
		return nil, nil, fmt.Errorf("failed to decode yt-dlp output: %w", err)
	}
	return info, out, nil
}

// a download of something already resolved. reusing the
// info json skips a second round trip to the site
type Download struct {
	// prefix of every file this download creates
	Base string

	runner   *Runner
	baseArgs []string
	infoPath string
	cleanup  func()
}

func (r *Runner) NewDownload(ctx *models.ExtractorContext, infoJSON []byte) (*Download, error) {
	dir := config.Env.DownloadsDirectory
	if dir != "" {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return nil, fmt.Errorf("failed to create downloads directory: %w", err)
		}
	}
	// a plain random name rather than the suggested one: for audio that
	// holds the title, and "%" or "[" in it would be read by yt-dlp's
	// output template and by the glob in Close
	base := filepath.Join(dir, strings.ReplaceAll(uuid.NewString(), "-", ""))

	infoPath := base + ".info.json"
	ctx.FilesTracker.Add(infoPath)
	if err := os.WriteFile(infoPath, infoJSON, 0644); err != nil {
		return nil, fmt.Errorf("failed to write yt-dlp info: %w", err)
	}

	proxy := ctx.Config.DownloadProxy
	if proxy == "" {
		proxy = ctx.Config.Proxy
	}
	args, cleanup, err := r.baseArgs(ctx, proxy)
	if err != nil {
		return nil, err
	}
	return &Download{
		Base:     base,
		runner:   r,
		baseArgs: args,
		infoPath: infoPath,
		cleanup:  cleanup,
	}, nil
}

// must be called when done. the downloaded files stay,
// tracked together with whatever yt-dlp left around:
// intermediate streams (.f137.mp4, .f140.m4a...) when it fails
func (d *Download) Close(ctx *models.ExtractorContext) {
	d.cleanup()
	leftovers, _ := filepath.Glob(d.Base + "*")
	ctx.FilesTracker.Add(leftovers...)
}

// downloads the given formats as mp4 to <outBase>.mp4
// (or .m4a and so on for audio) and returns the resulting path
func (d *Download) Fetch(
	ctx *models.ExtractorContext,
	selector string,
	outBase string,
) (string, error) {
	return d.fetch(ctx, selector, outBase, nil, &progressParser{
		ctx:   ctx,
		stage: models.StageDownload,
	})
}

// a piece gets at most this long to arrive, so that there
// is time left to download the whole thing and cut it here
const trimTimeout = 150 * time.Second

// downloads only the piece in ctx.Trim, without fetching the rest.
// with a maxrate it's re-encoded to h264/aac and cut where asked,
// with 0 it's copied, and starts at the closest keyframe before that.
// the format is updated to describe the piece.
// some sites serve pieces slowly or not at all: see CanFetchWhole
func (d *Download) FetchTrimmed(
	ctx *models.ExtractorContext,
	format *models.MediaFormat,
	selector string,
	outBase string,
	maxrate int64,
) (string, error) {
	// yt-dlp hands pieces over to ffmpeg, which seeks
	// in the remote file and can encode along the way
	out := "-progress pipe:1 -movflags +faststart"
	args := []string{"--download-sections", "*" + ctx.Trim.String()}
	if maxrate > 0 {
		args = append(args, "--force-keyframes-at-cuts")
		out = strings.Join(h264Args(maxrate), " ") + " -c:a aac -b:a 160k " + out
	}
	args = append(args, "--downloader", "ffmpeg", "--downloader-args", "ffmpeg_o:"+out)

	subCtx, cancel := context.WithTimeout(ctx.Context, trimTimeout)
	defer cancel()
	sub := *ctx
	sub.Context = subCtx

	filePath, err := d.fetch(&sub, selector, outBase, args, &progressParser{
		ctx:     ctx,
		stage:   models.StageDownload,
		seconds: float64(ctx.Trim.Seconds()),
	})
	if err == nil {
		// ffmpeg calls it a success even when the server can't
		// seek and nothing of what was asked for came through
		err = UpdateFormat(&sub, format, filePath)
	}
	if err != nil {
		// half a file would look already downloaded to the next attempt
		unfinished, _ := filepath.Glob(outBase + ".m*")
		for _, path := range unfinished {
			os.Remove(path)
		}
		return "", err
	}
	format.Trimmed = true
	return filePath, nil
}

// whether the media fits the limits as a whole, and can
// be downloaded in full when fetching a piece of it fails
func (info *Info) CanFetchWhole() bool {
	return !util.ExceedsMaxDuration(int32(math.Round(info.Duration))) &&
		!util.ExceedsMaxFileSize(info.EstimatedSize())
}

func (d *Download) fetch(
	ctx *models.ExtractorContext,
	selector string,
	outBase string,
	extraArgs []string,
	progress *progressParser,
) (string, error) {
	args := make([]string, 0, len(d.baseArgs)+len(extraArgs)+16)
	args = append(args, d.baseArgs...)
	args = append(args,
		"--load-info-json", d.infoPath,
		"-f", selector,
		"--merge-output-format", "mp4",
		"--no-part",
		"--newline", "--progress",
		"--progress-template", "download:"+progressTemplate,
		"--print", "after_move:filepath",
		"-o", outBase+".%(ext)s",
	)
	args = append(args, extraArgs...)

	out, err := d.runner.run(ctx, args, progress)
	if err != nil {
		return "", err
	}
	filePath := lastLine(out)
	if filePath == "" {
		return "", fmt.Errorf("yt-dlp did not report the downloaded file")
	}
	ctx.FilesTracker.Add(filePath)
	if _, err := os.Stat(filePath); err != nil {
		return "", fmt.Errorf("yt-dlp reported a missing file: %w", err)
	}
	return filePath, nil
}

// the video half of an h264 encode telegram plays in the chat
func h264Args(maxrate int64) []string {
	return []string{
		"-c:v", "libx264",
		"-preset", "veryfast",
		"-crf", "20",
		"-maxrate", strconv.FormatInt(maxrate, 10),
		"-bufsize", strconv.FormatInt(maxrate*2, 10),
		"-pix_fmt", "yuv420p",
		// x264 wants even sizes, gifs and phone videos don't always have them
		"-vf", "scale=trunc(iw/2)*2:trunc(ih/2)*2",
	}
}

// the arguments shared by every yt-dlp call, and a cleanup
// function for the temporary files they reference
func (r *Runner) baseArgs(ctx *models.ExtractorContext, proxy string) ([]string, func(), error) {
	args := []string{
		"--ignore-config",
		"--no-warnings",
		"--socket-timeout", "30",
	}
	cleanup := func() {}

	switch {
	case ctx.Config.DisableProxy:
		args = append(args, "--proxy", "")
	case proxy != "":
		args = append(args, "--proxy", proxy)
	case config.Env.Proxy != "":
		args = append(args, "--proxy", config.Env.Proxy)
	}

	// yt-dlp writes the session back into the cookie file when it
	// exits, so it gets a private copy: the original is owned by
	// whoever exported it (or by cookie-refresher)
	if _, err := os.Stat(r.cookieFile); err == nil {
		tmp, err := copyToTemp(r.cookieFile)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to copy cookies: %w", err)
		}
		args = append(args, "--cookies", tmp)
		cleanup = func() { os.Remove(tmp) }
	}

	if extra := strings.Fields(config.Env.YtdlpArgs); len(extra) > 0 {
		args = append(args, extra...)
	}
	return args, cleanup, nil
}

func copyToTemp(src string) (string, error) {
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()

	tmp := filepath.Join(os.TempDir(), "ytdlp-cookies-"+uuid.NewString()[:8]+".txt")
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return "", err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return tmp, nil
}

// reports whether the error describes the content itself (private,
// age restricted...), in which case another backend won't do better
func IsContentError(err error) bool {
	if errors.Is(err, util.ErrAuthenticationNeeded) {
		return false // it's about the bot
	}
	var e *util.Error
	return errors.As(err, &e)
}
