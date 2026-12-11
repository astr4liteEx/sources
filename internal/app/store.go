package app

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/spf13/cobra"

	"github.com/astr4liteEx/chainkit/cli"
	chainrecord "github.com/astr4liteEx/chainkit/record"

	"github.com/astr4liteEx/sources/internal/blob"
	"github.com/astr4liteEx/sources/internal/records"
	"github.com/astr4liteEx/sources/internal/source"
	"github.com/astr4liteEx/sources/internal/store"
	"github.com/astr4liteEx/sources/internal/version"
)

// dataDirectory resolves --data, then SOURCES_DATA, then the XDG data home.
func dataDirectory(cmd *cobra.Command) (string, error) {
	if flag := cmd.Root().PersistentFlags().Lookup("data"); flag != nil && flag.Value.String() != "" {
		return flag.Value.String(), nil
	}
	if value := os.Getenv("SOURCES_DATA"); value != "" {
		return value, nil
	}
	if value := os.Getenv("XDG_DATA_HOME"); value != "" {
		return filepath.Join(value, "sources"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share", "sources"), nil
}

func openStore(cmd *cobra.Command, writer bool) (*store.Store, error) {
	dir, err := dataDirectory(cmd)
	if err != nil {
		return nil, err
	}
	if writer {
		return store.OpenWriter(dir)
	}
	return store.Open(dir)
}

// storeCommand groups the local durable store, cache and snapshot surface.
func storeCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "store",
		Short: "Open, back up and inspect the local source store",
		Long: "The local store is one SQLite file with WAL and transactions plus a\n" +
			"content-addressed raw blob directory. It keeps source definitions,\n" +
			"releases, entities, raw observations, observations, subjects, facts,\n" +
			"matches, conflicts, snapshots, ingest runs and cache entries. Facts are\n" +
			"append-only; current is a derived view.",
	}
	cmd.AddCommand(storeInitCommand(), storeBackupCommand())
	return cmd
}

func storeInitCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "init",
		Short: "Create or migrate the local store",
		Long: "Create the local data directory, SQLite file and schema, or apply\n" +
			"pending migrations. It writes no records and never fetches a source.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openStore(cmd, true)
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			defer s.Close()
			return nil
		},
	}
}

func storeBackupCommand() *cobra.Command {
	var out string
	var blobs bool
	cmd := &cobra.Command{
		Use:   "backup --out <file> [--blobs]",
		Short: "Write a consistent backup of the local store",
		Long: "Write a consistent SQLite backup including history, facts, matches,\n" +
			"aliases, overrides, snapshots and pins. --blobs also copies the\n" +
			"content-addressed raw payload directory beside the backup. The target\n" +
			"must not already exist.",
		Annotations: map[string]string{cli.OutputAnnotation: "file"},
		Args:        cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if out == "" {
				return cli.Usagef("--out is required")
			}
			s, err := openStore(cmd, false)
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			defer s.Close()
			if _, err := s.Backup(cmd.Context(), out, blobs); err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&out, "out", "", "backup file path")
	cmd.Flags().BoolVar(&blobs, "blobs", false, "also copy the raw blob directory")
	return cmd
}

// marker sets one documented extension member on a record copy. The stored
// fact is append-only; these markers exist only in the command output.
func marker(extra map[string]jsontext.Value, name, value string) {
	if extra == nil {
		return
	}
	extra[name] = jsontext.Value([]byte(value))
}

func quoted(value string) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return `""`
	}
	return string(encoded)
}

func factsCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "facts",
		Short: "Read fact history and the current derived view",
		Long: "Facts are append-only. A correction is a new fact naming supersedes;\n" +
			"the old fact is never edited. --current selects the newest unsuperseded\n" +
			"fact per subject and predicate, optionally as it stood at --as-of.",
	}
	cmd.AddCommand(factsListCommand(), factsGetCommand())
	return cmd
}

