package app

import (
	"github.com/spf13/cobra"

	"github.com/astr4liteEx/chainkit/cli"
	chainrecord "github.com/astr4liteEx/chainkit/record"

	"github.com/astr4liteEx/sources/internal/pack"
	"github.com/astr4liteEx/sources/internal/records"
)

// packCommand groups the source-pack authoring commands. Both validate and
// describe run the structural validator and replay the pack fixtures offline.
func packCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "pack",
		Short: "Validate and describe source packs",
		Long: "Validate or describe a declarative YAML source pack. The validator\n" +
			"checks the schema, vocabulary, egress declaration, secrets and fixture\n" +
			"replay. It never fetches a source or changes a store.",
	}
	cmd.AddCommand(packValidateCommand(), packDescribeCommand())
	return cmd
}

func packValidateCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "validate <file>...",
		Short: "Validate source packs and replay their fixtures",
		Long: "Validate one or more YAML source packs. Validation covers the declared\n" +
			"metadata, inputs, outputs, request, extraction, policy and fixtures; each\n" +
			"fixture request, response and expected observation file is replayed from\n" +
			"local files only. A path of - reads standard input without fixture replay.",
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
				if path == "-" {
					out.Warnf("-", "pack.fixture", 0, "standard input has no pack directory; fixture replay is skipped")
					continue
				}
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
