// Package merge turns a folder of audio tracks into a chaptered M4B.
package merge

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/bryceallison/quire/internal/chapters"
	"github.com/bryceallison/quire/internal/ffmpeg"
	"github.com/bryceallison/quire/internal/probe"
)

// Options are the user-facing merge settings.
type Options struct {
	Folder   string
	Output   string // default: <parent of Folder>/<Album>.m4b
	Cover    string // default: cover/folder/front image in Folder
	NoCover  bool
	Title    string // default: album tag
	Author   string // default: artist tag
	Narrator string
	Year     string // default: year from the first track's date tag
	Bitrate  string // default "64k"
	Stereo   bool
	Encoder  string // default: aac_at on macOS, aac elsewhere
	Force    bool   // overwrite an existing output file
}

// Plan is everything needed to run (or print) the encode.
type Plan struct {
	Tracks     []probe.Track
	SortMethod chapters.SortMethod
	Chapters   []chapters.Chapter
	Total      time.Duration
	Title      string
	Author     string
	Narrator   string
	Year       string
	Cover      string
	Output     string
	Encoder    string
	Bitrate    string
	Channels   int
	Tags       [][2]string
}

// CoverNames are checked, case-insensitively, when no --cover is given.
var CoverNames = []string{
	"cover.jpg", "cover.jpeg", "cover.png",
	"folder.jpg", "folder.jpeg", "folder.png",
	"front.jpg", "front.jpeg", "front.png",
}

// MakePlan probes the folder and works out tracks, chapters, tags and paths.
func MakePlan(ctx context.Context, o Options) (*Plan, error) {
	folder, err := filepath.Abs(o.Folder)
	if err != nil {
		return nil, err
	}
	if fi, err := os.Stat(folder); err != nil {
		return nil, err
	} else if !fi.IsDir() {
		return nil, fmt.Errorf("%s is not a folder", folder)
	}
	paths, err := probe.ListAudioFiles(folder)
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("no audio files found in %s", folder)
	}
	tracks, err := probe.ProbeTracks(ctx, paths)
	if err != nil {
		return nil, err
	}
	p := &Plan{Tracks: tracks}
	p.SortMethod = chapters.Sort(p.Tracks)
	p.Chapters = chapters.Build(p.Tracks)
	p.Total = chapters.Total(p.Tracks)

	album := mostCommon(p.Tracks, func(t probe.Track) string { return t.Album })
	p.Title = firstNonEmpty(o.Title, album, filepath.Base(folder))
	p.Author = firstNonEmpty(o.Author, mostCommon(p.Tracks, func(t probe.Track) string { return t.Artist }))
	p.Narrator = o.Narrator
	// Rips often tag the date on only some tracks (e.g. one disc), so take
	// the most common year across all of them.
	p.Year = firstNonEmpty(o.Year, mostCommon(p.Tracks, func(t probe.Track) string { return yearOf(t.Date) }))

	switch {
	case o.NoCover:
	case o.Cover != "":
		c, err := filepath.Abs(o.Cover)
		if err != nil {
			return nil, err
		}
		if _, err := os.Stat(c); err != nil {
			return nil, fmt.Errorf("cover: %w", err)
		}
		p.Cover = c
	default:
		p.Cover = FindCover(folder)
	}

	if o.Output != "" {
		if p.Output, err = filepath.Abs(o.Output); err != nil {
			return nil, err
		}
	} else {
		p.Output = filepath.Join(filepath.Dir(folder), SafeFilename(p.Title)+".m4b")
	}
	if !o.Force {
		if _, err := os.Stat(p.Output); err == nil {
			return nil, fmt.Errorf("%s already exists (use --force to overwrite)", p.Output)
		}
	}

	p.Encoder = firstNonEmpty(o.Encoder, ffmpeg.DefaultEncoder(ctx))
	p.Bitrate = normalizeBitrate(firstNonEmpty(o.Bitrate, "64k"))
	p.Channels = 1
	if o.Stereo {
		p.Channels = 2
	}
	p.Tags = [][2]string{
		{"title", p.Title},
		{"album", p.Title},
		{"artist", p.Author},
		{"album_artist", p.Author},
		{"composer", p.Narrator}, // read as narrator by Audiobookshelf, Plex, BookPlayer
		{"date", p.Year},
		{"genre", "Audiobook"},
		{"media_type", "2"}, // iTunes "stik" atom: 2 = Audiobook
	}
	return p, nil
}

