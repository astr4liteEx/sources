package schema_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	"github.com/astr4liteEx/sources/internal/records"
	"github.com/astr4liteEx/sources/internal/schema"
)

func TestVocabularyVersionAndNames(t *testing.T) {
	if schema.VocabularyVersion != 1 {
		t.Fatalf("VocabularyVersion = %d, want 1", schema.VocabularyVersion)
	}
	want := []string{"eol_date", "support_status", "release_date", "cve", "affected_range", "fixed_version", "severity", "kev", "epss"}
	if got := schema.PredicateNames(); !reflect.DeepEqual(got, want) {
		t.Fatalf("PredicateNames = %v, want %v", got, want)
	}
	for _, p := range schema.Predicates {
		if p.Description == "" || len(p.Granularity) == 0 {
			t.Errorf("%s has no description or granularity", p.Name)
		}
		if p.ValueType == schema.ValueEnum && len(p.Values) == 0 {
			t.Errorf("%s is an enum with no values", p.Name)
		}
	}
}

func TestPublishedVocabularyMatchesGo(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "schema", "vocabulary.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Version    int                `json:"vocabulary_version"`
		Predicates []schema.Predicate `json:"predicates"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Version != schema.VocabularyVersion {
		t.Fatalf("published version %d, Go %d", doc.Version, schema.VocabularyVersion)
	}
	if !reflect.DeepEqual(doc.Predicates, schema.Predicates) {
		t.Fatalf("published vocabulary differs from internal/schema.Predicates")
	}
}

func TestPublishedRecordSchemas(t *testing.T) {
	kinds := records.Kinds()
	names := make([]string, 0, len(kinds))
	for kind := range kinds {
		names = append(names, kind)
	}
	sort.Strings(names)
	for _, kind := range names {
		path := filepath.Join("..", "..", "schema", kind+".schema.json")
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		var doc struct {
			Schema               string         `json:"$schema"`
			ID                   string         `json:"$id"`
			AdditionalProperties *bool          `json:"additionalProperties"`
			Properties           map[string]any `json:"properties"`
		}
		if err := json.Unmarshal(data, &doc); err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		if doc.Schema != "https://json-schema.org/draft/2020-12/schema" {
			t.Errorf("%s: schema = %q", kind, doc.Schema)
		}
		if doc.AdditionalProperties == nil || !*doc.AdditionalProperties {
			t.Errorf("%s: additionalProperties must be true", kind)
		}
		kindMember, ok := doc.Properties["kind"].(map[string]any)
		if !ok || kindMember["const"] != kind {
			t.Errorf("%s: kind const = %#v", kind, doc.Properties["kind"])
		}
		version, ok := doc.Properties["schema_version"].(map[string]any)
		if !ok || version["const"] != float64(1) {
			t.Errorf("%s: schema_version const = %#v", kind, doc.Properties["schema_version"])
		}
	}
}

func TestPublishedPackSchema(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "schema", "pack.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Additional *bool          `json:"additionalProperties"`
		Properties map[string]any `json:"properties"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Additional == nil || *doc.Additional {
		t.Fatalf("pack schema must reject unknown non-x- members")
	}
	version, ok := doc.Properties["schema_version"].(map[string]any)
	if !ok || version["const"] != float64(schema.PackVersion) {
		t.Fatalf("pack schema_version = %#v", doc.Properties["schema_version"])
	}
	if _, ok := doc.Properties["trust"]; ok {
		t.Fatal("pack schema must not have a trust member")
	}
}

func TestSafeURL(t *testing.T) {
	tests := []struct {
		url  string
		want bool
	}{
		{"https://docs.example.test/acme", true},
		{"https://198.51.100.10/acme", true},
		{"http://docs.example.test/acme", false},
		{"https://localhost/acme", false},
		{"https://127.0.0.1/acme", false},
		{"https://[::1]/acme", false},
		{"https://10.0.0.1/acme", false},
		{"https://169.254.169.254/latest", false},
		{"https://user:pass@docs.example.test/acme", false},
		{"file:///etc/passwd", false},
	}
	for _, tt := range tests {
		if got := schema.SafeURL(tt.url); got != tt.want {
			t.Errorf("SafeURL(%q) = %v, want %v", tt.url, got, tt.want)
		}
	}
}

func TestSecretText(t *testing.T) {
	for _, text := range []string{
		"api_key=abcdefghijklmnopqrstuvwxyz",
		"token: ghp_abcdefghijklmnopqrstuvwxyz012345",
		"password=hunter2hunter2hunter2",
	} {
		if !schema.SecretText(text) {
			t.Errorf("SecretText(%q) = false, want true", text)
		}
	}
	for _, text := range []string{
		"https://docs.example.test/acme",
		"name: ACME_DOCS_TOKEN",
		"content_hash: sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
	} {
		if schema.SecretText(text) {
			t.Errorf("SecretText(%q) = true, want false", text)
		}
	}
}
