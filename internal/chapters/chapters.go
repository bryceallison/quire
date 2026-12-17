// Package chapters orders tracks and turns them into chapter metadata.
package chapters

import (
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/bryceallison/quire/internal/probe"
)

// Chapter is one chapter in the output file.
type Chapter struct {
	Title string
	Start time.Duration
	End   time.Duration
}

// Duration is End-Start.
func (c Chapter) Duration() time.Duration { return c.End - c.Start }

// SortMethod reports how tracks were ordered.
type SortMethod string

const (
	SortByTags     SortMethod = "disc/track tags"
	SortByFilename SortMethod = "filename"
)

// Sort orders tracks in place. When every track has a track number and no
// (disc, track) pair repeats, it sorts by disc then track (a missing disc
// counts as disc 1). Otherwise it falls back to a natural filename sort.
func Sort(tracks []probe.Track) SortMethod {
	if tagsUsable(tracks) {
		sort.SliceStable(tracks, func(i, j int) bool {
			a, b := tracks[i], tracks[j]
			if da, db := discOf(a), discOf(b); da != db {
				return da < db
			}
			if a.TrackNum != b.TrackNum {
				return a.TrackNum < b.TrackNum
			}
			return NaturalLess(filepath.Base(a.Path), filepath.Base(b.Path))
		})
		return SortByTags
	}
	sort.SliceStable(tracks, func(i, j int) bool {
		return NaturalLess(filepath.Base(tracks[i].Path), filepath.Base(tracks[j].Path))
	})
	return SortByFilename
}

func discOf(t probe.Track) int {
	if t.Disc == 0 {
		return 1
	}
	return t.Disc
}

func tagsUsable(tracks []probe.Track) bool {
	seen := map[[2]int]bool{}
	for _, t := range tracks {
		if t.TrackNum == 0 {
			return false
		}
		k := [2]int{discOf(t), t.TrackNum}
		if seen[k] {
			return false
		}
		seen[k] = true
	}
	return true
}

// NaturalLess compares strings so that digit runs compare numerically:
// "1-2 x" < "1-10 x", "track9" < "track10". Comparison is case-insensitive,
// with the raw string as a tie-breaker so the order is total.
func NaturalLess(a, b string) bool {
	if c := naturalCompare(strings.ToLower(a), strings.ToLower(b)); c != 0 {
		return c < 0
	}
	return a < b
}

func naturalCompare(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	i, j := 0, 0
	for i < len(ra) && j < len(rb) {
		ca, cb := ra[i], rb[j]
		if unicode.IsDigit(ca) && unicode.IsDigit(cb) {
			si := i
			for i < len(ra) && unicode.IsDigit(ra[i]) {
				i++
			}
			sj := j
			for j < len(rb) && unicode.IsDigit(rb[j]) {
				j++
			}
			na := strings.TrimLeft(string(ra[si:i]), "0")
			nb := strings.TrimLeft(string(rb[sj:j]), "0")
			if len(na) != len(nb) {
				if len(na) < len(nb) {
					return -1
				}
				return 1
			}
			if na != nb {
				if na < nb {
					return -1
				}
				return 1
			}
			continue
		}
		if ca != cb {
			if ca < cb {
				return -1
			}
			return 1
		}
		i++
		j++
	}
	switch {
	case len(ra)-i < len(rb)-j:
		return -1
	case len(ra)-i > len(rb)-j:
		return 1
	}
	return 0
}

// Build makes one chapter per track. Start times are the running sum of the
// track durations, rounded to the millisecond; each chapter ends where the
// next begins, so there are no gaps or overlaps from rounding.
func Build(tracks []probe.Track) []Chapter {
	chs := make([]Chapter, len(tracks))
	var cum time.Duration
	for i, t := range tracks {
		chs[i].Title = ChapterTitle(t, i)
		chs[i].Start = cum.Round(time.Millisecond)
		cum += t.Duration
	}
	for i := range chs {
		if i+1 < len(chs) {
			chs[i].End = chs[i+1].Start
		} else {
			chs[i].End = cum.Round(time.Millisecond)
		}
	}
	return chs
}

// Total is the sum of track durations.
func Total(tracks []probe.Track) time.Duration {
	var d time.Duration
	for _, t := range tracks {
		d += t.Duration
	}
	return d
}

// ChapterTitle is the track's title tag, or else its file name without the
// extension and any leading "1-01 " style number prefix.
func ChapterTitle(t probe.Track, index int) string {
	if s := strings.TrimSpace(t.Title); s != "" {
		return s
	}
	name := strings.TrimSuffix(filepath.Base(t.Path), filepath.Ext(t.Path))
	stripped := strings.TrimLeftFunc(name, func(r rune) bool {
		return unicode.IsDigit(r) || r == '-' || r == '_' || r == '.'
	})
	stripped = strings.TrimSpace(stripped)
	if stripped == "" {
		if name != "" {
			return name
		}
		return fmt.Sprintf("Chapter %d", index+1)
	}
	return stripped
}

// EscapeValue escapes a value for an ffmetadata file: '=', ';', '#', '\'
// and newlines are backslash-escaped.
func EscapeValue(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '=', ';', '#', '\\', '\n':
			b.WriteByte('\\')
		case '\r':
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// Metadata is a global key/value pair for the ffmetadata header.
type Metadata struct {
	Key, Value string
}

// WriteFFMetadata writes an ffmetadata file with the given global tags and
// chapters (TIMEBASE=1/1000).
func WriteFFMetadata(w io.Writer, tags []Metadata, chs []Chapter) error {
	var b strings.Builder
	b.WriteString(";FFMETADATA1\n")
	for _, t := range tags {
		if t.Value == "" {
			continue
		}
		fmt.Fprintf(&b, "%s=%s\n", EscapeValue(t.Key), EscapeValue(t.Value))
	}
	for _, c := range chs {
		b.WriteString("\n[CHAPTER]\nTIMEBASE=1/1000\n")
		fmt.Fprintf(&b, "START=%d\n", c.Start.Milliseconds())
		fmt.Fprintf(&b, "END=%d\n", c.End.Milliseconds())
		fmt.Fprintf(&b, "title=%s\n", EscapeValue(c.Title))
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// FormatTimestamp renders d as H:MM:SS.mmm.
func FormatTimestamp(d time.Duration) string {
	d = d.Round(time.Millisecond)
	h := d / time.Hour
	d -= h * time.Hour
	m := d / time.Minute
	d -= m * time.Minute
	s := d / time.Second
	d -= s * time.Second
	return fmt.Sprintf("%d:%02d:%02d.%03d", h, m, s, d/time.Millisecond)
}
