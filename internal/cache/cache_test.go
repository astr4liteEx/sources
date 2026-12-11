package cache

import (
	"strings"
	"testing"
	"time"

	"github.com/astr4liteEx/sources/internal/records"
)

func testRelease() *records.SourceRelease {
	offline := false
	return &records.SourceRelease{
		Kind: records.KindSourceRelease, SchemaVersion: 1, ID: "srel-test",
		SourceID: "test-source",
		Policy: records.SourcePolicy{
			TTLSeconds: 900, NegativeTTLSeconds: 300, RefreshSeconds: 2592000,
			Store: "fact", RetainDays: 90, Offline: &offline,
			OnMiss: "unavailable", OnStale: "serve-stale-marked", Failure: "keep-old",
		},
	}
}

func TestKeyIsStableAndHasNoPrivateIdentity(t *testing.T) {
	release := testRelease()
	digest, key, err := Key(release, map[string]string{"product": "  Widget   Router "}, "https://example.test/api?q=widget")
	if err != nil {
		t.Fatal(err)
	}
	if digest == "" || key.Query["product"] != "Widget Router" {
		t.Fatalf("key = %+v, digest %q", key, digest)
	}
	other, _, err := Key(release, map[string]string{"product": "widget router"}, "https://example.test/api?q=widget")
	if err != nil {
		t.Fatal(err)
	}
	if other == digest {
		t.Fatal("case-different query produced the same key")
	}
	loaded, _, err := Key(release, map[string]string{"product": "Widget Router"}, "https://example.test/api?q=widget")
	if err != nil || loaded != digest {
		t.Fatalf("same query key = %q, %v", loaded, err)
	}
	encoded := key.SourceID + key.SourceReleaseID + key.RequestSHA256
	for _, private := range []string{"subject", "hostname", "report", "asset"} {
		if strings.Contains(strings.ToLower(encoded), private) {
			t.Fatalf("cache key contains %q", private)
		}
	}
}

func TestEntryFreshNegativeAndVerify(t *testing.T) {
	release := testRelease()
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	entry, err := Entry(release, nil, "https://example.test/api", []byte(`{"ok":true}`), now, false)
	if err != nil {
		t.Fatal(err)
	}
	if !Fresh(entry, now.Add(14*time.Minute)) || Fresh(entry, now.Add(15*time.Minute)) {
		t.Fatalf("positive TTL = %s", entry.ExpiresAt)
	}
	if problems := Verify(entry, []byte(`{"ok":true}`), now); len(problems) != 0 {
		t.Fatalf("verify fresh = %+v", problems)
	}
	if problems := Verify(entry, []byte(`{"ok":false}`), now); len(problems) == 0 || problems[0].Rule != RuleCacheHash {
		t.Fatalf("verify wrong body = %+v", problems)
	}
	negative, err := Entry(release, nil, "https://example.test/api", nil, now, true)
	if err != nil || !negative.Negative || negative.ResponseSHA256 != "" {
		t.Fatalf("negative = %+v, %v", negative, err)
	}
	if problems := Verify(negative, []byte("body"), now); len(problems) == 0 || problems[0].Rule != RuleCacheShape {
		t.Fatalf("verify negative body = %+v", problems)
	}
	release.Policy.NegativeTTLSeconds = 0
	if _, err := Entry(release, nil, "https://example.test/api", nil, now, true); err != ErrNegativeDisabled {
		t.Fatalf("zero negative TTL = %v", err)
	}
}