func factsListCommand() *cobra.Command {
	var subject, predicate, releaseID, asOf string
	var current bool
	cmd := &cobra.Command{
		Use:   "list [--subject <id>] [--predicate <p>] [--source-release <id>] [--current] [--as-of <time>]",
		Short: "List stored facts or the current view",
		Long: "List fact records in append-only order, or one current fact per\n" +
			"subject and predicate with --current. --as-of evaluates the current\n" +
			"view at a source assertion time instead of now. It never fetches.",
		Annotations: map[string]string{
			cli.OutputAnnotation: "records",
			cli.RolesAnnotation:  chainrecord.RoleSource,
			cli.EmitsAnnotation:  records.KindFact + "," + chainrecord.KindProblem,
		},
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openStore(cmd, false)
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			defer s.Close()
			facts, err := s.Facts(cmd.Context(), store.FactQuery{
				SubjectID: subject, Predicate: predicate, SourceReleaseID: releaseID,
				Current: current, AsOf: asOf,
			})
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			out := cli.NewOutput(cmd.OutOrStdout(), cmd.ErrOrStderr(), "sources")
			for i := range facts {
				if current {
					fresh, err := s.FactFreshness(cmd.Context(), &facts[i], time.Now().UTC())
					if err != nil {
						return cli.Exit(cli.ExitUnavailable, err)
					}
					if fresh.RefreshDueAt != "" {
						if facts[i].Extra == nil {
							facts[i].Extra = map[string]jsontext.Value{}
						}
						marker(facts[i].Extra, "x-stale", strconv.FormatBool(fresh.Stale))
						marker(facts[i].Extra, "x-refresh_due_at", quoted(fresh.RefreshDueAt))
						marker(facts[i].Extra, "x-policy_refresh_seconds", strconv.FormatInt(int64(fresh.Refresh/time.Second), 10))
					}
				}
				if err := out.Write(&facts[i]); err != nil {
					return cli.Exit(cli.ExitUnavailable, err)
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&subject, "subject", "", "subject id")
	cmd.Flags().StringVar(&predicate, "predicate", "", "vocabulary predicate")
	cmd.Flags().StringVar(&releaseID, "source-release", "", "source release id")
	cmd.Flags().BoolVar(&current, "current", false, "select the current derived view")
	cmd.Flags().StringVar(&asOf, "as-of", "", "evaluate current at YYYY-MM-DD or RFC 3339")
	return cmd
}

func factsGetCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "get <id>",
		Short: "Print one fact record, including a superseded history row",
		Annotations: map[string]string{
			cli.OutputAnnotation: "records",
			cli.RolesAnnotation:  chainrecord.RoleSource,
			cli.EmitsAnnotation:  records.KindFact + "," + chainrecord.KindProblem,
		},
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openStore(cmd, false)
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			defer s.Close()
			fact, err := s.Fact(cmd.Context(), args[0])
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			out := cli.NewOutput(cmd.OutOrStdout(), cmd.ErrOrStderr(), "sources")
			if err := out.Write(fact); err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			return nil
		},
	}
}

func cacheCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "cache",
		Short: "Inspect, verify and clear the disposable request cache",
		Long: "The cache is short-lived and keyed by source release, declared query\n" +
			"and request/policy digests. It never contains an asset, hostname, path,\n" +
			"report id or secret. Clearing it never touches facts or snapshots.",
	}
	cmd.AddCommand(cacheListCommand(), cacheVerifyCommand(), cacheClearCommand(), cachePauseCommand())
	return cmd
}

func cacheListCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List cache entries without bodies",
		Annotations: map[string]string{
			cli.OutputAnnotation: "records",
			cli.RolesAnnotation:  chainrecord.RoleSource,
			cli.EmitsAnnotation:  records.KindCacheEntry + "," + chainrecord.KindProblem,
		},
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openStore(cmd, false)
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			defer s.Close()
			entries, err := s.CacheEntries(cmd.Context())
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			out := cli.NewOutput(cmd.OutOrStdout(), cmd.ErrOrStderr(), "sources")
			for _, entry := range entries {
				if err := out.Write(entry); err != nil {
					return cli.Exit(cli.ExitUnavailable, err)
				}
			}
			return nil
		},
	}
}

func cacheVerifyCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "verify",
		Short: "Check cache entry shape, expiry and body hashes",
		Annotations: map[string]string{
			cli.RolesAnnotation: chainrecord.RoleChecker,
			cli.EmitsAnnotation: chainrecord.KindProblem,
		},
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openStore(cmd, false)
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			defer s.Close()
			problems, err := s.VerifyCache(cmd.Context(), time.Now().UTC())
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			out := cli.NewOutput(cmd.OutOrStdout(), cmd.ErrOrStderr(), "sources")
			for _, problem := range problems {
				level := chainrecord.Error
				if problem.Level == "warning" {
					level = chainrecord.Warning
				}
				if err := out.Problem(chainrecord.Problem{Path: problem.Key, Rule: problem.Rule, Level: level, Message: problem.Message}); err != nil {
					return cli.Exit(cli.ExitUnavailable, err)
				}
			}
			if out.Errors() > 0 {
				return cli.ErrProblems
			}
			return nil
		},
	}
}

