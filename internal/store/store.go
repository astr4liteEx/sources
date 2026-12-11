// Package store owns the local durable source store: one SQLite file, WAL,
// transactions and content-addressed raw blobs. It keeps source definitions,
// releases, entities, raw observations, observations, subjects, facts,
// matches, conflicts, snapshots, ingest runs and request-cache entries with
// their provenance and history. Facts and observations are append-only;
// "current" is a derived view. The SQLite driver is pure Go so the static
// CGO-free build keeps working.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"

	_ "modernc.org/sqlite"

	"github.com/astr4liteEx/sources/internal/blob"
	"github.com/astr4liteEx/sources/internal/jsonx"
	"github.com/astr4liteEx/sources/internal/records"
)

// SchemaVersion is the local store schema. A migration appends a version; it
// never rewrites an applied migration.
const SchemaVersion = 2

// File names inside one data directory.
const (
	DBFile    = "sources.sqlite"
	BlobDir   = "blobs"
	LockFile  = "sources.lock"
	DirMode   = 0o700
	FileMode  = 0o600
	MaxBundle = 1 << 30
)

// Store is one opened local store. A writer holds the advisory lock until
// Close; readers use SQLite WAL and require no lock.
type Store struct {
	db      *sql.DB
	dir     string
	blobs   blob.Writer
	lock    *os.File
	writer  bool
	nowFunc func() time.Time
}

// Open opens (or creates) the store without the writer lock.
func Open(dir string) (*Store, error) { return open(dir, false) }

// OpenWriter opens the store and takes the one-writer advisory lock. A second
// writer fails immediately instead of waiting forever.
func OpenWriter(dir string) (*Store, error) { return open(dir, true) }

func open(dir string, writer bool) (*Store, error) {
	if dir == "" {
		return nil, errors.New("store directory is required")
	}
	if err := os.MkdirAll(dir, DirMode); err != nil {
		return nil, err
	}
	if err := os.Chmod(dir, DirMode); err != nil {
		return nil, err
	}
	dbPath := filepath.Join(dir, DBFile)
	if _, err := os.Stat(dbPath); errors.Is(err, os.ErrNotExist) {
		file, err := os.OpenFile(dbPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, FileMode)
		if err != nil {
			return nil, err
		}
		_ = file.Close()
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db, dir: dir, blobs: blob.Writer{Root: filepath.Join(dir, BlobDir)}, nowFunc: time.Now}
	if err := s.configure(); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	if writer {
		lock, err := os.OpenFile(filepath.Join(dir, LockFile), os.O_CREATE|os.O_RDWR, FileMode)
		if err != nil {
			_ = db.Close()
			return nil, err
		}
		if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			_ = lock.Close()
			_ = db.Close()
			return nil, fmt.Errorf("store %s is already open for writing", dir)
		}
		s.lock = lock
		s.writer = true
	}
	if err := os.Chmod(dbPath, FileMode); err != nil {
		_ = s.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) configure() error {
	for _, pragma := range []string{
		"PRAGMA journal_mode=WAL",
		"PRAGMA synchronous=FULL",
		"PRAGMA busy_timeout=5000",
		"PRAGMA foreign_keys=ON",
	} {
		if _, err := s.db.Exec(pragma); err != nil {
			return fmt.Errorf("%s: %w", pragma, err)
		}
	}
	return nil
}

