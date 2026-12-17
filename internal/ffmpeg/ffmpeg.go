// Package ffmpeg finds the ffmpeg tools, builds command lines and runs them.
package ffmpeg

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// ErrMissing is returned by Check when ffmpeg or ffprobe is not on PATH.
var ErrMissing = errors.New("ffmpeg tools not found")

// Check verifies that ffmpeg and ffprobe are on PATH.
func Check() error {
	var missing []string
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			missing = append(missing, tool)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	hint := "install it with your package manager (for example: apt install ffmpeg)"
	if runtime.GOOS == "darwin" {
		hint = "install it with:\n\n    brew install ffmpeg"
	}
	return fmt.Errorf("%w: %s not found on PATH; %s", ErrMissing, strings.Join(missing, " and "), hint)
}

// HasEncoder reports whether this ffmpeg build lists the named encoder.
func HasEncoder(ctx context.Context, name string) bool {
	out, err := exec.CommandContext(ctx, "ffmpeg", "-hide_banner", "-encoders").Output()
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 && f[1] == name {
			return true
		}
	}
	return false
}

// DefaultEncoder is aac_at (Apple AudioToolbox) on macOS when ffmpeg has it,
// and ffmpeg's native aac encoder otherwise.
func DefaultEncoder(ctx context.Context) string {
	if runtime.GOOS == "darwin" && HasEncoder(ctx, "aac_at") {
		return "aac_at"
	}
	return "aac"
}

// ConcatList renders an ffmpeg concat-demuxer list for the given absolute
// paths. Single quotes are escaped as '\” so any file name is safe.
func ConcatList(paths []string) string {
	var b strings.Builder
	b.WriteString("ffconcat version 1.0\n")
	for _, p := range paths {
		b.WriteString("file '")
		b.WriteString(strings.ReplaceAll(p, "'", `'\''`))
		b.WriteString("'\n")
	}
	return b.String()
}

// MergeOptions describes a merge encode.
type MergeOptions struct {
	ConcatList string // path to the concat list file
	Metadata   string // path to the ffmetadata (chapters) file
	Cover      string // optional cover image (jpg/png)
	Output     string
	Encoder    string // aac_at or aac
	Bitrate    string // e.g. "64k"
	Channels   int    // 1 or 2
	Tags       [][2]string
	Progress   bool // add -progress pipe:1
}

// MergeArgs returns the ffmpeg arguments (without the leading "ffmpeg").
func MergeArgs(o MergeOptions) []string {
	args := []string{"-hide_banner", "-nostdin", "-y", "-v", "error"}
	args = append(args,
		"-f", "concat", "-safe", "0", "-i", o.ConcatList,
		"-f", "ffmetadata", "-i", o.Metadata,
	)
	if o.Cover != "" {
		args = append(args, "-i", o.Cover)
	}
	args = append(args, "-map", "0:a:0")
	if o.Cover != "" {
		args = append(args, "-map", "2:v:0")
	}
	args = append(args,
		"-map_metadata", "1", "-map_chapters", "1",
		"-c:a", o.Encoder, "-b:a", o.Bitrate, "-ac", strconv.Itoa(o.Channels),
	)
	if o.Cover != "" {
		args = append(args, "-c:v", "copy", "-disposition:v:0", "attached_pic")
	}
	for _, t := range o.Tags {
		if t[1] == "" {
			continue
		}
		args = append(args, "-metadata", t[0]+"="+t[1])
	}
	// The ipod muxer always writes the "M4A " brand; audiobooks use "M4B ".
	args = append(args, "-movflags", "+faststart", "-brand", "M4B ")
	if o.Progress {
		args = append(args, "-progress", "pipe:1", "-nostats")
	}
	args = append(args, "-f", "ipod", o.Output)
	return args
}

// Progress is one ffmpeg -progress update.
type Progress struct {
	OutTime time.Duration
	Speed   string
	Done    bool
}

// ParseProgress reads ffmpeg "-progress" key=value blocks from r and calls fn
// at the end of each block.
func ParseProgress(r io.Reader, fn func(Progress)) error {
	sc := bufio.NewScanner(r)
	var p Progress
	for sc.Scan() {
		k, v, ok := strings.Cut(strings.TrimSpace(sc.Text()), "=")
		if !ok {
			continue
		}
		switch k {
		case "out_time_us", "out_time_ms": // both are microseconds
			if n, err := strconv.ParseInt(v, 10, 64); err == nil && n >= 0 {
				p.OutTime = time.Duration(n) * time.Microsecond
			}
		case "speed":
			p.Speed = strings.TrimSpace(v)
		case "progress":
			p.Done = v == "end"
			if fn != nil {
				fn(p)
			}
		}
	}
	return sc.Err()
}

// Run runs ffmpeg with args. If onProgress is non-nil, the args must include
// "-progress pipe:1" and updates are delivered as they arrive.
func Run(ctx context.Context, args []string, onProgress func(Progress)) error {
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	var stdout io.ReadCloser
	if onProgress != nil {
		var err error
		if stdout, err = cmd.StdoutPipe(); err != nil {
			return err
		}
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	if stdout != nil {
		_ = ParseProgress(stdout, onProgress)
	}
	if err := cmd.Wait(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = "(no output)"
		}
		return fmt.Errorf("ffmpeg failed: %w\n%s", err, msg)
	}
	return nil
}

// ShellQuote renders a command line that can be pasted into a POSIX shell.
func ShellQuote(argv []string) string {
	parts := make([]string, len(argv))
	for i, a := range argv {
		parts[i] = quoteArg(a)
	}
	return strings.Join(parts, " ")
}

func quoteArg(s string) string {
	if s == "" {
		return "''"
	}
	safe := true
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./:=+,@%", r)) {
			safe = false
			break
		}
	}
	if safe {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