func cacheClearCommand() *cobra.Command {
	var expired bool
	cmd := &cobra.Command{
		Use:         "clear [--expired]",
		Short:       "Delete cache entries, never facts or snapshots",
		Annotations: map[string]string{cli.RolesAnnotation: chainrecord.RoleChecker},
		Args:        cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openStore(cmd, true)
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			defer s.Close()
			_, err = s.ClearCache(cmd.Context(), expired, time.Now().UTC())
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&expired, "expired", false, "delete only expired entries")
	return cmd
}

func cachePauseCommand() *cobra.Command {
	var until, reason string
	cmd := &cobra.Command{
		Use:   "pause <source-id> --until <time> [--reason <text>]",
		Short: "Persist a source pause such as Retry-After",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if until == "" {
				return cli.Usagef("--until is required")
			}
			parsed, err := time.Parse(time.RFC3339, until)
			if err != nil {
				return cli.Usagef("--until must be an RFC 3339 UTC timestamp")
			}
			s, err := openStore(cmd, true)
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			defer s.Close()
			if err := s.SetPause(cmd.Context(), args[0], parsed, reason); err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&until, "until", "", "pause end as RFC 3339 UTC")
	cmd.Flags().StringVar(&reason, "reason", "", "short pause reason")
	return cmd
}

func snapshotCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "snapshot",
		Short: "Inspect, pin and prune immutable source snapshots",
		Long: "A snapshot is immutable once written. A new complete snapshot\n" +
			"supersedes the current pointer without overwriting the old record; a\n" +
			"partial or failed refresh keeps the old snapshot and marks the source\n" +
			"stale. Pins protect a snapshot from retention pruning.",
	}
	cmd.AddCommand(snapshotListCommand(), snapshotShowCommand(), snapshotCurrentCommand(),
		snapshotPinCommand(), snapshotPruneCommand())
	return cmd
}

func snapshotListCommand() *cobra.Command {
	var releaseID string
	cmd := &cobra.Command{
		Use:   "list [--source-release <id>]",
		Short: "List snapshot history",
		Annotations: map[string]string{
			cli.OutputAnnotation: "records",
			cli.RolesAnnotation:  chainrecord.RoleSource,
			cli.EmitsAnnotation:  records.KindSnapshot + "," + chainrecord.KindProblem,
		},
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openStore(cmd, false)
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			defer s.Close()
			snapshots, err := s.Snapshots(cmd.Context(), releaseID)
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			out := cli.NewOutput(cmd.OutOrStdout(), cmd.ErrOrStderr(), "sources")
			for i := range snapshots {
				if err := out.Write(&snapshots[i]); err != nil {
					return cli.Exit(cli.ExitUnavailable, err)
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&releaseID, "source-release", "", "source release id")
	return cmd
}

func snapshotShowCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "show <id>",
		Short: "Print one snapshot record",
		Annotations: map[string]string{
			cli.OutputAnnotation: "records",
			cli.RolesAnnotation:  chainrecord.RoleSource,
			cli.EmitsAnnotation:  records.KindSnapshot + "," + chainrecord.KindProblem,
		},
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openStore(cmd, false)
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			defer s.Close()
			snapshot, err := s.Snapshot(cmd.Context(), args[0])
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			out := cli.NewOutput(cmd.OutOrStdout(), cmd.ErrOrStderr(), "sources")
			if err := out.Write(snapshot); err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			return nil
		},
	}
}

func snapshotCurrentCommand() *cobra.Command {
	var releaseID string
	cmd := &cobra.Command{
		Use:   "current --source-release <id>",
		Short: "Print the explicit current snapshot pointer",
		Annotations: map[string]string{
			cli.OutputAnnotation: "records",
			cli.RolesAnnotation:  chainrecord.RoleSource,
			cli.EmitsAnnotation:  records.KindSnapshot + "," + chainrecord.KindProblem,
		},
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if releaseID == "" {
				return cli.Usagef("--source-release is required")
			}
			s, err := openStore(cmd, false)
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			defer s.Close()
			snapshot, err := s.CurrentSnapshot(cmd.Context(), releaseID)
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			if snapshot == nil {
				return cli.Exit(cli.ExitUnavailable, errors.New("source release has no current snapshot"))
			}
			out := cli.NewOutput(cmd.OutOrStdout(), cmd.ErrOrStderr(), "sources")
			if err := out.Write(snapshot); err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&releaseID, "source-release", "", "source release id")
	return cmd
}

