package store

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/astr4liteEx/sources/internal/records"
)

func seededStore(t *testing.T) *Store {
	t.Helper()
	s := fixedStore(t)
	ctx := context.Background()
	if err := s.PutRecords(ctx, baseRecords()); err != nil {
		t.Fatal(err)
	}
	if err := s.PutRecords(ctx, []any{testFact("fact-one", "srel-test", "", "2025-01-01", "2030-01-01")}); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestExportImportRoundTripAndRawOptIn(t *testing.T) {
	source := seededStore(t)
	ctx := context.Background()
	var plain bytes.Buffer
	bundle, err := source.Export(ctx, &plain, ExportOptions{ToolVersion: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if bundle.Raw || bundle.Counts[records.KindRawObservation] != 0 || bundle.Counts[records.KindFact] != 1 {
		t.Fatalf("bundle = %+v", bundle)
	}
	if strings.Contains(plain.String(), records.KindRawObservation) {
		t.Fatal("raw record exported by default")
	}
	dest := fixedStore(t)
	result, err := dest.Import(ctx, bytes.NewReader(plain.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if result.Records != 5 {
		t.Fatalf("imported %d records", result.Records)
	}
	facts, err := dest.Facts(ctx, FactQuery{Current: true})
	if err != nil || len(facts) != 1 || facts[0].ID != "fact-one" {
		t.Fatalf("imported facts = %+v, %v", facts, err)
	}
	// A second import is idempotent.
	if _, err := dest.Import(ctx, bytes.NewReader(plain.Bytes())); err != nil {
		t.Fatalf("idempotent import: %v", err)
	}

	var withRaw bytes.Buffer
	if _, err := source.Export(ctx, &withRaw, ExportOptions{IncludeRaw: true, ToolVersion: "test"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(withRaw.String(), records.KindRawObservation) {
		t.Fatal("raw opt-in exported no raw record")
	}
	rawDest := fixedStore(t)
	if _, err := rawDest.Import(ctx, bytes.NewReader(withRaw.Bytes())); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := rawDest.recordBody(ctx, records.KindRawObservation, "raw-test"); err != nil || !ok {
		t.Fatalf("raw record missing after opt-in import: %v", err)
	}
}

func TestImportRejectsIncompleteBundleWithoutWriting(t *testing.T) {
	source := seededStore(t)
	ctx := context.Background()
	var plain bytes.Buffer
	if _, err := source.Export(ctx, &plain, ExportOptions{ToolVersion: "test"}); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(plain.String(), "\n"), "\n")
	var header map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &header); err != nil {
		t.Fatal(err)
	}
	counts := header["counts"].(map[string]any)
	counts[records.KindFact] = float64(99)
	changed, _ := json.Marshal(header)
	lines[0] = string(changed)
	dest := fixedStore(t)
	if _, err := dest.Import(ctx, strings.NewReader(strings.Join(lines, "\n")+"\n")); err == nil {
		t.Fatal("incomplete bundle imported")
	}
	countsAfter, err := dest.Counts(ctx)
	if err != nil || len(countsAfter) != 0 {
		t.Fatalf("incomplete import wrote records: %v %v", countsAfter, err)
	}
}

func TestImportConflictRollsBackWholeBundle(t *testing.T) {
	source := seededStore(t)
	ctx := context.Background()
	var plain bytes.Buffer
	if _, err := source.Export(ctx, &plain, ExportOptions{ToolVersion: "test"}); err != nil {
		t.Fatal(err)
	}
	dest := fixedStore(t)
	conflict := testEntity("srel-test")
	conflict.Name = "Different"
	if err := dest.PutRecords(ctx, []any{conflict}); err != nil {
		t.Fatal(err)
	}
	if _, err := dest.Import(ctx, bytes.NewReader(plain.Bytes())); err == nil {
		t.Fatal("conflicting import succeeded")
	}
	if _, ok, err := dest.recordBody(ctx, records.KindSourceRelease, "srel-test"); err != nil || ok {
		t.Fatalf("release from rolled-back import was written: ok=%v err=%v", ok, err)
	}
}

func TestBackupIncludesHistory(t *testing.T) {
	source := seededStore(t)
	ctx := context.Background()
	backup := filepath.Join(t.TempDir(), "sources.sqlite")
	if _, err := source.Backup(ctx, backup, false); err != nil {
		t.Fatal(err)
	}
	target := t.TempDir()
	data, err := os.ReadFile(backup)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, DBFile), data, FileMode); err != nil {
		t.Fatal(err)
	}
	restored, err := Open(target)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	facts, err := restored.Facts(ctx, FactQuery{})
	if err != nil || len(facts) != 1 {
		t.Fatalf("restored facts = %+v, %v", facts, err)
	}
	if _, err := source.Backup(ctx, backup, false); err == nil {
		t.Fatal("backup overwrote an existing file")
	}
}

func TestConcurrentWriterLock(t *testing.T) {
	dir := t.TempDir()
	first, err := OpenWriter(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	if _, err := OpenWriter(dir); err == nil {
		t.Fatal("second writer opened the same store")
	}
}

func TestBundleFileRejectsOverwrite(t *testing.T) {
	source := seededStore(t)
	path := filepath.Join(t.TempDir(), "bundle.jsonl")
	if _, err := source.WriteBundleFile(context.Background(), path, ExportOptions{ToolVersion: "test"}); err != nil {
		t.Fatal(err)
	}
	if _, err := source.WriteBundleFile(context.Background(), path, ExportOptions{ToolVersion: "test"}); err == nil {
		t.Fatal("bundle overwrote an existing file")
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	if !scanner.Scan() || !strings.Contains(scanner.Text(), records.KindBundle) {
		t.Fatal("bundle has no header")
	}
}

func TestImportReplaysSnapshotState(t *testing.T) {
	source := seededStore(t)
	ctx := context.Background()
	if _, err := source.Commit(ctx, CommitOptions{
		Records: []any{testSnapshot("snap-bundle", "srel-test", "complete")},
		Run:     testRun("run-bundle", "srel-test", "snap-bundle", "committed"),
	}); err != nil {
		t.Fatal(err)
	}
	var bundle bytes.Buffer
	if _, err := source.Export(ctx, &bundle, ExportOptions{ToolVersion: "test"}); err != nil {
		t.Fatal(err)
	}
	dest := fixedStore(t)
	if _, err := dest.Import(ctx, bytes.NewReader(bundle.Bytes())); err != nil {
		t.Fatal(err)
	}
	current, err := dest.CurrentSnapshot(ctx, "srel-test")
	if err != nil || current == nil || current.ID != "snap-bundle" {
		t.Fatalf("imported current snapshot = %+v, %v", current, err)
	}
	state, err := dest.State(ctx, "srel-test")
	if err != nil || state.Stale {
		t.Fatalf("imported state = %+v, %v", state, err)
	}
}
