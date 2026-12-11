// Package records defines the source-platform wire records. Every kind is
// owned here, carries a kind and schema_version and preserves unknown members
// in Extra. Validation lives in validate.go; the published JSON Schemas are
// in schema/.
package records

import (
	"encoding/json/jsontext"

	"github.com/astr4liteEx/sources/internal/jsonx"
	"github.com/astr4liteEx/sources/internal/schema"
)

// The wire kind names. Source-platform kinds carry the sources- domain prefix
// so they cannot collide with chainkit's shared kinds or another tool's.
const (
	KindSourceDefinition = "sources-source-definition"
	KindSourceRelease    = "sources-source-release"
	KindSourceEntity     = "sources-source-entity"
	KindSubject          = "sources-subject"
	KindSubjectAlias     = "sources-subject-alias"
	KindRawObservation   = "sources-raw-observation"
	KindObservation      = "sources-observation"
	KindFact             = "sources-fact"
	KindMatch            = "sources-match"
	KindConflict         = "sources-conflict"
	KindCacheEntry       = "sources-cache-entry"
	KindSnapshot         = "sources-snapshot"
	KindIngestRun        = "sources-ingest-run"
	KindBundle           = "sources-bundle"
	KindAnswer           = "sources-answer"
)

// Kinds returns every owned record kind and its current schema version.
func Kinds() map[string]int {
	return map[string]int{
		KindSourceDefinition: schema.RecordVersion,
		KindSourceRelease:    schema.RecordVersion,
		KindSourceEntity:     schema.RecordVersion,
		KindSubject:          schema.RecordVersion,
		KindSubjectAlias:     schema.RecordVersion,
		KindRawObservation:   schema.RecordVersion,
		KindObservation:      schema.RecordVersion,
		KindFact:             schema.RecordVersion,
		KindMatch:            schema.RecordVersion,
		KindConflict:         schema.RecordVersion,
		KindCacheEntry:       schema.RecordVersion,
		KindSnapshot:         schema.RecordVersion,
		KindIngestRun:        schema.RecordVersion,
		KindBundle:           schema.RecordVersion,
		KindAnswer:           schema.RecordVersion,
	}
}

// SourceDefinition is the declared integration, independent of an installed
// version.
type SourceDefinition struct {
	Kind          string                    `json:"kind"`
	SchemaVersion int                       `json:"schema_version,omitzero"`
	ID            string                    `json:"id"`
	SourceID      string                    `json:"source_id"`
	Name          string                    `json:"name"`
	Description   string                    `json:"description"`
	Version       string                    `json:"version"`
	Mode          string                    `json:"mode"`
	Tags          []string                  `json:"tags,omitzero"`
	Inputs        []DefinitionInput         `json:"inputs,omitzero"`
	Outputs       []DefinitionOutput        `json:"outputs"`
	License       string                    `json:"license"`
	TermsURL      string                    `json:"terms_url"`
	Homepage      string                    `json:"homepage,omitzero"`
	Maintainer    string                    `json:"maintainer"`
	ContentHash   string                    `json:"content_hash"`
	PolicyHash    string                    `json:"policy_hash"`
	Fixtures      []DefinitionFixture       `json:"fixtures"`
	Supersedes    string                    `json:"supersedes,omitzero"`
	Extra         map[string]jsontext.Value `json:",embed"`
}

func (SourceDefinition) RecordKind() string       { return KindSourceDefinition }
func (SourceDefinition) RecordSchemaVersion() int { return schema.RecordVersion }

// DefinitionInput is one declared query input.
type DefinitionInput struct {
	Name        string                    `json:"name"`
	Type        string                    `json:"type"`
	Required    bool                      `json:"required,omitzero"`
	MaxLength   int                       `json:"max_length,omitzero"`
	Pattern     string                    `json:"pattern,omitzero"`
	Description string                    `json:"description,omitzero"`
	Extra       map[string]jsontext.Value `json:",embed"`
}

// DefinitionOutput is one predicate a definition may produce.
type DefinitionOutput struct {
	Predicate   string                    `json:"predicate"`
	EntityKind  string                    `json:"entity_kind"`
	Granularity string                    `json:"granularity"`
	Unit        string                    `json:"unit,omitzero"`
	Description string                    `json:"description,omitzero"`
	Extra       map[string]jsontext.Value `json:",embed"`
}

