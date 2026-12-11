package store

import (
	"context"
	"testing"
	"time"

	"github.com/astr4liteEx/sources/internal/cache"
	"github.com/astr4liteEx/sources/internal/records"
)

func cacheForTest(release *records.SourceRelease) (*records.CacheEntry, error) {
	return cache.Entry(release, map[string]string{"product": "widget"},
		"https://example.test/api?q=widget", []byte(`{"data":[]}`),
		time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC), false)
}

func TestCacheTTLNegativePauseAndClear(t *testing.T) {
	s := fixedStore(t)
	ctx := context.Background()
	if err := s.PutRecords(ctx, []any{testRelease()}); err != nil {
		t.Fatal(err)
	}
	entry, err := cacheForTest(testRelease())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.PutCache(ctx, entry, []byte(`{"data":[]}`)); err != nil {
		t.Fatal(err)
	}
	key, err := entry.Key.Digest()
	if err != nil {
		t.Fatal(err)
	}
	got, body, ok, err := s.GetCache(ctx, key)
	if err != nil || !ok || string(body) != `{"data":[]}` || got.HitCount != 1 {
		t.Fatalf("cache get = %+v %q %v %v", got, body, ok, err)
	}
	now := time.Date(2026, 12, 11, 12, 10, 0, 0, time.UTC)
	if !cache.Fresh(got, now) {
		t.Fatal("15m entry is not fresh at 10m")
	}
	if cache.Fresh(got, now.Add(10*time.Minute)) {
		t.Fatal("expired entry is fresh")
	}
	negative, err := cache.Entry(testRelease(), nil, "https://example.test/api", nil,
		time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC), true)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.PutCache(ctx, negative, nil); err != nil {
		t.Fatal(err)
	}
	if negative.Status != "negative" || !negative.Negative {
		t.Fatalf("negative entry = %+v", negative)
	}
	noNegative := testRelease()
	noNegative.Policy.NegativeTTLSeconds = 0
	if _, err := cache.Entry(noNegative, nil, "https://example.test/api", nil, time.Now(), true); err == nil {
		t.Fatal("zero negative TTL created an entry")
	}
	until := time.Date(2026, 12, 11, 13, 0, 0, 0, time.UTC)
	if err := s.SetPause(ctx, "test-source", until, "429 Retry-After"); err != nil {
		t.Fatal(err)
	}
	if paused, ok, err := s.PausedUntil(ctx, "test-source", now); err != nil || !ok || !paused.Equal(until) {
		t.Fatalf("pause = %v %v %v", paused, ok, err)
	}
	if _, ok, _ := s.PausedUntil(ctx, "test-source", until); ok {
		t.Fatal("expired pause still active")
	}
	removed, err := s.ClearCache(ctx, false, now)
	if err != nil || removed != 2 {
		t.Fatalf("clear = %d %v", removed, err)
	}
	counts, _ := s.Counts(ctx)
	if counts[records.KindSourceRelease] != 1 {
		t.Fatalf("cache clear touched facts: %v", counts)
	}
}

func TestCacheVerifyDetectsMissingBody(t *testing.T) {
	s := fixedStore(t)
	ctx := context.Background()
	entry, err := cacheForTest(testRelease())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.PutCache(ctx, entry, []byte(`{"data":[]}`)); err != nil {
		t.Fatal(err)
	}
	// Remove the content-addressed body, keep the entry.
	if err := removeBlob(s, entry.BlobRef); err != nil {
		t.Fatal(err)
	}
	problems, err := s.VerifyCache(ctx, time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC))
	if err != nil || len(problems) == 0 || problems[0].Level != "error" {
		t.Fatalf("verify = %+v %v", problems, err)
	}
}
