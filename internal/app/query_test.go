package app

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"strings"
	"testing"
	"time"

	"github.com/astr4liteEx/sources/internal/records"
	"github.com/astr4liteEx/sources/internal/store"
)

func queryBool(v bool) *bool { return &v }

func queryRecords() []any {
	release := &records.SourceRelease{
		Kind: records.KindSourceRelease, SchemaVersion: 1,
		ID: "srel-test", SourceID: "test-source", DefinitionID: "test-source",
		PackSchemaVersion: 1, PackVersion: "1.0.0",
		ContentHash: "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		InstalledAt: "2026-12-10T00:00:00Z", Origin: "local-file", Trust: "local",
		Enabled: queryBool(true),
		Policy: records.SourcePolicy{
			TTLSeconds: 900, NegativeTTLSeconds: 300, RefreshSeconds: 2592000,
			Store: "fact", RetainDays: 90, Offline: queryBool(false),
			OnMiss: "unavailable", OnStale: "serve-stale-marked", Failure: "keep-old",
		},
	}
	raw := &records.RawObservation{
		Kind: records.KindRawObservation, SchemaVersion: 1,
		ID: "raw-test", SourceReleaseID: "srel-test",
		Request:   records.RawRequest{URL: "https://example.test/api", Method: "GET", Status: 200},
		FetchedAt: "2026-12-10T00:00:00Z", ContentType: "application/json",
		ByteCount:     func() *int64 { n := int64(2); return &n }(),
		PayloadSHA256: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
	}
	entity := &records.SourceEntity{
		Kind: records.KindSourceEntity, SchemaVersion: 1,
		ID: "sent-test", SourceReleaseID: "srel-test", EntityKind: "product",
		Name: "WidgetApp", NormalizedKey: "widgetapp", ProductID: "widgetapp",
	}
	subject := &records.Subject{
		Kind: records.KindSubject, SchemaVersion: 1, ID: "sub-test", Revision: "r1",
		Identity: records.SubjectIdentity{Manufacturer: "Acme", Product: "WidgetApp", Version: "1.0"},
	}
	match := &records.Match{
		Kind: records.KindMatch, SchemaVersion: 1, ID: "mat-test",
		SubjectID: "sub-test", SubjectRevision: "r1", SourceEntityID: "sent-test",
		Tier: 1, Method: "exact_identifier", Confidence: "high", Status: "confirmed",
		Granularity: "product", Reasons: []string{"product_id_exact"},
	}
	return []any{release, raw, entity, subject, match}
}

func queryFact(id, asOf string) *records.Fact {
	value, _ := jsontext.AppendQuote(nil, "2030-01-01")
	return &records.Fact{
		Kind: records.KindFact, SchemaVersion: 1, ID: id,
		SubjectID: "sub-test", SubjectRevision: "r1", MatchID: "mat-test",
		Predicate: "eol_date", Value: jsontext.Value(value), Unit: "date",
		AsOf: asOf, Confidence: "high", SourceReleaseID: "srel-test",
		Provenance: records.Provenance{
			RawObservationID: "raw-test", URL: "https://example.test/api",
			FetchedAt: "2026-12-10T00:00:00Z", Trust: "local",
		},
		Status: "current",
	}
}

func querySubject() *records.Subject {
	return &records.Subject{
		Kind: records.KindSubject, SchemaVersion: 1, ID: "query-q1", Revision: "query",
		Identity: records.SubjectIdentity{Manufacturer: "Acme", Product: "WidgetApp", Version: "1.0"},
		Extra:    map[string]jsontext.Value{"x-subject_id": jsontext.Value("\"sub-test\"")},
	}
}

func askQuery(t *testing.T, s *store.Store, query *records.Subject, offline bool) *records.Answer {
	t.Helper()
	answer, err := answerQuery(context.Background(), s, query, time.Now().UTC(), time.Now().UTC().Format(time.RFC3339), offline)
	if err != nil {
		t.Fatalf("answer: %v", err)
	}
	return answer
}

func TestQueryMatchedFacts(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	if err := s.PutRecords(ctx, append(queryRecords(), queryFact("fact-one", "2026-12-10"))); err != nil {
		t.Fatal(err)
	}
	answer := askQuery(t, s, querySubject(), false)
	if answer.Status != "matched" || answer.ID != "query-q1" {
		t.Fatalf("answer = %#v", answer)
	}
	if answer.SubjectID != "sub-test" || len(answer.Facts) != 1 {
		t.Fatalf("facts = %#v", answer)
	}
}

