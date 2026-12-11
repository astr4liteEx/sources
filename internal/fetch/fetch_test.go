package fetch

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/astr4liteEx/sources/internal/builtin"
	"github.com/astr4liteEx/sources/internal/cache"
	"github.com/astr4liteEx/sources/internal/egress"
	"github.com/astr4liteEx/sources/internal/jsonx"
	"github.com/astr4liteEx/sources/internal/pack"
	"github.com/astr4liteEx/sources/internal/ratelimit"
	"github.com/astr4liteEx/sources/internal/records"
	"github.com/astr4liteEx/sources/internal/source"
)

func fixtureOptions(t *testing.T, id string) Options {
	t.Helper()
	src, err := builtin.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	if len(src.Pack.Fixtures) == 0 {
		t.Fatalf("%s has no fixtures", id)
	}
	return Options{
		Pack: src.Pack, Fixture: src.Pack.Fixtures[0].Name,
		Trust: "built-in", Origin: "built-in", Enabled: true,
		ReadFile: builtin.ReadFile,
	}
}

func jsonLines(t *testing.T, values []any) string {
	t.Helper()
	var out strings.Builder
	for _, value := range values {
		line, err := jsonx.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		out.Write(line)
		out.WriteByte('\n')
	}
	return out.String()
}

func TestBuiltinFixturesAreDeterministicAndValid(t *testing.T) {
	for _, id := range []string{"eol-network", "endoflife-date"} {
		t.Run(id, func(t *testing.T) {
			opts := fixtureOptions(t, id)
			first, problems := Run(context.Background(), opts)
			if first == nil {
				t.Fatalf("no result: %+v", problems)
			}
			for _, problem := range problems {
				if problem.Level == LevelError {
					t.Fatalf("problem: %+v", problem)
				}
			}
			second, _ := Run(context.Background(), opts)
			if second == nil {
				t.Fatal("second run returned no result")
			}
			if got, want := jsonLines(t, second.Records), jsonLines(t, first.Records); got != want {
				t.Fatalf("fixture replay is not deterministic:\nfirst:  %s\nsecond: %s", want, got)
			}
			for _, record := range first.Records {
				for _, issue := range records.Validate(record) {
					if issue.Level == records.LevelError {
						t.Fatalf("invalid record: %s: %s", issue.Field, issue.Message)
					}
				}
			}
			if first.Release.Trust != "built-in" || first.Release.Origin != "built-in" {
				t.Fatalf("release = %+v", first.Release)
			}
			if first.Raw.Request.Status != 200 || len(first.Raw.PayloadSHA256) != 64 {
				t.Fatalf("raw = %+v", first.Raw)
			}
			if len(first.Observations) == 0 || len(first.Entities) == 0 {
				t.Fatal("no observations or entities")
			}
		})
	}
}

func TestEolNetworkPartialAndVocabularyMapping(t *testing.T) {
	src, err := builtin.Load("eol-network")
	if err != nil {
		t.Fatal(err)
	}
	response := map[string]any{
		"data": []any{
			map[string]any{
				"product_id":       "ACME-1",
				"product_name":     "Acme One",
				"lifecycle_status": "aging",
				"source":           map[string]any{"fetched_at": "2026-11-01T00:00:00Z"},
			},
		},
	}
	claims, err := pack.ExtractClaims(src.Pack, response, "2026-12-11T00:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	if len(claims) != 1 || claims[0].Predicate != "support_status" || claims[0].Value != "supported" {
		t.Fatalf("claims = %+v", claims)
	}
	if claims[0].AsOf != "2026-11-01T00:00:00Z" || claims[0].EntityKey != "ACME-1" {
		t.Fatalf("claim = %+v", claims[0])
	}
}

