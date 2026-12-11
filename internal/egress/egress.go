// Package egress is the bounded HTTP client for declared source packs. It
// sends GET requests only, pins the declared host, re-checks every resolved
// address, rejects cross-host redirects, enforces the pack's time and byte
// limits, reads auth from the environment or a 0600 file, and never puts a
// secret in an error.
package egress

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/astr4liteEx/sources/internal/ratelimit"
)

var (
	ErrHostNotAllowed = errors.New("host is not the declared source host")
	ErrPrivateHost    = errors.New("host resolves to a private or unsafe address")
	ErrRedirect       = errors.New("redirect goes outside the declared source host")
	ErrTooLarge       = errors.New("response is larger than the declared limit")
	ErrContentType    = errors.New("response is not JSON")
	ErrAuthMissing    = errors.New("auth reference is not set")
	ErrAuthFile       = errors.New("auth file is not a readable owner-only regular file")
	ErrMethod         = errors.New("only GET is allowed")
	ErrTooManyHops    = errors.New("too many redirects")
)

// Auth is one resolved auth reference. Header and Scheme describe how the
// value is sent; Dir is the pack directory for a relative file reference.
type Auth struct {
	Type     string
	Name     string
	Required bool
	Header   string
	Scheme   string
	Dir      string
}

// AuthError names the missing reference, never its value.
type AuthError struct{ Name string }

func (e *AuthError) Error() string { return "auth reference " + e.Name + " is not set" }
func (e *AuthError) Unwrap() error { return ErrAuthMissing }

// Request is one bounded source request.
type Request struct {
	URL          string
	DeclaredHost string
	Method       string
	Headers      map[string]string
	Auth         *Auth
	Timeout      time.Duration
	MaxBytes     int64
	UserAgent    string
	Limiter      *ratelimit.Limiter
}

// Response is the accepted 200 JSON response.
type Response struct {
	URL         string
	Status      int
	Header      http.Header
	Body        []byte
	FetchedAt   time.Time
	ContentType string
	Redirected  bool
}

// HTTPError is a non-200 answer. RetryAfter is zero when the source did not
// ask for a pause.
type HTTPError struct {
	Status     int
	RetryAfter time.Duration
}

func (e *HTTPError) Error() string {
	if e.RetryAfter > 0 {
		return fmt.Sprintf("source returned HTTP %d (retry after %s)", e.Status, e.RetryAfter.Round(time.Second))
	}
	return fmt.Sprintf("source returned HTTP %d", e.Status)
}

// TransportError keeps the query out of the message; the cause stays wrapped.
type TransportError struct {
	Host string
	Err  error
}

func (e *TransportError) Error() string { return "request to " + e.Host + " failed" }
func (e *TransportError) Unwrap() error { return e.Err }

// Client is the egress implementation. A zero Client is not ready; use
// NewClient. The exported hooks exist for deterministic tests.
type Client struct {
	Now          func() time.Time
	Resolver     func(context.Context, string) ([]net.IPAddr, error)
	Transport    http.RoundTripper
	AllowPrivate bool
	MaxRedirects int
}

// NewClient returns the production client.
func NewClient() *Client {
	return &Client{
		Now:          time.Now,
		Resolver:     net.DefaultResolver.LookupIPAddr,
		MaxRedirects: 3,
	}
}

func (c *Client) now() time.Time {
	if c.Now == nil {
		return time.Now()
	}
	return c.Now()
}

func (c *Client) lookup(ctx context.Context, host string) ([]net.IPAddr, error) {
	if c.Resolver == nil {
		return net.DefaultResolver.LookupIPAddr(ctx, host)
	}
	return c.Resolver(ctx, host)
}