// DefinitionFixture names one offline self-test.
type DefinitionFixture struct {
	Name         string                    `json:"name"`
	Request      string                    `json:"request"`
	Response     string                    `json:"response"`
	Observations string                    `json:"observations"`
	Extra        map[string]jsontext.Value `json:",embed"`
}

// SourceRelease is one installed release of a definition plus the local trust
// and policy assignment.
type SourceRelease struct {
	Kind              string                    `json:"kind"`
	SchemaVersion     int                       `json:"schema_version,omitzero"`
	ID                string                    `json:"id"`
	SourceID          string                    `json:"source_id"`
	DefinitionID      string                    `json:"definition_id"`
	PackSchemaVersion int                       `json:"pack_schema_version"`
	PackVersion       string                    `json:"pack_version"`
	ContentHash       string                    `json:"content_hash"`
	InstalledAt       string                    `json:"installed_at"`
	Origin            string                    `json:"origin"`
	UpstreamVersion   string                    `json:"upstream_version,omitzero"`
	Trust             string                    `json:"trust"`
	Enabled           *bool                     `json:"enabled"`
	Policy            SourcePolicy              `json:"policy"`
	Extra             map[string]jsontext.Value `json:",embed"`
}

func (SourceRelease) RecordKind() string       { return KindSourceRelease }
func (SourceRelease) RecordSchemaVersion() int { return schema.RecordVersion }

// SourcePolicy is the per-source durable, cache and failure policy.
type SourcePolicy struct {
	TTLSeconds         int                        `json:"ttl_seconds"`
	NegativeTTLSeconds int                        `json:"negative_ttl_seconds"`
	RefreshSeconds     int                        `json:"refresh_seconds"`
	Store              string                     `json:"store"`
	RetainDays         int                        `json:"retain_days"`
	Offline            *bool                      `json:"offline"`
	OnMiss             string                     `json:"on_miss"`
	OnStale            string                     `json:"on_stale"`
	Failure            string                     `json:"failure"`
	Predicates         map[string]PredicatePolicy `json:"predicates,omitempty"`
	Extra              map[string]jsontext.Value  `json:",embed"`
}

// PredicatePolicy overrides the source policy for one predicate.
type PredicatePolicy struct {
	TTLSeconds         *int                      `json:"ttl_seconds,omitempty"`
	NegativeTTLSeconds *int                      `json:"negative_ttl_seconds,omitempty"`
	RefreshSeconds     *int                      `json:"refresh_seconds,omitempty"`
	Store              *string                   `json:"store,omitempty"`
	RetainDays         *int                      `json:"retain_days,omitempty"`
	Offline            *bool                     `json:"offline,omitempty"`
	OnMiss             *string                   `json:"on_miss,omitempty"`
	OnStale            *string                   `json:"on_stale,omitempty"`
	Failure            *string                   `json:"failure,omitempty"`
	Extra              map[string]jsontext.Value `json:",embed"`
}

// SourceEntity is the source's own product, release, series, model or
// vulnerability identity.
type SourceEntity struct {
	Kind            string                    `json:"kind"`
	SchemaVersion   int                       `json:"schema_version,omitzero"`
	ID              string                    `json:"id"`
	SourceReleaseID string                    `json:"source_release_id"`
	EntityKind      string                    `json:"entity_kind"`
	Name            string                    `json:"name,omitzero"`
	NormalizedKey   string                    `json:"normalized_key,omitzero"`
	CPE             string                    `json:"cpe,omitzero"`
	PURL            string                    `json:"purl,omitzero"`
	ProductID       string                    `json:"product_id,omitzero"`
	Version         string                    `json:"version,omitzero"`
	Release         string                    `json:"release,omitzero"`
	URL             string                    `json:"url,omitzero"`
	Extra           map[string]jsontext.Value `json:",embed"`
}

func (SourceEntity) RecordKind() string       { return KindSourceEntity }
func (SourceEntity) RecordSchemaVersion() int { return schema.RecordVersion }