func TestEndoflifeDateOptionalEolAndStatusMapping(t *testing.T) {
	src, err := builtin.Load("endoflife-date")
	if err != nil {
		t.Fatal(err)
	}
	response := map[string]any{
		"schema_version": "1.2.1",
		"generated_at":   "2026-12-01T00:00:00Z",
		"result": []any{
			map[string]any{
				"name": "demo", "label": "Demo",
				"identifiers": []any{map[string]any{"type": "cpe", "id": "cpe:2.3:a:demo:demo"}},
				"releases": []any{
					map[string]any{
						"name": "1", "label": "1.x", "releaseDate": "2024-01-01",
						"isEol": false, "eolFrom": nil, "isMaintained": false,
					},
					map[string]any{
						"name": "2", "label": "2.x", "releaseDate": "2024-06-01",
						"isEol": false, "eolFrom": "2027-01-01", "isMaintained": true,
					},
				},
			},
		},
	}
	claims, err := pack.ExtractClaims(src.Pack, response, "2026-12-11T00:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	byKey := map[string]map[string]string{}
	for _, claim := range claims {
		if byKey[claim.EntityKey] == nil {
			byKey[claim.EntityKey] = map[string]string{}
		}
		byKey[claim.EntityKey][claim.Predicate] = claim.Value.(string)
	}
	if _, ok := byKey["demo/1"]["eol_date"]; ok {
		t.Fatalf("null eolFrom produced an eol_date: %+v", byKey["demo/1"])
	}
	if byKey["demo/1"]["support_status"] != "unsupported" {
		t.Fatalf("demo/1 status = %q", byKey["demo/1"]["support_status"])
	}
	if byKey["demo/2"]["support_status"] != "supported" || byKey["demo/2"]["eol_date"] != "2027-01-01" {
		t.Fatalf("demo/2 = %+v", byKey["demo/2"])
	}
	if claims[0].Identifiers["cpe"] != "cpe:2.3:a:demo:demo" {
		t.Fatalf("cpe = %+v", claims[0].Identifiers)
	}
}

func TestMalformedAndPartialFixtureResponses(t *testing.T) {
	src, err := builtin.Load("eol-network")
	if err != nil {
		t.Fatal(err)
	}
	request := map[string]any{
		"inputs": map[string]string{"product": "ACME-1"}, "method": "GET",
		"url": "https://eol.network/api/v1/search?q=ACME-1&per_page=50",
	}
	requestData, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name     string
		response string
		rule     string
	}{
		{
			name:     "malformed",
			response: `{"data": [`,
			rule:     RuleParse,
		},
		{
			name:     "missing identity",
			response: `{"data": [{"product_name": "No ID", "lifecycle_status": "aging"}]}`,
			rule:     RuleParse,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			write := func(name, body string) {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			write("request.json", string(requestData))
			write("response.json", tc.response)
			opts := Options{
				Pack: src.Pack, PackDir: dir, Fixture: "case",
				Trust: "built-in", Origin: "built-in", Enabled: true,
			}
			// Point the pack at the temporary fixture without changing its
			// request declaration or content hash.
			copyPack := *src.Pack
			copyPack.Fixtures = []pack.Fixture{{Name: "case", Request: "request.json", Response: "response.json", Observations: "unused.jsonl"}}
			opts.Pack = &copyPack
			result, problems := Run(context.Background(), opts)
			if result != nil {
				t.Fatalf("malformed response returned records")
			}
			found := false
			for _, problem := range problems {
				if problem.Rule == tc.rule && problem.Level == LevelError {
					found = true
				}
			}
			if !found {
				t.Fatalf("problems = %+v, want %s", problems, tc.rule)
			}
		})
	}
}

