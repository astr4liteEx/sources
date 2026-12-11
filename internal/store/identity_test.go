package store

import (
	"context"
	"strings"
	"testing"

	"github.com/astr4liteEx/sources/internal/records"
)

func subjectRecord(revision, version string) *records.Subject {
	return &records.Subject{
		Kind: records.KindSubject, SchemaVersion: 1, ID: "subj-rev", Revision: revision,
		Identity: records.SubjectIdentity{Manufacturer: "Acme", Product: "Widget", Version: version},
	}
}

func TestPutSubjectKeepsRevisionHistory(t *testing.T) {
	ctx := context.Background()
	s := fixedStore(t)
	if err := s.PutSubject(ctx, subjectRecord("rev-1", "1.0")); err != nil {
		t.Fatal(err)
	}
	if err := s.PutSubject(ctx, subjectRecord("rev-2", "2.0")); err != nil {
		t.Fatal(err)
	}
	current, err := s.Subject(ctx, "subj-rev")
	if err != nil {
		t.Fatal(err)
	}
	if current.Revision != "rev-2" || current.Identity.Version != "2.0" {
		t.Fatalf("current = %+v", current)
	}
	history, err := s.SubjectHistory(ctx, "subj-rev")
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 1 || history[0].Revision != "rev-1" {
		t.Fatalf("history = %+v", history)
	}
	// The same revision with different content is a caller error, not a
	// silent rewrite.
	if err := s.PutSubject(ctx, subjectRecord("rev-2", "2.1")); err == nil {
		t.Fatal("same revision with different content was accepted")
	}
}

func TestActiveAliasesHonourWithdrawal(t *testing.T) {
	ctx := context.Background()
	s := fixedStore(t)
	active := &records.SubjectAlias{
		Kind: records.KindSubjectAlias, SchemaVersion: 1, ID: "sal-one",
		SubjectID: "subj-test", Alias: "ACME-WR4K", AliasKind: "scanner",
		Provenance: "fixture", Confidence: "high", CreatedAt: testFetched,
		Actor: "fixture", Status: "active",
	}
	withdrawn := *active
	withdrawn.ID = "sal-two"
	withdrawn.Status = "withdrawn"
	withdrawn.WithdrawnAt = testFetched
	if err := s.PutRecords(ctx, []any{active, &withdrawn}); err != nil {
		t.Fatal(err)
	}
	list, err := s.ActiveAliases(ctx, "subj-test")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 0 {
		t.Fatalf("withdrawn alias still active: %+v", list)
	}
	all, err := s.Aliases(ctx, "subj-test", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 || !strings.Contains(all[1].Status, "withdrawn") {
		t.Fatalf("history = %+v", all)
	}
}
