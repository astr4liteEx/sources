package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/astr4liteEx/sources/internal/blob"
	"github.com/astr4liteEx/sources/internal/records"
)

// CacheWriter is the post-commit cache sink. A cache write is deliberately
// not part of the fact transaction: a cache failure is reported after the
// facts and provenance have committed, while a fact failure never writes a
// cache success. The store itself satisfies the interface.
type CacheWriter interface {
	PutCache(ctx context.Context, entry *records.CacheEntry, body []byte) error
}

// CommitOptions is one atomic durable refresh and an optional disposable cache
// write. Blobs are written before the transaction because content addressing
// makes an orphan blob harmless.
type CommitOptions struct {
	Records     []any
	Run         *records.IngestRun
	Blobs       map[string][]byte // blob reference -> bytes
	Cache       *records.CacheEntry
	CacheBody   []byte
	CacheWriter CacheWriter
}

// CommitResult reports a committed refresh. CacheErr is non-nil when the
// durable write succeeded and only the disposable cache write failed.
type CommitResult struct {
	CacheErr error
}

// Commit stores one refresh transaction. A run status of failed writes only
// its audit record and marks the source stale; partial keeps the previous
// current snapshot; committed makes a complete snapshot current. Cache is
// written only after the transaction commits.
func (s *Store) Commit(ctx context.Context, opt CommitOptions) (*CommitResult, error) {
	if opt.Run == nil {
		if opt.Cache != nil {
			return nil, errors.New("a cache write needs an ingest run")
		}
		if err := s.PutRecords(ctx, opt.Records); err != nil {
			return nil, err
		}
		return &CommitResult{}, nil
	}
	if err := validateRun(opt.Run); err != nil {
		return nil, err
	}
	rows := make([]recordRow, 0, len(opt.Records))
	var snapshot *records.Snapshot
	for _, value := range opt.Records {
		if _, ok := value.(*records.CacheEntry); ok {
			return nil, errors.New("cache entries use PutCache, not Commit records")
		}
		if _, ok := value.(*records.Bundle); ok {
			return nil, errors.New("a bundle header is not a stored record")
		}
		if opt.Run.SnapshotID != "" {
			switch rec := value.(type) {
			case *records.Observation:
				if rec.SnapshotID == "" && rec.SourceReleaseID == opt.Run.SourceReleaseID {
					copy := *rec
					copy.SnapshotID = opt.Run.SnapshotID
					value = &copy
				}
			case *records.Fact:
				if rec.SnapshotID == "" && rec.SourceReleaseID == opt.Run.SourceReleaseID {
					copy := *rec
					copy.SnapshotID = opt.Run.SnapshotID
					value = &copy
				}
			}
		}
		if snap, ok := value.(*records.Snapshot); ok {
			copy := *snap
			s.applySnapshotPolicy(ctx, &copy)
			value = &copy
		}
		row, err := encode(value)
		if err != nil {
			return nil, err
		}
		if snap, ok := value.(*records.Snapshot); ok {
			if snapshot != nil {
				return nil, errors.New("one refresh may name at most one snapshot")
			}
			snapshot = snap
		}
		rows = append(rows, row)
	}
	if opt.Run.Status == "failed" {
		if len(rows) != 0 {
			return nil, errors.New("a failed refresh commits no records; keep the old snapshot")
		}
		if opt.Cache != nil {
			return nil, errors.New("a failed refresh writes no cache success")
		}
	} else {
		if opt.Run.SnapshotID != "" {
			if snapshot == nil || snapshot.ID != opt.Run.SnapshotID {
				return nil, fmt.Errorf("snapshot %s named by the run is not in the transaction", opt.Run.SnapshotID)
			}
			if opt.Run.Status == "committed" && snapshot.Status != "complete" {
				return nil, errors.New("a committed run needs a complete snapshot")
			}
			if opt.Run.Status == "partial" && snapshot.Status != "partial" {
				return nil, errors.New("a partial run needs a partial snapshot")
			}
		} else if snapshot != nil {
			return nil, errors.New("a snapshot needs the run's snapshot_id")
		}
	}
	for ref, data := range opt.Blobs {
		if !blob.ValidRef(ref) {
			return nil, fmt.Errorf("blob map key %q is not a content-addressed reference", ref)
		}
		_, written, err := s.blobs.Put(data)
		if err != nil {
			return nil, err
		}
		if written != ref {
			return nil, fmt.Errorf("blob bytes do not match reference %s", ref)
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := insertRows(ctx, tx, rows, s.now()); err != nil {
		return nil, err
	}
	runRow, err := encode(opt.Run)
	if err != nil {
		return nil, err
	}
	if err := insertRows(ctx, tx, []recordRow{runRow}, s.now()); err != nil {
		return nil, err
	}
	if err := s.updateState(ctx, tx, opt.Run, snapshot); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	result := &CommitResult{}
	if opt.Cache != nil {
		writer := opt.CacheWriter
		if writer == nil {
			writer = s
		}
		if err := writer.PutCache(ctx, opt.Cache, opt.CacheBody); err != nil {
			result.CacheErr = err
		}
	}
	return result, nil
}

func validateRun(run *records.IngestRun) error {
	if run.Kind != records.KindIngestRun {
		return errors.New("run is not a sources-ingest-run record")
	}
	for _, problem := range records.Validate(run) {
		if problem.Level == records.LevelError {
			return fmt.Errorf("run: %s: %s", problem.Field, problem.Message)
		}
	}
	return nil
}
