package merge

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bryceallison/quire/internal/chapters"
	"github.com/bryceallison/quire/internal/ffmpeg"
	"github.com/bryceallison/quire/internal/probe"
	"github.com/bryceallison/quire/internal/testaudio"
)

func TestSafeFilename(t *testing.T) {
	cases := map[string]string{
		`The Hobbit: "There & Back Again"`: `The Hobbit_ _There & Back Again_`,
		"a/b\\c":                           "a_b_c",
		"  ..  ":                           "audiobook",
		"Ünïcode — 🌑":                      "Ünïcode — 🌑",
	}
	for in, want := range cases {
		if got := SafeFilename(in); got != want {
			t.Errorf("SafeFilename(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSmallHelpers(t *testing.T) {
	if got := yearOf("1937-09-21"); got != "1937" {
		t.Errorf("yearOf = %q", got)
	}
	if got := yearOf("2012-05-01T07:00:00Z"); got != "2012" {
		t.Errorf("yearOf = %q", got)
	}
	for in, want := range map[string]string{"64": "64k", "96k": "96k", "128K": "128k", "64kbps": "64k"} {
		if got := normalizeBitrate(in); got != want {
			t.Errorf("normalizeBitrate(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestMergeEndToEnd builds a two-disc XLD-style rip with awkward names,
// merges it, and checks the result with ffprobe.
func TestMergeEndToEnd(t *testing.T) {
	testaudio.RequireFFmpeg(t)
	ctx := context.Background()
	dir := testaudio.MkBookDir(t)
	want := testaudio.XLDBook(t, dir)
	testaudio.WriteCover(t, filepath.Join(dir, "Folder.JPG"))

	plan, err := MakePlan(ctx, Options{Folder: dir, Narrator: "Andy Serkis"})
	if err != nil {
		t.Fatal(err)
	}
	if plan.SortMethod != chapters.SortByTags {
		t.Errorf("sort method = %s", plan.SortMethod)
	}
	for i, ch := range plan.Chapters {
		if ch.Title != want[i].Title {
			t.Errorf("chapter %d = %q, want %q", i+1, ch.Title, want[i].Title)
		}
	}
	wantOut := filepath.Join(filepath.Dir(dir), `The Hobbit_ _There & Back Again_.m4b`)
	if plan.Output != wantOut {
		t.Errorf("output = %q, want %q", plan.Output, wantOut)
	}
	if filepath.Base(plan.Cover) != "Folder.JPG" {
		t.Errorf("cover = %q", plan.Cover)
	}

	var updates int
	if err := plan.Execute(ctx, func(ffmpeg.Progress) { updates++ }); err != nil {
		t.Fatal(err)
	}
	if updates == 0 {
		t.Error("no progress updates")
	}
	rep, err := plan.Verify(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.OK() {
		t.Fatalf("verify problems: %q", rep.Problems)
	}
	if rep.Chapters != 6 || !rep.HasCover || rep.Channels != 1 || rep.Codec != "aac" {
		t.Errorf("report: %+v", rep)
	}

	f, err := probe.ProbeFile(ctx, plan.Output)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{
		"title": `The Hobbit: "There & Back Again"`, "album": `The Hobbit: "There & Back Again"`,
		"artist": "J.R.R. Tolkien", "album_artist": "J.R.R. Tolkien", "composer": "Andy Serkis",
		"date": "1937", "genre": "Audiobook", "media_type": "2",
	} {
		if f.Tags[k] != v {
			t.Errorf("tag %s = %q, want %q", k, f.Tags[k], v)
		}
	}
	if f.Tags["major_brand"] != "M4B " {
		t.Errorf("major_brand = %q, want \"M4B \"", f.Tags["major_brand"])
	}
	// No leftover partial file next to the output.
	entries, _ := os.ReadDir(filepath.Dir(plan.Output))
	for _, e := range entries {
		if strings.Contains(e.Name(), "quire-partial") {
			t.Errorf("leftover %s", e.Name())
		}
	}

	// A second run refuses to overwrite without Force.
	if _, err := MakePlan(ctx, Options{Folder: dir}); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("expected already-exists error, got %v", err)
	}
}

// TestMergeUntaggedFallsBackToFilenames covers rips without track tags.
func TestMergeUntaggedFallsBackToFilenames(t *testing.T) {
	testaudio.RequireFFmpeg(t)
	ctx := context.Background()
	dir := testaudio.MkBookDir(t)
	testaudio.Write(t, dir, []testaudio.Track{
		{File: "1-10 Ten.m4a", Seconds: 1},
		{File: "1-2 Two.m4a", Seconds: 1},
		{File: "2-1 Disc Two.m4a", Seconds: 1},
	})
	out := filepath.Join(t.TempDir(), "out dir", "book's.m4b")
	plan, err := MakePlan(ctx, Options{Folder: dir, Output: out, Stereo: true, Bitrate: "96", Author: "Someone", Encoder: "aac"})
	if err != nil {
		t.Fatal(err)
	}
	if plan.SortMethod != chapters.SortByFilename {
		t.Errorf("sort method = %s", plan.SortMethod)
	}
	var titles []string
	for _, c := range plan.Chapters {
		titles = append(titles, c.Title)
	}
	if got := strings.Join(titles, "|"); got != "Two|Ten|Disc Two" {
		t.Errorf("titles = %s", got)
	}
	if plan.Title != filepath.Base(dir) || plan.Cover != "" {
		t.Errorf("title %q cover %q", plan.Title, plan.Cover)
	}
	if err := plan.Execute(ctx, nil); err != nil {
		t.Fatal(err)
	}
	rep, err := plan.Verify(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.OK() || rep.Channels != 2 || rep.HasCover {
		t.Errorf("report: %+v", rep)
	}
}
