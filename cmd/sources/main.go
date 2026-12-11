// Command sources is the local inventory source and fact platform.
package main

import (
	"os"

	"github.com/astr4liteEx/sources/internal/app"
)

func main() {
	os.Exit(app.Run(os.Args[1:], os.Stdout, os.Stderr))
}
