// Package fetch turns one validated pack and its declared input into raw,
// source-entity and observation records. It is the only package that opens a
// source connection; fixture replay uses local files and no network.
package fetch

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/astr4liteEx/sources/internal/cache"
	"github.com/astr4liteEx/sources/internal/egress"
	"github.com/astr4liteEx/sources/internal/jsonx"
	"github.com/astr4liteEx/sources/internal/pack"
	"github.com/astr4liteEx/sources/internal/ratelimit"
	"github.com/astr4liteEx/sources/internal/records"
	"github.com/astr4liteEx/sources/internal/schema"
	"github.com/astr4liteEx/sources/internal/source"
	"github.com/astr4liteEx/sources/internal/version"
)

// Problem levels and stable fetch rule names.
const (
	LevelError   = "error"
	LevelWarning = "warning"

	RuleInput   = "fetch.input"
	RuleMode    = "fetch.mode"
	RuleFixture = "fetch.fixture"
	RuleAuth    = "fetch.auth"
	RuleEgress  = "fetch.egress"
	RuleHTTP    = "fetch.http"
	RuleLimit   = "fetch.limit"
	RuleParse   = "fetch.parse"
	RuleRecord  = "fetch.record"
	RuleEmpty   = "fetch.empty"
	RuleTimeout = "fetch.timeout"
	RuleCache   = "fetch.cache"
)

// Problem is one fetch finding for the command to render.
type Problem struct {
	Rule    string
	Level   string
	Message string
	// RetryAfter carries a source-requested pause so the caller can persist
	// it for later runs.
	RetryAfter time.Duration
}

// Options are one fetch or fixture replay.
type Options struct {
	Pack      *pack.Pack
	PackDir   string
	PackLabel string
	Inputs    map[string]string
	Fixture   string
	Live      bool
	Trust     string
	Origin    string
	Enabled   bool
	FetchedAt time.Time
	UserAgent string
	Client    *egress.Client
	// ReadFile reads a fixture path relative to the pack directory. It is
	// set for embedded built-in packs; file packs use PackDir.
	ReadFile func(string) ([]byte, error)
	// CacheLookup reads a fresh disposable cache entry. A miss, a stale
	// entry or an error falls through to the network; a cache problem is a
	// warning, never a reason to lose a fact.
	CacheLookup func(context.Context, records.CacheKey) (*records.CacheEntry, []byte, bool, error)
	// PauseLookup returns a persisted source pause. A paused source does not
	// send a request; local facts remain readable.
	PauseLookup func(context.Context, string) (time.Time, bool, error)
}

// Result is the ordered record stream for one fetch.
type Result struct {
	Records      []any
	Release      *records.SourceRelease
	Raw          *records.RawObservation
	Entities     []*records.SourceEntity
	Observations []*records.Observation
	// Payload, RequestURL, Inputs and FetchedAt let a caller persist the raw
	// blob and a cache entry after the record stream commits.
	Payload    []byte
	RequestURL string
	Inputs     map[string]string
	FetchedAt  time.Time
	FromCache  bool
	Live       bool
}

