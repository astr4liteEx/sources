package app

import (
	"database/sql"
	"errors"
	"time"

	"github.com/spf13/cobra"

	"github.com/astr4liteEx/chainkit/cli"
	chainrecord "github.com/astr4liteEx/chainkit/record"

	"github.com/astr4liteEx/sources/internal/pack"
	"github.com/astr4liteEx/sources/internal/records"
	"github.com/astr4liteEx/sources/internal/schema"
	"github.com/astr4liteEx/sources/internal/source"
)

// packCommand groups the source-pack authoring commands. Both validate and
// describe run the structural validator and replay the pack fixtures offline.
func packCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "pack",
		Short: "Validate, describe, import and remove source packs",
		Long: "Validate or describe a declarative YAML source pack, record a disabled\n" +
			"local install, list or show installed releases, and remove an install\n" +
			"with no provenance. The validator checks the schema, vocabulary, egress\n" +
			"declaration, secrets and fixture replay. Import, list and show never\n" +
			"fetch a source.",
	}
	cmd.AddCommand(packValidateCommand(), packDescribeCommand(), packImportCommand(),
		packListCommand(), packShowCommand(), packRemoveCommand())
	return cmd
}

func packValidateCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "validate <file>...",
		Short: "Validate source packs and replay their fixtures",
		Long: "Validate one or more YAML source packs. Validation covers the declared\n" +
			"metadata, inputs, outputs, request, extraction, policy and fixtures; each\n" +
			"fixture request, response and expected observation file is replayed from\n" +
			"local files only.",
		Example: "  sources pack validate testdata/packs/valid/acme-lifecycle.yaml",
		Annotations: map[string]string{
			cli.InputAnnotation: "yaml/sources-pack",
			cli.RolesAnnotation: chainrecord.RoleChecker,
			cli.EmitsAnnotation: chainrecord.KindProblem,
		},
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			out := cli.NewOutput(cmd.OutOrStdout(), cmd.ErrOrStderr(), "sources")
			for _, path := range args {
				_, problems := pack.ValidateFile(path)
				if err := reportPackProblems(out, path, problems); err != nil {
					return err
				}
			}
			if out.Errors() > 0 {
				return cli.ErrProblems
			}
			return nil
		},
	}
}

func packDescribeCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "describe <file>",
		Short: "Validate a source pack and describe its installed definition",
		Long: "Validate one YAML source pack, replay its fixtures and emit one\n" +
			"source-definition record with the declared inputs, outputs, policy and\n" +
			"content/policy hashes. It never fetches or installs the pack.",
		Example: "  sources pack describe testdata/packs/valid/acme-lifecycle.yaml",
		Annotations: map[string]string{
			cli.InputAnnotation:  "yaml/sources-pack",
			cli.OutputAnnotation: "records",
			cli.RolesAnnotation:  chainrecord.RoleSource,
			cli.EmitsAnnotation:  records.KindSourceDefinition + "," + chainrecord.KindProblem,
		},
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			out := cli.NewOutput(cmd.OutOrStdout(), cmd.ErrOrStderr(), "sources")
			p, problems := pack.ValidateFile(args[0])
			if err := reportPackProblems(out, args[0], problems); err != nil {
				return err
			}
			if out.Errors() > 0 {
				return cli.ErrProblems
			}
			definition, problems := definitionRecord(p)
			if err := reportPackProblems(out, args[0], problems); err != nil {
				return err
			}
			if out.Errors() > 0 {
				return cli.ErrProblems
			}
			if err := out.Write(definition); err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			return nil
		},
	}
}

func reportPackProblems(out *cli.Output, path string, problems []pack.Problem) error {
	for _, p := range problems {
		level := chainrecord.Error
		if p.Level == pack.LevelWarning {
			level = chainrecord.Warning
		}
		problem := chainrecord.Problem{
			Path: path, Rule: p.Rule, Level: level, Message: p.Message,
		}
		if err := out.Problem(problem); err != nil {
			return cli.Exit(cli.ExitUnavailable, err)
		}
	}
	return nil
}

