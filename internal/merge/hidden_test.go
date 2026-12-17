//go:build darwin

package merge

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/bryceallison/quire/internal/testaudio"
)

func TestClearHidden(t *testing.T) {
	p := filepath.Join(t.TempDir(), "book.m4b")
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("chflags", "hidden", p).CombinedOutput(); err != nil {
		t.Fatalf("chflags: %v %s", err, out)
	}
	if h, _ := isHidden(p); !h {
		t.Fatal("setup: file should be hidden")
	}
	if err := clearHidden(p); err != nil {
		t.Fatal(err)
	}
	if h, _ := isHidden(p); h {
		t.Error("file is still hidden")
	}
	if err := clearHidden(p); err != nil { // no-op when already visible
		t.Error(err)
	}
}

func TestMergeOutputIsVisible(t *testing.T) {
	testaudio.RequireFFmpeg(t)
	dir := testaudio.MkBookDir(t)
	testaudio.Write(t, dir, []testaudio.Track{{File: "1-01 A.m4a", Seconds: 0.5, Title: "A", Track: "1"}})
	plan, err := MakePlan(context.Background(), Options{Folder: dir, Encoder: "aac"})
	if err != nil {
		t.Fatal(err)
	}
	if base := filepath.Base(tempOutputPath(plan.Output)); base[0] == '.' {
		t.Errorf("temp output %q starts with a dot; sync tools will hide it", base)
	}
	if err := plan.Execute(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if h, err := isHidden(plan.Output); err != nil || h {
		t.Errorf("output hidden=%v err=%v", h, err)
	}
}
