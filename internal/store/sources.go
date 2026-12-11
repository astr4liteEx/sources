package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/astr4liteEx/sources/internal/records"
)

// SourceDefinition returns one installed source definition by source id.
func (s *Store) SourceDefinition(ctx context.Context, id string) (*records.SourceDefinition, error) {
	body, ok, err := s.recordBody(ctx, records.KindSourceDefinition, id)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("source definition %s: %w", id, sql.ErrNoRows)
	}
	var definition records.SourceDefinition
	if err := json.Unmarshal(body, &definition); err != nil {
		return nil, err
	}
	return &definition, nil
}

// SourceDefinitions returns installed definitions in install order.
func (s *Store) SourceDefinitions(ctx context.Context) ([]records.SourceDefinition, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT body FROM records WHERE kind=? ORDER BY seq", records.KindSourceDefinition)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []records.SourceDefinition
	for rows.Next() {
		var body []byte
		if err := rows.Scan(&body); err != nil {
			return nil, err
		}
		var definition records.SourceDefinition
		if err := json.Unmarshal(body, &definition); err != nil {
			return nil, err
		}
		out = append(out, definition)
	}
	return out, rows.Err()
}

// RemoveSource removes definitions and releases that have no stored
// provenance. Facts, raw observations, entities, snapshots or runs keep the
// install: they name the release, and deleting it would orphan history. A
// built-in origin is never removable here.
func (s *Store) RemoveSource(ctx context.Context, sourceID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var releases int
	if err := tx.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM records WHERE kind=? AND json_extract(body,'$.source_id')=?",
		records.KindSourceRelease, sourceID).Scan(&releases); err != nil {
		return err
	}
	if releases == 0 {
		return fmt.Errorf("source %s is not installed", sourceID)
	}
	var builtin int
	if err := tx.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM records WHERE kind=? AND json_extract(body,'$.source_id')=? AND json_extract(body,'$.origin')='built-in'",
		records.KindSourceRelease, sourceID).Scan(&builtin); err != nil {
		return err
	}
	if builtin > 0 {
		return fmt.Errorf("source %s has a built-in release and cannot be removed", sourceID)
	}
	var provenance int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM records
		WHERE kind IN (?,?,?,?,?,?)
		AND json_extract(body,'$.source_release_id') IN (
			SELECT id FROM records WHERE kind=? AND json_extract(body,'$.source_id')=?
		)`,
		records.KindRawObservation, records.KindSourceEntity, records.KindObservation,
		records.KindFact, records.KindSnapshot, records.KindIngestRun,
		records.KindSourceRelease, sourceID).Scan(&provenance); err != nil {
		return err
	}
	if provenance > 0 {
		return fmt.Errorf("source %s has stored provenance; keep the install and delete the pack file to stop using it", sourceID)
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM cache_entries WHERE source_id=?", sourceID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM source_state WHERE source_release_id IN (
		SELECT id FROM records WHERE kind=? AND json_extract(body,'$.source_id')=?)`,
		records.KindSourceRelease, sourceID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		"DELETE FROM records WHERE kind IN (?,?) AND json_extract(body,'$.source_id')=?",
		records.KindSourceDefinition, records.KindSourceRelease, sourceID); err != nil {
		return err
	}
	return tx.Commit()
}
