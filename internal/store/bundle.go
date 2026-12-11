package store

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	chainrecord "github.com/astr4liteEx/chainkit/record"

	"github.com/astr4liteEx/sources/internal/jsonx"
	"github.com/astr4liteEx/sources/internal/records"
)

// BundleVersion is the export bundle format version.
const BundleVersion = 1

// exportOrder is deterministic: dependencies and evidence precede the records
// that name them, while each kind keeps its append-only stored order.
var exportOrder = []string{
	records.KindSourceDefinition,
	records.KindSourceRelease,
	records.KindSourceEntity,
	records.KindSubject,
	records.KindSubjectAlias,
	records.KindRawObservation,
	records.KindObservation,
	records.KindMatch,
	records.KindConflict,
	records.KindSnapshot,
	records.KindFact,
	records.KindIngestRun,
}

// ExportOptions selects bundle content. Raw payload references are opt-in;
// cache entries are always excluded because they are disposable.
type ExportOptions struct {
	IncludeRaw  bool
	ToolVersion string
	Now         time.Time
}

// Export writes one complete versioned JSON Lines bundle: a sources-bundle
// header with exact counts, then the selected records. A missing or extra
// record fails Import before any write.
func (s *Store) Export(ctx context.Context, w io.Writer, opt ExportOptions) (*records.Bundle, error) {
	if opt.Now.IsZero() {
		opt.Now = s.now()
	}
	if opt.ToolVersion == "" {
		opt.ToolVersion = "dev"
	}
	counts := map[string]int{}
	bodies := map[string][][]byte{}
	for _, kind := range exportOrder {
		if kind == records.KindRawObservation && !opt.IncludeRaw {
			continue
		}
		rows, err := s.db.QueryContext(ctx, "SELECT body FROM records WHERE kind=? ORDER BY seq", kind)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var body []byte
			if err := rows.Scan(&body); err != nil {
				rows.Close()
				return nil, err
			}
			bodies[kind] = append(bodies[kind], body)
			counts[kind]++
		}
		if err := rows.Close(); err != nil {
			return nil, err
		}
	}
	bundle := &records.Bundle{
		Kind: records.KindBundle, SchemaVersion: 1, BundleVersion: BundleVersion,
		ToolVersion: opt.ToolVersion, ExportedAt: opt.Now.UTC().Format(time.RFC3339),
		Raw: opt.IncludeRaw, Complete: true, Counts: counts,
	}
	if err := jsonx.WriteLine(w, bundle); err != nil {
		return nil, err
	}
	for _, kind := range exportOrder {
		for _, body := range bodies[kind] {
			if _, err := w.Write(append(body, '\n')); err != nil {
				return nil, err
			}
		}
	}
	return bundle, nil
}

// ImportResult is one committed bundle import.
type ImportResult struct {
	Bundle  *records.Bundle
	Records int
}

