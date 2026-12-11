package validate

import (
	"os"
	"path/filepath"
	"testing"
)

func read(t *testing.T, parts ...string) []byte {
	t.Helper()
	path := filepath.Join(append([]string{"..", ".."}, parts...)...)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestValidPack(t *testing.T) {
	result := Check("acme.yaml", read(t, "testdata", "packs", "valid", "acme-lifecycle.yaml"))
	if result.Packs != 1 || result.Records != 0 {
		t.Fatalf("counts = %+v", result)
	}
	if len(result.Problems) != 0 {
		t.Fatalf("problems = %+v", result.Problems)
	}
}

func TestValidRecords(t *testing.T) {
	result := Check("all.jsonl", read(t, "testdata", "records", "valid", "all.jsonl"))
	if result.Packs != 0 || result.Records != 11 {
		t.Fatalf("counts = %+v", result)
	}
	if len(result.Problems) != 0 {
		t.Fatalf("problems = %+v", result.Problems)
	}
}

func TestInvalidFixtures(t *testing.T) {
	for _, dir := range []string{"packs", "records"} {
		paths, err := filepath.Glob(filepath.Join("..", "..", "testdata", dir, "invalid", "*"))
		if err != nil {
			t.Fatal(err)
		}
		if len(paths) == 0 {
			t.Fatalf("no invalid %s fixtures", dir)
		}
		for _, path := range paths {
			t.Run(filepath.Base(path), func(t *testing.T) {
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				result := Check(filepath.Base(path), data)
				errors := 0
				for _, p := range result.Problems {
					if p.Level == "error" {
						errors++
					}
				}
				if errors == 0 {
					t.Fatalf("invalid fixture passed: %+v", result)
				}
			})
		}
	}
}

func TestEmptyAndMalformedInputs(t *testing.T) {
	result := Check("empty.jsonl", nil)
	if len(result.Problems) != 1 || result.Problems[0].Rule != "input.empty" {
		t.Fatalf("empty = %+v", result.Problems)
	}
	result = Check("bad.jsonl", []byte("{not json}\n"))
	if len(result.Problems) == 0 || result.Problems[0].Rule != "input" {
		t.Fatalf("malformed = %+v", result.Problems)
	}
}

func TestProblemRecordsPassThrough(t *testing.T) {
	line := []byte(`{"kind":"problem","schema_version":1,"rule":"upstream","level":"error","message":"other tool","command":"other"}` + "\n")
	result := Check("upstream.jsonl", line)
	if len(result.Forward) != 1 {
		t.Fatalf("forward = %d, want 1", len(result.Forward))
	}
	if len(result.Problems) != 0 {
		t.Fatalf("problems = %+v", result.Problems)
	}
}

func TestJSONRecordDetection(t *testing.T) {
	pretty := []byte("{\n  \"kind\": \"sources-snapshot\",\n  \"schema_version\": 1\n}\n")
	result := Check("one.json", pretty)
	if result.Records != 1 {
		t.Fatalf("records = %d, want 1", result.Records)
	}
	if len(result.Problems) == 0 {
		t.Fatal("a snapshot with missing fields passed")
	}
}
