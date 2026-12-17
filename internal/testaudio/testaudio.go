// Package testaudio generates small tagged audio files with ffmpeg for tests,
// so no binary fixtures need to be committed.
package testaudio

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Track describes one generated file.
type Track struct {
	File    string  // file name inside the folder
	Seconds float64 // duration
	Title   string  // "" = no title tag
	Album   string
	Artist  string
	Date    string
	Disc    string // "" = no disc tag; e.g. "1/2"
	Track   string // "" = no track tag; e.g. "3/12"
	Codec   string // default "alac"
}

// RequireFFmpeg skips the test when ffmpeg or ffprobe is missing.
func RequireFFmpeg(t testing.TB) {
	t.Helper()
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not on PATH", tool)
		}
	}
}

// Write generates each track as a sine tone (a different pitch per track)
// in dir, with the given tags.
func Write(t testing.TB, dir string, tracks []Track) {
	t.Helper()
	RequireFFmpeg(t)
	for i, tr := range tracks {
		codec := tr.Codec
		if codec == "" {
			codec = "alac"
		}
		args := []string{"-hide_banner", "-nostdin", "-v", "error", "-y",
			"-f", "lavfi", "-i", fmt.Sprintf("sine=frequency=%d:sample_rate=44100:duration=%g", 220+40*i, tr.Seconds),
			"-ac", "2", "-c:a", codec,
		}
		for _, kv := range [][2]string{
			{"title", tr.Title}, {"album", tr.Album}, {"artist", tr.Artist},
			{"date", tr.Date}, {"disc", tr.Disc}, {"track", tr.Track},
		} {
			if kv[1] != "" {
				args = append(args, "-metadata", kv[0]+"="+kv[1])
			}
		}
		args = append(args, filepath.Join(dir, tr.File))
		if out, err := exec.Command("ffmpeg", args...).CombinedOutput(); err != nil {
			t.Fatalf("generate %s: %v\n%s", tr.File, err, out)
		}
	}
}

// WriteCover makes a small solid-colour JPEG at path.
func WriteCover(t testing.TB, path string) {
	t.Helper()
	RequireFFmpeg(t)
	out, err := exec.Command("ffmpeg", "-hide_banner", "-nostdin", "-v", "error", "-y",
		"-f", "lavfi", "-i", "color=c=steelblue:s=300x300", "-frames:v", "1", path).CombinedOutput()
	if err != nil {
		t.Fatalf("generate cover: %v\n%s", err, out)
	}
}

// XLDBook writes a two-disc book named like an XLD "%d-%n %t" rip, with
// awkward characters in the file names and titles. It returns the tracks in
// their expected order.
func XLDBook(t testing.TB, dir string) []Track {
	t.Helper()
	album := `The Hobbit: "There & Back Again"`
	artist := "J.R.R. Tolkien"
	mk := func(disc, track int, title string, secs float64) Track {
		file := fmt.Sprintf("%d-%02d %s.m4a", disc, track, strings.ReplaceAll(title, "/", "_"))
		return Track{File: file, Seconds: secs, Title: title, Album: album, Artist: artist,
			Date: "1937-09-21", Disc: fmt.Sprintf("%d/2", disc), Track: fmt.Sprintf("%d/3", track)}
	}
	ordered := []Track{
		mk(1, 1, "An Unexpected Party", 2.5),
		mk(1, 2, "Roast Mutton; it's Bert's", 1.75),
		mk(1, 3, "A Short Rest = Élan", 3.1),
		mk(2, 1, "Over Hill & Under Hill #4", 1.2),
		mk(2, 2, "Riddles in the Dark 🌑", 2.05),
		mk(2, 3, `Out of the Frying-Pan \ "Fire"`, 1.9),
	}
	// Write in a scrambled order so directory order can't hide sort bugs.
	scrambled := []Track{ordered[4], ordered[0], ordered[5], ordered[2], ordered[1], ordered[3]}
	Write(t, dir, scrambled)
	return ordered
}

// MkBookDir creates a book folder with a name containing spaces, quotes and
// non-ASCII characters inside a fresh temp dir.
func MkBookDir(t testing.TB) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), `Tolkien's "Hobbit" — Ünïcode`)
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}