func definitionRecord(p *pack.Pack) (*records.SourceDefinition, []pack.Problem) {
	var problems []pack.Problem
	definition := &records.SourceDefinition{
		Kind:          records.KindSourceDefinition,
		SchemaVersion: 1,
		ID:            p.ID,
		SourceID:      p.ID,
		Name:          p.Name,
		Description:   p.Description,
		Version:       p.Version,
		Mode:          p.Request.Mode,
		Tags:          p.Tags,
		License:       p.License,
		TermsURL:      p.TermsURL,
		Homepage:      p.Homepage,
		Maintainer:    p.Maintainer,
		ContentHash:   p.ContentHash,
		PolicyHash:    p.PolicyHash,
	}
	for _, in := range p.Inputs {
		definition.Inputs = append(definition.Inputs, records.DefinitionInput{
			Name: in.Name, Type: in.Type, Required: in.Required,
			MaxLength: in.MaxLength, Pattern: in.Pattern, Description: in.Description,
		})
	}
	for _, out := range p.Outputs {
		definition.Outputs = append(definition.Outputs, records.DefinitionOutput{
			Predicate: out.Predicate, EntityKind: out.EntityKind,
			Granularity: out.Granularity, Unit: out.Unit, Description: out.Description,
		})
	}
	for _, f := range p.Fixtures {
		definition.Fixtures = append(definition.Fixtures, records.DefinitionFixture{
			Name: f.Name, Request: f.Request, Response: f.Response, Observations: f.Observations,
		})
	}
	for _, issue := range records.Validate(definition) {
		problems = append(problems, pack.Problem{
			Field: issue.Field, Rule: issue.Rule, Level: issue.Level, Message: issue.Message,
		})
	}
	return definition, problems
}

// packImportCommand registers a validated pack file locally. Trust is a local
// decision, so a pack never carries it; an import starts disabled and unknown
// unless the user names a different local tier.
func packImportCommand() *cobra.Command {
	var trust string
	cmd := &cobra.Command{
		Use:   "import <file> [--trust <tier>]",
		Short: "Validate a pack and record a disabled local install",
		Long: "Validate one declarative YAML pack, replay its fixtures and commit a\n" +
			"source-definition and a disabled source-release to the local store. The\n" +
			"import makes no network request and grants no egress or execution. Trust\n" +
			"defaults to unknown; built-in trust belongs only to the shipped packs.",
		Example: "  sources pack import my-pack.yaml --trust local",
		Annotations: map[string]string{
			cli.InputAnnotation:  "yaml/sources-pack",
			cli.OutputAnnotation: "records",
			cli.RolesAnnotation:  chainrecord.RoleSource,
			cli.EmitsAnnotation:  records.KindSourceDefinition + "," + records.KindSourceRelease + "," + chainrecord.KindProblem,
		},
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if trust == "" {
				trust = "unknown"
			}
			if !schema.Contains(schema.TrustTiers, trust) || trust == "built-in" {
				return cli.Usagef("--trust must be one of local, community, unknown or verified")
			}
			out := cli.NewOutput(cmd.OutOrStdout(), cmd.ErrOrStderr(), "sources")
			p, problems := pack.ValidateFile(args[0])
			if err := reportPackProblems(out, args[0], problems); err != nil {
				return err
			}
			if out.Errors() > 0 {
				return cli.ErrProblems
			}
			definition, problems := definitionRecord(p)
			if err := reportPackProblems(out, args[0], problems); err != nil {
				return err
			}
			if out.Errors() > 0 {
				return cli.ErrProblems
			}
			release := source.Release(p, "import", trust, false, time.Now().UTC(), "")
			if err := reportRecordProblems(out, args[0], release); err != nil {
				return err
			}
			if out.Errors() > 0 {
				return cli.ErrProblems
			}
			s, err := openStore(cmd, true)
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			defer s.Close()
			if err := s.PutRecords(cmd.Context(), []any{definition, release}); err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			if err := out.Write(definition); err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			if err := out.Write(release); err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&trust, "trust", "unknown", "local trust tier: local, community, unknown or verified")
	return cmd
}

