// Command quire builds and edits M4B audiobooks.
package main

import (
	"os"

	"github.com/bryceallison/quire/internal/cli"
)

func main() {
	os.Exit(cli.Execute())
}
