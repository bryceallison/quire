package cli

import (
	"errors"

	"github.com/spf13/cobra"
)

var errNotImplemented = errors.New("not implemented yet")

func stub(use, short string, nargs int) *cobra.Command {
	return &cobra.Command{
		Use:   use,
		Short: short + " (not implemented yet)",
		Args:  cobra.ExactArgs(nargs),
		RunE: func(cmd *cobra.Command, args []string) error {
			return errNotImplemented
		},
	}
}

func newChaptersCmd() *cobra.Command {
	return stub("chapters <file.m4b>", "List chapters; later edit, rename and merge them", 1)
}

func newTagCmd() *cobra.Command {
	return stub("tag <file.m4b>", "View and edit metadata", 1)
}

func newCoverCmd() *cobra.Command {
	return stub("cover <file.m4b> <image>", "Replace cover art", 2)
}

func newSplitCmd() *cobra.Command {
	return stub("split <file.m4b>", "Split into one file per chapter", 1)
}
