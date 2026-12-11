// Package version is the one source of the sources release string. A checkout
// reports "dev"; a release build stamps the value at link time (VERSIONING.md).
package version

// Version is the release version. The check builds a checkout unchanged, so it
// reports "dev". A release build can set it with:
//
//	go build -ldflags "-X github.com/astr4liteEx/sources/internal/version.Version=1.2.3" ./cmd/sources
var Version = "dev"
