package app

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(parts ...string) string {
	return filepath.Join(append([]string{"..", "..", "testdata"}, parts...)...)
}

func TestValidateCommand(t *testing.T) {
	for _, args := range [][]string{
		{"validate", fixture("packs", "valid", "acme-lifecycle.yaml")},
		{"validate", fixture("records", "valid", "all.jsonl")},
	} {
		code, stdout, stderr := run(t, args...)
		if code != 0 {
			t.Fatalf("%v: exit %d, stderr %q, stdout %q", args, code, stderr, stdout)
		}
		if stdout != "" || stderr != "" {
			t.Fatalf("%v: stdout %q stderr %q, want both empty", args, stdout, stderr)
		}
	}
}

func TestValidateCommandReportsProblems(t *testing.T) {
	code, stdout, stderr := run(t, "validate", fixture("packs", "invalid", "trust-self-promotion.yaml"))
	if code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if !strings.Contains(stdout, `"kind":"problem"`) || !strings.Contains(stdout, `"rule":"pack.trust"`) {
		t.Fatalf("stdout = %q", stdout)
	}
	if !strings.Contains(stderr, "trust-self-promotion.yaml") || !strings.Contains(stderr, "trust") {
		t.Fatalf("stderr = %q", stderr)
	}
}

func TestValidateCommandMissingFile(t *testing.T) {
	code, stdout, stderr := run(t, "validate", "does-not-exist.yaml")
	if code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if !strings.Contains(stdout, `"rule":"input"`) || !strings.Contains(stderr, "does-not-exist.yaml") {
		t.Fatalf("stdout %q stderr %q", stdout, stderr)
	}
}

func TestValidateCommandUsageAndDescribe(t *testing.T) {
	code, _, _ := run(t, "validate")
	if code != 2 {
		t.Fatalf("no args: exit %d, want 2", code)
	}
	code, stdout, stderr := run(t, "validate", "--describe")
	if code != 0 {
		t.Fatalf("describe: exit %d, stderr %q", code, stderr)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("describe is not JSON: %v", err)
	}
	if doc["kind"] != "command" || doc["name"] != "validate" || doc["source"] != "builtin" {
		t.Fatalf("describe = %v", doc)
	}
}