func (s *Store) migrate() error {
	var current int
	if err := s.db.QueryRow("SELECT COALESCE(MAX(version),0) FROM schema_migrations").Scan(&current); err != nil {
		// A fresh database has no table yet.
		current = 0
	}
	if current > SchemaVersion {
		return fmt.Errorf("store schema version %d is newer than this tool's %d", current, SchemaVersion)
	}
	if current == SchemaVersion {
		return nil
	}
	tx, err := s.db.BeginTx(context.Background(), nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY,
		applied_at TEXT NOT NULL
	)`); err != nil {
		return err
	}
	for version := current + 1; version <= SchemaVersion; version++ {
		sqlText, ok := migrations[version]
		if !ok {
			return fmt.Errorf("missing migration %d", version)
		}
		if _, err := tx.Exec(sqlText); err != nil {
			return fmt.Errorf("migration %d: %w", version, err)
		}
		if _, err := tx.Exec("INSERT INTO schema_migrations(version, applied_at) VALUES(?,?)",
			version, s.nowFunc().UTC().Format(time.RFC3339)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// migrations is append-only. A new schema version adds one entry and never
// changes an earlier one.
var migrations = map[int]string{
	1: `
CREATE TABLE records (
  seq INTEGER PRIMARY KEY AUTOINCREMENT,
  kind TEXT NOT NULL,
  id TEXT NOT NULL,
  body BLOB NOT NULL,
  created_at TEXT NOT NULL,
  UNIQUE(kind, id)
);
CREATE INDEX records_kind_seq ON records(kind, seq);
CREATE INDEX facts_subject_predicate ON records(
  json_extract(body, '$.subject_id'), json_extract(body, '$.predicate')
) WHERE kind = 'sources-fact';
CREATE INDEX facts_supersedes ON records(json_extract(body, '$.supersedes'))
  WHERE kind = 'sources-fact';
CREATE INDEX snapshots_source ON records(json_extract(body, '$.source_release_id'))
  WHERE kind = 'sources-snapshot';

CREATE VIEW current_facts AS
SELECT r.seq, r.id, r.body
FROM records r
WHERE r.kind = 'sources-fact'
  AND json_extract(r.body, '$.status') NOT IN ('superseded', 'rejected')
  AND NOT EXISTS (
    SELECT 1 FROM records n
    WHERE n.kind = 'sources-fact'
      AND json_extract(n.body, '$.supersedes') = r.id
  );

CREATE TRIGGER facts_no_update BEFORE UPDATE ON records
WHEN OLD.kind IN ('sources-fact', 'sources-observation', 'sources-raw-observation')
BEGIN SELECT RAISE(ABORT, 'append-only records cannot be updated'); END;
CREATE TRIGGER facts_no_delete BEFORE DELETE ON records
WHEN OLD.kind IN ('sources-fact', 'sources-observation', 'sources-raw-observation')
BEGIN SELECT RAISE(ABORT, 'append-only records cannot be deleted'); END;
CREATE TRIGGER snapshots_no_update BEFORE UPDATE ON records
WHEN OLD.kind = 'sources-snapshot'
BEGIN SELECT RAISE(ABORT, 'snapshots are immutable'); END;
CREATE TRIGGER runs_no_update BEFORE UPDATE ON records
WHEN OLD.kind = 'sources-ingest-run'
BEGIN SELECT RAISE(ABORT, 'ingest runs are immutable'); END;

CREATE TABLE source_state (
  source_release_id TEXT PRIMARY KEY,
  source_id TEXT NOT NULL DEFAULT '',
  stale INTEGER NOT NULL DEFAULT 0,
  stale_reason TEXT NOT NULL DEFAULT '',
  current_snapshot_id TEXT NOT NULL DEFAULT '',
  previous_snapshot_id TEXT NOT NULL DEFAULT '',
  updated_at TEXT NOT NULL
);

CREATE TABLE cache_entries (
  key TEXT PRIMARY KEY,
  source_id TEXT NOT NULL,
  source_release_id TEXT NOT NULL,
  query TEXT NOT NULL,
  request_sha256 TEXT NOT NULL,
  policy_hash TEXT NOT NULL,
  status TEXT NOT NULL,
  negative INTEGER NOT NULL DEFAULT 0,
  response_sha256 TEXT NOT NULL DEFAULT '',
  blob_ref TEXT NOT NULL DEFAULT '',
  fetched_at TEXT NOT NULL,
  expires_at TEXT NOT NULL,
  etag TEXT NOT NULL DEFAULT '',
  last_modified TEXT NOT NULL DEFAULT '',
  retry_after TEXT NOT NULL DEFAULT '',
  hit_count INTEGER NOT NULL DEFAULT 0,
  body BLOB NOT NULL
);
CREATE INDEX cache_source ON cache_entries(source_id, source_release_id);

CREATE TABLE source_pauses (
  source_id TEXT PRIMARY KEY,
  paused_until TEXT NOT NULL,
  reason TEXT NOT NULL DEFAULT '',
  updated_at TEXT NOT NULL
);

CREATE TABLE snapshot_pins (
  snapshot_id TEXT PRIMARY KEY,
  owner TEXT NOT NULL,
  pinned_at TEXT NOT NULL
);
`,
	2: `
CREATE TABLE subject_history (
  subject_id TEXT NOT NULL,
  revision TEXT NOT NULL,
  body BLOB NOT NULL,
  created_at TEXT NOT NULL,
  PRIMARY KEY(subject_id, revision)
);
`,
}

// Close releases the writer lock and the database.
func (s *Store) Close() error {
	if s == nil {
		return nil
	}
	var lockErr error
	if s.lock != nil {
		lockErr = syscall.Flock(int(s.lock.Fd()), syscall.LOCK_UN)
		if err := s.lock.Close(); err != nil && lockErr == nil {
			lockErr = err
		}
		s.lock = nil
	}
	if err := s.db.Close(); err != nil {
		return err
	}
	return lockErr
}

// Dir is the data directory this store opened.
func (s *Store) Dir() string { return s.dir }

// SchemaVersion reports the applied local schema version.
func (s *Store) SchemaVersion() (int, error) {
	var version int
	err := s.db.QueryRow("SELECT COALESCE(MAX(version),0) FROM schema_migrations").Scan(&version)
	return version, err
}

// BlobRoot is the content-addressed raw-payload directory.
func (s *Store) BlobRoot() string { return filepath.Join(s.dir, BlobDir) }

// SetClock replaces the clock for deterministic tests.
func (s *Store) SetClock(now func() time.Time) {
	if now != nil {
		s.nowFunc = now
	}
}

func (s *Store) now() time.Time { return s.nowFunc().UTC() }

// recordRow is one encoded wire record.
type recordRow struct {
	kind string
	id   string
	body []byte
}

// encode validates one typed record and returns its canonical bytes.
func encode(v any) (recordRow, error) {
	kinded, ok := v.(interface{ RecordKind() string })
	if !ok {
		return recordRow{}, fmt.Errorf("record %T does not name a kind", v)
	}
	body, err := jsonx.Marshal(v)
	if err != nil {
		return recordRow{}, err
	}
	var header struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &header); err != nil {
		return recordRow{}, err
	}
	if header.ID == "" {
		return recordRow{}, fmt.Errorf("record %T has no id", v)
	}
	for _, problem := range records.Validate(v) {
		if problem.Level == records.LevelError {
			return recordRow{}, fmt.Errorf("%s: %s", problem.Field, problem.Message)
		}
	}
	return recordRow{kind: kinded.RecordKind(), id: header.ID, body: body}, nil
}

// PutRecords stores records in one transaction. Duplicate ids with identical
// bytes are idempotent; a changed body is an error and rolls the whole batch
// back. Cache entries are disposable and use PutCache instead.
func (s *Store) PutRecords(ctx context.Context, values []any) error {
	rows := make([]recordRow, 0, len(values))
	for _, value := range values {
		if _, ok := value.(*records.CacheEntry); ok {
			return errors.New("cache entries use PutCache, not PutRecords")
		}
		if _, ok := value.(*records.Bundle); ok {
			return errors.New("a bundle header is not a stored record")
		}
		row, err := encode(value)
		if err != nil {
			return err
		}
		rows = append(rows, row)
	}
	return s.putRows(ctx, rows)
}

func (s *Store) putRows(ctx context.Context, rows []recordRow) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := insertRows(ctx, tx, rows, s.now()); err != nil {
		return err
	}
	return tx.Commit()
}

func insertRows(ctx context.Context, tx *sql.Tx, rows []recordRow, now time.Time) error {
	for _, row := range rows {
		result, err := tx.ExecContext(ctx,
			"INSERT OR IGNORE INTO records(kind,id,body,created_at) VALUES(?,?,?,?)",
			row.kind, row.id, row.body, now.UTC().Format(time.RFC3339))
		if err != nil {
			return err
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if affected == 1 {
			continue
		}
		var existing []byte
		if err := tx.QueryRowContext(ctx, "SELECT body FROM records WHERE kind=? AND id=?", row.kind, row.id).Scan(&existing); err != nil {
			return err
		}
		if string(existing) != string(row.body) {
			return fmt.Errorf("record %s %s already exists with different content", row.kind, row.id)
		}
	}
	return nil
}

// recordBody returns one stored record by kind and id.
func (s *Store) recordBody(ctx context.Context, kind, id string) ([]byte, bool, error) {
	var body []byte
	err := s.db.QueryRowContext(ctx, "SELECT body FROM records WHERE kind=? AND id=?", kind, id).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	return body, err == nil, err
}

// Counts returns the number of stored records per kind.
func (s *Store) Counts(ctx context.Context) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT kind, COUNT(*) FROM records GROUP BY kind ORDER BY kind")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := map[string]int{}
	for rows.Next() {
		var kind string
		var count int
		if err := rows.Scan(&kind, &count); err != nil {
			return nil, err
		}
		counts[kind] = count
	}
	return counts, rows.Err()
}