// Do performs one GET and returns only a bounded 200 JSON body.
func (c *Client) Do(ctx context.Context, req Request) (*Response, error) {
	if req.Method != "GET" {
		return nil, ErrMethod
	}
	parsed, err := url.Parse(req.URL)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil {
		return nil, fmt.Errorf("request URL must be an HTTPS URL without userinfo")
	}
	host := strings.ToLower(parsed.Hostname())
	declared := strings.ToLower(req.DeclaredHost)
	if declared == "" {
		declared = host
	}
	if host != declared {
		return nil, ErrHostNotAllowed
	}
	secret, hasAuth, err := resolveAuth(req.Auth)
	if err != nil {
		return nil, err
	}
	if err := c.checkHost(ctx, host); err != nil {
		return nil, err
	}
	headers := make(http.Header, len(req.Headers)+3)
	for name, value := range req.Headers {
		headers.Set(name, value)
	}
	if headers.Get("Accept") == "" {
		headers.Set("Accept", "application/json")
	}
	if headers.Get("User-Agent") == "" {
		headers.Set("User-Agent", req.UserAgent)
	}
	if hasAuth {
		auth := req.Auth
		header := auth.Header
		if header == "" {
			header = "Authorization"
		}
		value := secret
		if auth.Scheme != "" {
			value = auth.Scheme + " " + secret
		}
		headers.Set(header, value)
	}

	timeout := req.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	maxBytes := req.MaxBytes
	if maxBytes <= 0 {
		return nil, fmt.Errorf("max_bytes must be positive")
	}
	redirected := false
	maxRedirects := c.MaxRedirects
	if maxRedirects <= 0 {
		maxRedirects = 3
	}
	declaredAuthority := parsed.Host
	checkRedirect := func(next *http.Request, via []*http.Request) error {
		if len(via) >= maxRedirects {
			return ErrTooManyHops
		}
		if !strings.EqualFold(next.URL.Host, declaredAuthority) ||
			!strings.EqualFold(next.URL.Hostname(), declared) {
			return ErrRedirect
		}
		if err := c.checkHost(next.Context(), next.URL.Hostname()); err != nil {
			return err
		}
		redirected = true
		return nil
	}
	transport := c.Transport
	if transport == nil {
		transport = &http.Transport{
			Proxy:                 nil,
			ForceAttemptHTTP2:     true,
			DisableKeepAlives:     true,
			TLSHandshakeTimeout:   timeout,
			ResponseHeaderTimeout: timeout,
			DialContext:           c.dialContext(timeout),
			TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
		}
	}
	client := &http.Client{Transport: transport, Timeout: timeout, CheckRedirect: checkRedirect}
	if req.Limiter != nil {
		if err := req.Limiter.Wait(ctx); err != nil {
			return nil, err
		}
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, req.URL, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	for name, values := range headers {
		httpReq.Header[name] = values
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		switch {
		case errors.Is(err, ErrRedirect), errors.Is(err, ErrPrivateHost), errors.Is(err, ErrTooManyHops):
			return nil, err
		case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
			return nil, err
		default:
			return nil, &TransportError{Host: host, Err: err}
		}
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, &TransportError{Host: host, Err: err}
	}
	if int64(len(body)) > maxBytes {
		return nil, ErrTooLarge
	}
	contentType := resp.Header.Get("Content-Type")
	if resp.StatusCode != http.StatusOK {
		retryAfter := parseRetryAfter(resp.Header.Get("Retry-After"), c.now())
		if req.Limiter != nil && retryAfter > 0 {
			req.Limiter.Pause(retryAfter)
		}
		return nil, &HTTPError{Status: resp.StatusCode, RetryAfter: retryAfter}
	}
	if !jsonContentType(contentType) {
		return nil, ErrContentType
	}
	return &Response{
		URL: req.URL, Status: resp.StatusCode, Header: resp.Header,
		Body: body, FetchedAt: c.now().UTC().Truncate(time.Second),
		ContentType: contentType, Redirected: redirected,
	}, nil
}

func (c *Client) dialContext(timeout time.Duration) func(context.Context, string, string) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: timeout}
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		ips, err := c.lookup(ctx, host)
		if err != nil {
			return nil, err
		}
		var last error
		for _, candidate := range ips {
			if !c.AllowPrivate && !publicIP(candidate.IP) {
				return nil, ErrPrivateHost
			}
			conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(candidate.IP.String(), port))
			if err == nil {
				return conn, nil
			}
			last = err
		}
		if last == nil {
			last = fmt.Errorf("host resolved to no addresses")
		}
		return nil, last
	}
}

