package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	"github.com/astr4liteEx/sources/internal/records"
)

// PutSubject stores one inventory identity snapshot. A changed revision is a
// new snapshot: the previous row moves to subject_history and the records row
// is replaced. The same revision with different content is refused, so a
// subject revision cannot be silently rewritten.
func (s *Store) PutSubject(ctx context.Context, subject *records.Subject) error {
	if subject == nil || subject.Kind != records.KindSubject {
		return errors.New("not a sources-subject record")
	}
	for _, problem := range records.Validate(subject) {
		if problem.Level == records.LevelError {
			return fmt.Errorf("subject: %s: %s", problem.Field, problem.Message)
		}
	}
	body, err := json.Marshal(subject)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var existing []byte
	err = tx.QueryRowContext(ctx, "SELECT body FROM records WHERE kind=? AND id=?",
		records.KindSubject, subject.ID).Scan(&existing)
	if errors.Is(err, sql.ErrNoRows) {
		if err := insertRows(ctx, tx, []recordRow{{kind: subject.Kind, id: subject.ID, body: body}}, s.now()); err != nil {
			return err
		}
		return tx.Commit()
	}
	if err != nil {
		return err
	}
	if string(existing) == string(body) {
		return tx.Commit()
	}
	var previous records.Subject
	if err := json.Unmarshal(existing, &previous); err != nil {
		return err
	}
	if previous.Revision == subject.Revision {
		return fmt.Errorf("subject %s revision %s already exists with different content", subject.ID, subject.Revision)
	}
	now := s.now().UTC().Format(timeRFC3339)
	if _, err := tx.ExecContext(ctx,
		"INSERT OR IGNORE INTO subject_history(subject_id,revision,body,created_at) VALUES(?,?,?,?)",
		previous.ID, previous.Revision, existing, now); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		"UPDATE records SET body=?, created_at=? WHERE kind=? AND id=?",
		body, now, records.KindSubject, subject.ID); err != nil {
		return err
	}
	return tx.Commit()
}

const timeRFC3339 = "2006-01-02T15:04:05Z07:00"

// Subjects returns every current inventory identity snapshot in id order.
func (s *Store) Subjects(ctx context.Context) ([]records.Subject, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT body FROM records WHERE kind=? ORDER BY id", records.KindSubject)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []records.Subject
	for rows.Next() {
		var body []byte
		if err := rows.Scan(&body); err != nil {
			return nil, err
		}
		var subject records.Subject
		if err := json.Unmarshal(body, &subject); err != nil {
			return nil, err
		}
		out = append(out, subject)
	}
	return out, rows.Err()
}

// Subject returns one current inventory identity snapshot.
func (s *Store) Subject(ctx context.Context, id string) (*records.Subject, error) {
	body, ok, err := s.recordBody(ctx, records.KindSubject, id)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, sql.ErrNoRows
	}
	var subject records.Subject
	if err := json.Unmarshal(body, &subject); err != nil {
		return nil, err
	}
	return &subject, nil
}

// SubjectHistory returns revisions that a later PutSubject replaced, oldest
// first. The current record is not included.
func (s *Store) SubjectHistory(ctx context.Context, id string) ([]records.Subject, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT body FROM subject_history WHERE subject_id=? ORDER BY created_at, revision", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []records.Subject
	for rows.Next() {
		var body []byte
		if err := rows.Scan(&body); err != nil {
			return nil, err
		}
		var subject records.Subject
		if err := json.Unmarshal(body, &subject); err != nil {
			return nil, err
		}
		out = append(out, subject)
	}
	return out, rows.Err()
}

// Aliases returns alias records in stored order. includeWithdrawn keeps the
// withdrawal audit rows. ActiveAliases applies the append-only withdrawal
// rule: an alias with a later withdrawn record of the same value is inactive.
func (s *Store) Aliases(ctx context.Context, subjectID string, includeWithdrawn bool) ([]records.SubjectAlias, error) {
	query := "SELECT body FROM records WHERE kind=?"
	args := []any{records.KindSubjectAlias}
	if subjectID != "" {
		query += " AND json_extract(body,'$.subject_id')=?"
		args = append(args, subjectID)
	}
	query += " ORDER BY seq"
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []records.SubjectAlias
	for rows.Next() {
		var body []byte
		if err := rows.Scan(&body); err != nil {
			return nil, err
		}
		var alias records.SubjectAlias
		if err := json.Unmarshal(body, &alias); err != nil {
			return nil, err
		}
		if !includeWithdrawn && alias.Status != "active" {
			continue
		}
		out = append(out, alias)
	}
	return out, rows.Err()
}

// Alias returns one alias record by id.
func (s *Store) Alias(ctx context.Context, id string) (*records.SubjectAlias, error) {
	body, ok, err := s.recordBody(ctx, records.KindSubjectAlias, id)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, sql.ErrNoRows
	}
	var alias records.SubjectAlias
	if err := json.Unmarshal(body, &alias); err != nil {
		return nil, err
	}
	return &alias, nil
}

