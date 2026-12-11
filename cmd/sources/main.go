// Command sources is the inventory-facing source and fact platform. This
// checkout has the 03.2 pack/record schema and offline validation; fetching,
// storage, matching and assetcheck integration arrive in later plan 03 steps.
// See README.md.
package main

import (
	"context"
	"os"

	"github.com/astr4liteEx/sources/internal/app"
)

func main() {
	os.Exit(app.Run(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
