// Package cache defines the short-TTL request-cache identity and checks. The
// cache is disposable: it exists for accidental repeated commands and source
// courtesy, never as truth. A key names a source release, the declared query
// and a request/policy digest; it never contains a subject, asset, hostname,
// path, report identifier or secret.
package cache

import (
	"strings"
	"time"

	"github.com/astr4liteEx/sources/internal/jsonx"
	"github.com/astr4liteEx/sources/internal/records"
	"github.com/astr4liteEx/sources/internal/schema"
)

const (
	// DefaultTTL is the proposed short request-cache lifetime.
	DefaultTTL = 15 * time.Minute
	// DefaultNegativeTTL is the short lifetime of a definite not-found.
	DefaultNegativeTTL = 5 * time.Minute
)

// NormalizeQuery trims and collapses whitespace in the declared query values.
// It keeps the value's case: a source may treat names case-sensitively.
func NormalizeQuery(inputs map[string]string) map[string]string {
	if len(inputs) == 0 {
		return map[string]string{}
	}
	out := make(map[string]string, len(inputs))
	for name, value := range inputs {
		out[name] = strings.Join(strings.Fields(strings.TrimSpace(value)), " ")
	}
	return out
}

// PolicyHash is the stable digest of the source policy in a cache key.
func PolicyHash(policy records.SourcePolicy) (string, error) {
	return jsonx.Hash(policy)
}

// RequestHash hashes the method, rendered URL and declared query that identify
// one request. Headers, credentials and inventory identifiers are excluded.
func RequestHash(method, requestURL string, query map[string]string) (string, error) {
	hash, err := jsonx.Hash(struct {
		Method string            `json:"method"`
		URL    string            `json:"url"`
		Query  map[string]string `json:"query"`
	}{Method: method, URL: requestURL, Query: query})
	if err != nil {
		return "", err
	}
	return strings.TrimPrefix(hash, "sha256:"), nil
}

// Key builds the cache key and its digest for one declared request.
func Key(release *records.SourceRelease, inputs map[string]string, requestURL string) (string, records.CacheKey, error) {
	query := NormalizeQuery(inputs)
	requestHash, err := RequestHash("GET", requestURL, query)
	if err != nil {
		return "", records.CacheKey{}, err
	}
	policyHash, err := PolicyHash(release.Policy)
	if err != nil {
		return "", records.CacheKey{}, err
	}
	key := records.CacheKey{
		SourceID: release.SourceID, SourceReleaseID: release.ID,
		Query: query, RequestSHA256: requestHash, PolicyHash: policyHash,
	}
	digest, err := key.Digest()
	if err != nil {
		return "", records.CacheKey{}, err
	}
	return digest, key, nil
}

// Entry builds a fresh cache record for one response. A negative entry carries
// no body and uses the negative TTL; a positive entry names the response hash.
func Entry(release *records.SourceRelease, inputs map[string]string, requestURL string,
	body []byte, fetchedAt time.Time, negative bool) (*records.CacheEntry, error) {
	_, key, err := Key(release, inputs, requestURL)
	if err != nil {
		return nil, err
	}
	ttl := time.Duration(release.Policy.TTLSeconds) * time.Second
	if ttl <= 0 {
		ttl = DefaultTTL
	}
	negativeTTL := time.Duration(release.Policy.NegativeTTLSeconds) * time.Second
	if negativeTTL < 0 {
		negativeTTL = 0
	}
	entry := &records.CacheEntry{
		Kind: records.KindCacheEntry, SchemaVersion: schema.RecordVersion,
		Key: key, FetchedAt: fetchedAt.UTC().Format(time.RFC3339),
	}
	if negative {
		if negativeTTL == 0 {
			// A source with a zero negative TTL says "do not remember a
			// not-found"; the caller should not write an entry.
			return nil, ErrNegativeDisabled
		}
		entry.Status = "negative"
		entry.Negative = true
		entry.ExpiresAt = fetchedAt.Add(negativeTTL).UTC().Format(time.RFC3339)
		return entry, nil
	}
	if len(body) == 0 {
		return nil, ErrEmptyBody
	}
	entry.Status = "fresh"
	entry.ExpiresAt = fetchedAt.Add(ttl).UTC().Format(time.RFC3339)
	entry.ResponseSHA256 = strings.TrimPrefix(jsonx.HashBytes(body), "sha256:")
	return entry, nil
}

// Fresh reports whether an entry may be served without a request at now.
func Fresh(entry *records.CacheEntry, now time.Time) bool {
	if entry == nil || entry.Status == "stale" {
		return false
	}
	expires, ok := schema.TimeValue(entry.ExpiresAt)
	return ok && now.Before(expires)
}

// Expired reports whether a cache entry's expiry has passed.
func Expired(entry *records.CacheEntry, now time.Time) bool {
	if entry == nil {
		return true
	}
	expires, ok := schema.TimeValue(entry.ExpiresAt)
	return !ok || !now.Before(expires)
}

// Problem is one cache verification finding.
type Problem struct {
	Key     string
	Rule    string
	Level   string
	Message string
}

const (
	// RuleCacheExpired marks an entry that is still stored but no longer fresh.
	RuleCacheExpired = "cache.expired"
	// RuleCacheHash marks a positive entry whose body does not match its hash.
	RuleCacheHash = "cache.hash"
	// RuleCacheShape marks a negative entry that carries a response.
	RuleCacheShape = "cache.shape"
)

// Verify checks entry shape, expiry and the body hash when a body is available.
func Verify(entry *records.CacheEntry, body []byte, now time.Time) []Problem {
	if entry == nil {
		return nil
	}
	var problems []Problem
	key := entry.Key.SourceReleaseID
	if entry.Negative {
		if entry.ResponseSHA256 != "" || len(body) > 0 {
			problems = append(problems, Problem{Key: key, Rule: RuleCacheShape, Level: "error", Message: "negative entry carries a response"})
		}
	} else if entry.ResponseSHA256 != "" {
		if len(body) == 0 {
			problems = append(problems, Problem{Key: key, Rule: RuleCacheHash, Level: "error", Message: "positive entry has no stored body"})
		} else if strings.TrimPrefix(jsonx.HashBytes(body), "sha256:") != entry.ResponseSHA256 {
			problems = append(problems, Problem{Key: key, Rule: RuleCacheHash, Level: "error", Message: "stored body does not match response_sha256"})
		}
	}
	if Expired(entry, now) {
		problems = append(problems, Problem{Key: key, Rule: RuleCacheExpired, Level: "warning", Message: "entry is expired and may be cleared"})
	}
	return problems
}

// Sentinel errors keep the caller's messages stable.
var (
	ErrNegativeDisabled = errString("source policy disables negative caching")
	ErrEmptyBody        = errString("cache entry has no response body")
)

type errString string

func (e errString) Error() string { return string(e) }
