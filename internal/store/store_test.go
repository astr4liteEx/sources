package store

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/astr4liteEx/sources/internal/records"
)

func TestSchemaAndIdempotentRecords(t *testing.T) {
	s := fixedStore(t)
	ctx := context.Background()
	version, err := s.SchemaVersion()
	if err != nil || version != SchemaVersion {
		t.Fatalf("schema version = %d, %v", version, err)
	}
	if err := s.PutRecords(ctx, baseRecords()); err != nil {
		t.Fatal(err)
	}
	if err := s.PutRecords(ctx, baseRecords()); err != nil {
		t.Fatalf("idempotent insert: %v", err)
	}
	counts, err := s.Counts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if counts[records.KindSourceRelease] != 1 || counts[records.KindSourceEntity] != 1 {
		t.Fatalf("counts = %v", counts)
	}
	changed := testRelease()
	changed.PackVersion = "2.0.0"
	if err := s.PutRecords(ctx, []any{changed}); err == nil {
		t.Fatal("changed body with same id was accepted")
	}
}

func TestFactsAppendOnlyAndCurrent(t *testing.T) {
	s := fixedStore(t)
	ctx := context.Background()
	if err := s.PutRecords(ctx, baseRecords()); err != nil {
		t.Fatal(err)
	}
	first := testFact("fact-one", "srel-test", "", "2025-01-01", "2030-01-01")
	second := testFact("fact-two", "srel-test", "fact-one", "2025-06-01", "2031-01-01")
	if err := s.PutRecords(ctx, []any{first, second}); err != nil {
		t.Fatal(err)
	}
	history, err := s.Facts(ctx, FactQuery{SubjectID: "sub-test", Predicate: "eol_date"})
	if err != nil || len(history) != 2 {
		t.Fatalf("history = %d, %v", len(history), err)
	}
	current, err := s.Facts(ctx, FactQuery{SubjectID: "sub-test", Predicate: "eol_date", Current: true})
	if err != nil || len(current) != 1 || current[0].ID != "fact-two" {
		t.Fatalf("current = %+v, %v", current, err)
	}
	asOf, err := s.Facts(ctx, FactQuery{SubjectID: "sub-test", Predicate: "eol_date", Current: true, AsOf: "2025-03-01"})
	if err != nil || len(asOf) != 1 || asOf[0].ID != "fact-one" {
		t.Fatalf("as_of current = %+v, %v", asOf, err)
	}
	if _, err := s.db.Exec("UPDATE records SET body='{}' WHERE kind=? AND id=?", records.KindFact, "fact-one"); err == nil ||
		!strings.Contains(err.Error(), "append-only") {
		t.Fatalf("fact update error = %v", err)
	}
	if _, err := s.db.Exec("DELETE FROM records WHERE kind=? AND id=?", records.KindFact, "fact-one"); err == nil ||
		!strings.Contains(err.Error(), "append-only") {
		t.Fatalf("fact delete error = %v", err)
	}
}

func TestNoPartialWriteOnConflict(t *testing.T) {
	s := fixedStore(t)
	ctx := context.Background()
	if err := s.PutRecords(ctx, []any{testRelease()}); err != nil {
		t.Fatal(err)
	}
	fresh := testRaw("srel-test")
	fresh.ID = "raw-new"
	changed := testRelease()
	changed.PackVersion = "9.9.9"
	if err := s.PutRecords(ctx, []any{fresh, changed}); err == nil {
		t.Fatal("conflicting batch succeeded")
	}
	if _, ok, err := s.recordBody(ctx, records.KindRawObservation, "raw-new"); err != nil || ok {
		t.Fatalf("partial raw was written: ok=%v err=%v", ok, err)
	}
}

type failingCache struct{ err error }

func (f failingCache) PutCache(context.Context, *records.CacheEntry, []byte) error {
	return f.err
}

func TestCommitCacheFailureKeepsFacts(t *testing.T) {
	s := fixedStore(t)
	ctx := context.Background()
	release := testRelease()
	recordsList := []any{release, testRaw("srel-test")}
	run := testRun("run-cache", "srel-test", "", "committed")
	if err := s.PutRecords(ctx, []any{release}); err != nil {
		t.Fatal(err)
	}
	cacheEntry, err := cacheForTest(release)
	if err != nil {
		t.Fatal(err)
	}
	result, err := s.Commit(ctx, CommitOptions{
		Records: recordsList, Run: run,
		Cache: cacheEntry, CacheBody: []byte(`{"ok":true}`),
		CacheWriter: failingCache{err: errors.New("disk full")},
	})
	if err != nil {
		t.Fatalf("commit failed on cache error: %v", err)
	}
	if result.CacheErr == nil || !strings.Contains(result.CacheErr.Error(), "disk full") {
		t.Fatalf("cache error = %v", result.CacheErr)
	}
	if _, ok, err := s.recordBody(ctx, records.KindRawObservation, "raw-test"); err != nil || !ok {
		t.Fatalf("fact record missing after cache failure: %v", err)
	}
}

func TestCommitFactFailureWritesNoCache(t *testing.T) {
	s := fixedStore(t)
	ctx := context.Background()
	release := testRelease()
	if err := s.PutRecords(ctx, []any{release, testRaw("srel-test")}); err != nil {
		t.Fatal(err)
	}
	cacheEntry, err := cacheForTest(release)
	if err != nil {
		t.Fatal(err)
	}
	changed := testRaw("srel-test")
	changed.ByteCount = testInt64(999)
	_, err = s.Commit(ctx, CommitOptions{
		Records: []any{changed}, Run: testRun("run-fail-cache", "srel-test", "", "committed"),
		Cache: cacheEntry, CacheBody: []byte(`{"ok":true}`),
	})
	if err == nil {
		t.Fatal("conflicting fact commit succeeded")
	}
	key, err := cacheEntry.Key.Digest()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, ok, err := s.GetCache(ctx, key); err != nil || ok {
		t.Fatalf("cache was written after failed facts: ok=%v err=%v", ok, err)
	}
}
