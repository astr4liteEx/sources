package app

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/astr4liteEx/chainkit/cli"
	chainrecord "github.com/astr4liteEx/chainkit/record"

	"github.com/astr4liteEx/sources/internal/match"
	"github.com/astr4liteEx/sources/internal/records"
	"github.com/astr4liteEx/sources/internal/source"
	"github.com/astr4liteEx/sources/internal/store"
)

func subjectCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "subject",
		Short: "Store and inspect inventory identity snapshots",
		Long: "A subject is an opaque inventory identity supplied by assetlist. The\n" +
			"source platform stores its facets, never an asset hostname or path. A\n" +
			"changed revision is a new snapshot; put re-evaluates the subject and\n" +
			"stores proposed matches without confirming them.",
	}
	cmd.AddCommand(subjectPutCommand(), subjectListCommand(), subjectShowCommand(), subjectHistoryCommand())
	return cmd
}

func subjectPutCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "put <file.jsonl>",
		Short: "Store one or more subject records and re-evaluate them",
		Long: "Read sources-subject records, validate them, store each current\n" +
			"revision (keeping the previous revision in local history) and evaluate\n" +
			"them against stored source entities. Proposals are never confirmed.",
		Annotations: map[string]string{
			cli.InputAnnotation:  "jsonl/sources-subject",
			cli.OutputAnnotation: "records",
			cli.RolesAnnotation:  chainrecord.RoleSource,
			cli.EmitsAnnotation:  records.KindSubject + "," + records.KindMatch + "," + chainrecord.KindProblem,
		},
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			values, err := readRecordStream(args[0])
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			s, err := openStore(cmd, true)
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			defer s.Close()
			out := cli.NewOutput(cmd.OutOrStdout(), cmd.ErrOrStderr(), "sources")
			subjects := make([]*records.Subject, 0, len(values))
			for _, value := range values {
				subject, ok := value.(*records.Subject)
				if !ok {
					return cli.Usagef("subject put accepts only sources-subject records")
				}
				if err := s.PutSubject(cmd.Context(), subject); err != nil {
					return cli.Exit(cli.ExitUnavailable, err)
				}
				subjects = append(subjects, subject)
			}
			for _, subject := range subjects {
				if err := out.Write(subjectOutput(subject)); err != nil {
					return cli.Exit(cli.ExitUnavailable, err)
				}
			}
			for _, subject := range subjects {
				generated, err := match.Apply(cmd.Context(), s, match.ApplyOptions{SubjectID: subject.ID, Now: time.Now().UTC()})
				if err != nil {
					return cli.Exit(cli.ExitUnavailable, err)
				}
				for _, generatedMatch := range generated {
					if err := out.Write(generatedMatch); err != nil {
						return cli.Exit(cli.ExitUnavailable, err)
					}
				}
			}
			return nil
		},
	}
}

func subjectListCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List current inventory identity snapshots",
		Annotations: map[string]string{
			cli.OutputAnnotation: "records",
			cli.RolesAnnotation:  chainrecord.RoleSource,
			cli.EmitsAnnotation:  records.KindSubject + "," + chainrecord.KindProblem,
		},
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openStore(cmd, false)
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			defer s.Close()
			subjects, err := s.Subjects(cmd.Context())
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			out := cli.NewOutput(cmd.OutOrStdout(), cmd.ErrOrStderr(), "sources")
			for i := range subjects {
				if err := out.Write(subjectOutput(&subjects[i])); err != nil {
					return cli.Exit(cli.ExitUnavailable, err)
				}
			}
			return nil
		},
	}
}

func subjectShowCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "show <id>",
		Short: "Print one current subject and its canonical key",
		Annotations: map[string]string{
			cli.OutputAnnotation: "records",
			cli.RolesAnnotation:  chainrecord.RoleSource,
			cli.EmitsAnnotation:  records.KindSubject + "," + chainrecord.KindProblem,
		},
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openStore(cmd, false)
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			defer s.Close()
			subject, err := s.Subject(cmd.Context(), args[0])
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			out := cli.NewOutput(cmd.OutOrStdout(), cmd.ErrOrStderr(), "sources")
			if err := out.Write(subjectOutput(subject)); err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			return nil
		},
	}
}

func subjectHistoryCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "history <id>",
		Short: "Print replaced subject revisions",
		Annotations: map[string]string{
			cli.OutputAnnotation: "records",
			cli.RolesAnnotation:  chainrecord.RoleSource,
			cli.EmitsAnnotation:  records.KindSubject + "," + chainrecord.KindProblem,
		},
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openStore(cmd, false)
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			defer s.Close()
			history, err := s.SubjectHistory(cmd.Context(), args[0])
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			out := cli.NewOutput(cmd.OutOrStdout(), cmd.ErrOrStderr(), "sources")
			for i := range history {
				if err := out.Write(&history[i]); err != nil {
					return cli.Exit(cli.ExitUnavailable, err)
				}
			}
			return nil
		},
	}
}

func subjectOutput(subject *records.Subject) *records.Subject {
	copy := *subject
	copy.Extra = ensureExtra(copy.Extra)
	marker(copy.Extra, "x-canonical_key", quoted(match.CanonicalKey(*subject)))
	return &copy
}

func ensureExtra(extra map[string]jsontext.Value) map[string]jsontext.Value {
	if extra == nil {
		return map[string]jsontext.Value{}
	}
	return extra
}

func aliasCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "alias",
		Short: "Add, withdraw and list subject aliases",
		Long: "Aliases are append-only. Withdrawing an alias writes a new record with\n" +
			"status withdrawn; the earlier record remains in history. Adding or\n" +
			"withdrawing an alias re-evaluates the subject and stores proposals.",
	}
	cmd.AddCommand(aliasAddCommand(), aliasWithdrawCommand(), aliasListCommand())
	return cmd
}

func aliasAddCommand() *cobra.Command {
	var alias, kind, actor, provenance, confidence string
	cmd := &cobra.Command{
		Use:   "add <subject-id> --alias <text> [--kind <kind>] --actor <name>",
		Short: "Add a subject alias and re-evaluate the subject",
		Annotations: map[string]string{
			cli.OutputAnnotation: "records",
			cli.RolesAnnotation:  chainrecord.RoleSource,
			cli.EmitsAnnotation:  records.KindSubjectAlias + "," + records.KindMatch + "," + chainrecord.KindProblem,
		},
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(alias) == "" {
				return cli.Usagef("--alias is required")
			}
			if strings.TrimSpace(actor) == "" {
				return cli.Usagef("--actor is required")
			}
			now := time.Now().UTC()
			record := &records.SubjectAlias{
				Kind: records.KindSubjectAlias, SchemaVersion: 1,
				ID:        source.ID("sal-", args[0], alias, kind, actor, now.Format(time.RFC3339Nano)),
				SubjectID: args[0], Alias: alias, AliasKind: kind,
				Provenance: provenance, Confidence: confidence,
				CreatedAt: now.Format(time.RFC3339), Actor: actor, Status: "active",
			}
			s, err := openStore(cmd, true)
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			defer s.Close()
			if err := s.PutRecords(cmd.Context(), []any{record}); err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			return writeAliasAndMatches(cmd, s, record)
		},
	}
	cmd.Flags().StringVar(&alias, "alias", "", "alias text")
	cmd.Flags().StringVar(&kind, "kind", "manual", "scanner, old_name, vendor, cpe, purl or manual")
	cmd.Flags().StringVar(&actor, "actor", "", "person or tool that added the alias")
	cmd.Flags().StringVar(&provenance, "provenance", "manual", "where the alias came from")
	cmd.Flags().StringVar(&confidence, "confidence", "high", "high, medium, low or none")
	return cmd
}