// Import validates a whole bundle, including its exact per-kind counts and
// append-only links, before inserting anything in one transaction. A bad line,
// a count mismatch or a conflicting existing id writes nothing.
func (s *Store) Import(ctx context.Context, r io.Reader) (*ImportResult, error) {
	var (
		bundle  *records.Bundle
		values  []any
		rows    []recordRow
		counts  = map[string]int{}
		line    = 0
		stream  = records.NewStream()
		rawSeen bool
	)
	limited := &io.LimitedReader{R: r, N: MaxBundle + 1}
	for rec, err := range chainrecord.Records(limited) {
		if err != nil {
			return nil, err
		}
		line = rec.Line
		if rec.Kind == records.KindBundle {
			if bundle != nil {
				return nil, fmt.Errorf("line %d: a bundle has exactly one header", line)
			}
			value, problems := records.Decode(rec)
			if len(problems) > 0 {
				return nil, problemError(problems)
			}
			decoded, ok := value.(*records.Bundle)
			if !ok {
				return nil, errors.New("bundle header did not decode")
			}
			for _, problem := range records.Validate(decoded) {
				if problem.Level == records.LevelError {
					return nil, fmt.Errorf("line %d: %s: %s", line, problem.Field, problem.Message)
				}
			}
			bundle = decoded
			continue
		}
		if bundle == nil {
			return nil, fmt.Errorf("line %d: the first record must be a sources-bundle header", line)
		}
		value, problems := records.Decode(rec)
		if len(problems) > 0 {
			return nil, problemError(problems)
		}
		if value == nil {
			return nil, fmt.Errorf("line %d: unknown record", line)
		}
		kinded, ok := value.(interface{ RecordKind() string })
		if !ok {
			return nil, fmt.Errorf("line %d: record has no kind", line)
		}
		kind := kinded.RecordKind()
		if kind == records.KindCacheEntry {
			return nil, fmt.Errorf("line %d: cache entries are never exported or imported", line)
		}
		if kind == records.KindRawObservation {
			if !bundle.Raw {
				return nil, fmt.Errorf("line %d: raw observations need a bundle with raw=true", line)
			}
			rawSeen = true
		}
		for _, problem := range records.Validate(value) {
			if problem.Level == records.LevelError {
				return nil, fmt.Errorf("line %d: %s: %s", line, problem.Field, problem.Message)
			}
		}
		if issues := stream.Add(value, line); len(issues) > 0 {
			return nil, problemError(issues)
		}
		row, err := encode(value)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		values = append(values, value)
		rows = append(rows, row)
		counts[kind]++
	}
	if limited.N <= 0 {
		return nil, fmt.Errorf("bundle is larger than %d bytes", MaxBundle)
	}
	if bundle == nil {
		return nil, errors.New("bundle is empty; expected a sources-bundle header")
	}
	if !bundle.Raw && rawSeen {
		return nil, errors.New("raw records are present but the bundle says raw=false")
	}
	if err := compareCounts(bundle.Counts, counts); err != nil {
		return nil, err
	}
	for _, problem := range stream.Finish() {
		// A complete bundle has no dangling append-only link.
		return nil, fmt.Errorf("line %d: %s: %s", problem.Line, problem.Field, problem.Message)
	}
	if err := s.importRows(ctx, rows, values); err != nil {
		return nil, err
	}
	return &ImportResult{Bundle: bundle, Records: len(rows)}, nil
}

// importRows writes the validated records and replays their ingest runs into
// the current/previous snapshot pointer and stale state in the same
// transaction. Pins are local state and are not part of a bundle.
func (s *Store) importRows(ctx context.Context, rows []recordRow, values []any) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := insertRows(ctx, tx, rows, s.now()); err != nil {
		return err
	}
	snapshots := map[string]*records.Snapshot{}
	runs := make([]*records.IngestRun, 0)
	for _, value := range values {
		switch record := value.(type) {
		case *records.Snapshot:
			snapshots[record.ID] = record
		case *records.IngestRun:
			runs = append(runs, record)
		}
	}
	for _, run := range runs {
		if err := s.updateState(ctx, tx, run, snapshots[run.SnapshotID]); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func compareCounts(expected, actual map[string]int) error {
	for kind, count := range expected {
		if actual[kind] != count {
			return fmt.Errorf("bundle is incomplete: %s has %d records, header says %d", kind, actual[kind], count)
		}
	}
	for kind, count := range actual {
		if expected[kind] != count {
			return fmt.Errorf("bundle is incomplete: %s has %d records, header does not count it", kind, count)
		}
	}
	return nil
}

func problemError(problems []records.Problem) error {
	if len(problems) == 0 {
		return nil
	}
	first := problems[0]
	return fmt.Errorf("line %d: %s: %s", first.Line, first.Field, first.Message)
}

// WriteBundleFile is the file form of Export. The caller owns the blob
// sidecar for raw payloads.
func (s *Store) WriteBundleFile(ctx context.Context, path string, opt ExportOptions) (*records.Bundle, error) {
	file, err := createExclusive(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	buffered := bufio.NewWriter(file)
	bundle, err := s.Export(ctx, buffered, opt)
	if err != nil {
		return nil, err
	}
	if err := buffered.Flush(); err != nil {
		return nil, err
	}
	if err := file.Sync(); err != nil {
		return nil, err
	}
	return bundle, file.Close()
}

// RawBlobRefs returns the raw-observation blob references in the store.
func (s *Store) RawBlobRefs(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT body FROM records WHERE kind=?", records.KindRawObservation)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seen := map[string]bool{}
	var refs []string
	for rows.Next() {
		var body []byte
		if err := rows.Scan(&body); err != nil {
			return nil, err
		}
		var raw records.RawObservation
		if err := json.Unmarshal(body, &raw); err != nil {
			return nil, err
		}
		if raw.BlobRef != "" && !seen[raw.BlobRef] {
			seen[raw.BlobRef] = true
			refs = append(refs, raw.BlobRef)
		}
	}
	return refs, rows.Err()
}