func TestLiveFakeTransportAndAuth(t *testing.T) {
	src, err := builtin.Load("eol-network")
	if err != nil {
		t.Fatal(err)
	}
	responseData, err := builtin.ReadFile("fixtures/eol-network/response.json")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	client := egress.NewClient()
	client.AllowPrivate = true
	client.Now = func() time.Time { return now }
	client.Resolver = func(context.Context, string) ([]net.IPAddr, error) {
		return []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}, nil
	}
	client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Hostname() != "source.example.test" {
			t.Fatalf("host = %s", r.URL.Hostname())
		}
		return &http.Response{
			StatusCode: 200, Status: "200 OK",
			Header:  http.Header{"Content-Type": []string{"application/json"}},
			Body:    io.NopCloser(bytes.NewReader(responseData)),
			Request: r,
		}, nil
	})
	live := *src.Pack
	live.Request.URL = "https://source.example.test/api/v1/search?q={product}&per_page=50"
	t.Setenv("EOL_NETWORK_API_KEY", "")
	result, problems := Run(context.Background(), Options{
		Pack: &live, Inputs: map[string]string{"product": "WS-C2960X-48FPD-L"},
		Live: true, Trust: "built-in", Origin: "built-in", Enabled: true,
		UserAgent: "sources-test/1 (+https://example.test/contact)", Client: client,
	})
	if result == nil {
		t.Fatalf("live run failed: %+v", problems)
	}
	for _, problem := range problems {
		if problem.Level == LevelError {
			t.Fatalf("problem: %+v", problem)
		}
	}
	if result.Raw.Request.Status != 200 || len(result.Observations) != 4 {
		t.Fatalf("result = %+v", result)
	}
	if result.Raw.FetchedAt != "2026-12-11T00:00:00Z" {
		t.Fatalf("fetched_at = %q", result.Raw.FetchedAt)
	}

	missing := live
	missing.Request.Auth = &pack.Auth{Type: "env", Name: "SOURCE_MISSING_TOKEN", Required: boolPtr(true)}
	t.Setenv("SOURCE_MISSING_TOKEN", "")
	_, problems = Run(context.Background(), Options{
		Pack: &missing, Inputs: map[string]string{"product": "WS-C2960X-48FPD-L"},
		Live: true, Trust: "built-in", Origin: "built-in", Enabled: true, Client: client,
	})
	if len(problems) != 1 || problems[0].Rule != RuleAuth {
		t.Fatalf("missing auth = %+v", problems)
	}
}

