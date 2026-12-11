package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/astr4liteEx/sources/internal/policy"
	"github.com/astr4liteEx/sources/internal/records"
	"github.com/astr4liteEx/sources/internal/schema"
)

// Freshness is the derived stale marker for one fact. It is never written
// back into the append-only record.
type Freshness struct {
	Stale        bool
	RefreshDueAt string
	Refresh      time.Duration
}

// FactFreshness applies the source release's refresh interval, with the
// predicate override when one exists, to the fact's source assertion time.
// A missing release or an unparseable assertion time leaves the fact
// unmarked rather than inventing a stale answer.
func (s *Store) FactFreshness(ctx context.Context, fact *records.Fact, now time.Time) (Freshness, error) {
	release, err := s.SourceRelease(ctx, fact.SourceReleaseID)
	if errors.Is(err, sql.ErrNoRows) {
		return Freshness{}, nil
	}
	if err != nil {
		return Freshness{}, err
	}
	resolved := policy.Resolve(release.Policy, fact.Predicate)
	asserted, ok := schema.TimeValue(fact.AsOf)
	if !ok {
		asserted, ok = schema.TimeValue(fact.Provenance.FetchedAt)
	}
	if !ok {
		return Freshness{Refresh: resolved.Refresh}, nil
	}
	due := asserted.Add(resolved.Refresh)
	return Freshness{
		Stale:        !now.Before(due),
		RefreshDueAt: due.UTC().Format(time.RFC3339),
		Refresh:      resolved.Refresh,
	}, nil
}

// SourceRelease returns one installed release record.
func (s *Store) SourceRelease(ctx context.Context, id string) (*records.SourceRelease, error) {
	body, ok, err := s.recordBody(ctx, records.KindSourceRelease, id)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("source release %s: %w", id, sql.ErrNoRows)
	}
	var release records.SourceRelease
	if err := json.Unmarshal(body, &release); err != nil {
		return nil, err
	}
	return &release, nil
}

// applySnapshotPolicy fills the source assertion time and retention window a
// snapshot did not state. Retention is per source and never applies to a
// pinned snapshot at prune time.
func (s *Store) applySnapshotPolicy(ctx context.Context, snapshot *records.Snapshot) {
	if snapshot.AsOf == "" {
		switch {
		case snapshot.GeneratedAt != "":
			snapshot.AsOf = snapshot.GeneratedAt
		case snapshot.FetchedAt != "":
			snapshot.AsOf = snapshot.FetchedAt
		}
	}
	if snapshot.RetentionUntil != "" {
		return
	}
	release, err := s.SourceRelease(ctx, snapshot.SourceReleaseID)
	if err != nil {
		return
	}
	days := policy.Resolve(release.Policy, "").RetainDays
	fetched, ok := schema.TimeValue(snapshot.FetchedAt)
	if !ok || days <= 0 {
		return
	}
	snapshot.RetentionUntil = fetched.Add(time.Duration(days) * 24 * time.Hour).UTC().Format(time.RFC3339)
}
