package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func findDoc(t *testing.T, docs []map[string]any, kind, key string, value any) map[string]any {
	t.Helper()
	for _, doc := range docs {
		if doc["kind"] != kind {
			continue
		}
		if key == "" || doc[key] == value {
			return doc
		}
	}
	t.Fatalf("no %s record with %s=%v in %v", kind, key, value, docs)
	return nil
}

func countDocs(docs []map[string]any, kind, status string) int {
	count := 0
	for _, doc := range docs {
		if doc["kind"] == kind && (status == "" || doc["status"] == status) {
			count++
		}
	}
	return count
}

func TestMatchWorkflow(t *testing.T) {
	data := t.TempDir()
	for _, args := range [][]string{
		{"store", "init", "--data", data},
		{"ingest", "../../testdata/records/matching/release.jsonl", "--data", data},
	} {
		code, _, stderr := run(t, args...)
		if code != 0 {
			t.Fatalf("%v: exit %d, stderr %q", args, code, stderr)
		}
	}
	code, stdout, stderr := run(t, "subject", "put", "../../testdata/records/matching/subjects.jsonl", "--data", data)
	if code != 0 {
		t.Fatalf("subject put: exit %d, stderr %q", code, stderr)
	}
	docs := documents(t, stdout)
	if countDocs(docs, "sources-subject", "") != 3 {
		t.Fatalf("subject put = %v", docs)
	}
	cycle := findDoc(t, docs, "sources-match", "subject_id", "subj-widgetapp-85")
	if cycle["source_entity_id"] != "sent-wa-85" || cycle["tier"] != float64(2) ||
		cycle["status"] != "proposed" || cycle["confidence"] != "high" {
		t.Fatalf("cycle match = %v", cycle)
	}
	ambiguous := findDoc(t, docs, "sources-match", "subject_id", "subj-widgetapp-90")
	if ambiguous["status"] != "ambiguous" || ambiguous["tier"] != float64(6) {
		t.Fatalf("ambiguous match = %v", ambiguous)
	}

	code, stdout, _ = run(t, "match", "ambiguous", "--data", data)
	if code != 0 || countDocs(documents(t, stdout), "sources-match", "ambiguous") != 1 {
		t.Fatalf("match ambiguous = exit %d, %q", code, stdout)
	}
	code, stdout, _ = run(t, "match", "unmatched", "--data", data)
	if code != 0 {
		t.Fatalf("match unmatched: exit %d", code)
	}
	unmatched := documents(t, stdout)
	if findDoc(t, unmatched, "sources-subject", "id", "subj-router-9300") == nil {
		t.Fatalf("router not unmatched: %v", unmatched)
	}

	code, stdout, stderr = run(t, "alias", "add", "subj-router-9300", "--alias", "ACME-WR4K",
		"--kind", "scanner", "--actor", "reviewer", "--data", data)
	if code != 0 {
		t.Fatalf("alias add: exit %d, stderr %q", code, stderr)
	}
	aliasMatch := findDoc(t, documents(t, stdout), "sources-match", "subject_id", "subj-router-9300")
	if aliasMatch["tier"] != float64(3) || aliasMatch["status"] != "proposed" {
		t.Fatalf("alias match = %v", aliasMatch)
	}

	cycleID, _ := cycle["id"].(string)
	code, stdout, stderr = run(t, "match", "confirm", cycleID, "--actor", "reviewer",
		"--note", "checked the 8.5 cycle", "--data", data)
	if code != 0 {
		t.Fatalf("match confirm: exit %d, stderr %q", code, stderr)
	}
	confirmed := findDoc(t, documents(t, stdout), "sources-match", "status", "confirmed")
	if confirmed["tier"] != float64(0) || confirmed["method"] != "manual" {
		t.Fatalf("confirmed = %v", confirmed)
	}
	if _, ok := confirmed["override"].(map[string]any); !ok {
		t.Fatalf("confirmed has no override: %v", confirmed)
	}

	code, stdout, stderr = run(t, "match", "re-evaluate", "--subject", "subj-widgetapp-85", "--data", data)
	if code != 0 || stdout != "" {
		t.Fatalf("manual match did not survive re-evaluation: exit %d, out %q, err %q", code, stdout, stderr)
	}

	ambiguousID, _ := ambiguous["id"].(string)
	code, stdout, stderr = run(t, "match", "reject", ambiguousID, "--actor", "reviewer",
		"--note", "two candidate rows", "--data", data)
	if code != 0 {
		t.Fatalf("match reject: exit %d, stderr %q", code, stderr)
	}
	rejected := findDoc(t, documents(t, stdout), "sources-match", "status", "rejected")
	if rejected["tier"] != float64(6) || rejected["method"] != "none" {
		t.Fatalf("rejected = %v", rejected)
	}

	rejectedID, _ := rejected["id"].(string)
	code, stdout, stderr = run(t, "match", "override", rejectedID, "--entity", "sent-wa-90-a",
		"--actor", "reviewer", "--note", "primary row is authoritative", "--data", data)
	if code != 0 {
		t.Fatalf("match override: exit %d, stderr %q", code, stderr)
	}
	overridden := findDoc(t, documents(t, stdout), "sources-match", "status", "confirmed")
	if overridden["tier"] != float64(0) || overridden["source_entity_id"] != "sent-wa-90-a" {
		t.Fatalf("override = %v", overridden)
	}

	code, stdout, _ = run(t, "match", "list", "--status", "confirmed", "--data", data)
	if code != 0 || countDocs(documents(t, stdout), "sources-match", "confirmed") != 2 {
		t.Fatalf("confirmed list = exit %d, %q", code, stdout)
	}

	// A changed subject revision marks the manual decision stale and asks
	// for a new decision instead of silently reusing it.
	revision := filepath.Join(t.TempDir(), "revision.jsonl")
	subject := map[string]any{
		"kind": "sources-subject", "schema_version": 1, "id": "subj-widgetapp-85", "revision": "rev-2",
		"identity": map[string]any{
			"manufacturer": "Acme", "product": "WidgetApp Server",
			"version": "8.5.63", "release": "8.5",
		},
	}
	encoded, _ := json.Marshal(subject)
	if err := os.WriteFile(revision, append(encoded, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr = run(t, "subject", "put", revision, "--data", data)
	if code != 0 {
		t.Fatalf("subject revision put: exit %d, stderr %q", code, stderr)
	}
	revised := documents(t, stdout)
	if countDocs(revised, "sources-match", "stale") != 1 || countDocs(revised, "sources-match", "proposed") != 1 {
		t.Fatalf("revision change = %v", revised)
	}
}

func TestMatchConflictView(t *testing.T) {
	data := t.TempDir()
	for _, args := range [][]string{
		{"store", "init", "--data", data},
		{"ingest", "../../testdata/records/valid/all.jsonl", "--data", data},
	} {
		code, _, stderr := run(t, args...)
		if code != 0 {
			t.Fatalf("%v: exit %d, stderr %q", args, code, stderr)
		}
	}
	code, stdout, stderr := run(t, "match", "conflicts", "--open", "--data", data)
	if code != 0 {
		t.Fatalf("match conflicts: exit %d, stderr %q", code, stderr)
	}
	conflict := findDoc(t, documents(t, stdout), "sources-conflict", "status", "open")
	id, _ := conflict["id"].(string)
	code, stdout, stderr = run(t, "match", "conflict", id, "--data", data)
	if code != 0 || !strings.Contains(stdout, id) {
		t.Fatalf("match conflict = exit %d, out %q, err %q", code, stdout, stderr)
	}
}
