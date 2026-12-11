// Package app holds the sources command tree and the in-process entry point
// its tests call (chainkit style.md S11.3 and S12.1).
package app

import (
	"context"
	"io"

	"github.com/spf13/cobra"

	"github.com/astr4liteEx/chainkit/cli"

	"github.com/astr4liteEx/sources/internal/records"
	"github.com/astr4liteEx/sources/internal/version"
)

// NewTool describes the tool once. cli generates version, --version, help,
// --describe, completion and extension dispatch from this tree (style.md
// S2.31), so the command metadata cannot drift from the command surface.
func NewTool() *cli.Tool {
	return &cli.Tool{
		Name:    "sources",
		Summary: "Fetch inventory source facts and match them to assets",
		Long: "sources is the inventory-facing source/fact platform for the tools suite.\n\n" +
			"This 03.7 step adds the local source workflow: validate and describe a\n" +
			"declarative pack, import it as a disabled install, list and show\n" +
			"installed releases, and remove an install with no provenance. A pack\n" +
			"cannot set its own trust, carry a secret or execute code. Fetch, store,\n" +
			"matching and manual decisions stay separate. The default check uses no\n" +
			"network.",
		Version: version.Version,
		Commands: []*cobra.Command{
			validateCommand(),
			packCommand(),
			fetchCommand(),
			storeCommand(),
			factsCommand(),
			cacheCommand(),
			snapshotCommand(),
			exportCommand(),
			importCommand(),
			ingestCommand(),
			subjectCommand(),
			aliasCommand(),
			matchCommand(),
			queryCommand(),
		},
		Globals: func(cmd *cobra.Command) {
			// cli handles --describe before cobra; the flag makes it visible
			// in help as well.
			cmd.PersistentFlags().Bool("describe", false, "Print one JSON description and exit")
			cmd.PersistentFlags().String("data", "", "local data directory (default: SOURCES_DATA or $XDG_DATA_HOME/sources)")
		},

		// Add every kind this tool owns when a command first emits it. cli
		// already advertises command, version and problem (protocol P1.5,
		// "Version advertisements and compatibility").
		SchemaVersions: records.Kinds(),
	}
}

// Run is the whole program apart from reading os.Args and the streams, so a
// test can call it with in-memory streams (style.md S11.4).
func Run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	return cli.Run(ctx, NewTool(), args, stdin, stdout, stderr)
}