func snapshotPinCommand() *cobra.Command {
	var owner string
	cmd := &cobra.Command{
		Use:   "pin <id> [--owner <name>]",
		Short: "Keep a snapshot past normal retention",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openStore(cmd, true)
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			defer s.Close()
			if err := s.PinSnapshot(cmd.Context(), args[0], owner); err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&owner, "owner", "", "pin owner such as report:r1")
	return cmd
}

func snapshotPruneCommand() *cobra.Command {
	var releaseID string
	cmd := &cobra.Command{
		Use:   "prune --source-release <id>",
		Short: "Prune unpinned snapshots past retention",
		Long: "Delete unpinned, non-current snapshots whose retention_until has\n" +
			"passed. Pinned snapshots and the current snapshot are never removed;\n" +
			"facts and provenance are untouched.",
		Annotations: map[string]string{
			cli.OutputAnnotation: "records",
			cli.RolesAnnotation:  chainrecord.RoleSource,
			cli.EmitsAnnotation:  records.KindSnapshot + "," + chainrecord.KindProblem,
		},
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if releaseID == "" {
				return cli.Usagef("--source-release is required")
			}
			s, err := openStore(cmd, true)
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			defer s.Close()
			removed, err := s.PruneSnapshots(cmd.Context(), releaseID, time.Now().UTC())
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			_ = removed
			return nil
		},
	}
	cmd.Flags().StringVar(&releaseID, "source-release", "", "source release id")
	return cmd
}

func exportCommand() *cobra.Command {
	var out string
	var raw bool
	cmd := &cobra.Command{
		Use:   "export --out <file> [--raw]",
		Short: "Export a versioned JSON Lines fact bundle",
		Long: "Export a complete bundle: a counts header and source definitions,\n" +
			"releases, entities, subjects, aliases, observations, matches, conflicts,\n" +
			"snapshots, facts and ingest runs. Raw observations are opt-in; cache\n" +
			"entries are never exported. With --raw, payload blobs are copied beside\n" +
			"the bundle as <file>.blobs.",
		Annotations: map[string]string{cli.OutputAnnotation: "file"},
		Args:        cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if out == "" {
				return cli.Usagef("--out is required")
			}
			s, err := openStore(cmd, false)
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			defer s.Close()
			_, err = s.WriteBundleFile(cmd.Context(), out, store.ExportOptions{
				IncludeRaw: raw, ToolVersion: version.Version, Now: time.Now().UTC(),
			})
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			if raw {
				if err := copyExportBlobs(cmd.Context(), s, out+".blobs"); err != nil {
					return cli.Exit(cli.ExitUnavailable, err)
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&out, "out", "", "bundle file path")
	cmd.Flags().BoolVar(&raw, "raw", false, "include raw observations and payload blobs")
	return cmd
}

func copyExportBlobs(ctx context.Context, s *store.Store, dir string) error {
	refs, err := s.RawBlobRefs(ctx)
	if err != nil {
		return err
	}
	if len(refs) == 0 {
		return nil
	}
	writer := blob.Writer{Root: dir}
	for _, ref := range refs {
		data, err := blob.Get(s.BlobRoot(), ref)
		if err != nil {
			return err
		}
		_, written, err := writer.Put(data)
		if err != nil {
			return err
		}
		if written != ref {
			return fmt.Errorf("copied blob %s has reference %s", ref, written)
		}
	}
	return nil
}

func importCommand() *cobra.Command {
	var raw bool
	cmd := &cobra.Command{
		Use:   "import <file> [--raw]",
		Short: "Import a complete bundle, or write nothing",
		Long: "Read a versioned bundle, check its header counts, schema and append-only\n" +
			"links, then insert every record in one transaction. A bad line, missing\n" +
			"record, count mismatch or conflicting existing id writes nothing.",
		Annotations: map[string]string{cli.InputAnnotation: "jsonl/sources-bundle"},
		Args:        cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path := args[0]
			header, err := bundleHeader(path)
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			s, err := openStore(cmd, true)
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			defer s.Close()
			if header.Raw {
				if err := importBlobs(s, path+".blobs"); err != nil {
					return cli.Exit(cli.ExitUnavailable, err)
				}
			} else if raw {
				return cli.Usagef("--raw needs a bundle exported with --raw")
			}
			file, err := os.Open(path)
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			defer file.Close()
			if _, err := s.Import(cmd.Context(), file); err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&raw, "raw", false, "require and import raw payload blobs")
	return cmd
}

func bundleHeader(path string) (*records.Bundle, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64<<10), 1<<20)
	if !scanner.Scan() {
		return nil, errors.New("bundle is empty")
	}
	var bundle records.Bundle
	if err := json.Unmarshal(scanner.Bytes(), &bundle); err != nil {
		return nil, fmt.Errorf("bundle header is not JSON: %w", err)
	}
	if bundle.Kind != records.KindBundle {
		return nil, errors.New("first record is not a sources-bundle header")
	}
	return &bundle, nil
}

