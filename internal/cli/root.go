// Package cli defines quire's Cobra commands.
package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/bryceallison/quire/internal/ffmpeg"
)

// Version is set at build time with -ldflags "-X .../internal/cli.Version=...".
var Version = "dev"

func newRoot() *cobra.Command {
	root := &cobra.Command{
		Use:           "quire",
		Short:         "Make and edit M4B audiobooks",
		Long:          "quire turns folders of ripped audiobook tracks into chaptered M4B files.\nIt uses ffmpeg and ffprobe, which must be on your PATH.",
		Version:       Version,
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			return ffmpeg.Check()
		},
	}
	root.AddCommand(newMergeCmd(), newChaptersCmd(), newTagCmd(), newCoverCmd(), newSplitCmd())
	return root
}

// Execute runs the CLI and returns the process exit code.
func Execute() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := newRoot().ExecuteContext(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "quire:", err)
		if errors.Is(ctx.Err(), context.Canceled) {
			return 130
		}
		return 1
	}
	return 0
}
