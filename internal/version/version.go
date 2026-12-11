// Package version holds the sources build version.
package version

// Version is the development version. Release builds may override it with
// -ldflags "-X github.com/astr4liteEx/sources/internal/version.Version=...".
var Version = "0.0.0-dev"

// String returns the build version.
func String() string {
	return Version
}
