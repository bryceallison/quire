package chapters

import (
	"bytes"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/bryceallison/quire/internal/probe"
)

func ms(n int64) time.Duration { return time.Duration(n) * time.Millisecond }

func names(tracks []probe.Track) []string {
	out := make([]string, len(tracks))
	for i, t := range tracks {
		out[i] = filepath.Base(t.Path)
	}
	return out
}

func TestNaturalLess(t *testing.T) {
	want := []string{
		"1-1 a.m4a", "1-02 b.m4a", "1-9 c.m4a", "1-10 d.m4a", "2-01 e.m4a", "10-01 f.m4a",
		"Track 2.mp3", "track 10.mp3", "Ünïcode 1.m4a",
	}
	got := append([]string(nil), want...)
	for i, j := 0, len(got)-1; i < j; i, j = i+1, j-1 {
		got[i], got[j] = got[j], got[i]
	}
	sort.Slice(got, func(i, j int) bool { return NaturalLess(got[i], got[j]) })
	if !reflect.DeepEqual(got, want) {
		t.Errorf("natural sort\n got %q\nwant %q", got, want)
	}
	if NaturalLess("a01", "a1") == NaturalLess("a1", "a01") {
		t.Error("order between a01 and a1 must be total")
	}
}

func TestSortByTags(t *testing.T) {
	tracks := []probe.Track{
		{Path: "/b/z.m4a", Disc: 2, TrackNum: 1},
		{Path: "/b/y.m4a", Disc: 1, TrackNum: 10},
		{Path: "/b/x.m4a", Disc: 1, TrackNum: 2},
		{Path: "/b/w.m4a", Disc: 2, TrackNum: 3},
	}
	if m := Sort(tracks); m != SortByTags {
		t.Fatalf("method = %s", m)
	}
	want := []string{"x.m4a", "y.m4a", "z.m4a", "w.m4a"}
	if got := names(tracks); !reflect.DeepEqual(got, want) {
		t.Errorf("got %q want %q", got, want)
	}
}

func TestSortMissingDiscCountsAsDiscOne(t *testing.T) {
	tracks := []probe.Track{
		{Path: "/b/c.m4a", Disc: 2, TrackNum: 1},
		{Path: "/b/a.m4a", Disc: 0, TrackNum: 2},
		{Path: "/b/b.m4a", Disc: 0, TrackNum: 1},
	}
	Sort(tracks)
	if got, want := names(tracks), []string{"b.m4a", "a.m4a", "c.m4a"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q want %q", got, want)
	}
}

func TestSortFallsBackToFilename(t *testing.T) {
	cases := map[string][]probe.Track{
		"missing track tag": {
			{Path: "/b/2-01 c.m4a", Disc: 2, TrackNum: 1},
			{Path: "/b/1-10 b.m4a"},
			{Path: "/b/1-2 a.m4a", Disc: 1, TrackNum: 2},
		},
		"duplicate disc/track": {
			{Path: "/b/2-01 c.m4a", Disc: 1, TrackNum: 1},
			{Path: "/b/1-10 b.m4a", Disc: 1, TrackNum: 1},
			{Path: "/b/1-2 a.m4a", Disc: 1, TrackNum: 2},
		},
	}
	for name, tracks := range cases {
		t.Run(name, func(t *testing.T) {
			if m := Sort(tracks); m != SortByFilename {
				t.Fatalf("method = %s", m)
			}
			if got, want := names(tracks), []string{"1-2 a.m4a", "1-10 b.m4a", "2-01 c.m4a"}; !reflect.DeepEqual(got, want) {
				t.Errorf("got %q want %q", got, want)
			}
		})
	}
}

func TestBuildTiming(t *testing.T) {
	tracks := []probe.Track{
		{Title: "One", Duration: 1500400 * time.Microsecond},  // 1.5004s
		{Title: "Two", Duration: 2000600 * time.Microsecond},  // 2.0006s
		{Title: "Three", Duration: 999999 * time.Microsecond}, // 0.999999s
	}
	got := Build(tracks)
	want := []Chapter{
		{Title: "One", Start: 0, End: ms(1500)},
		{Title: "Two", Start: ms(1500), End: ms(3501)}, // 3.501000s rounds to 3501, not 1500+2001
		{Title: "Three", Start: ms(3501), End: ms(4501)},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
	for i := 1; i < len(got); i++ {
		if got[i].Start != got[i-1].End {
			t.Errorf("gap between chapter %d and %d", i, i+1)
		}
	}
	if total := Total(tracks); total != 4500999*time.Microsecond {
		t.Errorf("total = %s", total)
	}
}

func TestBuildDoesNotDriftOverManyTracks(t *testing.T) {
	// 300 tracks of 1.0004s: rounding each track would drift 120ms; rounding
	// the running sum keeps the last chapter within 1ms of the truth.
	tracks := make([]probe.Track, 300)
	for i := range tracks {
		tracks[i] = probe.Track{Title: "x", Duration: 1000400 * time.Microsecond}
	}
	chs := Build(tracks)
	last := chs[len(chs)-1]
	if want := ms(299 * 1000400 / 1000); last.Start-want > time.Millisecond || want-last.Start > time.Millisecond {
		t.Errorf("last start %s, want ~%s", last.Start, want)
	}
	if last.End != ms(300120) {
		t.Errorf("last end %s", last.End)
	}
}

func TestChapterTitle(t *testing.T) {
	cases := []struct {
		t    probe.Track
		want string
	}{
		{probe.Track{Title: "  Riddles  ", Path: "/x/1-05 foo.m4a"}, "Riddles"},
		{probe.Track{Path: "/x/1-05 Our Story Begins.m4a"}, "Our Story Begins"},
		{probe.Track{Path: "/x/07. Chapter Seven.mp3"}, "Chapter Seven"},
		{probe.Track{Path: "/x/1984.mp3"}, "1984"},
	}
	for _, c := range cases {
		if got := ChapterTitle(c.t, 0); got != c.want {
			t.Errorf("ChapterTitle(%q) = %q, want %q", c.t.Path, got, c.want)
		}
	}
}

func TestWriteFFMetadata(t *testing.T) {
	var buf bytes.Buffer
	err := WriteFFMetadata(&buf,
		[]Metadata{{"title", "A = B; C"}, {"empty", ""}},
		[]Chapter{
			{Title: "Plain", Start: 0, End: ms(1500)},
			{Title: `Esc = ; # \ "q" 'q' Ünï 🌑` + "\nline2", Start: ms(1500), End: ms(4501)},
		})
	if err != nil {
		t.Fatal(err)
	}
	want := `;FFMETADATA1
title=A \= B\; C

[CHAPTER]
TIMEBASE=1/1000
START=0
END=1500
title=Plain

[CHAPTER]
TIMEBASE=1/1000
START=1500
END=4501
title=Esc \= \; \# \\ "q" 'q' Ünï 🌑\
line2
`
	if got := buf.String(); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestFormatTimestamp(t *testing.T) {
	cases := map[time.Duration]string{
		0:                                       "0:00:00.000",
		ms(1500):                                "0:00:01.500",
		10*time.Hour + 2*time.Minute + ms(3004): "10:02:03.004",
		1999600 * time.Microsecond:              "0:00:02.000",
	}
	for d, want := range cases {
		if got := FormatTimestamp(d); got != want {
			t.Errorf("FormatTimestamp(%s) = %q, want %q", d, got, want)
		}
	}
}
