package egress

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/astr4liteEx/sources/internal/ratelimit"
)

func testClient(server *httptest.Server) *Client {
	client := NewClient()
	client.AllowPrivate = true
	client.Transport = server.Client().Transport
	client.Now = func() time.Time { return time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC) }
	return client
}

func TestGETJSONWithAuthAndHeaders(t *testing.T) {
	t.Setenv("SOURCE_TOKEN", "s3cret")
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method = %s", r.Method)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer s3cret" {
			t.Errorf("Authorization = %q", got)
		}
		if got := r.Header.Get("User-Agent"); got != "sources-test/1 (+https://example.test/contact)" {
			t.Errorf("User-Agent = %q", got)
		}
		if got := r.Header.Get("Accept"); got != "application/json" {
			t.Errorf("Accept = %q", got)
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()
	client := testClient(server)
	response, err := client.Do(context.Background(), Request{
		URL: server.URL, DeclaredHost: "127.0.0.1", Method: "GET",
		Auth:    &Auth{Type: "env", Name: "SOURCE_TOKEN", Required: true, Header: "Authorization", Scheme: "Bearer"},
		Timeout: time.Second, MaxBytes: 1024,
		UserAgent: "sources-test/1 (+https://example.test/contact)",
	})
	if err != nil {
		t.Fatal(err)
	}
	if response.Status != 200 || string(response.Body) != `{"ok":true}` {
		t.Fatalf("response = %d %q", response.Status, response.Body)
	}
	if response.ContentType != "application/json; charset=utf-8" {
		t.Fatalf("content type = %q", response.ContentType)
	}
}

func TestAuthMissingAndOptional(t *testing.T) {
	t.Setenv("SOURCE_TOKEN", "")
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "" {
			t.Errorf("optional auth sent %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	client := testClient(server)
	_, err := client.Do(context.Background(), Request{
		URL: server.URL, DeclaredHost: "127.0.0.1", Method: "GET",
		Auth:    &Auth{Type: "env", Name: "SOURCE_TOKEN", Required: true},
		Timeout: time.Second, MaxBytes: 1024,
	})
	if !errors.Is(err, ErrAuthMissing) {
		t.Fatalf("required missing = %v, want ErrAuthMissing", err)
	}
	_, err = client.Do(context.Background(), Request{
		URL: server.URL, DeclaredHost: "127.0.0.1", Method: "GET",
		Auth:    &Auth{Type: "env", Name: "SOURCE_TOKEN", Required: false},
		Timeout: time.Second, MaxBytes: 1024,
	})
	if err != nil {
		t.Fatalf("optional missing = %v", err)
	}
}

func TestFileAuthMode(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "token")
	if err := os.WriteFile(name, []byte("file-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer file-secret" {
			t.Errorf("Authorization = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	client := testClient(server)
	_, err := client.Do(context.Background(), Request{
		URL: server.URL, DeclaredHost: "127.0.0.1", Method: "GET",
		Auth:    &Auth{Type: "file", Name: "token", Dir: dir, Required: true, Scheme: "Bearer"},
		Timeout: time.Second, MaxBytes: 1024,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(name, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = client.Do(context.Background(), Request{
		URL: server.URL, DeclaredHost: "127.0.0.1", Method: "GET",
		Auth:    &Auth{Type: "file", Name: "token", Dir: dir, Required: true},
		Timeout: time.Second, MaxBytes: 1024,
	})
	if !errors.Is(err, ErrAuthFile) {
		t.Fatalf("0644 file = %v, want ErrAuthFile", err)
	}
}

func TestPrivateAndMismatchedHosts(t *testing.T) {
	client := NewClient()
	_, err := client.Do(context.Background(), Request{
		URL: "https://127.0.0.1/", DeclaredHost: "127.0.0.1", Method: "GET",
		Timeout: time.Second, MaxBytes: 1024,
	})
	if !errors.Is(err, ErrPrivateHost) {
		t.Fatalf("literal loopback = %v, want ErrPrivateHost", err)
	}
	client.Resolver = func(context.Context, string) ([]net.IPAddr, error) {
		return []net.IPAddr{{IP: net.ParseIP("10.0.0.1")}}, nil
	}
	_, err = client.Do(context.Background(), Request{
		URL: "https://source.example.test/", DeclaredHost: "source.example.test", Method: "GET",
		Timeout: time.Second, MaxBytes: 1024,
	})
	if !errors.Is(err, ErrPrivateHost) {
		t.Fatalf("resolved private = %v, want ErrPrivateHost", err)
	}
	_, err = client.Do(context.Background(), Request{
		URL: "https://source.example.test/", DeclaredHost: "other.example.test", Method: "GET",
		Timeout: time.Second, MaxBytes: 1024,
	})
	if !errors.Is(err, ErrHostNotAllowed) {
		t.Fatalf("host mismatch = %v, want ErrHostNotAllowed", err)
	}
}

func TestRedirects(t *testing.T) {
	var redirectTo string
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/final" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"final":true}`))
			return
		}
		http.Redirect(w, r, redirectTo, http.StatusFound)
	}))
	defer server.Close()
	client := testClient(server)
	redirectTo = "/final"
	response, err := client.Do(context.Background(), Request{
		URL: server.URL + "/start", DeclaredHost: "127.0.0.1", Method: "GET",
		Timeout: time.Second, MaxBytes: 1024,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !response.Redirected || string(response.Body) != `{"final":true}` {
		t.Fatalf("same-host redirect = %v %q", response.Redirected, response.Body)
	}
	redirectTo = "https://evil.example.test/steal"
	_, err = client.Do(context.Background(), Request{
		URL: server.URL + "/start", DeclaredHost: "127.0.0.1", Method: "GET",
		Timeout: time.Second, MaxBytes: 1024,
	})
	if !errors.Is(err, ErrRedirect) {
		t.Fatalf("cross-host redirect = %v, want ErrRedirect", err)
	}
}

func TestLimitsContentTypeTimeoutAndRetryAfter(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/large":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(strings.Repeat("x", 2048)))
		case "/text":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("no"))
		case "/slow":
			time.Sleep(200 * time.Millisecond)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{}`))
		case "/limited":
			w.Header().Set("Retry-After", "2")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte("no"))
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer server.Close()
	client := testClient(server)
	base := Request{DeclaredHost: "127.0.0.1", Method: "GET", Timeout: time.Second, MaxBytes: 1024}
	base.URL = server.URL + "/large"
	if _, err := client.Do(context.Background(), base); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("large body = %v, want ErrTooLarge", err)
	}
	base.URL = server.URL + "/text"
	if _, err := client.Do(context.Background(), base); !errors.Is(err, ErrContentType) {
		t.Fatalf("text body = %v, want ErrContentType", err)
	}
	base.URL = server.URL + "/slow"
	base.Timeout = 50 * time.Millisecond
	if _, err := client.Do(context.Background(), base); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("slow body = %v, want deadline", err)
	}
	now := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	limiter := ratelimit.New(10, time.Minute)
	limiter.SetClock(func() time.Time { return now }, nil)
	base.URL = server.URL + "/limited"
	base.Timeout = time.Second
	_, err := client.Do(context.Background(), Request{
		URL: base.URL, DeclaredHost: base.DeclaredHost, Method: "GET",
		Timeout: base.Timeout, MaxBytes: base.MaxBytes, Limiter: limiter,
	})
	var httpErr *HTTPError
	if !errors.As(err, &httpErr) || httpErr.Status != 429 || httpErr.RetryAfter != 2*time.Second {
		t.Fatalf("429 = %v", err)
	}
	if got := limiter.PausedUntil(); !got.Equal(now.Add(2 * time.Second)) {
		t.Fatalf("pause until %v, want %v", got, now.Add(2*time.Second))
	}
}

func TestParseRetryAfter(t *testing.T) {
	now := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	if got := parseRetryAfter("3", now); got != 3*time.Second {
		t.Fatalf("seconds = %v", got)
	}
	if got := parseRetryAfter(now.Add(5*time.Second).Format(http.TimeFormat), now); got != 5*time.Second {
		t.Fatalf("http date = %v", got)
	}
	if got := parseRetryAfter("nonsense", now); got != 0 {
		t.Fatalf("invalid = %v", got)
	}
}

func TestNonGetRejected(t *testing.T) {
	_, err := NewClient().Do(context.Background(), Request{Method: "POST", URL: "https://example.test/", DeclaredHost: "example.test"})
	if !errors.Is(err, ErrMethod) {
		t.Fatalf("POST = %v", err)
	}
}