func TestQueryStaleAndOffline(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	if err := s.PutRecords(ctx, append(queryRecords(), queryFact("fact-old", "2020-01-01"))); err != nil {
		t.Fatal(err)
	}
	stale := askQuery(t, s, querySubject(), false)
	if stale.Status != "stale" || !strings.Contains(stale.Reason, "2020-01-01") || len(stale.Facts) != 1 {
		t.Fatalf("stale = %#v", stale)
	}
	offline := askQuery(t, s, querySubject(), true)
	if offline.Status != "offline" || !strings.Contains(offline.Reason, "offline") {
		t.Fatalf("offline = %#v", offline)
	}
}

func TestQueryAmbiguousCandidates(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	list := queryRecords()
	second := &records.SourceEntity{
		Kind: records.KindSourceEntity, SchemaVersion: 1,
		ID: "sent-two", SourceReleaseID: "srel-test", EntityKind: "product",
		Name: "WidgetApp", NormalizedKey: "widgetapp", Release: "1.0-e",
	}
	ambiguous := &records.Match{
		Kind: records.KindMatch, SchemaVersion: 1, ID: "mat-amb",
		SubjectID: "sub-test", SubjectRevision: "r1", SourceEntityID: "sent-test",
		Tier: 6, Method: "none", Confidence: "none", Status: "ambiguous",
		Granularity: "product", Reasons: []string{"multiple_candidates"},
		Extra: map[string]jsontext.Value{"x-candidates": jsontext.Value(`["sent-test","sent-two"]`)},
	}
	if err := s.PutRecords(ctx, append(list, second, ambiguous)); err != nil {
		t.Fatal(err)
	}
	answer := askQuery(t, s, querySubject(), false)
	if answer.Status != "ambiguous" || len(answer.Candidates) != 2 {
		t.Fatalf("answer = %#v", answer)
	}
	if answer.Candidates[0].EntityID == "" || answer.Candidates[0].ProductID != "widgetapp" {
		t.Fatalf("candidates = %#v", answer.Candidates)
	}
}

func TestQueryNotCoveredUnavailableAndUnmatched(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	query := querySubject()
	if err := s.PutRecords(ctx, []any{queryRecords()[3]}); err != nil {
		t.Fatal(err)
	}
	answer := askQuery(t, s, query, false)
	if answer.Status != "not-covered" {
		t.Fatalf("no release answer = %#v", answer)
	}
	// An unknown identity matches no stored subject.
	unknown := querySubject()
	unknown.ID = "query-q2"
	unknown.Identity.Product = "AbsentApp"
	unknown.Extra = map[string]jsontext.Value{}
	if got := askQuery(t, s, unknown, false); got.Status != "unmatched" {
		t.Fatalf("unknown = %#v", got)
	}
	// An enabled source with no facts is unavailable, or offline when asked.
	if err := s.PutRecords(ctx, []any{queryRecords()[0]}); err != nil {
		t.Fatal(err)
	}
	if got := askQuery(t, s, query, false); got.Status != "unavailable" {
		t.Fatalf("enabled = %#v", got)
	}
	if got := askQuery(t, s, query, true); got.Status != "offline" {
		t.Fatalf("offline = %#v", got)
	}
}

func TestQueryCLIKeepsTheQueryIDOnError(t *testing.T) {
	data := t.TempDir()
	s, err := store.OpenWriter(data)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.PutRecords(context.Background(), queryRecords()); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	input := `{"kind":"sources-subject","schema_version":1,"id":"query-q1","revision":"query","identity":{"product":"WidgetApp","version":"1.0"},"x-subject_id":"sub-test"}` + "\n" +
		`{"kind":"sources-subject","schema_version":1,"id":"query-bad","revision":"query","identity":{}}` + "\n"
	var stdout, stderr bytes.Buffer
	code := Run(context.Background(), []string{"query", "--offline", "--data", data}, strings.NewReader(input), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	docs := documents(t, stdout.String())
	if len(docs) != 2 {
		t.Fatalf("docs = %#v", docs)
	}
	if docs[0]["id"] != "query-q1" || docs[1]["id"] != "query-bad" {
		t.Fatalf("query ids changed: %#v", docs)
	}
	if docs[0]["status"] != "offline" || docs[1]["status"] != "error" {
		t.Fatalf("statuses = %#v", docs)
	}
}
