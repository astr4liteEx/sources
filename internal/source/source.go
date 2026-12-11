// Package source turns validated declarative packs into installed source
// releases. Trust and enablement are arguments, never pack members.
package source

import (
	"strings"
	"time"

	"github.com/astr4liteEx/sources/internal/jsonx"
	"github.com/astr4liteEx/sources/internal/pack"
	"github.com/astr4liteEx/sources/internal/records"
)

// ID returns a deterministic local id with one short content hash. The
// prefix distinguishes record kinds while keeping the id readable.
func ID(prefix string, values ...any) string {
	encoded, err := jsonx.Marshal(values)
	if err != nil {
		return prefix + "000000000000000000000000"
	}
	digest := strings.TrimPrefix(jsonx.HashBytes(encoded), "sha256:")
	return prefix + digest[:24]
}

// Release builds the immutable installed-release record for a pack. enabled
// is a local decision; origin and trust are assigned by the caller.
func Release(p *pack.Pack, origin, trust string, enabled bool, fetchedAt time.Time, upstream string) *records.SourceRelease {
	installed := fetchedAt.UTC().Format(time.RFC3339)
	return &records.SourceRelease{
		Kind:              records.KindSourceRelease,
		SchemaVersion:     1,
		ID:                ID("srel-", p.ID, p.ContentHash, origin, trust),
		SourceID:          p.ID,
		DefinitionID:      p.ID,
		PackSchemaVersion: p.SchemaVersion,
		PackVersion:       p.Version,
		ContentHash:       p.ContentHash,
		InstalledAt:       installed,
		Origin:            origin,
		UpstreamVersion:   upstream,
		Trust:             trust,
		Enabled:           &enabled,
		Policy:            Policy(p.Policy),
	}
}

// Policy copies a pack policy into its wire form.
func Policy(p pack.Policy) records.SourcePolicy {
	out := records.SourcePolicy{
		TTLSeconds:         p.TTLSeconds,
		NegativeTTLSeconds: p.NegativeTTLSeconds,
		RefreshSeconds:     p.RefreshSeconds,
		Store:              p.Store,
		RetainDays:         p.RetainDays,
		Offline:            p.Offline,
		OnMiss:             p.OnMiss,
		OnStale:            p.OnStale,
		Failure:            p.Failure,
	}
	if len(p.Predicates) > 0 {
		out.Predicates = map[string]records.PredicatePolicy{}
		for name, override := range p.Predicates {
			out.Predicates[name] = records.PredicatePolicy{
				TTLSeconds:         override.TTLSeconds,
				NegativeTTLSeconds: override.NegativeTTLSeconds,
				RefreshSeconds:     override.RefreshSeconds,
				Store:              override.Store,
				RetainDays:         override.RetainDays,
				Offline:            override.Offline,
				OnMiss:             override.OnMiss,
				OnStale:            override.OnStale,
				Failure:            override.Failure,
			}
		}
	}
	return out
}
