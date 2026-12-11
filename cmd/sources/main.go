// Command sources is the inventory-facing source and fact platform. The 03.1
// scaffold has only the tool identity; later plan 03 steps add source packs,
// records, the fact store and network commands. See README.md.
package main

import (
	"context"
	"os"

	"github.com/astr4liteEx/sources/internal/app"
)

func main() {
	os.Exit(app.Run(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
