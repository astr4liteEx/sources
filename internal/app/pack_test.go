package app

import (
	"strings"
	"testing"
)

const customPack = "../../testdata/packs/custom/acme-observatory/acme-observatory.yaml"

// TestCustomPackValidateDescribeAndFetch is the 03.7 acceptance test for the
// hand-written custom pack: the structural validator, the definition record,
// and an offline fixture replay all use the same declarations.
func TestCustomPackValidateDescribeAndFetch(t *testing.T) {
	code, stdout, stderr := run(t, "pack", "validate", customPack)
	if code != 0 {
		t.Fatalf("pack validate: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if stdout != "" {
		t.Fatalf("pack validate: stdout = %q, want no problems", stdout)
	}

	code, stdout, stderr = run(t, "pack", "describe", customPack)
	if code != 0 {
		t.Fatalf("pack describe: exit %d, stderr %q", code, stderr)
	}
	docs := documents(t, stdout)
	if len(docs) != 1 {
		t.Fatalf("pack describe: %d records, want 1", len(docs))
	}
	definition := docs[0]
	if definition["kind"] != "sources-source-definition" ||
		definition["id"] != "acme-observatory" ||
		definition["source_id"] != "acme-observatory" ||
		definition["mode"] != "query" {
		t.Fatalf("definition = %v", definition)
	}
	if !strings.HasPrefix(definition["content_hash"].(string), "sha256:") ||
		!strings.HasPrefix(definition["policy_hash"].(string), "sha256:") {
		t.Fatalf("hashes = %v / %v", definition["content_hash"], definition["policy_hash"])
	}
	if _, ok := definition["trust"]; ok {
		t.Fatalf("a pack file must not describe a trust decision: %v", definition)
	}

	code, stdout, stderr = run(t, "fetch", "--pack", customPack, "--fixture", "observatory")
	if code != 0 {
		t.Fatalf("fetch fixture: exit %d, stderr %q", code, stderr)
	}
	docs = documents(t, stdout)
	observations := 0
	seen := map[string]bool{}
	for _, doc := range docs {
		switch doc["kind"] {
		case "sources-source-release":
			if doc["origin"] != "local-file" || doc["trust"] != "local" {
				t.Fatalf("fixture release = %v", doc)
			}
		case "sources-observation":
			observations++
			seen[doc["predicate"].(string)+"/"+doc["value"].(string)] = true
			if doc["as_of"] != "2026-12-01T00:00:00Z" {
				t.Fatalf("observation as_of = %v", doc["as_of"])
			}
		}
	}
	if observations != 6 {
		t.Fatalf("observations = %d, want 6", observations)
	}
	for _, key := range []string{
		"eol_date/2028-02-14",
		"release_date/2023-02-14",
		"support_status/supported",
		"eol_date/2026-09-01",
		"release_date/2020-09-01",
		"support_status/end_of_life",
	} {
		if !seen[key] {
			t.Errorf("missing observation %s", key)
		}
	}
}

// TestCustomPackImportListShowRemove covers the local install workflow. Import
// records the definition and a disabled release; list/show read them back;
// remove deletes an install that has no provenance.
func TestCustomPackImportListShowRemove(t *testing.T) {
	data := t.TempDir()
	if code, _, stderr := run(t, "store", "init", "--data", data); code != 0 {
		t.Fatalf("store init: exit %d, stderr %q", code, stderr)
	}

	code, stdout, stderr := run(t, "pack", "import", customPack, "--data", data)
	if code != 0 {
		t.Fatalf("pack import: exit %d, stderr %q", code, stderr)
	}
	docs := documents(t, stdout)
	if len(docs) != 2 ||
		docs[0]["kind"] != "sources-source-definition" ||
		docs[1]["kind"] != "sources-source-release" {
		t.Fatalf("pack import = %v", docs)
	}
	release := docs[1]
	if release["origin"] != "import" || release["trust"] != "unknown" || release["enabled"] != false {
		t.Fatalf("imported release must default to disabled/unknown: %v", release)
	}
	releaseID := release["id"].(string)

	code, stdout, stderr = run(t, "pack", "list", "--data", data)
	if code != 0 {
		t.Fatalf("pack list: exit %d, stderr %q", code, stderr)
	}
	docs = documents(t, stdout)
	if len(docs) != 1 || docs[0]["id"] != releaseID || docs[0]["source_id"] != "acme-observatory" {
		t.Fatalf("pack list = %v", docs)
	}

	code, stdout, stderr = run(t, "pack", "show", "acme-observatory", "--data", data)
	if code != 0 {
		t.Fatalf("pack show: exit %d, stderr %q", code, stderr)
	}
	docs = documents(t, stdout)
	if len(docs) != 2 ||
		docs[0]["kind"] != "sources-source-definition" ||
		docs[1]["kind"] != "sources-source-release" ||
		docs[0]["name"] != "Acme Observatory hardware reference" {
		t.Fatalf("pack show = %v", docs)
	}

	code, stdout, stderr = run(t, "pack", "list", "--source", "other-source", "--data", data)
	if code != 0 || stdout != "" {
		t.Fatalf("pack list --source other = exit %d, %q, %q", code, stdout, stderr)
	}

	code, stdout, stderr = run(t, "pack", "remove", "acme-observatory", "--data", data)
	if code != 0 {
		t.Fatalf("pack remove: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	code, stdout, _ = run(t, "pack", "list", "--data", data)
	if code != 0 || stdout != "" {
		t.Fatalf("pack list after remove = exit %d, %q", code, stdout)
	}
}

// TestCustomPackRemoveRefusesProvenance proves that uninstalling never orphans
// facts or raw payloads. The pack file can still be deleted; the installed
// release and its provenance stay.
func TestCustomPackRemoveRefusesProvenance(t *testing.T) {
	data := t.TempDir()
	code, _, stderr := run(t, "fetch", "--pack", customPack, "--fixture", "observatory", "--save", "--data", data)
	if code != 0 {
		t.Fatalf("fixture save: exit %d, stderr %q", code, stderr)
	}
	code, stdout, stderr := run(t, "pack", "remove", "acme-observatory", "--data", data)
	if code != 1 {
		t.Fatalf("remove with provenance = exit %d, want 1; stdout %q stderr %q", code, stdout, stderr)
	}
	if !strings.Contains(stdout, `"rule":"pack.remove"`) {
		t.Fatalf("remove problem = %q", stdout)
	}
	code, stdout, _ = run(t, "pack", "list", "--data", data)
	if code != 0 || !strings.Contains(stdout, `"source_id":"acme-observatory"`) {
		t.Fatalf("release vanished after a refused remove: exit %d, %q", code, stdout)
	}
}
