// Package probe reads audio file metadata with ffprobe.
package probe

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// AudioExtensions are the file extensions treated as audio input.
var AudioExtensions = map[string]bool{
	".m4a": true, ".m4b": true, ".mp3": true, ".flac": true, ".aac": true,
	".wav": true, ".aif": true, ".aiff": true, ".ogg": true, ".opus": true,
}

// Track is one input audio file.
type Track struct {
	Path     string
	Duration time.Duration
	Title    string
	Album    string
	Artist   string
	Date     string
	Disc     int // 0 when the tag is missing
	TrackNum int // 0 when the tag is missing
}

// Chapter is a chapter as reported by ffprobe.
type Chapter struct {
	Title string
	Start time.Duration
	End   time.Duration
}

// File is the result of probing a single (output) file.
type File struct {
	Duration time.Duration
	Tags     map[string]string
	Chapters []Chapter
	HasCover bool
	Streams  []Stream
}

// Stream is the subset of ffprobe stream info we care about.
type Stream struct {
	CodecType string
	CodecName string
	Channels  int
	AttachPic bool
}

type ffprobeOutput struct {
	Format struct {
		Duration string            `json:"duration"`
		Tags     map[string]string `json:"tags"`
	} `json:"format"`
	Streams []struct {
		CodecType   string            `json:"codec_type"`
		CodecName   string            `json:"codec_name"`
		Channels    int               `json:"channels"`
		Tags        map[string]string `json:"tags"`
		Disposition map[string]int    `json:"disposition"`
	} `json:"streams"`
	Chapters []struct {
		StartTime string            `json:"start_time"`
		EndTime   string            `json:"end_time"`
		Tags      map[string]string `json:"tags"`
	} `json:"chapters"`
}

func run(ctx context.Context, path string) (*ffprobeOutput, error) {
	cmd := exec.CommandContext(ctx, "ffprobe",
		"-v", "error",
		"-print_format", "json",
		"-show_format", "-show_streams", "-show_chapters",
		"--", path)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("ffprobe %q: %w: %s", path, err, strings.TrimSpace(stderr.String()))
	}
	var out ffprobeOutput
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		return nil, fmt.Errorf("parse ffprobe output for %q: %w", path, err)
	}
	return &out, nil
}

// lowerKeys merges tag maps with lower-cased keys; earlier maps win.
func lowerKeys(maps ...map[string]string) map[string]string {
	out := map[string]string{}
	for _, m := range maps {
		for k, v := range m {
			k = strings.ToLower(k)
			if _, ok := out[k]; !ok {
				out[k] = v
			}
		}
	}
	return out
}

// ParseSeconds parses an ffprobe decimal seconds string ("123.456000").
func ParseSeconds(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if s == "" || s == "N/A" {
		return 0, fmt.Errorf("no duration")
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, err
	}
	return time.Duration(f*1e6+0.5) * time.Microsecond, nil
}

// ParseIndex parses tag values like "3", "3/12" or " 03 / 12" and returns 3.
// It returns 0 if no leading integer is present.
func ParseIndex(s string) int {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '/'); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// ProbeTrack reads one input audio file.
func ProbeTrack(ctx context.Context, path string) (Track, error) {
	out, err := run(ctx, path)
	if err != nil {
		return Track{}, err
	}
	var audioTags map[string]string
	for _, s := range out.Streams {
		if s.CodecType == "audio" {
			audioTags = s.Tags
			break
		}
	}
	if audioTags == nil && !hasAudio(out) {
		return Track{}, fmt.Errorf("%q has no audio stream", path)
	}
	tags := lowerKeys(out.Format.Tags, audioTags)
	dur, err := ParseSeconds(out.Format.Duration)
	if err != nil {
		return Track{}, fmt.Errorf("%q: cannot read duration: %w", path, err)
	}
	disc := tags["disc"]
	if disc == "" {
		disc = tags["discnumber"]
	}
	return Track{
		Path:     path,
		Duration: dur,
		Title:    strings.TrimSpace(tags["title"]),
		Album:    strings.TrimSpace(tags["album"]),
		Artist:   strings.TrimSpace(firstNonEmpty(tags["artist"], tags["album_artist"])),
		Date:     strings.TrimSpace(tags["date"]),
		Disc:     ParseIndex(disc),
		TrackNum: ParseIndex(tags["track"]),
	}, nil
}

func hasAudio(out *ffprobeOutput) bool {
	for _, s := range out.Streams {
		if s.CodecType == "audio" {
			return true
		}
	}
	return false
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// ProbeFile reads a finished file: duration, tags, chapters and cover.
func ProbeFile(ctx context.Context, path string) (*File, error) {
	out, err := run(ctx, path)
	if err != nil {
		return nil, err
	}
	dur, err := ParseSeconds(out.Format.Duration)
	if err != nil {
		return nil, fmt.Errorf("%q: cannot read duration: %w", path, err)
	}
	f := &File{Duration: dur, Tags: lowerKeys(out.Format.Tags)}
	for _, s := range out.Streams {
		st := Stream{CodecType: s.CodecType, CodecName: s.CodecName, Channels: s.Channels, AttachPic: s.Disposition["attached_pic"] == 1}
		if st.AttachPic {
			f.HasCover = true
		}
		f.Streams = append(f.Streams, st)
	}
	for _, c := range out.Chapters {
		start, _ := ParseSeconds(c.StartTime)
		end, _ := ParseSeconds(c.EndTime)
		f.Chapters = append(f.Chapters, Chapter{Title: lowerKeys(c.Tags)["title"], Start: start, End: end})
	}
	return f, nil
}

// ListAudioFiles returns the audio files directly inside dir (not recursive),
// skipping hidden files such as macOS "._" resource forks.
func ListAudioFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || strings.HasPrefix(name, ".") {
			continue
		}
		if AudioExtensions[strings.ToLower(filepath.Ext(name))] {
			files = append(files, filepath.Join(dir, name))
		}
	}
	return files, nil
}

// ProbeTracks probes every path, in order.
func ProbeTracks(ctx context.Context, paths []string) ([]Track, error) {
	tracks := make([]Track, 0, len(paths))
	for _, p := range paths {
		t, err := ProbeTrack(ctx, p)
		if err != nil {
			return nil, err
		}
		tracks = append(tracks, t)
	}
	return tracks, nil
}
