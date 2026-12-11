package store

import (
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"strings"
	"testing"
	"time"

	"github.com/astr4liteEx/sources/internal/records"
)

func TestSnapshotImmutabilityPartialAndRetention(t *testing.T) {
	s := fixedStore(t)
	ctx := context.Background()
	release := testRelease()
	if err := s.PutRecords(ctx, []any{release}); err != nil {
		t.Fatal(err)
	}
	commit := func(snapshot *records.Snapshot, run *records.IngestRun) {
		t.Helper()
		if _, err := s.Commit(ctx, CommitOptions{
			Records: []any{snapshot}, Run: run,
		}); err != nil {
			t.Fatalf("commit %s: %v", snapshot.ID, err)
		}
	}
	commit(testSnapshot("snap-zero", release.ID, "complete"), testRun("run-zero", release.ID, "snap-zero", "committed"))
	commit(testSnapshot("snap-one", release.ID, "complete"), testRun("run-one", release.ID, "snap-one", "committed"))
	if err := s.PinSnapshot(ctx, "snap-one", "report:r1"); err != nil {
		t.Fatal(err)
	}
	commit(testSnapshot("snap-two", release.ID, "complete"), testRun("run-two", release.ID, "snap-two", "committed"))
	current, err := s.CurrentSnapshot(ctx, release.ID)
	if err != nil || current == nil || current.ID != "snap-two" {
		t.Fatalf("current = %+v, %v", current, err)
	}
	if _, err := s.db.Exec("UPDATE records SET body='{}' WHERE kind=? AND id=?", records.KindSnapshot, "snap-two"); err == nil ||
		!strings.Contains(err.Error(), "immutable") {
		t.Fatalf("snapshot update error = %v", err)
	}
	removed, err := s.PruneSnapshots(ctx, release.ID, time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 || removed[0] != "snap-zero" {
		t.Fatalf("pruned = %v, want snap-zero only", removed)
	}
	for _, id := range []string{"snap-one", "snap-two"} {
		if _, err := s.Snapshot(ctx, id); err != nil {
			t.Fatalf("snapshot %s missing: %v", id, err)
		}
	}
	partial := testSnapshot("snap-three", release.ID, "partial")
	if _, err := s.Commit(ctx, CommitOptions{
		Records: []any{partial}, Run: testRun("run-three", release.ID, "snap-three", "partial"),
	}); err != nil {
		t.Fatal(err)
	}
	current, _ = s.CurrentSnapshot(ctx, release.ID)
	if current == nil || current.ID != "snap-two" {
		t.Fatalf("partial refresh replaced current: %+v", current)
	}
	state, err := s.State(ctx, release.ID)
	if err != nil || !state.Stale || !strings.Contains(state.StaleReason, "partial") {
		t.Fatalf("partial state = %+v, %v", state, err)
	}
	if _, err := s.Commit(ctx, CommitOptions{
		Run: testRun("run-four", release.ID, "", "failed"),
	}); err != nil {
		t.Fatal(err)
	}
	current, _ = s.CurrentSnapshot(ctx, release.ID)
	if current == nil || current.ID != "snap-two" {
		t.Fatalf("failed refresh replaced current: %+v", current)
	}
	state, _ = s.State(ctx, release.ID)
	if !state.Stale || !strings.Contains(state.StaleReason, "failed") {
		t.Fatalf("failed state = %+v", state)
	}
}

func TestFailedRunCommitsNoRecords(t *testing.T) {
	s := fixedStore(t)
	ctx := context.Background()
	if err := s.PutRecords(ctx, []any{testRelease()}); err != nil {
		t.Fatal(err)
	}
	_, err := s.Commit(ctx, CommitOptions{
		Records: []any{testSnapshot("snap-bad", "srel-test", "complete")},
		Run:     testRun("run-bad", "srel-test", "", "failed"),
	})
	if err == nil {
		t.Fatal("failed run accepted records")
	}
	if _, err := s.Snapshot(ctx, "snap-bad"); err == nil {
		t.Fatal("failed run stored a snapshot")
	}
}

func TestCommitLinksSnapshotToObservationsAndFacts(t *testing.T) {
	s := fixedStore(t)
	ctx := context.Background()
	release := testRelease()
	if err := s.PutRecords(ctx, baseRecords()); err != nil {
		t.Fatal(err)
	}
	observation := &records.Observation{
		Kind: records.KindObservation, SchemaVersion: 1, ID: "obs-link",
		SourceReleaseID: release.ID, SourceEntityID: "sent-test",
		Predicate: "eol_date", Value: jsontext.Value(`"2030-01-01"`), Unit: "date",
		AsOf: "2025-01-01", Confidence: "high",
		Provenance: records.Provenance{RawObservationID: "raw-test", URL: "https://example.test/api", FetchedAt: testFetched, Trust: "local"},
	}
	fact := testFact("fact-link", release.ID, "", "2025-01-01", "2030-01-01")
	snapshot := testSnapshot("snap-link", release.ID, "complete")
	if _, err := s.Commit(ctx, CommitOptions{
		Records: []any{snapshot, observation, fact},
		Run:     testRun("run-link", release.ID, "snap-link", "committed"),
	}); err != nil {
		t.Fatal(err)
	}
	for kind, id := range map[string]string{records.KindObservation: "obs-link", records.KindFact: "fact-link"} {
		body, ok, err := s.recordBody(ctx, kind, id)
		if err != nil || !ok {
			t.Fatalf("%s: ok=%v err=%v", kind, ok, err)
		}
		var got struct {
			SnapshotID string `json:"snapshot_id"`
		}
		if err := json.Unmarshal(body, &got); err != nil {
			t.Fatal(err)
		}
		if got.SnapshotID != "snap-link" {
			t.Fatalf("%s snapshot_id = %q", kind, got.SnapshotID)
		}
	}
}