func importBlobs(s *store.Store, dir string) error {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("raw bundle needs a %s blob directory", dir)
	}
	writer := blob.Writer{Root: s.BlobRoot()}
	return filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		_, ref, err := writer.Put(data)
		if err != nil {
			return err
		}
		if !blob.ValidRef(ref) {
			return fmt.Errorf("imported blob %s has no valid reference", path)
		}
		return nil
	})
}

func ingestCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "ingest <file.jsonl>",
		Short: "Store one fetch stream and its ingest-run audit record",
		Long: "Read a sources fetch JSON Lines stream, validate every record, and\n" +
			"commit the source release, raw reference, entities and observations in\n" +
			"one transaction. Raw payload bytes are not embedded; use a pack fixture\n" +
			"or a caller that writes the content-addressed blob.",
		Annotations: map[string]string{
			cli.InputAnnotation:  "jsonl/sources-stream",
			cli.OutputAnnotation: "records",
			cli.RolesAnnotation:  chainrecord.RoleSource,
			cli.EmitsAnnotation:  records.KindIngestRun + "," + chainrecord.KindProblem,
		},
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			values, err := readRecordStream(args[0])
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			var release *records.SourceRelease
			var snapshotID string
			observations := 0
			entities := 0
			kept := make([]any, 0, len(values))
			for _, value := range values {
				switch record := value.(type) {
				case *records.SourceRelease:
					release = record
				case *records.Snapshot:
					snapshotID = record.ID
				case *records.Observation:
					observations++
				case *records.SourceEntity:
					entities++
				case *records.CacheEntry, *records.Bundle:
					// Cache entries are disposable and never durable; an
					// export header is not a stored record.
					continue
				}
				kept = append(kept, value)
			}
			values = kept
			if release == nil {
				return cli.Usagef("stream has no sources-source-release record")
			}
			now := time.Now().UTC()
			run := &records.IngestRun{
				Kind: records.KindIngestRun, SchemaVersion: 1,
				ID:              source.ID("run-", release.ID, len(values), now.Format(time.RFC3339Nano)),
				SourceReleaseID: release.ID, StartedAt: now.Format(time.RFC3339),
				EndedAt: now.Format(time.RFC3339), ObservationCount: observations,
				SnapshotID: snapshotID, Status: "committed",
			}
			s, err := openStore(cmd, true)
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			defer s.Close()
			if existing, err := s.SourceRelease(cmd.Context(), release.ID); err == nil {
				values = replaceRelease(values, existing)
			} else if !errors.Is(err, sql.ErrNoRows) {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			if _, err := s.Commit(cmd.Context(), store.CommitOptions{Records: values, Run: run}); err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			out := cli.NewOutput(cmd.OutOrStdout(), cmd.ErrOrStderr(), "sources")
			if entities > 0 {
				evaluateAfterIngest(cmd.Context(), s, out)
			}
			if err := out.Write(run); err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			return nil
		},
	}
}

func readRecordStream(path string) ([]any, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var values []any
	for rec, err := range chainrecord.Records(file) {
		if err != nil {
			return nil, err
		}
		value, problems := records.Decode(rec)
		if len(problems) > 0 {
			return nil, fmt.Errorf("line %d: %s: %s", rec.Line, problems[0].Field, problems[0].Message)
		}
		if value == nil {
			return nil, fmt.Errorf("line %d: unknown record", rec.Line)
		}
		values = append(values, value)
	}
	if len(values) == 0 {
		return nil, errors.New("input has no records")
	}
	return values, nil
}