// Subject is an opaque inventory identity supplied by assetlist. It carries
// identity facets, never a hostname, asset path or customer value.
type Subject struct {
	Kind          string                    `json:"kind"`
	SchemaVersion int                       `json:"schema_version,omitzero"`
	ID            string                    `json:"id"`
	Revision      string                    `json:"revision"`
	Identity      SubjectIdentity           `json:"identity"`
	Extra         map[string]jsontext.Value `json:",embed"`
}

func (Subject) RecordKind() string       { return KindSubject }
func (Subject) RecordSchemaVersion() int { return schema.RecordVersion }

// SubjectIdentity is the inventory-side identity facet set.
type SubjectIdentity struct {
	Manufacturer string                    `json:"manufacturer,omitzero"`
	Model        string                    `json:"model,omitzero"`
	Product      string                    `json:"product,omitzero"`
	Version      string                    `json:"version,omitzero"`
	Edition      string                    `json:"edition,omitzero"`
	Build        string                    `json:"build,omitzero"`
	CPE          string                    `json:"cpe,omitzero"`
	PURL         string                    `json:"purl,omitzero"`
	ProductID    string                    `json:"product_id,omitzero"`
	Release      string                    `json:"release,omitzero"`
	Backported   *bool                     `json:"backported,omitzero"`
	Extra        map[string]jsontext.Value `json:",embed"`
}

// SubjectAlias is a named alternative for a subject. It is append-only with a
// status; withdrawing creates a new record.
type SubjectAlias struct {
	Kind          string                    `json:"kind"`
	SchemaVersion int                       `json:"schema_version,omitzero"`
	ID            string                    `json:"id"`
	SubjectID     string                    `json:"subject_id"`
	Alias         string                    `json:"alias"`
	AliasKind     string                    `json:"alias_kind"`
	Provenance    string                    `json:"provenance"`
	Confidence    string                    `json:"confidence"`
	CreatedAt     string                    `json:"created_at"`
	Actor         string                    `json:"actor"`
	Status        string                    `json:"status"`
	WithdrawnAt   string                    `json:"withdrawn_at,omitzero"`
	Extra         map[string]jsontext.Value `json:",embed"`
}

func (SubjectAlias) RecordKind() string       { return KindSubjectAlias }
func (SubjectAlias) RecordSchemaVersion() int { return schema.RecordVersion }

// RawObservation is the untouched source response or record reference.
type RawObservation struct {
	Kind            string                    `json:"kind"`
	SchemaVersion   int                       `json:"schema_version,omitzero"`
	ID              string                    `json:"id"`
	SourceReleaseID string                    `json:"source_release_id"`
	SourceEntityID  string                    `json:"source_entity_id,omitzero"`
	Request         RawRequest                `json:"request"`
	FetchedAt       string                    `json:"fetched_at"`
	ContentType     string                    `json:"content_type"`
	ByteCount       *int64                    `json:"byte_count"`
	PayloadSHA256   string                    `json:"payload_sha256"`
	BlobRef         string                    `json:"blob_ref,omitzero"`
	Redirected      bool                      `json:"redirected,omitzero"`
	Truncated       bool                      `json:"truncated,omitzero"`
	Extra           map[string]jsontext.Value `json:",embed"`
}

func (RawObservation) RecordKind() string       { return KindRawObservation }
func (RawObservation) RecordSchemaVersion() int { return schema.RecordVersion }

// RawRequest records the non-secret request facts needed to reproduce a raw
// observation. Headers and credentials are deliberately absent.
type RawRequest struct {
	URL    string                    `json:"url"`
	Method string                    `json:"method"`
	Status int                       `json:"status"`
	Params map[string]string         `json:"params,omitzero"`
	Extra  map[string]jsontext.Value `json:",embed"`
}

// Provenance answers which source release, raw payload, URL and time a
// normalized observation or fact came from.
type Provenance struct {
	RawObservationID string                    `json:"raw_observation_id,omitzero"`
	URL              string                    `json:"url,omitzero"`
	UpstreamVersion  string                    `json:"upstream_version,omitzero"`
	GeneratedAt      string                    `json:"generated_at,omitzero"`
	FetchedAt        string                    `json:"fetched_at"`
	Trust            string                    `json:"trust"`
	Extra            map[string]jsontext.Value `json:",embed"`
}

