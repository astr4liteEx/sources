package match

import (
	"testing"

	"github.com/astr4liteEx/sources/internal/records"
)

func subjectFor(manufacturer, product, model, version, release, cpe string) records.Subject {
	return records.Subject{
		Kind: records.KindSubject, SchemaVersion: 1, ID: "subj-test", Revision: "rev-1",
		Identity: records.SubjectIdentity{
			Manufacturer: manufacturer, Product: product, Model: model,
			Version: version, Release: release, CPE: cpe,
		},
	}
}

func entityFor(id, name, key, kind, version, release, cpe string) records.SourceEntity {
	return records.SourceEntity{
		Kind: records.KindSourceEntity, SchemaVersion: 1, ID: id,
		SourceReleaseID: "srel-test", EntityKind: kind, Name: name,
		NormalizedKey: key, Version: version, Release: release, CPE: cpe,
	}
}

func TestVersionInCycle(t *testing.T) {
	cases := []struct {
		subject, cycle string
		want           bool
	}{
		{"8.5.62", "8.5", true},
		{"8.5", "8.5", true},
		{"8.5.62", "8.50", false},
		{"9.0.1", "8.5", false},
		{"8.5", "8.5.62", false},
		{"v2.1.3", "2.1", true},
	}
	for _, item := range cases {
		if got := VersionInCycle(item.subject, item.cycle); got != item.want {
			t.Errorf("VersionInCycle(%q,%q)=%v want %v", item.subject, item.cycle, got, item.want)
		}
	}
}

func TestCPE22And23FormsAreEquivalent(t *testing.T) {
	subject := subjectFor("Acme", "Widget", "", "", "", "cpe:/a:acme:widget:1.0")
	entity := entityFor("sent-widget", "Acme Widget", "acme/widget", "product", "", "",
		"cpe:2.3:a:acme:widget:1.0:*:*:*:*:*:*:*")
	draft := Evaluate(subject, nil, []records.SourceEntity{entity})
	if draft == nil || draft.Tier != 1 || draft.Status != "proposed" {
		t.Fatalf("draft = %+v", draft)
	}
	if draft.Evidence.CPE == "" || !contains(draft.Reasons, "cpe_exact") {
		t.Fatalf("draft evidence/reasons = %+v", draft)
	}
}

func TestExactIdentityPicksVersionCycle(t *testing.T) {
	subject := subjectFor("Acme", "WidgetApp Server", "", "8.5.62", "8.5", "")
	entities := []records.SourceEntity{
		entityFor("sent-wa-85", "WidgetApp Server 8.5", "acme/widgetapp-server", "release", "8.5", "8.5", ""),
		entityFor("sent-wa-90", "WidgetApp Server 9.0", "acme/widgetapp-server", "release", "9.0", "9.0", ""),
	}
	draft := Evaluate(subject, nil, entities)
	if draft == nil || draft.Tier != 2 || draft.Status != "proposed" || draft.EntityID != "sent-wa-85" {
		t.Fatalf("draft = %+v", draft)
	}
	if draft.Granularity != "release" || draft.Evidence.Version != "8.5" {
		t.Fatalf("granularity/evidence = %+v", draft)
	}
	if !contains(draft.Reasons, "vendor_product_exact") {
		t.Fatalf("reasons = %v", draft.Reasons)
	}
}

func TestWrongFamilyDoesNotBecomeExact(t *testing.T) {
	subject := subjectFor("Acme", "WidgetRouter", "WidgetRouter 9300", "", "", "")
	entity := entityFor("sent-wr-9200", "Acme WidgetRouter 9200", "acme/widgetrouter-9200", "hardware_model", "", "", "")
	draft := Evaluate(subject, nil, []records.SourceEntity{entity})
	if draft == nil {
		t.Fatal("no draft")
	}
	if draft.Tier < 5 || draft.Status == "confirmed" {
		t.Fatalf("wrong family matched too strongly: %+v", draft)
	}
	if draft.Tier == 6 && !contains(draft.Reasons, "no_candidate") {
		t.Fatalf("rejected reasons = %v", draft.Reasons)
	}
}

func TestNormalizedFuzzyStaysLow(t *testing.T) {
	subject := subjectFor("Acme", "WidgetRouter", "WidgetRouter Series Pro 9300", "", "", "")
	entity := entityFor("sent-wr-9200", "Acme WidgetRouter Series Pro 9200",
		"acme/widgetrouter-series-pro-9200", "hardware_model", "", "", "")
	draft := Evaluate(subject, nil, []records.SourceEntity{entity})
	if draft == nil || draft.Tier != 5 || draft.Status != "proposed" || draft.Confidence != "low" {
		t.Fatalf("fuzzy draft = %+v", draft)
	}
	if !contains(draft.Reasons, "fuzzy_tokens") {
		t.Fatalf("reasons = %v", draft.Reasons)
	}
}

func TestTwoExactCandidatesAreAmbiguous(t *testing.T) {
	subject := subjectFor("Acme", "WidgetApp Server", "", "8.5.62", "8.5", "")
	entities := []records.SourceEntity{
		entityFor("sent-wa-a", "WidgetApp Server A", "acme/widgetapp-server", "release", "8.5", "8.5", ""),
		entityFor("sent-wa-b", "WidgetApp Server B", "acme/widgetapp-server", "release", "8.5", "8.5", ""),
	}
	draft := Evaluate(subject, nil, entities)
	if draft == nil || draft.Tier != 6 || draft.Status != "ambiguous" {
		t.Fatalf("draft = %+v", draft)
	}
	if !contains(draft.Reasons, "multiple_candidates") || len(draft.CandidateIDs) != 2 {
		t.Fatalf("candidates = %+v", draft.CandidateIDs)
	}
}

func TestAliasTier(t *testing.T) {
	subject := subjectFor("Acme", "WidgetRouter", "", "", "", "")
	entity := entityFor("sent-wr4k", "ACME-WR4K", "acme-wr4k", "product", "", "", "")
	aliases := []records.SubjectAlias{{
		Kind: records.KindSubjectAlias, SchemaVersion: 1, ID: "sal-wr4k",
		SubjectID: subject.ID, Alias: "ACME-WR4K", AliasKind: "scanner",
		Provenance: "invented scanner", Confidence: "high", CreatedAt: "2026-12-01T00:00:00Z",
		Actor: "fixture", Status: "active",
	}}
	draft := Evaluate(subject, aliases, []records.SourceEntity{entity})
	if draft == nil || draft.Tier != 3 || draft.Status != "proposed" {
		t.Fatalf("draft = %+v", draft)
	}
	if !contains(draft.Reasons, "alias_confirmed") || draft.Evidence.Alias != "ACME-WR4K" {
		t.Fatalf("alias evidence = %+v", draft)
	}
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
