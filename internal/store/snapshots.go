package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/astr4liteEx/sources/internal/records"
	"github.com/astr4liteEx/sources/internal/schema"
)

// Snapshots returns one source release's snapshot history, oldest first.
func (s *Store) Snapshots(ctx context.Context, sourceReleaseID string) ([]records.Snapshot, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT body FROM records WHERE kind=? ORDER BY seq", records.KindSnapshot)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []records.Snapshot
	for rows.Next() {
		var body []byte
		if err := rows.Scan(&body); err != nil {
			return nil, err
		}
		var snapshot records.Snapshot
		if err := json.Unmarshal(body, &snapshot); err != nil {
			return nil, err
		}
		if sourceReleaseID == "" || snapshot.SourceReleaseID == sourceReleaseID {
			out = append(out, snapshot)
		}
	}
	return out, rows.Err()
}

// Snapshot returns one immutable snapshot record.
func (s *Store) Snapshot(ctx context.Context, id string) (*records.Snapshot, error) {
	body, ok, err := s.recordBody(ctx, records.KindSnapshot, id)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, sql.ErrNoRows
	}
	var snapshot records.Snapshot
	if err := json.Unmarshal(body, &snapshot); err != nil {
		return nil, err
	}
	return &snapshot, nil
}

// CurrentSnapshot returns the explicit current snapshot pointer for a source
// release. It never guesses "latest".
func (s *Store) CurrentSnapshot(ctx context.Context, sourceReleaseID string) (*records.Snapshot, error) {
	state, err := s.State(ctx, sourceReleaseID)
	if err != nil {
		return nil, err
	}
	if state.CurrentSnapshotID == "" {
		return nil, nil
	}
	return s.Snapshot(ctx, state.CurrentSnapshotID)
}

// PinSnapshot keeps one snapshot past normal retention. A pin is local state;
// a repeated pin with a different owner updates the owner.
func (s *Store) PinSnapshot(ctx context.Context, id, owner string) error {
	if _, err := s.Snapshot(ctx, id); err != nil {
		return err
	}
	if owner == "" {
		owner = "manual"
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO snapshot_pins(snapshot_id,owner,pinned_at) VALUES(?,?,?)
ON CONFLICT(snapshot_id) DO UPDATE SET owner=excluded.owner, pinned_at=excluded.pinned_at`,
		id, owner, s.now().UTC().Format(time.RFC3339))
	return err
}

// SnapshotPinned reports whether a snapshot has a pin.
func (s *Store) SnapshotPinned(ctx context.Context, id string) (bool, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM snapshot_pins WHERE snapshot_id=?", id).Scan(&count); err != nil {
		return false, err
	}
	return count > 0, nil
}

// PruneSnapshots removes only unpinned, non-current snapshots whose retention
// has passed. It never rewrites a snapshot or touches facts. The old record is
// deleted as retention allows, which is different from an in-place update.
func (s *Store) PruneSnapshots(ctx context.Context, sourceReleaseID string, now time.Time) ([]string, error) {
	snapshots, err := s.Snapshots(ctx, sourceReleaseID)
	if err != nil {
		return nil, err
	}
	state, stateErr := s.State(ctx, sourceReleaseID)
	if stateErr != nil && !errors.Is(stateErr, sql.ErrNoRows) {
		return nil, stateErr
	}
	var removed []string
	for i := range snapshots {
		snapshot := snapshots[i]
		if stateErr == nil && snapshot.ID == state.CurrentSnapshotID {
			continue
		}
		pinned, err := s.SnapshotPinned(ctx, snapshot.ID)
		if err != nil {
			return nil, err
		}
		if pinned || snapshot.RetentionUntil == "" {
			continue
		}
		until, ok := schema.TimeValue(snapshot.RetentionUntil)
		if !ok || now.Before(until) {
			continue
		}
		result, err := s.db.ExecContext(ctx, "DELETE FROM records WHERE kind=? AND id=?", records.KindSnapshot, snapshot.ID)
		if err != nil {
			return nil, err
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return nil, err
		}
		if affected > 0 {
			removed = append(removed, snapshot.ID)
		}
	}
	return removed, nil
}