func TestModeAndInputErrors(t *testing.T) {
	src, err := builtin.Load("eol-network")
	if err != nil {
		t.Fatal(err)
	}
	if result, problems := Run(context.Background(), Options{Pack: src.Pack}); result != nil ||
		len(problems) != 1 || problems[0].Rule != RuleMode {
		t.Fatalf("no mode = %+v %+v", result, problems)
	}
	if result, problems := Run(context.Background(), Options{Pack: src.Pack, Live: true, Fixture: "x"}); result != nil ||
		len(problems) != 1 || problems[0].Rule != RuleMode {
		t.Fatalf("both modes = %+v %+v", result, problems)
	}
	if result, problems := Run(context.Background(), Options{Pack: src.Pack, Live: true, Inputs: map[string]string{"product": strings.Repeat("x", 201)}}); result != nil ||
		len(problems) != 1 || problems[0].Rule != RuleInput {
		t.Fatalf("long input = %+v %+v", result, problems)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func boolPtr(value bool) *bool { return &value }

func TestKeylessAndKeyedRateLimits(t *testing.T) {
	src, err := builtin.Load("eol-network")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	sleeps := 0
	setFake := func(l *ratelimit.Limiter) {
		l.SetClock(func() time.Time { return now }, func(_ context.Context, d time.Duration) error {
			sleeps++
			now = now.Add(d)
			return nil
		})
	}
	t.Setenv("EOL_NETWORK_API_KEY", "")
	keyless := rateLimiter(src.Pack, authReference(Options{Pack: src.Pack}))
	setFake(keyless)
	for i := 0; i < 10; i++ {
		if err := keyless.Wait(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if err := keyless.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	if sleeps == 0 {
		t.Fatal("keyless limit did not wait after 10 requests")
	}
	t.Setenv("EOL_NETWORK_API_KEY", "key")
	keyed := rateLimiter(src.Pack, authReference(Options{Pack: src.Pack}))
	sleeps = 0
	setFake(keyed)
	for i := 0; i < 60; i++ {
		if err := keyed.Wait(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if sleeps != 0 {
		t.Fatalf("keyed limit waited inside 60 requests: %d", sleeps)
	}
	if err := keyed.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	if sleeps == 0 {
		t.Fatal("keyed limit did not wait after 60 requests")
	}
}

func TestCacheLookupNegativeStaleAndPause(t *testing.T) {
	src, err := builtin.Load("eol-network")
	if err != nil {
		t.Fatal(err)
	}
	responseData, err := builtin.ReadFile("fixtures/eol-network/response.json")
	if err != nil {
		t.Fatal(err)
	}
	live := *src.Pack
	live.Request.URL = "https://source.example.test/api/v1/search?q={product}&per_page=50"
	inputs := map[string]string{"product": "WS-C2960X-48FPD-L"}
	requestURL := pack.RenderURL(live.Request.URL, inputs)
	release := source.Release(&live, "built-in", "built-in", true, time.Now(), "")
	fresh, err := cache.Entry(release, inputs, requestURL, responseData, time.Now(), false)
	if err != nil {
		t.Fatal(err)
	}
	lookup := func(ctx context.Context, _ records.CacheKey) (*records.CacheEntry, []byte, bool, error) {
		return fresh, responseData, true, nil
	}
	result, problems := Run(context.Background(), Options{
		Pack: &live, Inputs: inputs, Live: true, Trust: "built-in", Origin: "built-in",
		Enabled: true, CacheLookup: lookup,
	})
	if result == nil || !result.FromCache || len(result.Observations) == 0 {
		t.Fatalf("fresh cache = %+v, %+v", result, problems)
	}
	for _, problem := range problems {
		if problem.Level == LevelError {
			t.Fatalf("fresh cache problem: %+v", problem)
		}
	}

	negative, err := cache.Entry(release, inputs, requestURL, nil, time.Now(), true)
	if err != nil {
		t.Fatal(err)
	}
	result, problems = Run(context.Background(), Options{
		Pack: &live, Inputs: inputs, Live: true, Trust: "built-in", Origin: "built-in",
		Enabled: true, CacheLookup: func(context.Context, records.CacheKey) (*records.CacheEntry, []byte, bool, error) {
			return negative, nil, true, nil
		},
	})
	if result == nil || !result.FromCache || len(result.Records) != 1 || len(result.Observations) != 0 {
		t.Fatalf("negative cache = %+v", result)
	}
	found := false
	for _, problem := range problems {
		if problem.Rule == RuleCache && problem.Level == LevelWarning {
			found = true
		}
	}
	if !found {
		t.Fatalf("negative cache problems = %+v", problems)
	}

	expired, err := cache.Entry(release, inputs, requestURL, responseData, time.Now().Add(-8*24*time.Hour), false)
	if err != nil {
		t.Fatal(err)
	}
	client := egress.NewClient()
	client.AllowPrivate = true
	client.Resolver = func(context.Context, string) ([]net.IPAddr, error) {
		return []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}, nil
	}
	client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: 200, Status: "200 OK",
			Header: http.Header{"Content-Type": []string{"application/json"}},
			Body:   io.NopCloser(bytes.NewReader(responseData)), Request: r,
		}, nil
	})
	result, problems = Run(context.Background(), Options{
		Pack: &live, Inputs: inputs, Live: true, Trust: "built-in", Origin: "built-in",
		Enabled: true, Client: client,
		CacheLookup: func(context.Context, records.CacheKey) (*records.CacheEntry, []byte, bool, error) {
			return expired, responseData, true, nil
		},
	})
	if result == nil || result.FromCache || len(result.Observations) == 0 {
		t.Fatalf("stale cache did not refetch: %+v, %+v", result, problems)
	}

	result, problems = Run(context.Background(), Options{
		Pack: &live, Inputs: inputs, Live: true, Trust: "built-in", Origin: "built-in", Enabled: true,
		PauseLookup: func(context.Context, string) (time.Time, bool, error) {
			return time.Now().Add(time.Hour), true, nil
		},
	})
	if result != nil || len(problems) != 1 || problems[0].Rule != RuleLimit {
		t.Fatalf("pause = %+v, %+v", result, problems)
	}
}