// Observation is one normalized claim from one source entity, before a
// subject match.
type Observation struct {
	Kind            string                    `json:"kind"`
	SchemaVersion   int                       `json:"schema_version,omitzero"`
	ID              string                    `json:"id"`
	SourceReleaseID string                    `json:"source_release_id"`
	SnapshotID      string                    `json:"snapshot_id,omitzero"`
	SourceEntityID  string                    `json:"source_entity_id"`
	Predicate       string                    `json:"predicate"`
	Value           jsontext.Value            `json:"value"`
	Unit            string                    `json:"unit,omitzero"`
	AsOf            string                    `json:"as_of"`
	ValidFrom       string                    `json:"valid_from,omitzero"`
	ValidTo         string                    `json:"valid_to,omitzero"`
	Confidence      string                    `json:"confidence"`
	Provenance      Provenance                `json:"provenance"`
	Supersedes      string                    `json:"supersedes,omitzero"`
	Extra           map[string]jsontext.Value `json:",embed"`
}

func (Observation) RecordKind() string       { return KindObservation }
func (Observation) RecordSchemaVersion() int { return schema.RecordVersion }

// Fact is an observation linked to a subject through a match. Facts are
// append-only; a correction is a new fact that names the old one.
type Fact struct {
	Kind            string                    `json:"kind"`
	SchemaVersion   int                       `json:"schema_version,omitzero"`
	ID              string                    `json:"id"`
	SubjectID       string                    `json:"subject_id"`
	SubjectRevision string                    `json:"subject_revision"`
	MatchID         string                    `json:"match_id"`
	Predicate       string                    `json:"predicate"`
	Value           jsontext.Value            `json:"value"`
	Unit            string                    `json:"unit,omitzero"`
	AsOf            string                    `json:"as_of"`
	ValidFrom       string                    `json:"valid_from,omitzero"`
	ValidTo         string                    `json:"valid_to,omitzero"`
	Confidence      string                    `json:"confidence"`
	SourceReleaseID string                    `json:"source_release_id"`
	SnapshotID      string                    `json:"snapshot_id,omitzero"`
	Provenance      Provenance                `json:"provenance"`
	Status          string                    `json:"status"`
	Supersedes      string                    `json:"supersedes,omitzero"`
	SupersededBy    string                    `json:"superseded_by,omitzero"`
	Extra           map[string]jsontext.Value `json:",embed"`
}

func (Fact) RecordKind() string       { return KindFact }
func (Fact) RecordSchemaVersion() int { return schema.RecordVersion }

// Match says that a subject and a source entity denote the same thing at a
// granularity. It carries a tier, confidence, status and reasons, never a
// silent boolean.
type Match struct {
	Kind            string                    `json:"kind"`
	SchemaVersion   int                       `json:"schema_version,omitzero"`
	ID              string                    `json:"id"`
	SubjectID       string                    `json:"subject_id"`
	SubjectRevision string                    `json:"subject_revision"`
	SourceEntityID  string                    `json:"source_entity_id"`
	Tier            int                       `json:"tier"`
	Method          string                    `json:"method"`
	Confidence      string                    `json:"confidence"`
	Status          string                    `json:"status"`
	Granularity     string                    `json:"granularity"`
	Reasons         []string                  `json:"reasons"`
	Evidence        MatchEvidence             `json:"evidence,omitzero"`
	Override        *MatchOverride            `json:"override,omitzero"`
	ReEvaluationKey string                    `json:"re_evaluation_key,omitzero"`
	Supersedes      string                    `json:"supersedes,omitzero"`
	Extra           map[string]jsontext.Value `json:",embed"`
}

func (Match) RecordKind() string       { return KindMatch }
func (Match) RecordSchemaVersion() int { return schema.RecordVersion }

// MatchEvidence is the identifier or value evidence used by a match.
type MatchEvidence struct {
	CPE       string                    `json:"cpe,omitzero"`
	PURL      string                    `json:"purl,omitzero"`
	ProductID string                    `json:"product_id,omitzero"`
	Alias     string                    `json:"alias,omitzero"`
	Version   string                    `json:"version,omitzero"`
	Edition   string                    `json:"edition,omitzero"`
	Extra     map[string]jsontext.Value `json:",embed"`
}

