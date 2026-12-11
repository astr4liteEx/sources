package app

import (
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/astr4liteEx/chainkit/cli"
	chainrecord "github.com/astr4liteEx/chainkit/record"

	"github.com/astr4liteEx/sources/internal/validate"
)

// validateCommand checks source packs and records without fetching, storing
// or changing anything.
func validateCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "validate <file>...",
		Short: "Validate source packs and source-platform records",
		Long: "Validate one or more YAML source packs or JSON/JSONL record files.\n\n" +
			"A path of - reads standard input. File type is detected from the\n" +
			"extension and content. Problems are chainkit problem records on stdout\n" +
			"and lines on stderr; exit 1 means at least one error, 0 means no errors.",
		Example: "  sources validate testdata/packs/valid/acme-lifecycle.yaml\n  sources validate testdata/records/valid/all.jsonl",
		Annotations: map[string]string{
			cli.InputAnnotation: "records",
			cli.RolesAnnotation: chainrecord.RoleChecker,
			cli.EmitsAnnotation: chainrecord.KindProblem,
			cli.ReadsAnnotation: "sources-source-definition,sources-source-release,sources-source-entity,sources-subject,sources-subject-alias,sources-raw-observation,sources-observation,sources-fact,sources-match,sources-conflict,sources-snapshot",
		},
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			out := cli.NewOutput(cmd.OutOrStdout(), cmd.ErrOrStderr(), "sources")
			stdin := cmd.InOrStdin()
			for _, path := range args {
				var data []byte
				var err error
				if path == "-" {
					data, err = io.ReadAll(stdin)
				} else {
					data, err = os.ReadFile(path)
				}
				if err != nil {
					if err := out.Errorf(path, "input", 0, "%v", err); err != nil {
						return cli.Exit(cli.ExitUnavailable, err)
					}
					continue
				}
				result := validate.Check(path, data)
				for _, raw := range result.Forward {
					if err := out.WriteRaw(raw); err != nil {
						return cli.Exit(cli.ExitUnavailable, err)
					}
				}
				for _, p := range result.Problems {
					problem := chainrecord.Problem{
						Path: p.File, Line: p.Line, Rule: p.Rule,
						Level: chainrecord.Level(p.Level), Message: p.Message,
					}
					if err := out.Problem(problem); err != nil {
						return cli.Exit(cli.ExitUnavailable, err)
					}
				}
			}
			if out.Errors() > 0 {
				return cli.ErrProblems
			}
			return nil
		},
	}
}
