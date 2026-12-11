package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/astr4liteEx/sources/internal/blob"
	"github.com/astr4liteEx/sources/internal/cache"
	"github.com/astr4liteEx/sources/internal/jsonx"
	"github.com/astr4liteEx/sources/internal/records"
	"github.com/astr4liteEx/sources/internal/schema"
)

// PutCache stores one disposable cache entry. A positive entry's body is
// written to the content-addressed blob directory and its hash must match.
// This method is the CacheWriter implementation; a failure here never rolls
// back a committed fact transaction.
func (s *Store) PutCache(ctx context.Context, entry *records.CacheEntry, body []byte) error {
	if entry == nil || entry.Kind != records.KindCacheEntry {
		return errors.New("not a sources-cache-entry record")
	}
	for _, problem := range records.Validate(entry) {
		if problem.Level == records.LevelError {
			return fmt.Errorf("cache entry: %s: %s", problem.Field, problem.Message)
		}
	}
	key, err := entry.Key.Digest()
	if err != nil {
		return err
	}
	if entry.Negative {
		if len(body) != 0 {
			return errors.New("a negative cache entry carries no body")
		}
	} else {
		if len(body) == 0 {
			return errors.New("a positive cache entry needs a body")
		}
		digest, ref, err := s.blobs.Put(body)
		if err != nil {
			return err
		}
		if entry.ResponseSHA256 != "" && entry.ResponseSHA256 != digest {
			return errors.New("cache body does not match response_sha256")
		}
		entry.ResponseSHA256 = digest
		entry.BlobRef = ref
	}
	query, err := jsonx.Marshal(entry.Key.Query)
	if err != nil {
		return err
	}
	encoded, err := jsonx.Marshal(entry)
	if err != nil {
		return err
	}
	negative := 0
	if entry.Negative {
		negative = 1
	}
	_, err = s.db.ExecContext(ctx, `
INSERT INTO cache_entries(key,source_id,source_release_id,query,request_sha256,policy_hash,status,negative,
  response_sha256,blob_ref,fetched_at,expires_at,etag,last_modified,retry_after,hit_count,body)
VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,0,?)
ON CONFLICT(key) DO UPDATE SET
  status=excluded.status, negative=excluded.negative,
  response_sha256=excluded.response_sha256, blob_ref=excluded.blob_ref,
  fetched_at=excluded.fetched_at, expires_at=excluded.expires_at,
  etag=excluded.etag, last_modified=excluded.last_modified,
  retry_after=excluded.retry_after, hit_count=0, body=excluded.body`,
		key, entry.Key.SourceID, entry.Key.SourceReleaseID, string(query),
		entry.Key.RequestSHA256, entry.Key.PolicyHash, entry.Status, negative,
		entry.ResponseSHA256, entry.BlobRef, entry.FetchedAt, entry.ExpiresAt,
		entry.ETag, entry.LastModified, entry.RetryAfter, encoded)
	return err
}

// GetCache returns a cache entry and its body, increments its hit count, and
// reports whether the key exists. A hit is mutable cache state, not a fact.
func (s *Store) GetCache(ctx context.Context, key string) (*records.CacheEntry, []byte, bool, error) {
	var (
		encoded, body []byte
		hitCount      int
	)
	err := s.db.QueryRowContext(ctx,
		"SELECT body, hit_count FROM cache_entries WHERE key=?", key).Scan(&encoded, &hitCount)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, false, nil
	}
	if err != nil {
		return nil, nil, false, err
	}
	var entry records.CacheEntry
	if err := json.Unmarshal(encoded, &entry); err != nil {
		return nil, nil, false, err
	}
	hitCount++
	entry.HitCount = hitCount
	if _, err := s.db.ExecContext(ctx, "UPDATE cache_entries SET hit_count=? WHERE key=?", hitCount, key); err != nil {
		return nil, nil, false, err
	}
	if entry.BlobRef != "" {
		body, err = blob.Get(s.BlobRoot(), entry.BlobRef)
		if err != nil {
			return nil, nil, false, err
		}
	}
	return &entry, body, true, nil
}

// CacheEntries returns the stored cache records without bodies.
func (s *Store) CacheEntries(ctx context.Context) ([]*records.CacheEntry, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT body FROM cache_entries ORDER BY fetched_at, key")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var entries []*records.CacheEntry
	for rows.Next() {
		var encoded []byte
		if err := rows.Scan(&encoded); err != nil {
			return nil, err
		}
		var entry records.CacheEntry
		if err := json.Unmarshal(encoded, &entry); err != nil {
			return nil, err
		}
		entries = append(entries, &entry)
	}
	return entries, rows.Err()
}

// ClearCache deletes only disposable cache entries. Facts, snapshots and
// provenance are untouched.
func (s *Store) ClearCache(ctx context.Context, expiredOnly bool, now time.Time) (int, error) {
	query := "DELETE FROM cache_entries"
	var args []any
	if expiredOnly {
		query += " WHERE expires_at < ?"
		args = append(args, now.UTC().Format(time.RFC3339))
	}
	result, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, err
	}
	return int(affected), nil
}

// VerifyCache checks entry shape, expiry and body hashes. Expiry is a warning;
// a corrupt or shape-invalid entry is an error.
func (s *Store) VerifyCache(ctx context.Context, now time.Time) ([]cache.Problem, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT body FROM cache_entries ORDER BY fetched_at, key")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var problems []cache.Problem
	for rows.Next() {
		var encoded []byte
		if err := rows.Scan(&encoded); err != nil {
			return nil, err
		}
		var entry records.CacheEntry
		if err := json.Unmarshal(encoded, &entry); err != nil {
			return nil, err
		}
		var body []byte
		if entry.BlobRef != "" {
			body, err = blob.Get(s.BlobRoot(), entry.BlobRef)
			if err != nil {
				problems = append(problems, cache.Problem{
					Key: entry.Key.SourceReleaseID, Rule: cache.RuleCacheHash,
					Level: "error", Message: "stored body is missing: " + err.Error(),
				})
				continue
			}
		}
		problems = append(problems, cache.Verify(&entry, body, now)...)
	}
	return problems, rows.Err()
}

// SetPause persists a source pause across runs so a Retry-After is not
// forgotten when the process exits.
func (s *Store) SetPause(ctx context.Context, sourceID string, until time.Time, reason string) error {
	if sourceID == "" {
		return errors.New("pause needs a source id")
	}
	if until.IsZero() {
		return errors.New("pause needs an end time")
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO source_pauses(source_id,paused_until,reason,updated_at) VALUES(?,?,?,?)
ON CONFLICT(source_id) DO UPDATE SET
  paused_until=excluded.paused_until, reason=excluded.reason, updated_at=excluded.updated_at`,
		sourceID, until.UTC().Format(time.RFC3339), reason, s.now().UTC().Format(time.RFC3339))
	return err
}

// PausedUntil returns an active persisted pause, if any.
func (s *Store) PausedUntil(ctx context.Context, sourceID string, now time.Time) (time.Time, bool, error) {
	var until, reason, updated string
	err := s.db.QueryRowContext(ctx,
		"SELECT paused_until, reason, updated_at FROM source_pauses WHERE source_id=?", sourceID).Scan(&until, &reason, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	parsed, ok := schema.TimeValue(until)
	if !ok || !now.Before(parsed) {
		return time.Time{}, false, nil
	}
	return parsed, true, nil
}

// PolicyHash returns the cache policy digest for a release.
func PolicyHash(policy records.SourcePolicy) (string, error) { return cache.PolicyHash(policy) }