// ActiveAliases returns aliases that are still active after applying every
// withdrawn record for the same subject, alias text and kind.
func (s *Store) ActiveAliases(ctx context.Context, subjectID string) ([]records.SubjectAlias, error) {
	all, err := s.Aliases(ctx, subjectID, true)
	if err != nil {
		return nil, err
	}
	withdrawn := map[string]bool{}
	for _, alias := range all {
		if alias.Status == "withdrawn" {
			withdrawn[aliasKey(alias)] = true
		}
	}
	var out []records.SubjectAlias
	for _, alias := range all {
		if alias.Status != "active" || withdrawn[aliasKey(alias)] {
			continue
		}
		out = append(out, alias)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func aliasKey(alias records.SubjectAlias) string {
	return alias.SubjectID + "\x00" + alias.AliasKind + "\x00" + alias.Alias
}

// SourceEntities returns entities from one source release, or all entities
// when releaseID is empty.
func (s *Store) SourceEntities(ctx context.Context, releaseID string) ([]records.SourceEntity, error) {
	query := "SELECT body FROM records WHERE kind=?"
	args := []any{records.KindSourceEntity}
	if releaseID != "" {
		query += " AND json_extract(body,'$.source_release_id')=?"
		args = append(args, releaseID)
	}
	query += " ORDER BY id"
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []records.SourceEntity
	for rows.Next() {
		var body []byte
		if err := rows.Scan(&body); err != nil {
			return nil, err
		}
		var entity records.SourceEntity
		if err := json.Unmarshal(body, &entity); err != nil {
			return nil, err
		}
		out = append(out, entity)
	}
	return out, rows.Err()
}

// SourceReleases returns installed source releases in install order.
func (s *Store) SourceReleases(ctx context.Context) ([]records.SourceRelease, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT body FROM records WHERE kind=? ORDER BY seq", records.KindSourceRelease)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []records.SourceRelease
	for rows.Next() {
		var body []byte
		if err := rows.Scan(&body); err != nil {
			return nil, err
		}
		var release records.SourceRelease
		if err := json.Unmarshal(body, &release); err != nil {
			return nil, err
		}
		out = append(out, release)
	}
	return out, rows.Err()
}

// MatchQuery filters match history or its current derived view.
type MatchQuery struct {
	SubjectID       string
	Status          string
	SourceReleaseID string
	// Current hides a match that a later match names with supersedes.
	Current bool
}

// Matches returns match records in stored order, or the current view when
// Current is set.
func (s *Store) Matches(ctx context.Context, query MatchQuery) ([]records.Match, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT body FROM records WHERE kind=? ORDER BY seq", records.KindMatch)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var all []records.Match
	for rows.Next() {
		var body []byte
		if err := rows.Scan(&body); err != nil {
			return nil, err
		}
		var match records.Match
		if err := json.Unmarshal(body, &match); err != nil {
			return nil, err
		}
		all = append(all, match)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	superseded := map[string]bool{}
	for _, match := range all {
		if match.Supersedes != "" {
			superseded[match.Supersedes] = true
		}
	}
	var out []records.Match
	for _, match := range all {
		if query.Current && superseded[match.ID] {
			continue
		}
		if query.SubjectID != "" && match.SubjectID != query.SubjectID {
			continue
		}
		if query.Status != "" && match.Status != query.Status {
			continue
		}
		if query.SourceReleaseID != "" && matchSourceRelease(match) != query.SourceReleaseID {
			continue
		}
		out = append(out, match)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].SubjectID != out[j].SubjectID {
			return out[i].SubjectID < out[j].SubjectID
		}
		left, right := matchSourceRelease(out[i]), matchSourceRelease(out[j])
		if left != right {
			return left < right
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// Match returns one match record, including a superseded history row.
func (s *Store) Match(ctx context.Context, id string) (*records.Match, error) {
	body, ok, err := s.recordBody(ctx, records.KindMatch, id)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, sql.ErrNoRows
	}
	var match records.Match
	if err := json.Unmarshal(body, &match); err != nil {
		return nil, err
	}
	return &match, nil
}

// matchSourceRelease reads the x-source_release_id extension that generated
// matches carry, so the queue can group them without opening the entity.
func matchSourceRelease(match records.Match) string {
	value, ok := match.Extra["x-source_release_id"]
	if !ok {
		return ""
	}
	var id string
	if err := json.Unmarshal(value, &id); err != nil {
		return ""
	}
	return id
}

// Conflicts returns conflict records, optionally for one subject. Current
// hides a conflict superseded by a resolution record.
func (s *Store) Conflicts(ctx context.Context, subjectID string, current bool) ([]records.Conflict, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT body FROM records WHERE kind=? ORDER BY seq", records.KindConflict)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var all []records.Conflict
	for rows.Next() {
		var body []byte
		if err := rows.Scan(&body); err != nil {
			return nil, err
		}
		var conflict records.Conflict
		if err := json.Unmarshal(body, &conflict); err != nil {
			return nil, err
		}
		all = append(all, conflict)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	superseded := map[string]bool{}
	for _, conflict := range all {
		if conflict.Supersedes != "" {
			superseded[conflict.Supersedes] = true
		}
	}
	var out []records.Conflict
	for _, conflict := range all {
		if current && superseded[conflict.ID] {
			continue
		}
		if subjectID != "" && conflict.SubjectID != subjectID {
			continue
		}
		out = append(out, conflict)
	}
	return out, nil
}

// Conflict returns one conflict record.
func (s *Store) Conflict(ctx context.Context, id string) (*records.Conflict, error) {
	body, ok, err := s.recordBody(ctx, records.KindConflict, id)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, sql.ErrNoRows
	}
	var conflict records.Conflict
	if err := json.Unmarshal(body, &conflict); err != nil {
		return nil, err
	}
	return &conflict, nil
}

// SourceEntity returns one source entity by id.
func (s *Store) SourceEntity(ctx context.Context, id string) (*records.SourceEntity, error) {
	body, ok, err := s.recordBody(ctx, records.KindSourceEntity, id)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, sql.ErrNoRows
	}
	var entity records.SourceEntity
	if err := json.Unmarshal(body, &entity); err != nil {
		return nil, err
	}
	return &entity, nil
}