func aliasWithdrawCommand() *cobra.Command {
	var actor string
	cmd := &cobra.Command{
		Use:   "withdraw <alias-id> --actor <name>",
		Short: "Withdraw an alias and re-evaluate the subject",
		Annotations: map[string]string{
			cli.OutputAnnotation: "records",
			cli.RolesAnnotation:  chainrecord.RoleSource,
			cli.EmitsAnnotation:  records.KindSubjectAlias + "," + records.KindMatch + "," + chainrecord.KindProblem,
		},
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(actor) == "" {
				return cli.Usagef("--actor is required")
			}
			s, err := openStore(cmd, true)
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			defer s.Close()
			previous, err := s.Alias(cmd.Context(), args[0])
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			now := time.Now().UTC()
			record := *previous
			record.ID = source.ID("sal-", previous.ID, "withdrawn", actor, now.Format(time.RFC3339Nano))
			record.Status = "withdrawn"
			record.WithdrawnAt = now.Format(time.RFC3339)
			record.Actor = actor
			if err := s.PutRecords(cmd.Context(), []any{&record}); err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			return writeAliasAndMatches(cmd, s, &record)
		},
	}
	cmd.Flags().StringVar(&actor, "actor", "", "person or tool that withdrew the alias")
	return cmd
}

func aliasListCommand() *cobra.Command {
	var subject string
	var all bool
	cmd := &cobra.Command{
		Use:   "list [--subject <id>] [--all]",
		Short: "List active aliases or the append-only history",
		Annotations: map[string]string{
			cli.OutputAnnotation: "records",
			cli.RolesAnnotation:  chainrecord.RoleSource,
			cli.EmitsAnnotation:  records.KindSubjectAlias + "," + chainrecord.KindProblem,
		},
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openStore(cmd, false)
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			defer s.Close()
			var aliases []records.SubjectAlias
			if all {
				aliases, err = s.Aliases(cmd.Context(), subject, true)
			} else {
				aliases, err = s.ActiveAliases(cmd.Context(), subject)
			}
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			out := cli.NewOutput(cmd.OutOrStdout(), cmd.ErrOrStderr(), "sources")
			for i := range aliases {
				if err := out.Write(&aliases[i]); err != nil {
					return cli.Exit(cli.ExitUnavailable, err)
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&subject, "subject", "", "subject id")
	cmd.Flags().BoolVar(&all, "all", false, "include withdrawn records")
	return cmd
}

func writeAliasAndMatches(cmd *cobra.Command, s *store.Store, alias *records.SubjectAlias) error {
	out := cli.NewOutput(cmd.OutOrStdout(), cmd.ErrOrStderr(), "sources")
	if err := out.Write(alias); err != nil {
		return cli.Exit(cli.ExitUnavailable, err)
	}
	generated, err := match.Apply(cmd.Context(), s, match.ApplyOptions{SubjectID: alias.SubjectID, Now: time.Now().UTC()})
	if err != nil {
		return cli.Exit(cli.ExitUnavailable, err)
	}
	for _, generatedMatch := range generated {
		if err := out.Write(generatedMatch); err != nil {
			return cli.Exit(cli.ExitUnavailable, err)
		}
	}
	return nil
}

func matchCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "match",
		Short: "Evaluate, review and override subject matches",
		Long: "Matching is tiered: CPE/PURL/product id, exact vendor/product and\n" +
			"version, alias, family and normalized fuzzy. Every result is a\n" +
			"proposed, ambiguous or rejected record with confidence and reasons;\n" +
			"nothing is confirmed silently. Confirm, reject or override append a\n" +
			"manual record with actor, time and note.",
	}
	cmd.AddCommand(matchSubjectCommand(), matchListCommand(), matchShowCommand(),
		matchAmbiguousCommand(), matchUnmatchedCommand(), matchConflictsCommand(),
		matchConflictShowCommand(), matchConfirmCommand(), matchRejectCommand(),
		matchOverrideCommand(), matchReevaluateCommand())
	return cmd
}

