// Package app implements the sources command line.
package app

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/astr4liteEx/sources/internal/version"
)

const (
	summary = "Local inventory source and fact platform"
	usage   = "sources <command> [flags]"
)

type description struct {
	Summary string `json:"summary"`
	Usage   string `json:"usage"`
	Version string `json:"version"`
}

type versionRecord struct {
	Kind           string         `json:"kind"`
	SchemaVersion  int            `json:"schema_version"`
	Version        string         `json:"version"`
	SchemaVersions map[string]int `json:"schema_versions"`
}

// Run executes sources with the arguments after the program name and returns
// its exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return usageError(stderr, "a command is required")
	}
	switch args[0] {
	case "--describe":
		if len(args) != 1 {
			return usageError(stderr, "--describe takes no arguments")
		}
		if err := writeJSON(stdout, description{summary, usage, version.String()}); err != nil {
			return failed(stderr, err)
		}
		return 0
	case "help", "--help", "-h":
		if len(args) != 1 {
			return usageError(stderr, "help takes no arguments")
		}
		if _, err := io.WriteString(stdout, helpText); err != nil {
			return failed(stderr, err)
		}
		return 0
	case "version", "--version", "-V":
		if len(args) != 1 {
			return usageError(stderr, "version takes no arguments")
		}
		record := versionRecord{
			Kind:           "version",
			SchemaVersion:  1,
			Version:        version.String(),
			SchemaVersions: map[string]int{},
		}
		if err := writeJSON(stdout, record); err != nil {
			return failed(stderr, err)
		}
		return 0
	default:
		return usageError(stderr, fmt.Sprintf("unknown command %q", args[0]))
	}
}

func writeJSON(w io.Writer, value any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return enc.Encode(value)
}

func usageError(stderr io.Writer, message string) int {
	fmt.Fprintf(stderr, "sources: %s\n", message)
	fmt.Fprintln(stderr, "Run 'sources help' for usage.")
	return 2
}

func failed(stderr io.Writer, err error) int {
	fmt.Fprintf(stderr, "sources: %v\n", err)
	return 3
}

const helpText = `sources is the local inventory source and fact platform.

Usage:
  sources <command> [flags]

Commands:
  help          Show this help
  version       Print one version record

Flags:
  --describe    Print one JSON description of the tool
  -h, --help    Show this help
  -V, --version Print one version record

This 03.1 scaffold has no source, fact, cache or match commands yet.
Records are JSON Lines; see README.md.
`
