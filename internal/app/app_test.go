package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/astr4liteEx/sources/internal/version"
)

func run(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := Run(args, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestDescribe(t *testing.T) {
	code, stdout, stderr := run(t, "--describe")
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	if stderr != "" {
		t.Fatalf("stderr = %q, want empty", stderr)
	}
	if strings.Count(stdout, "\n") != 1 {
		t.Fatalf("describe is not one line: %q", stdout)
	}
	var got description
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("describe is not JSON: %v: %q", err, stdout)
	}
	want := description{
		Summary: "Local inventory source and fact platform",
		Usage:   "sources <command> [flags]",
		Version: version.String(),
	}
	if got != want {
		t.Fatalf("describe = %+v, want %+v", got, want)
	}
}

func TestVersion(t *testing.T) {
	for _, args := range [][]string{{"version"}, {"--version"}, {"-V"}} {
		code, stdout, stderr := run(t, args...)
		if code != 0 {
			t.Fatalf("%v: exit %d, stderr %q", args, code, stderr)
		}
		var got versionRecord
		if err := json.Unmarshal([]byte(stdout), &got); err != nil {
			t.Fatalf("%v: version is not JSON: %v: %q", args, err, stdout)
		}
		if got.Kind != "version" || got.SchemaVersion != 1 || got.Version != "0.0.0-dev" {
			t.Fatalf("%v: version record = %+v", args, got)
		}
		if got.SchemaVersions == nil || len(got.SchemaVersions) != 0 {
			t.Fatalf("%v: schema_versions = %#v, want empty object", args, got.SchemaVersions)
		}
	}
}

func TestHelp(t *testing.T) {
	for _, args := range [][]string{{"help"}, {"--help"}, {"-h"}} {
		code, stdout, stderr := run(t, args...)
		if code != 0 {
			t.Fatalf("%v: exit %d, stderr %q", args, code, stderr)
		}
		for _, want := range []string{"Usage:", "sources <command>", "version", "--describe"} {
			if !strings.Contains(stdout, want) {
				t.Fatalf("%v: help does not contain %q:\n%s", args, want, stdout)
			}
		}
	}
}

func TestUsageErrors(t *testing.T) {
	tests := [][]string{
		nil,
		{"unknown"},
		{"help", "extra"},
		{"version", "extra"},
		{"--describe", "extra"},
	}
	for _, args := range tests {
		code, stdout, stderr := run(t, args...)
		if code != 2 {
			t.Fatalf("%v: exit %d, want 2", args, code)
		}
		if stdout != "" {
			t.Fatalf("%v: stdout = %q, want empty", args, stdout)
		}
		if !strings.Contains(stderr, "sources:") || !strings.Contains(stderr, "sources help") {
			t.Fatalf("%v: stderr = %q", args, stderr)
		}
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) {
	return 0, errors.New("write failed")
}

func TestOutputFailure(t *testing.T) {
	var stderr bytes.Buffer
	if code := Run([]string{"version"}, failingWriter{}, &stderr); code != 3 {
		t.Fatalf("exit %d, want 3", code)
	}
	if !strings.Contains(stderr.String(), "write failed") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}