func matchSubjectCommand() *cobra.Command {
	var releaseID string
	cmd := &cobra.Command{
		Use:   "subject <subject-id> [--source-release <id>]",
		Short: "Evaluate one subject and store proposed matches",
		Annotations: map[string]string{
			cli.OutputAnnotation: "records",
			cli.RolesAnnotation:  chainrecord.RoleSource,
			cli.EmitsAnnotation:  records.KindMatch + "," + chainrecord.KindProblem,
		},
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openStore(cmd, true)
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			defer s.Close()
			generated, err := match.Apply(cmd.Context(), s, match.ApplyOptions{
				SubjectID: args[0], SourceReleaseID: releaseID, Now: time.Now().UTC(),
			})
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			out := cli.NewOutput(cmd.OutOrStdout(), cmd.ErrOrStderr(), "sources")
			for _, generatedMatch := range generated {
				if err := out.Write(generatedMatch); err != nil {
					return cli.Exit(cli.ExitUnavailable, err)
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&releaseID, "source-release", "", "evaluate one source release")
	return cmd
}

func matchListCommand() *cobra.Command {
	var subject, status, releaseID string
	var all bool
	cmd := &cobra.Command{
		Use:   "list [--subject <id>] [--status <status>] [--source-release <id>] [--all]",
		Short: "List current matches or the append-only history",
		Annotations: map[string]string{
			cli.OutputAnnotation: "records",
			cli.RolesAnnotation:  chainrecord.RoleSource,
			cli.EmitsAnnotation:  records.KindMatch + "," + chainrecord.KindProblem,
		},
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openStore(cmd, false)
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			defer s.Close()
			matches, err := s.Matches(cmd.Context(), store.MatchQuery{
				SubjectID: subject, Status: status, SourceReleaseID: releaseID, Current: !all,
			})
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			return writeMatches(cmd, matches)
		},
	}
	cmd.Flags().StringVar(&subject, "subject", "", "subject id")
	cmd.Flags().StringVar(&status, "status", "", "proposed, confirmed, rejected, ambiguous or stale")
	cmd.Flags().StringVar(&releaseID, "source-release", "", "source release id")
	cmd.Flags().BoolVar(&all, "all", false, "include superseded history")
	return cmd
}

func matchShowCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "show <match-id>",
		Short: "Print one match record",
		Annotations: map[string]string{
			cli.OutputAnnotation: "records",
			cli.RolesAnnotation:  chainrecord.RoleSource,
			cli.EmitsAnnotation:  records.KindMatch + "," + chainrecord.KindProblem,
		},
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openStore(cmd, false)
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			defer s.Close()
			record, err := s.Match(cmd.Context(), args[0])
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			out := cli.NewOutput(cmd.OutOrStdout(), cmd.ErrOrStderr(), "sources")
			if err := out.Write(record); err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			return nil
		},
	}
}

func matchAmbiguousCommand() *cobra.Command {
	var subject string
	cmd := &cobra.Command{
		Use:   "ambiguous [--subject <id>]",
		Short: "List current ambiguous match proposals",
		Annotations: map[string]string{
			cli.OutputAnnotation: "records",
			cli.RolesAnnotation:  chainrecord.RoleSource,
			cli.EmitsAnnotation:  records.KindMatch + "," + chainrecord.KindProblem,
		},
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openStore(cmd, false)
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			defer s.Close()
			matches, err := s.Matches(cmd.Context(), store.MatchQuery{SubjectID: subject, Status: "ambiguous", Current: true})
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			return writeMatches(cmd, matches)
		},
	}
	cmd.Flags().StringVar(&subject, "subject", "", "subject id")
	return cmd
}

