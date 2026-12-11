// Package policy resolves one source's per-predicate durable, cache, refresh,
// retention, offline and failure settings. A predicate override replaces only
// the members it names; the source policy remains the default.
package policy

import (
	"time"

	"github.com/astr4liteEx/sources/internal/cache"
	"github.com/astr4liteEx/sources/internal/records"
)

// Proposed defaults for members a source does not set.
const (
	DefaultRefresh    = 30 * 24 * time.Hour
	DefaultRetainDays = 90
)

// Resolved is one effective policy for a source and optional predicate.
type Resolved struct {
	TTL         time.Duration
	NegativeTTL time.Duration
	Refresh     time.Duration
	Store       string
	RetainDays  int
	Offline     bool
	OnMiss      string
	OnStale     string
	Failure     string
}

// Resolve returns the effective policy. predicate may be empty for a request
// policy or name one vocabulary predicate for a fact policy.
func Resolve(source records.SourcePolicy, predicate string) Resolved {
	out := Resolved{
		TTL:         time.Duration(source.TTLSeconds) * time.Second,
		NegativeTTL: time.Duration(source.NegativeTTLSeconds) * time.Second,
		Refresh:     time.Duration(source.RefreshSeconds) * time.Second,
		Store:       source.Store,
		RetainDays:  source.RetainDays,
		OnMiss:      source.OnMiss,
		OnStale:     source.OnStale,
		Failure:     source.Failure,
	}
	if source.Offline != nil {
		out.Offline = *source.Offline
	}
	if v, ok := source.Predicates[predicate]; ok && predicate != "" {
		if v.TTLSeconds != nil {
			out.TTL = time.Duration(*v.TTLSeconds) * time.Second
		}
		if v.NegativeTTLSeconds != nil {
			out.NegativeTTL = time.Duration(*v.NegativeTTLSeconds) * time.Second
		}
		if v.RefreshSeconds != nil {
			out.Refresh = time.Duration(*v.RefreshSeconds) * time.Second
		}
		if v.Store != nil {
			out.Store = *v.Store
		}
		if v.RetainDays != nil {
			out.RetainDays = *v.RetainDays
		}
		if v.Offline != nil {
			out.Offline = *v.Offline
		}
		if v.OnMiss != nil {
			out.OnMiss = *v.OnMiss
		}
		if v.OnStale != nil {
			out.OnStale = *v.OnStale
		}
		if v.Failure != nil {
			out.Failure = *v.Failure
		}
	}
	if out.TTL <= 0 {
		out.TTL = cache.DefaultTTL
	}
	if out.NegativeTTL < 0 {
		out.NegativeTTL = 0
	}
	if out.Refresh <= 0 {
		out.Refresh = DefaultRefresh
	}
	if out.Store == "" {
		out.Store = "fact"
	}
	if out.RetainDays == 0 {
		out.RetainDays = DefaultRetainDays
	}
	if out.OnMiss == "" {
		out.OnMiss = "unavailable"
	}
	if out.OnStale == "" {
		out.OnStale = "serve-stale-marked"
	}
	if out.Failure == "" {
		out.Failure = "keep-old"
	}
	return out
}