// Empty reports whether no evidence member is set.
func (e MatchEvidence) Empty() bool {
	return e.CPE == "" && e.PURL == "" && e.ProductID == "" && e.Alias == "" && e.Version == "" && e.Edition == ""
}

// MatchOverride records a person's correction and its reason.
type MatchOverride struct {
	Actor string                    `json:"actor"`
	At    string                    `json:"at"`
	Note  string                    `json:"note,omitzero"`
	Extra map[string]jsontext.Value `json:",embed"`
}

// Conflict records disagreeing current facts for one subject and predicate.
// A resolution is a new record; the old conflict is not rewritten.
type Conflict struct {
	Kind          string                    `json:"kind"`
	SchemaVersion int                       `json:"schema_version,omitzero"`
	ID            string                    `json:"id"`
	SubjectID     string                    `json:"subject_id"`
	Predicate     string                    `json:"predicate"`
	FactIDs       []string                  `json:"fact_ids"`
	AsOf          string                    `json:"as_of"`
	Severity      string                    `json:"severity"`
	Status        string                    `json:"status"`
	Resolution    *ConflictResolution       `json:"resolution,omitzero"`
	Supersedes    string                    `json:"supersedes,omitzero"`
	Extra         map[string]jsontext.Value `json:",embed"`
}

func (Conflict) RecordKind() string       { return KindConflict }
func (Conflict) RecordSchemaVersion() int { return schema.RecordVersion }

// ConflictResolution closes a conflict by policy, a person or suppression.
type ConflictResolution struct {
	Kind         string                    `json:"kind"`
	ChosenFactID string                    `json:"chosen_fact_id,omitzero"`
	Actor        string                    `json:"actor"`
	At           string                    `json:"at"`
	Note         string                    `json:"note,omitzero"`
	Extra        map[string]jsontext.Value `json:",embed"`
}

// Snapshot is one immutable source dataset at one as_of.
type Snapshot struct {
	Kind            string                    `json:"kind"`
	SchemaVersion   int                       `json:"schema_version,omitzero"`
	ID              string                    `json:"id"`
	SourceReleaseID string                    `json:"source_release_id"`
	DatasetVersion  string                    `json:"dataset_version"`
	AsOf            string                    `json:"as_of,omitzero"`
	GeneratedAt     string                    `json:"generated_at"`
	FetchedAt       string                    `json:"fetched_at"`
	PayloadSHA256   string                    `json:"payload_sha256"`
	RowCount        *int64                    `json:"row_count"`
	Coverage        string                    `json:"coverage"`
	Status          string                    `json:"status"`
	RetentionUntil  string                    `json:"retention_until,omitzero"`
	Extra           map[string]jsontext.Value `json:",embed"`
}

func (Snapshot) RecordKind() string       { return KindSnapshot }
func (Snapshot) RecordSchemaVersion() int { return schema.RecordVersion }

// CacheKey is the disposable request-cache identity. It deliberately has no
// subject, asset, hostname, report path or other private identifier: only the
// source release, the declared query values, the request digest and the
// relevant policy hash.
type CacheKey struct {
	SourceID        string            `json:"source_id"`
	SourceReleaseID string            `json:"source_release_id"`
	Query           map[string]string `json:"query"`
	RequestSHA256   string            `json:"request_sha256"`
	PolicyHash      string            `json:"policy_hash"`
}

// Digest returns the deterministic cache key hash.
func (k CacheKey) Digest() (string, error) { return jsonx.Hash(k) }

// CacheEntry is one short-TTL request-cache entry. It is mutable and
// disposable; clearing it never touches facts or snapshots.
type CacheEntry struct {
	Kind           string                    `json:"kind"`
	SchemaVersion  int                       `json:"schema_version,omitzero"`
	Key            CacheKey                  `json:"key"`
	Status         string                    `json:"status"`
	Negative       bool                      `json:"negative,omitzero"`
	ResponseSHA256 string                    `json:"response_sha256,omitzero"`
	BlobRef        string                    `json:"blob_ref,omitzero"`
	FetchedAt      string                    `json:"fetched_at"`
	ExpiresAt      string                    `json:"expires_at"`
	ETag           string                    `json:"etag,omitzero"`
	LastModified   string                    `json:"last_modified,omitzero"`
	RetryAfter     string                    `json:"retry_after,omitzero"`
	HitCount       int                       `json:"hit_count,omitzero"`
	Extra          map[string]jsontext.Value `json:",embed"`
}