func matchUnmatchedCommand() *cobra.Command {
	var subject string
	cmd := &cobra.Command{
		Use:   "unmatched [--subject <id>]",
		Short: "List subjects with no current proposed or confirmed match",
		Long: "The unmatched queue is subject-oriented: a subject with no proposed\n" +
			"or confirmed match is printed with its current match ids, including\n" +
			"any rejected or ambiguous proposals it already has.",
		Annotations: map[string]string{
			cli.OutputAnnotation: "records",
			cli.RolesAnnotation:  chainrecord.RoleSource,
			cli.EmitsAnnotation:  records.KindSubject + "," + chainrecord.KindProblem,
		},
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openStore(cmd, false)
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			defer s.Close()
			subjects, err := s.Subjects(cmd.Context())
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			matches, err := s.Matches(cmd.Context(), store.MatchQuery{SubjectID: subject, Current: true})
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			bySubject := map[string][]records.Match{}
			for _, item := range matches {
				bySubject[item.SubjectID] = append(bySubject[item.SubjectID], item)
			}
			out := cli.NewOutput(cmd.OutOrStdout(), cmd.ErrOrStderr(), "sources")
			for i := range subjects {
				item := subjects[i]
				if subject != "" && item.ID != subject {
					continue
				}
				current := bySubject[item.ID]
				positive := false
				for _, proposal := range current {
					if proposal.Status == "proposed" || proposal.Status == "confirmed" {
						positive = true
						break
					}
				}
				if positive {
					continue
				}
				copy := item
				copy.Extra = ensureExtra(copy.Extra)
				marker(copy.Extra, "x-match_status", quoted("unmatched"))
				marker(copy.Extra, "x-match_ids", quoted(joinIDs(current)))
				if err := out.Write(&copy); err != nil {
					return cli.Exit(cli.ExitUnavailable, err)
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&subject, "subject", "", "subject id")
	return cmd
}

func matchConflictsCommand() *cobra.Command {
	var subject string
	var all, openOnly bool
	cmd := &cobra.Command{
		Use:   "conflicts [--subject <id>] [--open] [--all]",
		Short: "List stored fact conflicts",
		Annotations: map[string]string{
			cli.OutputAnnotation: "records",
			cli.RolesAnnotation:  chainrecord.RoleSource,
			cli.EmitsAnnotation:  records.KindConflict + "," + chainrecord.KindProblem,
		},
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openStore(cmd, false)
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			defer s.Close()
			conflicts, err := s.Conflicts(cmd.Context(), subject, !all)
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			out := cli.NewOutput(cmd.OutOrStdout(), cmd.ErrOrStderr(), "sources")
			for i := range conflicts {
				if openOnly && conflicts[i].Status != "open" {
					continue
				}
				if err := out.Write(&conflicts[i]); err != nil {
					return cli.Exit(cli.ExitUnavailable, err)
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&subject, "subject", "", "subject id")
	cmd.Flags().BoolVar(&openOnly, "open", false, "only open conflicts")
	cmd.Flags().BoolVar(&all, "all", false, "include superseded conflicts")
	return cmd
}

func matchConflictShowCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "conflict <id>",
		Short: "Print one conflict record",
		Annotations: map[string]string{
			cli.OutputAnnotation: "records",
			cli.RolesAnnotation:  chainrecord.RoleSource,
			cli.EmitsAnnotation:  records.KindConflict + "," + chainrecord.KindProblem,
		},
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openStore(cmd, false)
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			defer s.Close()
			record, err := s.Conflict(cmd.Context(), args[0])
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			out := cli.NewOutput(cmd.OutOrStdout(), cmd.ErrOrStderr(), "sources")
			if err := out.Write(record); err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			return nil
		},
	}
}

func matchConfirmCommand() *cobra.Command {
	var actor, note string
	cmd := &cobra.Command{
		Use:   "confirm <match-id> --actor <name> [--note <text>]",
		Short: "Confirm a proposed match as a manual tier-0 decision",
		Annotations: map[string]string{
			cli.OutputAnnotation: "records",
			cli.RolesAnnotation:  chainrecord.RoleSource,
			cli.EmitsAnnotation:  records.KindMatch + "," + chainrecord.KindProblem,
		},
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return manualMatchCommand(cmd, args[0], actor, note, func(previous *records.Match, subject records.Subject, entity *records.SourceEntity, now time.Time) (*records.Match, error) {
				if previous.Status != "proposed" {
					return nil, fmt.Errorf("match %s is %s, not proposed", previous.ID, previous.Status)
				}
				return match.ManualDecision(previous, "confirmed", actor, note, now), nil
			})
		},
	}
	cmd.Flags().StringVar(&actor, "actor", "", "person or tool making the decision")
	cmd.Flags().StringVar(&note, "note", "", "why the decision was made")
	return cmd
}