func (c *Client) checkHost(ctx context.Context, host string) error {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return ErrPrivateHost
	}
	if ip := net.ParseIP(host); ip != nil {
		if !c.AllowPrivate && !publicIP(ip) {
			return ErrPrivateHost
		}
		return nil
	}
	ips, err := c.lookup(ctx, host)
	if err != nil {
		return &TransportError{Host: host, Err: err}
	}
	if len(ips) == 0 {
		return &TransportError{Host: host, Err: fmt.Errorf("host resolved to no addresses")}
	}
	for _, candidate := range ips {
		if !c.AllowPrivate && !publicIP(candidate.IP) {
			return ErrPrivateHost
		}
	}
	return nil
}

func publicIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	return !ip.IsLoopback() && !ip.IsPrivate() && !ip.IsLinkLocalUnicast() &&
		!ip.IsLinkLocalMulticast() && !ip.IsMulticast() && !ip.IsUnspecified() &&
		!ip.IsInterfaceLocalMulticast()
}

func resolveAuth(auth *Auth) (string, bool, error) {
	if auth == nil {
		return "", false, nil
	}
	switch auth.Type {
	case "env":
		value, ok := os.LookupEnv(auth.Name)
		if !ok || strings.TrimSpace(value) == "" {
			if auth.Required {
				return "", false, &AuthError{Name: auth.Name}
			}
			return "", false, nil
		}
		return strings.TrimSpace(value), true, nil
	case "file":
		name := auth.Name
		if !filepath.IsAbs(name) {
			name = filepath.Join(auth.Dir, filepath.FromSlash(name))
		}
		info, err := os.Stat(name)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 || info.Mode().Perm()&0o400 == 0 {
			if auth.Required {
				return "", false, ErrAuthFile
			}
			return "", false, nil
		}
		data, err := os.ReadFile(name)
		if err != nil {
			return "", false, ErrAuthFile
		}
		value := strings.TrimSpace(string(data))
		if value == "" {
			if auth.Required {
				return "", false, &AuthError{Name: auth.Name}
			}
			return "", false, nil
		}
		return value, true, nil
	default:
		return "", false, fmt.Errorf("unsupported auth type %q", auth.Type)
	}
}

// AuthConfigured reports whether the reference resolves without exposing the
// value. It is used to choose a keyed rate limit before a request.
func AuthConfigured(auth *Auth) bool {
	if auth == nil {
		return false
	}
	switch auth.Type {
	case "env":
		value, ok := os.LookupEnv(auth.Name)
		return ok && strings.TrimSpace(value) != ""
	case "file":
		name := auth.Name
		if !filepath.IsAbs(name) {
			name = filepath.Join(auth.Dir, filepath.FromSlash(name))
		}
		info, err := os.Stat(name)
		return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o077 == 0 && info.Mode().Perm()&0o400 != 0
	default:
		return false
	}
}

func jsonContentType(value string) bool {
	if value == "" {
		return false
	}
	mediaType, _, err := mime.ParseMediaType(value)
	if err != nil {
		return false
	}
	return mediaType == "application/json" || strings.HasSuffix(mediaType, "+json")
}

// parseRetryAfter accepts delta-seconds or an HTTP date.
func parseRetryAfter(value string, now time.Time) time.Duration {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil {
		if seconds <= 0 {
			return 0
		}
		const maxSeconds = int64((1<<63 - 1) / int64(time.Second))
		if seconds > maxSeconds {
			seconds = maxSeconds
		}
		return time.Duration(seconds) * time.Second
	}
	if when, err := http.ParseTime(value); err == nil && when.After(now) {
		return when.Sub(now)
	}
	return 0
}
