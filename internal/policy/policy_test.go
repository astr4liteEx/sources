package policy

import (
	"testing"
	"time"

	"github.com/astr4liteEx/sources/internal/records"
)

func TestResolveDefaultsAndPredicateOverrides(t *testing.T) {
	offline := false
	ttl, refresh := 60, int(7*24*3600)
	store := "snapshot"
	base := records.SourcePolicy{
		TTLSeconds: 900, NegativeTTLSeconds: 300, RefreshSeconds: 2592000,
		Store: "fact", RetainDays: 90, Offline: &offline,
		OnMiss: "unavailable", OnStale: "serve-stale-marked", Failure: "keep-old",
		Predicates: map[string]records.PredicatePolicy{
			"eol_date": {TTLSeconds: &ttl, RefreshSeconds: &refresh, Store: &store},
		},
	}
	source := Resolve(base, "")
	if source.TTL != 15*time.Minute || source.NegativeTTL != 5*time.Minute ||
		source.Refresh != 30*24*time.Hour || source.Store != "fact" {
		t.Fatalf("source policy = %+v", source)
	}
	eol := Resolve(base, "eol_date")
	if eol.TTL != time.Minute || eol.Refresh != 7*24*time.Hour || eol.Store != "snapshot" {
		t.Fatalf("eol policy = %+v", eol)
	}
	if eol.Offline || eol.RetainDays != 90 || eol.OnMiss != "unavailable" {
		t.Fatalf("predicate override reset an unset member: %+v", eol)
	}
	empty := Resolve(records.SourcePolicy{}, "")
	if empty.TTL != 15*time.Minute || empty.Refresh != 30*24*time.Hour ||
		empty.Store != "fact" || empty.OnMiss != "unavailable" {
		t.Fatalf("empty policy defaults = %+v", empty)
	}
}