// FindCover returns the first matching cover image in dir, or "".
func FindCover(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	byLower := map[string]string{}
	for _, e := range entries {
		if !e.IsDir() {
			byLower[strings.ToLower(e.Name())] = e.Name()
		}
	}
	for _, name := range CoverNames {
		if real, ok := byLower[name]; ok {
			return filepath.Join(dir, real)
		}
	}
	return ""
}

var unsafeChars = regexp.MustCompile(`[/\\:*?"<>|\x00-\x1f]`)

// SafeFilename replaces characters that are not allowed in file names on
// macOS, Linux or Windows.
func SafeFilename(s string) string {
	s = unsafeChars.ReplaceAllString(s, "_")
	s = strings.Trim(strings.TrimSpace(s), ".")
	if s == "" {
		return "audiobook"
	}
	return s
}

func normalizeBitrate(b string) string {
	b = strings.TrimSpace(strings.ToLower(b))
	b = strings.TrimSuffix(b, "bps")
	if b != "" && b[len(b)-1] >= '0' && b[len(b)-1] <= '9' {
		b += "k"
	}
	return b
}

var yearRe = regexp.MustCompile(`\b(1[5-9]|20)\d\d\b`)

func yearOf(date string) string {
	return yearRe.FindString(date)
}

func mostCommon(tracks []probe.Track, get func(probe.Track) string) string {
	counts := map[string]int{}
	best, bestN := "", 0
	for _, t := range tracks {
		v := get(t)
		if v == "" {
			continue
		}
		counts[v]++
		if counts[v] > bestN {
			best, bestN = v, counts[v]
		}
	}
	return best
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// Files are the temporary inputs ffmpeg reads.
type Files struct {
	Dir        string
	ConcatList string
	Metadata   string
	TempOutput string
}

// Args returns the ffmpeg arguments for the plan using the given files.
func (p *Plan) Args(f Files, progress bool) []string {
	return ffmpeg.MergeArgs(ffmpeg.MergeOptions{
		ConcatList: f.ConcatList,
		Metadata:   f.Metadata,
		Cover:      p.Cover,
		Output:     f.TempOutput,
		Encoder:    p.Encoder,
		Bitrate:    p.Bitrate,
		Channels:   p.Channels,
		Tags:       p.Tags,
		Progress:   progress,
	})
}

// PlaceholderFiles are the paths shown by --dry-run.
func (p *Plan) PlaceholderFiles() Files {
	return Files{ConcatList: "<tmp>/inputs.ffconcat", Metadata: "<tmp>/chapters.ffmeta", TempOutput: p.Output}
}

// WriteInputs writes the concat list and ffmetadata file to a new temp dir.
func (p *Plan) WriteInputs() (Files, error) {
	dir, err := os.MkdirTemp("", "quire-merge-")
	if err != nil {
		return Files{}, err
	}
	f := Files{
		Dir:        dir,
		ConcatList: filepath.Join(dir, "inputs.ffconcat"),
		Metadata:   filepath.Join(dir, "chapters.ffmeta"),
	}
	paths := make([]string, len(p.Tracks))
	for i, t := range p.Tracks {
		paths[i] = t.Path
	}
	if err := os.WriteFile(f.ConcatList, []byte(ffmpeg.ConcatList(paths)), 0o644); err != nil {
		return f, err
	}
	mf, err := os.Create(f.Metadata)
	if err != nil {
		return f, err
	}
	if err := chapters.WriteFFMetadata(mf, nil, p.Chapters); err != nil {
		mf.Close()
		return f, err
	}
	if err := mf.Close(); err != nil {
		return f, err
	}
	f.TempOutput = tempOutputPath(p.Output)
	return f, nil
}

// tempOutputPath is where ffmpeg writes before the rename to output. Encoding
// next to the final file means a failed or interrupted run never leaves a
// half-written .m4b under the real name. The name must not start with a dot:
// iCloud Drive (and other sync tools) set the macOS hidden flag on dotfiles,
// and that flag survives the rename.
func tempOutputPath(output string) string {
	return filepath.Join(filepath.Dir(output), filepath.Base(output)+".quire-partial")
}

// Execute encodes the plan. onProgress may be nil.
func (p *Plan) Execute(ctx context.Context, onProgress func(ffmpeg.Progress)) (err error) {
	if err := os.MkdirAll(filepath.Dir(p.Output), 0o755); err != nil {
		return err
	}
	f, err := p.WriteInputs()
	if f.Dir != "" {
		defer os.RemoveAll(f.Dir)
	}
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			os.Remove(f.TempOutput)
		}
	}()
	if err := ffmpeg.Run(ctx, p.Args(f, onProgress != nil), onProgress); err != nil {
		return err
	}
	if err := os.Rename(f.TempOutput, p.Output); err != nil {
		return err
	}
	// Belt and braces: make sure the finished book is visible in Finder.
	return clearHidden(p.Output)
}

