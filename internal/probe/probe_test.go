package probe

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/bryceallison/quire/internal/testaudio"
)

func TestParseIndex(t *testing.T) {
	cases := map[string]int{"3": 3, "03/12": 3, " 2 / 2 ": 2, "": 0, "x": 0, "/5": 0, "-1": 0}
	for in, want := range cases {
		if got := ParseIndex(in); got != want {
			t.Errorf("ParseIndex(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestParseSeconds(t *testing.T) {
	d, err := ParseSeconds("123.456789")
	if err != nil || d != 123456789*time.Microsecond {
		t.Errorf("got %v, %v", d, err)
	}
	if _, err := ParseSeconds("N/A"); err == nil {
		t.Error("N/A should be an error")
	}
}

func TestProbeTrackAndList(t *testing.T) {
	dir := testaudio.MkBookDir(t)
	testaudio.Write(t, dir, []testaudio.Track{
		{File: `1-02 It's "Quoted" — Ünï.m4a`, Seconds: 1.5, Title: `It's "Quoted" — Ünï`, Album: "Book", Artist: "Author", Date: "2001", Disc: "1/2", Track: "2/9"},
		{File: "notags.flac", Seconds: 0.5, Codec: "flac"},
	})
	for _, junk := range []string{"._1-02 x.m4a", "cover.jpg", "notes.txt"} {
		os.WriteFile(filepath.Join(dir, junk), []byte("x"), 0o644)
	}
	files, err := ListAudioFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 {
		t.Fatalf("ListAudioFiles = %q", files)
	}
	tr, err := ProbeTrack(context.Background(), filepath.Join(dir, `1-02 It's "Quoted" — Ünï.m4a`))
	if err != nil {
		t.Fatal(err)
	}
	if tr.Title != `It's "Quoted" — Ünï` || tr.Album != "Book" || tr.Artist != "Author" || tr.Disc != 1 || tr.TrackNum != 2 || tr.Date != "2001" {
		t.Errorf("tags: %+v", tr)
	}
	if d := tr.Duration - 1500*time.Millisecond; d < -5*time.Millisecond || d > 5*time.Millisecond {
		t.Errorf("duration = %s", tr.Duration)
	}
	nt, err := ProbeTrack(context.Background(), filepath.Join(dir, "notags.flac"))
	if err != nil {
		t.Fatal(err)
	}
	if nt.Title != "" || nt.Disc != 0 || nt.TrackNum != 0 {
		t.Errorf("expected no tags: %+v", nt)
	}
}
