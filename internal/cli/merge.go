package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/bryceallison/quire/internal/chapters"
	"github.com/bryceallison/quire/internal/ffmpeg"
	"github.com/bryceallison/quire/internal/merge"
)

func newMergeCmd() *cobra.Command {
	var o merge.Options
	var dryRun, quiet bool
	cmd := &cobra.Command{
		Use:   "merge <folder>",
		Short: "Merge a folder of tracks into one chaptered M4B",
		Long: `Merge every audio file in <folder> into a single AAC .m4b with one chapter per
track. Tracks are ordered by disc and track number tags, or by file name when
those are missing. Chapter names come from the track titles.

Tags written: title and album (from the album tag), artist and album artist
(--author, else the artist tag), composer (--narrator), date (--year), genre
"Audiobook", and the iTunes media type that marks the file as an audiobook.`,
		Example: `  quire merge "~/Rips/The Hobbit"
  quire merge ./book --narrator "Andy Serkis" --cover art.jpg
  quire merge ./book --bitrate 96k --stereo --output ~/Audiobooks/book.m4b
  quire merge ./book --dry-run`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			o.Folder = args[0]
			if dryRun {
				o.Force = true // don't fail a preview just because the output exists
			}
			ctx := cmd.Context()
			out := cmd.OutOrStdout()
			plan, err := merge.MakePlan(ctx, o)
			if err != nil {
				return err
			}
			printPlan(out, plan)
			if dryRun {
				fmt.Fprintln(out, "\n<tmp>/chapters.ffmeta:")
				var meta strings.Builder
				if err := chapters.WriteFFMetadata(&meta, nil, plan.Chapters); err != nil {
					return err
				}
				for _, line := range strings.Split(strings.TrimRight(meta.String(), "\n"), "\n") {
					fmt.Fprintln(out, "  "+line)
				}
				fmt.Fprintln(out, "\nffmpeg command:")
				fmt.Fprintln(out, "  "+ffmpeg.ShellQuote(append([]string{"ffmpeg"}, plan.Args(plan.PlaceholderFiles(), true)...)))
				fmt.Fprintln(out, "\n(dry run: nothing was written)")
				return nil
			}

			fmt.Fprintf(out, "\nEncoding with %s at %s %s…\n", plan.Encoder, plan.Bitrate, channelName(plan.Channels))
			start := time.Now()
			var pr *progressPrinter
			if !quiet {
				pr = newProgressPrinter(os.Stderr, plan.Total)
			}
			var onProgress func(ffmpeg.Progress)
			if pr != nil {
				onProgress = pr.update
			}
			err = plan.Execute(ctx, onProgress)
			if pr != nil {
				pr.finish()
			}
			if err != nil {
				return err
			}
			elapsed := time.Since(start)

			rep, err := plan.Verify(ctx)
			if err != nil {
				return fmt.Errorf("verify: %w", err)
			}
			printReport(out, plan, rep, elapsed)
			if !rep.OK() {
				return merge.ErrVerify
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVarP(&o.Output, "output", "o", "", "output file (default: <Album>.m4b next to the folder)")
	f.StringVar(&o.Cover, "cover", "", "cover image (default: cover/folder/front .jpg/.png in the folder)")
	f.BoolVar(&o.NoCover, "no-cover", false, "don't embed cover art")
	f.StringVar(&o.Title, "title", "", "book title (default: album tag)")
	f.StringVar(&o.Author, "author", "", "author (default: artist tag)")
	f.StringVar(&o.Narrator, "narrator", "", "narrator, stored in the composer tag")
	f.StringVar(&o.Year, "year", "", "release year (default: from the date tag)")
	f.StringVar(&o.Bitrate, "bitrate", "64k", "AAC bitrate, e.g. 64k or 96k")
	f.BoolVar(&o.Stereo, "stereo", false, "encode in stereo (default is mono)")
	f.StringVar(&o.Encoder, "encoder", "", "AAC encoder (default: aac_at on macOS, aac elsewhere)")
	f.BoolVarP(&o.Force, "force", "f", false, "overwrite the output file if it exists")
	f.BoolVarP(&dryRun, "dry-run", "n", false, "print the chapters and ffmpeg command without encoding")
	f.BoolVarP(&quiet, "quiet", "q", false, "don't show progress")
	cmd.MarkFlagsMutuallyExclusive("cover", "no-cover")
	return cmd
}

func channelName(n int) string {
	if n == 1 {
		return "mono"
	}
	return "stereo"
}

func printPlan(w io.Writer, p *merge.Plan) {
	fmt.Fprintf(w, "Title:    %s\n", p.Title)
	fmt.Fprintf(w, "Author:   %s\n", orNone(p.Author))
	if p.Narrator != "" {
		fmt.Fprintf(w, "Narrator: %s\n", p.Narrator)
	}
	fmt.Fprintf(w, "Year:     %s\n", orNone(p.Year))
	if p.Cover != "" {
		fmt.Fprintf(w, "Cover:    %s\n", p.Cover)
	} else {
		fmt.Fprintf(w, "Cover:    (none)\n")
	}
	fmt.Fprintf(w, "Output:   %s\n", p.Output)
	fmt.Fprintf(w, "\n%d chapters, %s total (ordered by %s):\n", len(p.Chapters), chapters.FormatTimestamp(p.Total), p.SortMethod)
	width := len(fmt.Sprint(len(p.Chapters)))
	for i, c := range p.Chapters {
		t := p.Tracks[i]
		fmt.Fprintf(w, "  %*d  %s  %-40s  %s\n", width, i+1, chapters.FormatTimestamp(c.Start), c.Title,
			dim(filepath.Base(t.Path)))
	}
}

func printReport(w io.Writer, p *merge.Plan, r merge.Report, elapsed time.Duration) {
	status := "OK"
	if !r.OK() {
		status = "PROBLEMS FOUND"
	}
	fmt.Fprintf(w, "\nWrote %s\n", p.Output)
	fmt.Fprintf(w, "  size      %s\n", humanBytes(r.Size))
	fmt.Fprintf(w, "  audio     %s, %s, %s\n", r.Codec, channelName(r.Channels), p.Bitrate)
	fmt.Fprintf(w, "  duration  %s (inputs %s)\n", chapters.FormatTimestamp(r.Duration), chapters.FormatTimestamp(p.Total))
	fmt.Fprintf(w, "  chapters  %d of %d\n", r.Chapters, len(p.Chapters))
	fmt.Fprintf(w, "  cover     %s\n", yesNo(r.HasCover))
	fmt.Fprintf(w, "  took      %s\n", elapsed.Round(time.Second))
	fmt.Fprintf(w, "  verify    %s\n", status)
	for _, prob := range r.Problems {
		fmt.Fprintf(w, "    - %s\n", prob)
	}
}

func orNone(s string) string {
	if s == "" {
		return "(none)"
	}
	return s
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func dim(s string) string {
	if !isTerminal(os.Stdout) {
		return s
	}
	return "\x1b[2m" + s + "\x1b[0m"
}

func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

func isTerminal(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

// progressPrinter draws a one-line progress bar on a terminal, or prints a
// line every 10% when output is redirected.
type progressPrinter struct {
	w        io.Writer
	total    time.Duration
	tty      bool
	start    time.Time
	lastPct  int
	lastDraw time.Time
	drew     bool
}

func newProgressPrinter(f *os.File, total time.Duration) *progressPrinter {
	return &progressPrinter{w: f, total: total, tty: isTerminal(f), start: time.Now(), lastPct: -1}
}

func (p *progressPrinter) update(pr ffmpeg.Progress) {
	frac := 0.0
	if p.total > 0 {
		frac = float64(pr.OutTime) / float64(p.total)
	}
	if pr.Done {
		frac = 1
	}
	frac = min(max(frac, 0), 1)
	pct := int(frac * 100)
	if !p.tty {
		if pct/10 > p.lastPct/10 || (pr.Done && p.lastPct != 100) {
			fmt.Fprintf(p.w, "  %3d%%\n", pct)
			p.lastPct = pct
		}
		return
	}
	if !pr.Done && time.Since(p.lastDraw) < 100*time.Millisecond {
		return
	}
	p.lastDraw = time.Now()
	const barWidth = 30
	filled := int(frac * barWidth)
	bar := strings.Repeat("█", filled) + strings.Repeat("░", barWidth-filled)
	eta := "--:--"
	if el := time.Since(p.start); frac > 0.01 && !pr.Done {
		remain := time.Duration(float64(el) * (1 - frac) / frac)
		eta = clock(remain)
	}
	speed := pr.Speed
	if speed == "" || speed == "N/A" {
		speed = "-"
	}
	fmt.Fprintf(p.w, "\r\x1b[K  %s %3d%%  %s / %s  %s  ETA %s", bar, pct,
		clock(pr.OutTime), clock(p.total), speed, eta)
	p.drew = true
}

func (p *progressPrinter) finish() {
	if p.tty && p.drew {
		fmt.Fprintln(p.w)
	}
}

func clock(d time.Duration) string {
	d = d.Round(time.Second)
	return fmt.Sprintf("%d:%02d:%02d", int(d.Hours()), int(d.Minutes())%60, int(d.Seconds())%60)
}