// Run validates the declared input, fetches or replays one fixture, extracts
// claims and builds a self-contained record stream. It returns an error-level
// problem and no result when any step fails.
func Run(ctx context.Context, opts Options) (*Result, []Problem) {
	if opts.Pack == nil {
		return nil, []Problem{{Rule: RuleInput, Level: LevelError, Message: "no source pack"}}
	}
	if (opts.Fixture == "") == !opts.Live {
		return nil, []Problem{{Rule: RuleMode, Level: LevelError, Message: "choose exactly one of --fixture or --live"}}
	}
	var (
		payload     []byte
		requestURL  string
		inputs      map[string]string
		fetchedAt   time.Time
		status      = 200
		contentType = "application/json"
		redirected  bool
		fromCache   bool
	)
	var problems []Problem
	if opts.Fixture != "" {
		fixture, ok := findFixture(opts.Pack, opts.Fixture)
		if !ok {
			return nil, []Problem{{Rule: RuleFixture, Level: LevelError, Message: fmt.Sprintf("fixture %q is not declared", opts.Fixture)}}
		}
		requestData, err := readFixture(opts, fixture.Request)
		if err != nil {
			return nil, []Problem{{Rule: RuleFixture, Level: LevelError, Message: fmt.Sprintf("read fixture request: %v", err)}}
		}
		var request pack.FixtureRequest
		if err := json.Unmarshal(requestData, &request); err != nil {
			return nil, []Problem{{Rule: RuleFixture, Level: LevelError, Message: fmt.Sprintf("fixture request is not JSON: %v", err)}}
		}
		if request.Method != "GET" {
			return nil, []Problem{{Rule: RuleFixture, Level: LevelError, Message: "fixture request method must be GET"}}
		}
		inputs = request.Inputs
		if len(opts.Inputs) > 0 && !sameInputs(opts.Inputs, inputs) {
			return nil, []Problem{{Rule: RuleInput, Level: LevelError, Message: "supplied inputs do not match the fixture request"}}
		}
		if errs := pack.CheckInputs(opts.Pack, inputs); len(errs) > 0 {
			return nil, inputProblems(errs)
		}
		requestURL = pack.RenderURL(opts.Pack.Request.URL, inputs)
		if request.URL != requestURL {
			return nil, []Problem{{Rule: RuleFixture, Level: LevelError, Message: fmt.Sprintf("fixture url is %q; the pack renders %q", request.URL, requestURL)}}
		}
		fetchedAt, err = fixtureTime(request.FetchedAt, opts.FetchedAt)
		if err != nil {
			return nil, []Problem{{Rule: RuleFixture, Level: LevelError, Message: err.Error()}}
		}
		if request.Status != 0 {
			status = request.Status
		}
		if request.ContentType != "" {
			contentType = request.ContentType
		}
		payload, err = readFixture(opts, fixture.Response)
		if err != nil {
			return nil, []Problem{{Rule: RuleFixture, Level: LevelError, Message: fmt.Sprintf("read fixture response: %v", err)}}
		}
	} else {
		inputs = opts.Inputs
		if errs := pack.CheckInputs(opts.Pack, inputs); len(errs) > 0 {
			return nil, inputProblems(errs)
		}
		requestURL = pack.RenderURL(opts.Pack.Request.URL, inputs)
		keyRelease := source.Release(opts.Pack, opts.Origin, opts.Trust, opts.Enabled, time.Now(), "")
		var cacheEntry *records.CacheEntry
		if opts.CacheLookup != nil {
			if _, key, keyErr := cache.Key(keyRelease, inputs, requestURL); keyErr != nil {
				problems = append(problems, Problem{Rule: RuleCache, Level: LevelWarning, Message: "cache key: " + keyErr.Error()})
			} else {
				entry, body, ok, cacheErr := opts.CacheLookup(ctx, key)
				switch {
				case cacheErr != nil:
					problems = append(problems, Problem{Rule: RuleCache, Level: LevelWarning, Message: "cache read: " + cacheErr.Error()})
				case ok && cache.Fresh(entry, time.Now()):
					cacheEntry = entry
					if entry.Negative {
						stamp, _ := schema.TimeValue(entry.FetchedAt)
						if stamp.IsZero() {
							stamp = time.Now()
						}
						release := source.Release(opts.Pack, opts.Origin, opts.Trust, opts.Enabled, stamp, "")
						result := &Result{
							Records: []any{release}, Release: release, RequestURL: requestURL,
							Inputs: inputs, FetchedAt: stamp, FromCache: true, Live: true,
						}
						problem := Problem{
							Rule: RuleCache, Level: LevelWarning,
							Message: "negative cache is fresh; the source has no record for this query",
						}
						return result, append(problems, problem)
					}
					payload, status, contentType = body, 200, "application/json"
					fetchedAt, _ = schema.TimeValue(entry.FetchedAt)
					if fetchedAt.IsZero() {
						fetchedAt = time.Now()
					}
					fromCache = true
				}
			}
		}
		if !fromCache && cacheEntry == nil {
			if opts.PauseLookup != nil {
				if pausedUntil, paused, pauseErr := opts.PauseLookup(ctx, opts.Pack.ID); pauseErr == nil && paused {
					return nil, []Problem{{Rule: RuleLimit, Level: LevelError,
						Message: fmt.Sprintf("source is paused until %s", pausedUntil.UTC().Format(time.RFC3339))}}
				}
			}
			auth := authReference(opts)
			limiter := rateLimiter(opts.Pack, auth)
			client := opts.Client
			if client == nil {
				client = egress.NewClient()
			}
			userAgent := opts.UserAgent
			if userAgent == "" {
				userAgent = DefaultUserAgent()
			}
			host, err := requestHost(requestURL)
			if err != nil {
				return nil, []Problem{{Rule: RuleEgress, Level: LevelError, Message: err.Error()}}
			}
			response, err := client.Do(ctx, egress.Request{
				URL: requestURL, DeclaredHost: host, Method: "GET",
				Headers: opts.Pack.Request.Headers, Auth: auth,
				Timeout:  time.Duration(opts.Pack.Request.TimeoutMS) * time.Millisecond,
				MaxBytes: int64(opts.Pack.Request.MaxBytes), UserAgent: userAgent,
				Limiter: limiter,
			})
			if err != nil {
				return nil, []Problem{egressProblem(err)}
			}
			payload, status, contentType, redirected = response.Body, response.Status, response.ContentType, response.Redirected
			fetchedAt = response.FetchedAt
			if !opts.FetchedAt.IsZero() {
				fetchedAt = opts.FetchedAt
			}
		}
	}
	if int64(len(payload)) > int64(opts.Pack.Request.MaxBytes) {
		return nil, []Problem{{Rule: RuleLimit, Level: LevelError, Message: fmt.Sprintf("payload is larger than %d bytes", opts.Pack.Request.MaxBytes)}}
	}
	fetchedAtText := fetchedAt.UTC().Format(time.RFC3339)
	var decoded any
	if err := json.Unmarshal(payload, &decoded); err != nil {
		return nil, []Problem{{Rule: RuleParse, Level: LevelError, Message: fmt.Sprintf("response is not JSON: %v", err)}}
	}
	claims, err := pack.ExtractClaims(opts.Pack, decoded, fetchedAtText)
	if err != nil {
		return nil, []Problem{{Rule: RuleParse, Level: LevelError, Message: err.Error()}}
	}
	if len(claims) == 0 {
		problems = append(problems, Problem{Rule: RuleEmpty, Level: LevelWarning, Message: "source returned no observations"})
	}
	upstream := ""
	if len(claims) > 0 {
		upstream = claims[0].UpstreamVersion
	}
	release := source.Release(opts.Pack, opts.Origin, opts.Trust, opts.Enabled, fetchedAt, upstream)
	digest := strings.TrimPrefix(jsonx.HashBytes(payload), "sha256:")
	rawID := source.ID("raw-", release.ID, requestURL, digest, fetchedAtText, status)
	byteCount := int64(len(payload))
	params := map[string]string{}
	for name, value := range inputs {
		params[name] = value
	}
	if len(params) == 0 {
		params = nil
	}
	raw := &records.RawObservation{
		Kind:            records.KindRawObservation,
		SchemaVersion:   1,
		ID:              rawID,
		SourceReleaseID: release.ID,
		Request: records.RawRequest{
			URL: requestURL, Method: "GET", Status: status, Params: params,
		},
		FetchedAt:     fetchedAtText,
		ContentType:   contentType,
		ByteCount:     &byteCount,
		PayloadSHA256: digest,
		Redirected:    redirected,
	}
	entityByKey := map[string]*records.SourceEntity{}
	entityKind := map[string]string{}
	for _, claim := range claims {
		existing, ok := entityByKey[claim.EntityKey]
		if !ok {
			entityKind[claim.EntityKey] = claim.EntityKind
			entityByKey[claim.EntityKey] = &records.SourceEntity{
				Kind:            records.KindSourceEntity,
				SchemaVersion:   1,
				ID:              source.ID("sent-", release.ID, claim.EntityKey, claim.EntityKind, claim.Identifiers),
				SourceReleaseID: release.ID,
				EntityKind:      claim.EntityKind,
				Name:            claim.Name,
				NormalizedKey:   claim.EntityKey,
				CPE:             claim.Identifiers["cpe"],
				PURL:            claim.Identifiers["purl"],
				ProductID:       claim.Identifiers["product_id"],
				Version:         claim.Identifiers["version"],
				Release:         claim.Identifiers["release"],
			}
			continue
		}
		if entityKind[claim.EntityKey] != claim.EntityKind {
			return nil, []Problem{{Rule: RuleRecord, Level: LevelError, Message: fmt.Sprintf("entity %q has conflicting entity kinds", claim.EntityKey)}}
		}
		if existing.Name == "" {
			existing.Name = claim.Name
		}
	}
	keys := make([]string, 0, len(entityByKey))
	for key := range entityByKey {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	entities := make([]*records.SourceEntity, 0, len(keys))
	for _, key := range keys {
		entities = append(entities, entityByKey[key])
	}
	observations := make([]*records.Observation, 0, len(claims))
	for _, claim := range claims {
		entity := entityByKey[claim.EntityKey]
		valueJSON, err := jsonx.Marshal(claim.Value)
		if err != nil {
			return nil, []Problem{{Rule: RuleRecord, Level: LevelError, Message: fmt.Sprintf("encode %s value: %v", claim.Predicate, err)}}
		}
		asOf := claim.AsOf
		if asOf == "" {
			asOf = fetchedAtText
		}
		observations = append(observations, &records.Observation{
			Kind:            records.KindObservation,
			SchemaVersion:   1,
			ID:              source.ID("obs-", raw.ID, entity.ID, claim.Predicate, string(valueJSON), asOf, claim.ValidFrom, claim.ValidTo),
			SourceReleaseID: release.ID,
			SourceEntityID:  entity.ID,
			Predicate:       claim.Predicate,
			Value:           jsontext.Value(valueJSON),
			Unit:            claim.Unit,
			AsOf:            asOf,
			ValidFrom:       claim.ValidFrom,
			ValidTo:         claim.ValidTo,
			Confidence:      "high",
			Provenance: records.Provenance{
				RawObservationID: raw.ID, URL: requestURL,
				UpstreamVersion: claim.UpstreamVersion,
				GeneratedAt:     asOf, FetchedAt: fetchedAtText, Trust: opts.Trust,
			},
		})
	}
	all := make([]any, 0, 2+len(entities)+len(observations))
	all = append(all, release, raw)
	for _, entity := range entities {
		all = append(all, entity)
	}
	for _, observation := range observations {
		all = append(all, observation)
	}
	for _, record := range all {
		for _, issue := range records.Validate(record) {
			if issue.Level == records.LevelError {
				return nil, []Problem{{Rule: RuleRecord, Level: LevelError, Message: fmt.Sprintf("%s: %s", issue.Field, issue.Message)}}
			}
		}
	}
	stream := records.NewStream()
	for i, record := range all {
		if issues := stream.Add(record, i+1); len(issues) > 0 {
			return nil, []Problem{{Rule: RuleRecord, Level: LevelError, Message: issues[0].Message}}
		}
	}
	for _, issue := range stream.Finish() {
		level := LevelError
		if issue.Level == records.LevelWarning {
			level = LevelWarning
		}
		if level == LevelError {
			return nil, []Problem{{Rule: RuleRecord, Level: LevelError, Message: issue.Message}}
		}
		problems = append(problems, Problem{Rule: RuleRecord, Level: LevelWarning, Message: issue.Message})
	}
	return &Result{Records: all, Release: release, Raw: raw, Entities: entities, Observations: observations,
		Payload: payload, RequestURL: requestURL, Inputs: inputs, FetchedAt: fetchedAt,
		FromCache: fromCache, Live: opts.Live}, problems
}

// DefaultUserAgent identifies the tool and a project contact page. An
// operator should override it with a real contact for a live source.
func DefaultUserAgent() string {
	return "sources/" + version.Version + " (+https://github.com/astr4liteEx/sources)"
}

func findFixture(p *pack.Pack, name string) (pack.Fixture, bool) {
	for _, fixture := range p.Fixtures {
		if fixture.Name == name {
			return fixture, true
		}
	}
	return pack.Fixture{}, false
}

func readFixture(opts Options, name string) ([]byte, error) {
	if !schema.RelativePath(name) {
		return nil, fmt.Errorf("%q is not a clean relative path", name)
	}
	var data []byte
	var err error
	if opts.ReadFile != nil {
		data, err = opts.ReadFile(name)
	} else {
		data, err = os.ReadFile(filepath.Join(opts.PackDir, filepath.FromSlash(name)))
	}
	if err != nil {
		return nil, err
	}
	if len(data) > schema.MaxPackBytes {
		return nil, fmt.Errorf("fixture is larger than %d bytes", schema.MaxPackBytes)
	}
	return data, nil
}

func fixtureTime(value string, override time.Time) (time.Time, error) {
	if !override.IsZero() {
		return override.UTC(), nil
	}
	if value == "" {
		value = pack.DefaultFixtureFetchedAt
	}
	if !schema.ValidTime(value) {
		return time.Time{}, fmt.Errorf("fixture fetched_at must be an RFC 3339 UTC timestamp ending in Z")
	}
	return time.Parse(time.RFC3339, value)
}

func sameInputs(left, right map[string]string) bool {
	if len(left) != len(right) {
		return false
	}
	for name, value := range left {
		if right[name] != value {
			return false
		}
	}
	return true
}

func inputProblems(errs []error) []Problem {
	problems := make([]Problem, 0, len(errs))
	for _, err := range errs {
		problems = append(problems, Problem{Rule: RuleInput, Level: LevelError, Message: err.Error()})
	}
	return problems
}

func authReference(opts Options) *egress.Auth {
	auth := opts.Pack.Request.Auth
	if auth == nil {
		return nil
	}
	return &egress.Auth{
		Type: auth.Type, Name: auth.Name, Required: auth.RequiredValue(),
		Header: auth.Header, Scheme: auth.Scheme, Dir: opts.PackDir,
	}
}

func rateLimiter(p *pack.Pack, auth *egress.Auth) *ratelimit.Limiter {
	limit := p.Request.RateLimit
	if limit == nil {
		// A source with no declared bucket still gets a pause register so a
		// Retry-After is honored if the caller retries.
		return ratelimit.New(0, time.Minute)
	}
	requests := limit.Requests
	if egress.AuthConfigured(auth) && limit.KeyedRequests > 0 {
		requests = limit.KeyedRequests
	}
	return ratelimit.New(requests, time.Duration(limit.WindowSeconds)*time.Second)
}

func requestHost(rawURL string) (string, error) {
	if !schema.SafeURL(rawURL) {
		return "", fmt.Errorf("request URL must be HTTPS without userinfo or a private host")
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Hostname() == "" {
		return "", fmt.Errorf("request URL has no host")
	}
	return parsed.Hostname(), nil
}

func egressProblem(err error) Problem {
	var httpErr *egress.HTTPError
	switch {
	case errors.Is(err, egress.ErrAuthMissing), errors.Is(err, egress.ErrAuthFile):
		return Problem{Rule: RuleAuth, Level: LevelError, Message: err.Error()}
	case errors.Is(err, egress.ErrHostNotAllowed), errors.Is(err, egress.ErrPrivateHost),
		errors.Is(err, egress.ErrRedirect), errors.Is(err, egress.ErrTooManyHops):
		return Problem{Rule: RuleEgress, Level: LevelError, Message: err.Error()}
	case errors.Is(err, egress.ErrTooLarge):
		return Problem{Rule: RuleLimit, Level: LevelError, Message: err.Error()}
	case errors.Is(err, egress.ErrContentType):
		return Problem{Rule: RuleParse, Level: LevelError, Message: err.Error()}
	case errors.As(err, &httpErr):
		return Problem{Rule: RuleHTTP, Level: LevelError, Message: httpErr.Error(), RetryAfter: httpErr.RetryAfter}
	case errors.Is(err, context.Canceled):
		return Problem{Rule: RuleTimeout, Level: LevelError, Message: "request was canceled"}
	case errors.Is(err, context.DeadlineExceeded):
		return Problem{Rule: RuleTimeout, Level: LevelError, Message: "request timed out"}
	default:
		return Problem{Rule: RuleEgress, Level: LevelError, Message: err.Error()}
	}
}