func (CacheEntry) RecordKind() string       { return KindCacheEntry }
func (CacheEntry) RecordSchemaVersion() int { return schema.RecordVersion }

// IngestRun is one refresh transaction's audit record. A failed run commits
// nothing and therefore names no new snapshot.
type IngestRun struct {
	Kind               string                    `json:"kind"`
	SchemaVersion      int                       `json:"schema_version,omitzero"`
	ID                 string                    `json:"id"`
	SourceReleaseID    string                    `json:"source_release_id"`
	StartedAt          string                    `json:"started_at"`
	EndedAt            string                    `json:"ended_at"`
	RequestCount       int                       `json:"request_count,omitzero"`
	Bytes              int64                     `json:"bytes,omitzero"`
	ParseErrors        int                       `json:"parse_errors,omitzero"`
	ObservationCount   int                       `json:"observation_count,omitzero"`
	SnapshotID         string                    `json:"snapshot_id,omitzero"`
	PreviousSnapshotID string                    `json:"previous_snapshot_id,omitzero"`
	Status             string                    `json:"status"`
	Extra              map[string]jsontext.Value `json:",embed"`
}

func (IngestRun) RecordKind() string       { return KindIngestRun }
func (IngestRun) RecordSchemaVersion() int { return schema.RecordVersion }

// Bundle is the first record of a versioned JSON Lines export. The counts let
// an importer prove it received a complete bundle before it writes anything.
type Bundle struct {
	Kind          string                    `json:"kind"`
	SchemaVersion int                       `json:"schema_version,omitzero"`
	BundleVersion int                       `json:"bundle_version"`
	ToolVersion   string                    `json:"tool_version"`
	ExportedAt    string                    `json:"exported_at"`
	Raw           bool                      `json:"raw,omitzero"`
	Complete      bool                      `json:"complete"`
	Counts        map[string]int            `json:"counts"`
	Extra         map[string]jsontext.Value `json:",embed"`
}

func (Bundle) RecordKind() string       { return KindBundle }
func (Bundle) RecordSchemaVersion() int { return schema.RecordVersion }

// Answer is one response to an assetcheck-style subject query. It is an
// output-only record: the store never keeps it. Facts and matches are the
// current records for the subject; Candidates are the tied entities of an
// ambiguous match, named so an interactive caller can ask a person.
type Answer struct {
	Kind            string                    `json:"kind"`
	SchemaVersion   int                       `json:"schema_version,omitzero"`
	ID              string                    `json:"id"`
	Status          string                    `json:"status"`
	SubjectID       string                    `json:"subject_id,omitzero"`
	SubjectRevision string                    `json:"subject_revision,omitzero"`
	CheckedAt       string                    `json:"checked_at"`
	Reason          string                    `json:"reason,omitzero"`
	Facts           []Fact                    `json:"facts,omitzero"`
	Matches         []Match                   `json:"matches,omitzero"`
	Candidates      []AnswerCandidate         `json:"candidates,omitzero"`
	Extra           map[string]jsontext.Value `json:",embed"`
}

func (Answer) RecordKind() string       { return KindAnswer }
func (Answer) RecordSchemaVersion() int { return schema.RecordVersion }

// AnswerCandidate is one source entity tied in an ambiguous match. ProductID
// and Release are what an interactive resolver can save on the inventory
// component; EntityID is the source-side identity.
type AnswerCandidate struct {
	EntityID   string                    `json:"entity_id"`
	Name       string                    `json:"name,omitzero"`
	Version    string                    `json:"version,omitzero"`
	Release    string                    `json:"release,omitzero"`
	CPE        string                    `json:"cpe,omitzero"`
	ProductID  string                    `json:"product_id,omitzero"`
	MatchID    string                    `json:"match_id,omitzero"`
	Tier       int                       `json:"tier,omitzero"`
	Confidence string                    `json:"confidence,omitzero"`
	Reasons    []string                  `json:"reasons,omitzero"`
	Extra      map[string]jsontext.Value `json:",embed"`
}
