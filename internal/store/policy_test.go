package store

import (
	"context"
	"testing"
	"time"

	"github.com/astr4liteEx/sources/internal/policy"
)

func TestPolicyDefaultsAndOverrides(t *testing.T) {
	release := testRelease()
	base := policy.Resolve(release.Policy, "")
	if base.TTL != 15*time.Minute || base.NegativeTTL != 5*time.Minute || base.Store != "fact" {
		t.Fatalf("base policy = %+v", base)
	}
	eol := policy.Resolve(release.Policy, "eol_date")
	if eol.TTL != time.Minute || eol.Refresh != 7*24*time.Hour {
		t.Fatalf("eol override = %+v", eol)
	}
	if eol.Store != "fact" || eol.Offline {
		t.Fatalf("unset override changed source policy: %+v", eol)
	}
}

func TestSnapshotPolicyDefaultsAndFactFreshness(t *testing.T) {
	s := fixedStore(t)
	ctx := context.Background()
	release := testRelease()
	if err := s.PutRecords(ctx, baseRecords()); err != nil {
		t.Fatal(err)
	}
	snapshot := testSnapshot("snap-policy", release.ID, "complete")
	snapshot.RetentionUntil = ""
	if _, err := s.Commit(ctx, CommitOptions{
		Records: []any{snapshot}, Run: testRun("run-policy", release.ID, "snap-policy", "committed"),
	}); err != nil {
		t.Fatal(err)
	}
	stored, err := s.Snapshot(ctx, "snap-policy")
	if err != nil {
		t.Fatal(err)
	}
	if stored.AsOf != stored.GeneratedAt || stored.RetentionUntil != "2027-03-11T00:00:00Z" {
		t.Fatalf("snapshot defaults = %+v", stored)
	}
	fact := testFact("fact-policy", release.ID, "", "2025-01-01", "2030-01-01")
	if err := s.PutRecords(ctx, []any{fact}); err != nil {
		t.Fatal(err)
	}
	fresh, err := s.FactFreshness(ctx, fact, time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if !fresh.Stale || fresh.Refresh != 7*24*time.Hour || fresh.RefreshDueAt != "2025-01-08T00:00:00Z" {
		t.Fatalf("freshness = %+v", fresh)
	}
	missing := testFact("fact-missing-release", "srel-absent", "", "2025-01-01", "2030-01-01")
	fresh, err = s.FactFreshness(ctx, missing, time.Now())
	if err != nil || fresh.RefreshDueAt != "" || fresh.Stale {
		t.Fatalf("missing release freshness = %+v, %v", fresh, err)
	}
}
