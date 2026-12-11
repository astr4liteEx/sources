package fetch

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/astr4liteEx/sources/internal/egress"
	"github.com/astr4liteEx/sources/internal/pack"
)

// TestCustomPackLiveFakeService runs the hand-written custom pack through the
// real live path against an in-process fake service. It resolves the invented
// host to loopback and injects the response, so the test is offline and never
// contacts example.test.
func TestCustomPackLiveFakeService(t *testing.T) {
	const packPath = "../../testdata/packs/custom/acme-observatory/acme-observatory.yaml"
	src, packProblems := pack.ValidateFile(packPath)
	if len(packProblems) > 0 {
		t.Fatalf("pack problems: %+v", packProblems)
	}
	response, err := os.ReadFile(filepath.Join(filepath.Dir(packPath), "response.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ACME_OBSERVATORY_TOKEN", "test-token-not-a-secret")
	now := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	client := egress.NewClient()
	client.AllowPrivate = true
	client.Now = func() time.Time { return now }
	client.Resolver = func(context.Context, string) ([]net.IPAddr, error) {
		return []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}, nil
	}
	client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Hostname() != "inventory.example.test" {
			t.Errorf("host = %s", r.URL.Hostname())
		}
		if r.URL.Path != "/acme/observatory" || r.URL.Query().Get("product") != "nebula" {
			t.Errorf("request = %s", r.URL)
		}
		if got := r.Header.Get("Authorization"); !strings.HasPrefix(got, "Bearer ") {
			t.Errorf("authorization = %q", got)
		}
		return &http.Response{
			StatusCode: 200, Status: "200 OK",
			Header:  http.Header{"Content-Type": []string{"application/json"}},
			Body:    io.NopCloser(bytes.NewReader(response)),
			Request: r,
		}, nil
	})

	result, problems := Run(context.Background(), Options{
		Pack: src, PackDir: filepath.Dir(packPath),
		Inputs: map[string]string{"product": "nebula"}, Live: true,
		Trust: "unknown", Origin: "import", Enabled: false,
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
	if result.Raw.Request.Status != 200 || len(result.Observations) != 6 {
		t.Fatalf("result = %+v", result)
	}
	if result.Release.Origin != "import" || result.Release.Trust != "unknown" || result.Release.Enabled != nil && *result.Release.Enabled {
		t.Fatalf("release = %+v", result.Release)
	}
}
