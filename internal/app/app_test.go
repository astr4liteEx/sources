package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/astr4liteEx/sources/internal/version"
)

// run calls the command in process with an empty PATH, so extension discovery
// is deterministic and the test never runs another program.
func run(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	t.Setenv("PATH", t.TempDir())
	var stdout, stderr bytes.Buffer
	code := Run(context.Background(), args, strings.NewReader(""), &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

// documents decodes JSON Lines output. Every command in the scaffold writes
// one line.
func documents(t *testing.T, output string) []map[string]any {
	t.Helper()
	if output == "" {
		return nil
	}
	lines := strings.Split(strings.TrimSuffix(output, "\n"), "\n")
	docs := make([]map[string]any, 0, len(lines))
	for _, line := range lines {
		var doc map[string]any
		if err := json.Unmarshal([]byte(line), &doc); err != nil {
			t.Fatalf("not JSON Lines: %v: %q", err, line)
		}
		docs = append(docs, doc)
	}
	return docs
}

func TestVersion(t *testing.T) {
	code, stdout, stderr := run(t, "version")
	if code != 0 {
		t.Fatalf("version: exit %d, stderr %q", code, stderr)
	}
	if stderr != "" {
		t.Fatalf("version: stderr = %q, want empty", stderr)
	}
	docs := documents(t, stdout)
	if len(docs) != 1 {
		t.Fatalf("version: %d records, want 1", len(docs))
	}
	doc := docs[0]
	if doc["kind"] != "version" || doc["schema_version"] != float64(1) {
		t.Fatalf("version record = %v", doc)
	}
	if doc["version"] != version.Version {
		t.Fatalf("version = %v, want %q", doc["version"], version.Version)
	}
	versions, ok := doc["schema_versions"].(map[string]any)
	if !ok {
		t.Fatalf("schema_versions = %#v", doc["schema_versions"])
	}
	for _, kind := range []string{"version", "command", "problem", "sources-fact", "sources-match", "sources-cache-entry", "sources-snapshot", "sources-ingest-run"} {
		if versions[kind] != float64(1) {
			t.Errorf("schema_versions[%q] = %v, want 1", kind, versions[kind])
		}
	}

	flagCode, flagOut, flagErr := run(t, "--version")
	if flagCode != 0 || flagOut != stdout || flagErr != "" {
		t.Fatalf("--version = exit %d, stdout %q, stderr %q", flagCode, flagOut, flagErr)
	}
}

func TestDescribe(t *testing.T) {
	code, stdout, stderr := run(t, "--describe")
	if code != 0 {
		t.Fatalf("--describe: exit %d, stderr %q", code, stderr)
	}
	docs := documents(t, stdout)
	if len(docs) != 1 {
		t.Fatalf("--describe: %d lines, want 1", len(docs))
	}
	if docs[0]["summary"] == "" || docs[0]["version"] != version.Version {
		t.Fatalf("describe = %v", docs[0])
	}

	// Every built-in command answers --describe without doing work (P5.1).
	code, stdout, _ = run(t, "version", "--describe")
	if code != 0 {
		t.Fatalf("version --describe: exit %d", code)
	}
	docs = documents(t, stdout)
	if len(docs) != 1 || docs[0]["kind"] != "command" ||
		docs[0]["name"] != "version" || docs[0]["source"] != "builtin" {
		t.Fatalf("version --describe = %v", docs)
	}
}

func TestHelp(t *testing.T) {
	for _, args := range [][]string{{"--help"}, {"help"}} {
		code, stdout, stderr := run(t, args...)
		if code != 0 {
			t.Fatalf("%v: exit %d, stderr %q", args, code, stderr)
		}
		for _, want := range []string{"sources", "version", "--describe", "pack", "validate", "fetch"} {
			if !strings.Contains(stdout, want) {
				t.Fatalf("%v: help does not name %q:\n%s", args, want, stdout)
			}
		}
	}

	code, _, stderr := run(t)
	if code != 2 {
		t.Fatalf("bare tool: exit %d, want 2", code)
	}
	if !strings.Contains(stderr, "Usage:") {
		t.Fatalf("bare tool: stderr = %q", stderr)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

// TestNoNetwork proves the scaffold commands finish without a network call.
// The scaffold imports no HTTP client; this guard makes a future default-client
// call fail the test instead of leaving the suite.
func TestNoNetwork(t *testing.T) {
	oldTransport, oldClient := http.DefaultTransport, http.DefaultClient
	http.DefaultTransport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return nil, fmt.Errorf("unexpected network request to %s", r.URL)
	})
	http.DefaultClient = &http.Client{Transport: http.DefaultTransport}
	t.Cleanup(func() {
		http.DefaultTransport = oldTransport
		http.DefaultClient = oldClient
	})

	for _, args := range [][]string{
		{"version"}, {"--version"}, {"--describe"}, {"--help"}, {"help"},
		{"validate", "../../testdata/records/valid/all.jsonl"},
		{"pack", "validate", "../../testdata/packs/valid/acme-lifecycle.yaml"},
		{"pack", "describe", "../../testdata/packs/valid/acme-lifecycle.yaml"},
		{"fetch", "--builtin", "eol-network", "--fixture", "exact-and-similar", "--enable"},
		{"fetch", "--builtin", "endoflife-date", "--fixture", "full-dataset", "--enable"},
		{"fetch", "--pack", "../../testdata/packs/valid/acme-lifecycle.yaml", "--fixture", "widgetrouter"},
	} {
		code, _, stderr := run(t, args...)
		if code != 0 {
			t.Fatalf("%v: exit %d, stderr %q", args, code, stderr)
		}
	}
}

func TestLocalStoreCacheSnapshotAndBundleWorkflow(t *testing.T) {
	data := t.TempDir()
	for _, args := range [][]string{
		{"store", "init", "--data", data},
		{"fetch", "--builtin", "eol-network", "--fixture", "exact-and-similar", "--enable", "--save", "--data", data},
		{"cache", "verify", "--data", data},
	} {
		code, _, stderr := run(t, args...)
		if code != 0 {
			t.Fatalf("%v: exit %d, stderr %q", args, code, stderr)
		}
	}
	code, stdout, _ := run(t, "cache", "list", "--data", data)
	if code != 0 || stdout != "" {
		t.Fatalf("cache list = exit %d, %q", code, stdout)
	}

	code, stdout, stderr := run(t, "ingest", "../../testdata/records/valid/all.jsonl", "--data", data)
	if code != 0 {
		t.Fatalf("ingest: exit %d, stderr %q", code, stderr)
	}
	docs := documents(t, stdout)
	if len(docs) != 1 || docs[0]["kind"] != "sources-ingest-run" {
		t.Fatalf("ingest output = %v", docs)
	}
	code, stdout, _ = run(t, "facts", "list", "--current", "--data", data)
	if code != 0 {
		t.Fatalf("facts list: exit %d", code)
	}
	docs = documents(t, stdout)
	if len(docs) != 1 || docs[0]["kind"] != "sources-fact" {
		t.Fatalf("facts = %v", docs)
	}
	if _, ok := docs[0]["x-stale"].(bool); !ok {
		t.Fatalf("fact has no derived stale marker: %v", docs[0])
	}
	if docs[0]["snapshot_id"] != "snap-acme-2026-12-01" {
		t.Fatalf("fact snapshot_id = %v", docs[0]["snapshot_id"])
	}
	code, stdout, _ = run(t, "snapshot", "current", "--source-release", "srel-acme-lifecycle-1", "--data", data)
	if code != 0 || !strings.Contains(stdout, "snap-acme-2026-12-01") {
		t.Fatalf("snapshot current = exit %d, %q", code, stdout)
	}

	bundle := filepath.Join(t.TempDir(), "bundle.jsonl")
	code, _, stderr = run(t, "export", "--out", bundle, "--data", data)
	if code != 0 {
		t.Fatalf("export: exit %d, stderr %q", code, stderr)
	}
	other := t.TempDir()
	for _, args := range [][]string{
		{"store", "init", "--data", other},
		{"import", bundle, "--data", other},
	} {
		code, _, stderr := run(t, args...)
		if code != 0 {
			t.Fatalf("%v: exit %d, stderr %q", args, code, stderr)
		}
	}
	code, stdout, _ = run(t, "facts", "list", "--current", "--data", other)
	if code != 0 || !strings.Contains(stdout, "fact-acme-eol-1") ||
		!strings.Contains(stdout, "snap-acme-2026-12-01") {
		t.Fatalf("imported facts = exit %d, %q", code, stdout)
	}
	code, stdout, _ = run(t, "snapshot", "current", "--source-release", "srel-acme-lifecycle-1", "--data", other)
	if code != 0 || !strings.Contains(stdout, "snap-acme-2026-12-01") {
		t.Fatalf("imported current snapshot = exit %d, %q", code, stdout)
	}
}