// Report is the result of checking the finished file against the plan.
type Report struct {
	Duration  time.Duration
	Chapters  int
	HasCover  bool
	Channels  int
	Codec     string
	Size      int64
	Problems  []string
	MediaType string
}

// OK reports whether verification found no problems.
func (r Report) OK() bool { return len(r.Problems) == 0 }

// DurationTolerance is how far the output's total duration may differ from
// the sum of the inputs. AAC frames are 1024 samples, so a few frames of
// padding at the end is normal.
const DurationTolerance = 500 * time.Millisecond

// Verify probes the output and compares it with the plan.
func (p *Plan) Verify(ctx context.Context) (Report, error) {
	f, err := probe.ProbeFile(ctx, p.Output)
	if err != nil {
		return Report{}, err
	}
	r := Report{Duration: f.Duration, Chapters: len(f.Chapters), HasCover: f.HasCover, MediaType: f.Tags["media_type"]}
	if fi, err := os.Stat(p.Output); err == nil {
		r.Size = fi.Size()
	}
	for _, s := range f.Streams {
		if s.CodecType == "audio" {
			r.Codec, r.Channels = s.CodecName, s.Channels
			break
		}
	}
	if len(f.Chapters) != len(p.Chapters) {
		r.Problems = append(r.Problems, fmt.Sprintf("chapter count: expected %d, found %d", len(p.Chapters), len(f.Chapters)))
	} else {
		for i, c := range f.Chapters {
			want := p.Chapters[i]
			if c.Title != want.Title {
				r.Problems = append(r.Problems, fmt.Sprintf("chapter %d title: expected %q, found %q", i+1, want.Title, c.Title))
			}
			if d := absDur(c.Start - want.Start); d > 2*time.Millisecond {
				r.Problems = append(r.Problems, fmt.Sprintf("chapter %d start: expected %s, found %s", i+1,
					chapters.FormatTimestamp(want.Start), chapters.FormatTimestamp(c.Start)))
			}
		}
	}
	if d := absDur(f.Duration - p.Total); d > DurationTolerance {
		r.Problems = append(r.Problems, fmt.Sprintf("duration: inputs total %s, output is %s",
			chapters.FormatTimestamp(p.Total), chapters.FormatTimestamp(f.Duration)))
	}
	if p.Cover != "" && !f.HasCover {
		r.Problems = append(r.Problems, "cover art missing from output")
	}
	if r.Channels != p.Channels {
		r.Problems = append(r.Problems, fmt.Sprintf("channels: expected %d, found %d", p.Channels, r.Channels))
	}
	return r, nil
}

func absDur(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

// ErrVerify is returned when the output does not match the inputs.
var ErrVerify = errors.New("output verification failed")
