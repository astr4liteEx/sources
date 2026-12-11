package match

import (
	"context"
	"testing"
	"time"

	"github.com/astr4liteEx/sources/internal/records"
	"github.com/astr4liteEx/sources/internal/store"
)

const (
	applyHash = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	applyNow  = "2026-12-11T00:00:00Z"
)

func boolPtr(v bool) *bool { return &v }

func applyRelease(id, sourceID, installed string) *records.SourceRelease {
	return &records.SourceRelease{
		Kind: records.KindSourceRelease, SchemaVersion: 1, ID: id, SourceID: sourceID,
		DefinitionID: sourceID, PackSchemaVersion: 1, PackVersion: "1.0.0",
		ContentHash: applyHash, InstalledAt: installed, Origin: "local-file", Trust: "local",
		Enabled: boolPtr(true),
		Policy: records.SourcePolicy{
			TTLSeconds: 900, NegativeTTLSeconds: 300, RefreshSeconds: 2592000,
			Store: "fact", RetainDays: 90, Offline: boolPtr(true),
			OnMiss: "unavailable", OnStale: "serve-stale-marked", Failure: "keep-old",
		},
	}
}

func applyEntity(id, releaseID, name, key, release string) *records.SourceEntity {
	return &records.SourceEntity{
		Kind: records.KindSourceEntity, SchemaVersion: 1, ID: id, SourceReleaseID: releaseID,
		EntityKind: "release", Name: name, NormalizedKey: key, Version: release, Release: release,
	}
}

func applySubject(revision string, version, release string) *records.Subject {
	return &records.Subject{
		Kind: records.KindSubject, SchemaVersion: 1, ID: "subj-apply", Revision: revision,
		Identity: records.SubjectIdentity{
			Manufacturer: "Acme", Product: "WidgetApp Server", Version: version, Release: release,
		},
	}
}

func applyStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.SetClock(func() time.Time { return time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC) })
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestApplyProposesCycleMatch(t *testing.T) {
	ctx := context.Background()
	s := applyStore(t)
	release := applyRelease("srel-apply", "widgetapp", applyNow)
	if err := s.PutRecords(ctx, []any{
		release,
		applyEntity("sent-wa-85", release.ID, "WidgetApp Server 8.5", "acme/widgetapp-server", "8.5"),
		applyEntity("sent-wa-90", release.ID, "WidgetApp Server 9.0", "acme/widgetapp-server", "9.0"),
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutSubject(ctx, applySubject("rev-1", "8.5.62", "8.5")); err != nil {
		t.Fatal(err)
	}
	out, err := Apply(ctx, s, ApplyOptions{SubjectID: "subj-apply", Now: time.Now().UTC()})
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 || out[0].SourceEntityID != "sent-wa-85" || out[0].Tier != 2 ||
		out[0].Status != "proposed" {
		t.Fatalf("apply = %+v", out)
	}
	if out[0].Override != nil {
		t.Fatal("apply confirmed a match")
	}
	// Re-running the same evaluation is idempotent.
	again, err := Apply(ctx, s, ApplyOptions{SubjectID: "subj-apply", Now: time.Now().UTC()})
	if err != nil {
		t.Fatal(err)
	}
	if len(again) != 0 {
		t.Fatalf("second apply = %+v", again)
	}
}

func TestManualDecisionSurvivesUntilRevisionChanges(t *testing.T) {
	ctx := context.Background()
	s := applyStore(t)
	release := applyRelease("srel-apply", "widgetapp", applyNow)
	if err := s.PutRecords(ctx, []any{
		release,
		applyEntity("sent-wa-85", release.ID, "WidgetApp Server 8.5", "acme/widgetapp-server", "8.5"),
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutSubject(ctx, applySubject("rev-1", "8.5.62", "8.5")); err != nil {
		t.Fatal(err)
	}
	proposals, err := Apply(ctx, s, ApplyOptions{SubjectID: "subj-apply", Now: time.Now().UTC()})
	if err != nil || len(proposals) != 1 {
		t.Fatalf("proposals = %+v, %v", proposals, err)
	}
	confirmed := ManualDecision(proposals[0], "confirmed", "reviewer", "checked the cycle", time.Now().UTC())
	if err := s.PutRecords(ctx, []any{confirmed}); err != nil {
		t.Fatal(err)
	}
	again, err := Apply(ctx, s, ApplyOptions{SubjectID: "subj-apply", Now: time.Now().UTC()})
	if err != nil {
		t.Fatal(err)
	}
	if len(again) != 0 {
		t.Fatalf("manual match did not survive: %+v", again)
	}
	if err := s.PutSubject(ctx, applySubject("rev-2", "8.5.63", "8.5")); err != nil {
		t.Fatal(err)
	}
	changed, err := Apply(ctx, s, ApplyOptions{SubjectID: "subj-apply", Now: time.Now().UTC()})
	if err != nil {
		t.Fatal(err)
	}
	var stale, fresh *records.Match
	for _, match := range changed {
		if match.Status == "stale" {
			stale = match
		}
		if match.Status == "proposed" {
			fresh = match
		}
	}
	if stale == nil || fresh == nil {
		t.Fatalf("changed revision = %+v", changed)
	}
	if !contains(stale.Reasons, "subject_revision_changed") || stale.Supersedes != confirmed.ID {
		t.Fatalf("stale = %+v", stale)
	}
	rejected := ManualDecision(fresh, "rejected", "reviewer", "no longer the same build", time.Now().UTC())
	if err := s.PutRecords(ctx, []any{rejected}); err != nil {
		t.Fatal(err)
	}
	blocked, err := Apply(ctx, s, ApplyOptions{SubjectID: "subj-apply", Now: time.Now().UTC()})
	if err != nil {
		t.Fatal(err)
	}
	if len(blocked) != 0 {
		t.Fatalf("manual rejection did not suppress proposals: %+v", blocked)
	}
}

func TestNewSourceReleaseStalesOldMatch(t *testing.T) {
	ctx := context.Background()
	s := applyStore(t)
	oldRelease := applyRelease("srel-old", "widgetapp", "2026-12-01T00:00:00Z")
	if err := s.PutRecords(ctx, []any{
		oldRelease,
		applyEntity("sent-old-85", oldRelease.ID, "WidgetApp Server 8.5", "acme/widgetapp-server", "8.5"),
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutSubject(ctx, applySubject("rev-1", "8.5.62", "8.5")); err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(ctx, s, ApplyOptions{SubjectID: "subj-apply", Now: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	newRelease := applyRelease("srel-new", "widgetapp", "2026-12-10T00:00:00Z")
	if err := s.PutRecords(ctx, []any{
		newRelease,
		applyEntity("sent-new-85", newRelease.ID, "WidgetApp Server 8.5", "acme/widgetapp-server", "8.5"),
	}); err != nil {
		t.Fatal(err)
	}
	out, err := Apply(ctx, s, ApplyOptions{SubjectID: "subj-apply", Now: time.Now().UTC()})
	if err != nil {
		t.Fatal(err)
	}
	var stale, fresh *records.Match
	for _, match := range out {
		if match.Status == "stale" {
			stale = match
		}
		if match.Status == "proposed" && match.SourceEntityID == "sent-new-85" {
			fresh = match
		}
	}
	if stale == nil || !contains(stale.Reasons, "source_release_changed") {
		t.Fatalf("missing stale old match: %+v", out)
	}
	if fresh == nil {
		t.Fatalf("missing new proposal: %+v", out)
	}
}

func TestAliasChangeReevaluates(t *testing.T) {
	ctx := context.Background()
	s := applyStore(t)
	release := applyRelease("srel-apply", "widgetapp", applyNow)
	if err := s.PutRecords(ctx, []any{
		release,
		&records.SourceEntity{
			Kind: records.KindSourceEntity, SchemaVersion: 1, ID: "sent-wr4k",
			SourceReleaseID: release.ID, EntityKind: "product", Name: "ACME-WR4K",
			NormalizedKey: "acme-wr4k",
		},
	}); err != nil {
		t.Fatal(err)
	}
	subject := &records.Subject{
		Kind: records.KindSubject, SchemaVersion: 1, ID: "subj-apply", Revision: "rev-1",
		Identity: records.SubjectIdentity{Manufacturer: "Acme", Product: "WidgetRouter"},
	}
	if err := s.PutSubject(ctx, subject); err != nil {
		t.Fatal(err)
	}
	first, err := Apply(ctx, s, ApplyOptions{SubjectID: subject.ID, Now: time.Now().UTC()})
	if err != nil || len(first) != 1 || first[0].Status != "rejected" {
		t.Fatalf("first = %+v, %v", first, err)
	}
	alias := &records.SubjectAlias{
		Kind: records.KindSubjectAlias, SchemaVersion: 1, ID: "sal-wr4k",
		SubjectID: subject.ID, Alias: "ACME-WR4K", AliasKind: "scanner",
		Provenance: "invented scanner", Confidence: "high", CreatedAt: applyNow,
		Actor: "fixture", Status: "active",
	}
	if err := s.PutRecords(ctx, []any{alias}); err != nil {
		t.Fatal(err)
	}
	second, err := Apply(ctx, s, ApplyOptions{SubjectID: subject.ID, Now: time.Now().UTC()})
	if err != nil || len(second) != 1 || second[0].Tier != 3 || second[0].Status != "proposed" {
		t.Fatalf("second = %+v, %v", second, err)
	}
	if second[0].Supersedes != first[0].ID {
		t.Fatalf("supersedes = %q want %q", second[0].Supersedes, first[0].ID)
	}
}
