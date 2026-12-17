package ffmpeg

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestConcatListEscapesQuotes(t *testing.T) {
	got := ConcatList([]string{"/a/1-01 Plain.m4a", `/a/It's "x" Ünï.m4a`})
	want := "ffconcat version 1.0\nfile '/a/1-01 Plain.m4a'\nfile '/a/It'\\''s \"x\" Ünï.m4a'\n"
	if got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

func TestParseProgress(t *testing.T) {
	in := "frame=0\nout_time_us=1500000\nspeed=42.1x\nprogress=continue\nout_time_us=N/A\nout_time_ms=3000000\nprogress=end\n"
	var got []Progress
	if err := ParseProgress(strings.NewReader(in), func(p Progress) { got = append(got, p) }); err != nil {
		t.Fatal(err)
	}
	want := []Progress{
		{OutTime: 1500 * time.Millisecond, Speed: "42.1x"},
		{OutTime: 3 * time.Second, Speed: "42.1x", Done: true},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestMergeArgs(t *testing.T) {
	args := MergeArgs(MergeOptions{
		ConcatList: "/t/in.ffconcat", Metadata: "/t/ch.ffmeta", Cover: "/b/cover.jpg",
		Output: "/o/x.m4b", Encoder: "aac_at", Bitrate: "64k", Channels: 1,
		Tags: [][2]string{{"title", "T"}, {"composer", ""}, {"media_type", "2"}}, Progress: true,
	})
	s := strings.Join(args, " ")
	for _, want := range []string{
		"-f concat -safe 0 -i /t/in.ffconcat",
		"-f ffmetadata -i /t/ch.ffmeta -i /b/cover.jpg",
		"-map 0:a:0 -map 2:v:0 -map_metadata 1 -map_chapters 1",
		"-c:a aac_at -b:a 64k -ac 1",
		"-c:v copy -disposition:v:0 attached_pic",
		"-metadata title=T -metadata media_type=2",
		"-brand M4B  -progress pipe:1 -nostats",
		"-f ipod /o/x.m4b",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("args missing %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "composer") {
		t.Error("empty tags should be skipped")
	}
	noCover := strings.Join(MergeArgs(MergeOptions{Encoder: "aac", Bitrate: "64k", Channels: 2}), " ")
	if strings.Contains(noCover, "2:v") || strings.Contains(noCover, "attached_pic") {
		t.Errorf("cover args without cover: %s", noCover)
	}
}

func TestShellQuote(t *testing.T) {
	got := ShellQuote([]string{"ffmpeg", "-i", "/a/It's here.m4a", "-metadata", "title=A B"})
	want := `ffmpeg -i '/a/It'\''s here.m4a' -metadata 'title=A B'`
	if got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
}