func matchRejectCommand() *cobra.Command {
	var actor, note string
	cmd := &cobra.Command{
		Use:   "reject <match-id> --actor <name> [--note <text>]",
		Short: "Reject a proposed or ambiguous match",
		Annotations: map[string]string{
			cli.OutputAnnotation: "records",
			cli.RolesAnnotation:  chainrecord.RoleSource,
			cli.EmitsAnnotation:  records.KindMatch + "," + chainrecord.KindProblem,
		},
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return manualMatchCommand(cmd, args[0], actor, note, func(previous *records.Match, subject records.Subject, entity *records.SourceEntity, now time.Time) (*records.Match, error) {
				if previous.Status == "rejected" {
					return nil, fmt.Errorf("match %s is already rejected", previous.ID)
				}
				return match.ManualDecision(previous, "rejected", actor, note, now), nil
			})
		},
	}
	cmd.Flags().StringVar(&actor, "actor", "", "person or tool making the decision")
	cmd.Flags().StringVar(&note, "note", "", "why the decision was made")
	return cmd
}

func matchOverrideCommand() *cobra.Command {
	var entityID, actor, note string
	cmd := &cobra.Command{
		Use:   "override <match-id> --entity <source-entity-id> --actor <name> [--note <text>]",
		Short: "Replace a match with a person's chosen source entity",
		Annotations: map[string]string{
			cli.OutputAnnotation: "records",
			cli.RolesAnnotation:  chainrecord.RoleSource,
			cli.EmitsAnnotation:  records.KindMatch + "," + chainrecord.KindProblem,
		},
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return manualMatchCommand(cmd, args[0], actor, note, func(previous *records.Match, subject records.Subject, entity *records.SourceEntity, now time.Time) (*records.Match, error) {
				if entity == nil {
					return nil, errors.New("override needs an existing source entity")
				}
				return match.ManualOverride(previous, subject, *entity, actor, note, now), nil
			})
		},
	}
	cmd.Flags().StringVar(&entityID, "entity", "", "source entity id to make canonical")
	cmd.Flags().StringVar(&actor, "actor", "", "person or tool making the decision")
	cmd.Flags().StringVar(&note, "note", "", "why the entity is correct")
	return cmd
}

func manualMatchCommand(cmd *cobra.Command, matchID, actor, note string, decide func(*records.Match, records.Subject, *records.SourceEntity, time.Time) (*records.Match, error)) error {
	if strings.TrimSpace(actor) == "" {
		return cli.Usagef("--actor is required")
	}
	s, err := openStore(cmd, true)
	if err != nil {
		return cli.Exit(cli.ExitUnavailable, err)
	}
	defer s.Close()
	previous, err := s.Match(cmd.Context(), matchID)
	if err != nil {
		return cli.Exit(cli.ExitUnavailable, err)
	}
	subject, err := s.Subject(cmd.Context(), previous.SubjectID)
	if err != nil {
		return cli.Exit(cli.ExitUnavailable, err)
	}
	var entity *records.SourceEntity
	if flag := cmd.Flags().Lookup("entity"); flag != nil && flag.Value.String() != "" {
		entity, err = s.SourceEntity(cmd.Context(), flag.Value.String())
		if err != nil {
			return cli.Exit(cli.ExitUnavailable, err)
		}
	}
	record, err := decide(previous, *subject, entity, time.Now().UTC())
	if err != nil {
		return cli.Exit(cli.ExitUnavailable, err)
	}
	if err := s.PutRecords(cmd.Context(), []any{record}); err != nil {
		return cli.Exit(cli.ExitUnavailable, err)
	}
	out := cli.NewOutput(cmd.OutOrStdout(), cmd.ErrOrStderr(), "sources")
	if err := out.Write(record); err != nil {
		return cli.Exit(cli.ExitUnavailable, err)
	}
	return nil
}

