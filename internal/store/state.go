package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/astr4liteEx/sources/internal/records"
)

// updateState records the outcome of one refresh transaction. A failed or
// partial refresh marks the source stale and keeps the previous current
// snapshot; only a committed complete snapshot moves the pointer.
func (s *Store) updateState(ctx context.Context, tx *sql.Tx, run *records.IngestRun, snapshot *records.Snapshot) error {
	now := s.now().UTC().Format(time.RFC3339)
	var current, sourceID string
	err := tx.QueryRowContext(ctx,
		"SELECT current_snapshot_id, source_id FROM source_state WHERE source_release_id=?",
		run.SourceReleaseID).Scan(&current, &sourceID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if sourceID == "" {
		sourceID = ""
	}
	stale, reason, previous := 0, "", current
	switch run.Status {
	case "failed":
		stale, reason = 1, "refresh failed: "+run.ID
	case "partial":
		stale, reason = 1, "refresh partial: "+run.ID
	case "committed":
		if snapshot != nil && snapshot.Status == "complete" {
			previous, current = current, snapshot.ID
		} else if snapshot != nil {
			stale, reason = 1, "committed run names a non-complete snapshot: "+run.ID
		}
	}
	_, err = tx.ExecContext(ctx, `
INSERT INTO source_state(source_release_id,source_id,stale,stale_reason,current_snapshot_id,previous_snapshot_id,updated_at)
VALUES(?,?,?,?,?,?,?)
ON CONFLICT(source_release_id) DO UPDATE SET
  stale=excluded.stale,
  stale_reason=excluded.stale_reason,
  current_snapshot_id=excluded.current_snapshot_id,
  previous_snapshot_id=excluded.previous_snapshot_id,
  updated_at=excluded.updated_at,
  source_id=CASE WHEN excluded.source_id<>'' THEN excluded.source_id ELSE source_state.source_id END`,
		run.SourceReleaseID, sourceID, stale, reason, current, previous, now)
	return err
}

// SourceState is one source release's local stale and snapshot pointer state.
type SourceState struct {
	SourceReleaseID    string
	Stale              bool
	StaleReason        string
	CurrentSnapshotID  string
	PreviousSnapshotID string
	UpdatedAt          string
}

// State returns a source release's local state.
func (s *Store) State(ctx context.Context, sourceReleaseID string) (*SourceState, error) {
	var state SourceState
	var stale int
	err := s.db.QueryRowContext(ctx, `
SELECT source_release_id, stale, stale_reason, current_snapshot_id, previous_snapshot_id, updated_at
FROM source_state WHERE source_release_id=?`, sourceReleaseID).Scan(
		&state.SourceReleaseID, &stale, &state.StaleReason,
		&state.CurrentSnapshotID, &state.PreviousSnapshotID, &state.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("source release %s has no state: %w", sourceReleaseID, sql.ErrNoRows)
	}
	if err != nil {
		return nil, err
	}
	state.Stale = stale != 0
	return &state, nil
}