func packListCommand() *cobra.Command {
	var sourceID string
	cmd := &cobra.Command{
		Use:   "list [--source <id>]",
		Short: "List installed source releases",
		Long: "List installed source-release records from the local store in install\n" +
			"order. A source release names its pack version, content hash, origin,\n" +
			"trust and enablement. The command never fetches or changes anything.",
		Annotations: map[string]string{
			cli.OutputAnnotation: "records",
			cli.RolesAnnotation:  chainrecord.RoleSource,
			cli.EmitsAnnotation:  records.KindSourceRelease,
		},
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openStore(cmd, false)
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			defer s.Close()
			releases, err := s.SourceReleases(cmd.Context())
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			out := cli.NewOutput(cmd.OutOrStdout(), cmd.ErrOrStderr(), "sources")
			for i := range releases {
				if sourceID != "" && releases[i].SourceID != sourceID {
					continue
				}
				if err := out.Write(&releases[i]); err != nil {
					return cli.Exit(cli.ExitUnavailable, err)
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&sourceID, "source", "", "only releases for one source id")
	return cmd
}

func packShowCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "show <source-id>",
		Short: "Describe an installed source and its releases",
		Long: "Print the stored source-definition record and every installed release\n" +
			"for one source id. It reads the local store only and never fetches.",
		Annotations: map[string]string{
			cli.OutputAnnotation: "records",
			cli.RolesAnnotation:  chainrecord.RoleSource,
			cli.EmitsAnnotation:  records.KindSourceDefinition + "," + records.KindSourceRelease + "," + chainrecord.KindProblem,
		},
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openStore(cmd, false)
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			defer s.Close()
			out := cli.NewOutput(cmd.OutOrStdout(), cmd.ErrOrStderr(), "sources")
			definition, err := s.SourceDefinition(cmd.Context(), args[0])
			if errors.Is(err, sql.ErrNoRows) {
				if err := out.Errorf("source:"+args[0], "pack.notInstalled", 0, "source %q is not installed", args[0]); err != nil {
					return cli.Exit(cli.ExitUnavailable, err)
				}
				return cli.ErrProblems
			}
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			releases, err := s.SourceReleases(cmd.Context())
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			if err := out.Write(definition); err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			for i := range releases {
				if releases[i].SourceID != args[0] {
					continue
				}
				if err := out.Write(&releases[i]); err != nil {
					return cli.Exit(cli.ExitUnavailable, err)
				}
			}
			return nil
		},
	}
	return cmd
}

func packRemoveCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "remove <source-id>",
		Short: "Remove an installed source with no stored provenance",
		Long: "Remove the definitions and releases of one imported source from the\n" +
			"local store. Removal is refused when facts, raw observations, entities,\n" +
			"snapshots or runs name the release, because they keep provenance; delete\n" +
			"the pack file to stop using the source and keep that history. Built-in\n" +
			"releases are never removed here.",
		Annotations: map[string]string{
			cli.RolesAnnotation: chainrecord.RoleSink,
			cli.EmitsAnnotation: chainrecord.KindProblem,
		},
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openStore(cmd, true)
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			defer s.Close()
			if err := s.RemoveSource(cmd.Context(), args[0]); err != nil {
				out := cli.NewOutput(cmd.OutOrStdout(), cmd.ErrOrStderr(), "sources")
				if problemErr := out.Errorf("source:"+args[0], "pack.remove", 0, "%v", err); problemErr != nil {
					return cli.Exit(cli.ExitUnavailable, problemErr)
				}
				return cli.ErrProblems
			}
			return nil
		},
	}
	return cmd
}

// reportRecordProblems renders record validation as pack-style problems.
func reportRecordProblems(out *cli.Output, path string, value any) error {
	for _, issue := range records.Validate(value) {
		problem := recordsProblem(issue)
		if err := reportPackProblems(out, path, []pack.Problem{problem}); err != nil {
			return err
		}
	}
	return nil
}

func recordsProblem(issue records.Problem) pack.Problem {
	level := pack.LevelError
	if issue.Level == records.LevelWarning {
		level = pack.LevelWarning
	}
	return pack.Problem{Field: issue.Field, Rule: issue.Rule, Level: level, Message: issue.Message}
}
