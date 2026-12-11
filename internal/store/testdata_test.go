package store

import (
	"encoding/json/jsontext"
	"os"
	"testing"
	"time"

	"github.com/astr4liteEx/sources/internal/blob"
	"github.com/astr4liteEx/sources/internal/records"
)

const (
	testFetched = "2026-12-11T00:00:00Z"
	testHash    = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
)

func testBool(v bool) *bool    { return &v }
func testInt(v int) *int       { return &v }
func testInt64(v int64) *int64 { return &v }

func testRelease() *records.SourceRelease {
	return &records.SourceRelease{
		Kind: records.KindSourceRelease, SchemaVersion: 1,
		ID: "srel-test", SourceID: "test-source", DefinitionID: "test-source",
		PackSchemaVersion: 1, PackVersion: "1.0.0", ContentHash: testHash,
		InstalledAt: testFetched, Origin: "local-file", Trust: "local",
		Enabled: testBool(true),
		Policy: records.SourcePolicy{
			TTLSeconds: 900, NegativeTTLSeconds: 300, RefreshSeconds: 2592000,
			Store: "fact", RetainDays: 90, Offline: testBool(false),
			OnMiss: "unavailable", OnStale: "serve-stale-marked", Failure: "keep-old",
			Predicates: map[string]records.PredicatePolicy{
				"eol_date": {TTLSeconds: testInt(60), RefreshSeconds: testInt(604800)},
			},
		},
	}
}

func testRaw(releaseID string) *records.RawObservation {
	return &records.RawObservation{
		Kind: records.KindRawObservation, SchemaVersion: 1,
		ID: "raw-test", SourceReleaseID: releaseID,
		Request:   records.RawRequest{URL: "https://example.test/api", Method: "GET", Status: 200},
		FetchedAt: testFetched, ContentType: "application/json",
		ByteCount: testInt64(2), PayloadSHA256: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
	}
}

func testEntity(releaseID string) *records.SourceEntity {
	return &records.SourceEntity{
		Kind: records.KindSourceEntity, SchemaVersion: 1,
		ID: "sent-test", SourceReleaseID: releaseID, EntityKind: "product",
		Name: "Widget", NormalizedKey: "widget", CPE: "cpe:2.3:a:acme:widget:1:*:*:*:*:*:*:*",
	}
}

func testSubject() *records.Subject {
	return &records.Subject{
		Kind: records.KindSubject, SchemaVersion: 1, ID: "sub-test", Revision: "r1",
		Identity: records.SubjectIdentity{Manufacturer: "Acme", Product: "Widget", Version: "1.0"},
	}
}

func testMatch() *records.Match {
	return &records.Match{
		Kind: records.KindMatch, SchemaVersion: 1, ID: "mat-test",
		SubjectID: "sub-test", SubjectRevision: "r1", SourceEntityID: "sent-test",
		Tier: 1, Method: "exact_identifier", Confidence: "high", Status: "confirmed",
		Granularity: "product", Reasons: []string{"cpe_exact"},
		Evidence: records.MatchEvidence{CPE: "cpe:2.3:a:acme:widget:1:*:*:*:*:*:*:*"},
	}
}

func testFact(id, releaseID, supersedes, asOf, value string) *records.Fact {
	valueJSON, _ := jsontext.AppendQuote(nil, value)
	return &records.Fact{
		Kind: records.KindFact, SchemaVersion: 1, ID: id,
		SubjectID: "sub-test", SubjectRevision: "r1", MatchID: "mat-test",
		Predicate: "eol_date", Value: jsontext.Value(valueJSON), Unit: "date",
		AsOf: asOf, Confidence: "high", SourceReleaseID: releaseID,
		Provenance: records.Provenance{
			RawObservationID: "raw-test", URL: "https://example.test/api",
			FetchedAt: testFetched, Trust: "local",
		},
		Status: "current", Supersedes: supersedes,
	}
}

func testSnapshot(id, releaseID, status string) *records.Snapshot {
	return &records.Snapshot{
		Kind: records.KindSnapshot, SchemaVersion: 1, ID: id, SourceReleaseID: releaseID,
		DatasetVersion: "2026.12.11", GeneratedAt: testFetched, FetchedAt: testFetched,
		PayloadSHA256: "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc",
		RowCount:      testInt64(10), Coverage: "full", Status: status,
		RetentionUntil: "2027-01-01T00:00:00Z",
	}
}

func testRun(id, releaseID, snapshotID, status string) *records.IngestRun {
	return &records.IngestRun{
		Kind: records.KindIngestRun, SchemaVersion: 1, ID: id, SourceReleaseID: releaseID,
		StartedAt: "2026-12-11T00:00:00Z", EndedAt: "2026-12-11T00:00:01Z",
		ObservationCount: 1, SnapshotID: snapshotID, Status: status,
	}
}

func fixedStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.SetClock(func() time.Time { return time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC) })
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func baseRecords() []any {
	return []any{testRelease(), testRaw("srel-test"), testEntity("srel-test"), testSubject(), testMatch()}
}

func removeBlob(s *Store, ref string) error {
	path, err := blob.Path(s.BlobRoot(), ref)
	if err != nil {
		return err
	}
	return os.Remove(path)
}
