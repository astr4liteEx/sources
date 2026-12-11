package builtin

import (
	"testing"
	"time"

	"github.com/astr4liteEx/sources/internal/records"
	"github.com/astr4liteEx/sources/internal/source"
)

func TestBuiltinsLoadAndStayDisabled(t *testing.T) {
	ids, err := IDs()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"endoflife-date", "eol-network"}
	if len(ids) != len(want) {
		t.Fatalf("ids = %v, want %v", ids, want)
	}
	for i := range want {
		if ids[i] != want[i] {
			t.Fatalf("ids = %v, want %v", ids, want)
		}
	}
	stamp := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	for _, id := range ids {
		src, err := Load(id)
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		if src.Pack.ID != id || src.Pack.ContentHash == "" {
			t.Fatalf("%s: pack = %+v", id, src.Pack)
		}
		release := source.Release(src.Pack, "built-in", "built-in", false, stamp, "1.2.1")
		if release.Enabled == nil || *release.Enabled {
			t.Fatalf("%s: built-in release is enabled", id)
		}
		if release.Origin != "built-in" || release.Trust != "built-in" {
			t.Fatalf("%s: origin/trust = %s/%s", id, release.Origin, release.Trust)
		}
		for _, issue := range records.Validate(release) {
			if issue.Level == records.LevelError {
				t.Fatalf("%s: %s: %s", id, issue.Field, issue.Message)
			}
		}
	}
}

func TestUnknownBuiltin(t *testing.T) {
	if _, err := Load("nonesuch"); err == nil {
		t.Fatal("unknown built-in loaded")
	}
}
