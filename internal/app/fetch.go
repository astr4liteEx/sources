package app

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/astr4liteEx/chainkit/cli"
	chainrecord "github.com/astr4liteEx/chainkit/record"

	"github.com/astr4liteEx/sources/internal/builtin"
	"github.com/astr4liteEx/sources/internal/fetch"
	"github.com/astr4liteEx/sources/internal/pack"
	"github.com/astr4liteEx/sources/internal/records"
	"github.com/astr4liteEx/sources/internal/schema"
)

// fetchCommand is the minimal source surface: one pack, one declared input,
// one fixture replay or one live request, and a self-contained record stream.
func fetchCommand() *cobra.Command {
	var (
		packPath  string
		builtinID string
		fixture   string
		live      bool
		enable    bool
		inputs    []string
		fetchedAt string
		userAgent string
	)
	cmd := &cobra.Command{
		Use:   "fetch (--pack <file>|--builtin <id>) (--fixture <name>|--live) [--input name=value]...",
		Short: "Fetch or replay one source pack and emit records",
		Long: "Fetch one declared source and emit JSON Lines records: the installed\n" +
			"source release, the raw observation, source entities and normalized\n" +
			"observations. A fixture replay uses local files only and a fixed clock,\n" +
			"so it is deterministic and part of the default check. A live request\n" +
			"uses the bounded egress client and the pack's timeout, byte limit,\n" +
			"rate limit and auth reference. Built-in packs get built-in trust\n" +
			"locally and are disabled by default; pass --enable to use one.",
		Example: "  sources fetch --builtin eol-network --fixture exact-and-similar --enable\n" +
			"  sources fetch --pack my-pack.yaml --input product=widget --live",
		Annotations: map[string]string{
			cli.InputAnnotation:  "yaml/sources-pack",
			cli.OutputAnnotation: "records",
			cli.RolesAnnotation:  chainrecord.RoleSource,
			cli.EmitsAnnotation: records.KindSourceRelease + "," + records.KindRawObservation + "," +
				records.KindSourceEntity + "," + records.KindObservation + "," + chainrecord.KindProblem,
		},
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			out := cli.NewOutput(cmd.OutOrStdout(), cmd.ErrOrStderr(), "sources")
			if (packPath == "") == (builtinID == "") {
				return cli.Usagef("choose exactly one of --pack or --builtin")
			}
			if (fixture == "") == !live {
				return cli.Usagef("choose exactly one of --fixture or --live")
			}
			if enable && builtinID == "" {
				return cli.Usagef("--enable applies only to a built-in source")
			}
			parsedInputs, err := parseInputs(inputs)
			if err != nil {
				return cli.Usagef("%v", err)
			}
			var (
				p        *pack.Pack
				packDir  string
				label    string
				trust    string
				origin   string
				readFile func(string) ([]byte, error)
			)
			if builtinID != "" {
				if !enable {
					if err := out.Errorf("builtin:"+builtinID, "fetch.disabled", 0,
						"built-in source %q is disabled by default; pass --enable", builtinID); err != nil {
						return cli.Exit(cli.ExitUnavailable, err)
					}
					return cli.ErrProblems
				}
				src, err := builtin.Load(builtinID)
				if err != nil {
					if err := out.Errorf("builtin:"+builtinID, "fetch.builtin", 0, "%v", err); err != nil {
						return cli.Exit(cli.ExitUnavailable, err)
					}
					return cli.ErrProblems
				}
				p, packDir, label = src.Pack, "", "builtin:"+builtinID
				trust, origin, readFile = "built-in", "built-in", builtin.ReadFile
			} else {
				loaded, problems := pack.ValidateFile(packPath)
				if err := reportPackProblems(out, packPath, problems); err != nil {
					return err
				}
				if out.Errors() > 0 {
					return cli.ErrProblems
				}
				p, packDir, label = loaded, filepath.Dir(packPath), packPath
				trust, origin = "local", "local-file"
			}
			var stamp time.Time
			if fetchedAt != "" {
				if !schema.ValidTime(fetchedAt) {
					return cli.Usagef("--fetched-at must be an RFC 3339 UTC timestamp ending in Z")
				}
				stamp, err = time.Parse(time.RFC3339, fetchedAt)
				if err != nil {
					return cli.Usagef("--fetched-at is not a timestamp: %v", err)
				}
			}
			result, problems := fetch.Run(cmd.Context(), fetch.Options{
				Pack: p, PackDir: packDir, PackLabel: label, Inputs: parsedInputs,
				Fixture: fixture, Live: live, Trust: trust, Origin: origin,
				Enabled: true, FetchedAt: stamp, UserAgent: userAgent, ReadFile: readFile,
			})
			for _, problem := range problems {
				level := chainrecord.Error
				if problem.Level == fetch.LevelWarning {
					level = chainrecord.Warning
				}
				if err := out.Problem(chainrecord.Problem{
					Path: label, Rule: problem.Rule, Level: level, Message: problem.Message,
				}); err != nil {
					return cli.Exit(cli.ExitUnavailable, err)
				}
			}
			if result == nil || out.Errors() > 0 {
				return cli.ErrProblems
			}
			for _, record := range result.Records {
				if err := out.Write(record); err != nil {
					return cli.Exit(cli.ExitUnavailable, err)
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&packPath, "pack", "", "declarative YAML pack file")
	cmd.Flags().StringVar(&builtinID, "builtin", "", "built-in source id")
	cmd.Flags().StringVar(&fixture, "fixture", "", "replay one declared fixture from local files")
	cmd.Flags().BoolVar(&live, "live", false, "make one bounded live request")
	cmd.Flags().BoolVar(&enable, "enable", false, "explicitly use a built-in source that is disabled by default")
	cmd.Flags().StringArrayVar(&inputs, "input", nil, "declared input as name=value (repeatable)")
	cmd.Flags().StringVar(&fetchedAt, "fetched-at", "", "override the fetch time with an RFC 3339 UTC timestamp")
	cmd.Flags().StringVar(&userAgent, "user-agent", "", "User-Agent with a project name and contact")
	return cmd
}

func parseInputs(values []string) (map[string]string, error) {
	inputs := map[string]string{}
	for _, pair := range values {
		name, value, ok := strings.Cut(pair, "=")
		if !ok || strings.TrimSpace(name) == "" {
			return nil, fmt.Errorf("--input %q must be name=value", pair)
		}
		if _, exists := inputs[name]; exists {
			return nil, fmt.Errorf("--input %q is repeated", name)
		}
		inputs[name] = value
	}
	if len(inputs) == 0 {
		return nil, nil
	}
	return inputs, nil
}