func matchReevaluateCommand() *cobra.Command {
	var subject, releaseID string
	cmd := &cobra.Command{
		Use:   "re-evaluate [--subject <id>] [--source-release <id>]",
		Short: "Re-evaluate stored subjects after a source, alias or identity change",
		Long: "Re-evaluation appends new proposals instead of editing history. A\n" +
			"manual decision survives while its subject revision and source\n" +
			"release are unchanged; a changed subject or release marks it stale\n" +
			"and asks for a fresh decision.",
		Annotations: map[string]string{
			cli.OutputAnnotation: "records",
			cli.RolesAnnotation:  chainrecord.RoleSource,
			cli.EmitsAnnotation:  records.KindMatch + "," + chainrecord.KindProblem,
		},
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openStore(cmd, true)
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			defer s.Close()
			var subjects []records.Subject
			if subject != "" {
				one, err := s.Subject(cmd.Context(), subject)
				if err != nil {
					return cli.Exit(cli.ExitUnavailable, err)
				}
				subjects = []records.Subject{*one}
			} else {
				subjects, err = s.Subjects(cmd.Context())
				if err != nil {
					return cli.Exit(cli.ExitUnavailable, err)
				}
			}
			out := cli.NewOutput(cmd.OutOrStdout(), cmd.ErrOrStderr(), "sources")
			for _, item := range subjects {
				generated, err := match.Apply(cmd.Context(), s, match.ApplyOptions{
					SubjectID: item.ID, SourceReleaseID: releaseID, Now: time.Now().UTC(),
				})
				if err != nil {
					return cli.Exit(cli.ExitUnavailable, err)
				}
				for _, generatedMatch := range generated {
					if err := out.Write(generatedMatch); err != nil {
						return cli.Exit(cli.ExitUnavailable, err)
					}
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&subject, "subject", "", "subject id")
	cmd.Flags().StringVar(&releaseID, "source-release", "", "source release id")
	return cmd
}

func writeMatches(cmd *cobra.Command, matches []records.Match) error {
	out := cli.NewOutput(cmd.OutOrStdout(), cmd.ErrOrStderr(), "sources")
	for i := range matches {
		if err := out.Write(&matches[i]); err != nil {
			return cli.Exit(cli.ExitUnavailable, err)
		}
	}
	return nil
}

func joinIDs(matches []records.Match) string {
	ids := make([]string, 0, len(matches))
	for _, item := range matches {
		ids = append(ids, item.ID)
	}
	sort.Strings(ids)
	return strings.Join(ids, ",")
}

// evaluateAfterIngest re-evaluates stored subjects when new source entities
// arrive. It writes proposals only; a failure is a warning after the ingest
// transaction has already committed.
func evaluateAfterIngest(ctx context.Context, s *store.Store, out *cli.Output) {
	subjects, err := s.Subjects(ctx)
	if err != nil {
		_ = out.Warnf("match", "match.re-evaluate", 0, "re-evaluate after ingest: %v", err)
		return
	}
	for _, subject := range subjects {
		if _, err := match.Apply(ctx, s, match.ApplyOptions{SubjectID: subject.ID, Now: time.Now().UTC()}); err != nil {
			_ = out.Warnf("match", "match.re-evaluate", 0, "re-evaluate %s: %v", subject.ID, err)
		}
	}
}
