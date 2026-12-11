// Package schema owns the source-platform versions, the fact vocabulary and
// the shared validation rules. The vocabulary and the published schemas are
// data; this package is the Go view that the pack and record validators use.
package schema

// The versions are independent: the tool version is in internal/version, and
// a pack, a record kind and the predicate vocabulary can move separately.
const (
	// PackVersion is the source-pack authoring schema version.
	PackVersion = 1
	// RecordVersion is the current version of every record kind in this
	// repository. A kind can gain a version of its own later.
	RecordVersion = 1
	// VocabularyVersion is the fact-predicate vocabulary version.
	VocabularyVersion = 1
)

// MaxPackBytes bounds one source pack. A pack is data and should stay small
// enough to review by hand.
const MaxPackBytes = 1 << 20

// ValueType is a predicate value's JSON type.
type ValueType string

const (
	ValueDate   ValueType = "date"
	ValueString ValueType = "string"
	ValueEnum   ValueType = "enum"
	ValueBool   ValueType = "bool"
	ValueNumber ValueType = "number"
)

// Predicate is one fact vocabulary entry. Granularity lists the source
// granularities at which the predicate may be asserted.
type Predicate struct {
	Name        string    `json:"name"`
	ValueType   ValueType `json:"value_type"`
	Unit        string    `json:"unit,omitempty"`
	Values      []string  `json:"values,omitempty"`
	Granularity []string  `json:"granularity"`
	Description string    `json:"description"`
}

// Predicates is the version 1 fact vocabulary from decision S3. The order is
// stable for generated documentation and tests.
var Predicates = []Predicate{
	{
		Name:        "eol_date",
		ValueType:   ValueDate,
		Unit:        "date",
		Granularity: []string{"family", "product", "release", "version"},
		Description: "The date the source says the product or release reaches end of life.",
	},
	{
		Name:        "support_status",
		ValueType:   ValueEnum,
		Unit:        "status",
		Values:      []string{"supported", "unsupported", "announced", "end_of_sale", "end_of_life", "unknown"},
		Granularity: []string{"family", "product", "release", "version"},
		Description: "The source's support state, kept as the source states it.",
	},
	{
		Name:        "release_date",
		ValueType:   ValueDate,
		Unit:        "date",
		Granularity: []string{"product", "release", "version"},
		Description: "The date the source says a release became available.",
	},
	{
		Name:        "cve",
		ValueType:   ValueString,
		Unit:        "identifier",
		Granularity: []string{"release", "version"},
		Description: "A CVE identifier associated with the source entity or release.",
	},
	{
		Name:        "affected_range",
		ValueType:   ValueString,
		Unit:        "version-range",
		Granularity: []string{"release", "version"},
		Description: "The source's affected version range, kept as source text.",
	},
	{
		Name:        "fixed_version",
		ValueType:   ValueString,
		Unit:        "version",
		Granularity: []string{"release", "version"},
		Description: "The first version the source says fixes the issue.",
	},
	{
		Name:        "severity",
		ValueType:   ValueEnum,
		Unit:        "severity",
		Values:      []string{"none", "low", "medium", "high", "critical", "unknown"},
		Granularity: []string{"release", "version"},
		Description: "The source's severity for a vulnerability claim.",
	},
	{
		Name:        "kev",
		ValueType:   ValueBool,
		Unit:        "boolean",
		Granularity: []string{"release", "version"},
		Description: "Whether the source lists the vulnerability as known exploited.",
	},
	{
		Name:        "epss",
		ValueType:   ValueNumber,
		Unit:        "probability",
		Granularity: []string{"release", "version"},
		Description: "The source's EPSS probability from 0 to 1.",
	},
}

// PredicateByName returns a vocabulary entry.
func PredicateByName(name string) (Predicate, bool) {
	for _, p := range Predicates {
		if p.Name == name {
			return p, true
		}
	}
	return Predicate{}, false
}

// PredicateNames returns the vocabulary names in order.
func PredicateNames() []string {
	names := make([]string, 0, len(Predicates))
	for _, p := range Predicates {
		names = append(names, p.Name)
	}
	return names
}

// InputTypes are the declared input classes a pack may request. They describe
// inventory identity, not free-form text or private identifiers.
var InputTypes = []string{"product", "model", "cpe", "purl", "version", "edition", "vendor", "release"}

// Granularities are the source-entity granularities a match or output may name.
var Granularities = []string{"family", "product", "release", "version"}

// TrustTiers are the local source-trust levels from S7. A pack never assigns
// its own trust; the tiers belong to an installed source release.
var TrustTiers = []string{"built-in", "verified", "local", "community", "unknown"}

// ConfidenceLevels are ordinal, not invented decimals.
var ConfidenceLevels = []string{"high", "medium", "low", "none"}

// MatchTiers maps the S4 tier number to its method name. Tier 0 is the
// strongest (manual/verified) and tier 6 is no safe mapping.
var MatchTiers = map[int]string{
	0: "manual",
	1: "exact_identifier",
	2: "exact_identity",
	3: "alias",
	4: "family",
	5: "fuzzy",
	6: "none",
}

// MatchStatuses are the workflow states for a match.
var MatchStatuses = []string{"proposed", "confirmed", "rejected", "ambiguous", "stale"}

// MatchReasons are the closed reason codes a match may carry. More than one
// can apply; a match always carries at least one.
var MatchReasons = []string{
	"cpe_exact",
	"purl_exact",
	"product_id_exact",
	"vendor_product_exact",
	"normalized_identity_exact",
	"alias_confirmed",
	"alias_local",
	"alias_community",
	"family_containment",
	"fuzzy_tokens",
	"manual_confirmed",
	"manual_rejected",
	"multiple_candidates",
	"no_candidate",
	"version_mismatch",
	"edition_mismatch",
	"source_release_changed",
	"subject_revision_changed",
}

// FactStatuses are the stored states of a fact. "Current" is a view over the
// append-only history, not a claim that a later fact cannot supersede it.
var FactStatuses = []string{"current", "superseded", "disputed", "stale", "rejected"}

// ConflictStatuses are the workflow states for a conflict.
var ConflictStatuses = []string{"open", "resolved", "ignored"}

// ConflictSeverities rank how much a disagreement matters.
var ConflictSeverities = []string{"low", "medium", "high"}

// ResolutionKinds are the ways a conflict may be closed.
var ResolutionKinds = []string{"source_preference", "manual", "suppress"}

// AliasKinds are the provenance classes for a subject alias.
var AliasKinds = []string{"scanner", "old_name", "vendor", "cpe", "purl", "manual"}

// AliasStatuses are active or withdrawn; removing an alias appends a record.
var AliasStatuses = []string{"active", "withdrawn"}

// EntityKinds are the source-side identity classes.
var EntityKinds = []string{"product", "release", "series", "hardware_model", "vulnerability", "dataset_row"}

// DefinitionModes are the two declarative collection modes.
var DefinitionModes = []string{"query", "dataset"}

// ReleaseOrigins say where an installed source came from, independent of its
// trust level.
var ReleaseOrigins = []string{"built-in", "local-file", "import", "process-extension"}

// StorePolicies say what durable layer a source uses.
var StorePolicies = []string{"fact", "snapshot", "cache-only"}

// OnMissPolicies describe a source that does not answer.
var OnMissPolicies = []string{"unavailable", "not-found", "stale"}

// OnStalePolicies describe a source whose local data is old.
var OnStalePolicies = []string{"serve-stale-marked", "error", "refresh"}

// FailurePolicies describe a failed refresh transaction.
var FailurePolicies = []string{"keep-old", "empty", "fail-run"}

// CacheStatuses describe a disposable request-cache entry.
var CacheStatuses = []string{"fresh", "stale", "negative"}

// SnapshotStatuses describe a dataset snapshot's completeness.
var SnapshotStatuses = []string{"complete", "partial", "stale"}

// IngestStatuses describe one refresh transaction.
var IngestStatuses = []string{"committed", "failed", "partial"}

// AnswerStatuses are the outcomes of one subject query. Matched and stale
// answers carry facts; ambiguous carries candidates; the rest explain why no
// fact is available.
var AnswerStatuses = []string{"matched", "ambiguous", "unmatched", "not-covered", "stale", "unavailable", "offline", "error"}

// HighStakesPredicates require a confirmed or exact match before a subject
// fact may be stored. The list is policy data, not a property of a source.
var HighStakesPredicates = map[string]bool{
	"eol_date":       true,
	"support_status": true,
	"cve":            true,
	"affected_range": true,
	"fixed_version":  true,
	"severity":       true,
	"kev":            true,
	"epss":           true,
}

// RecordVersions advertises the record kinds this repository owns.
func RecordVersions(kinds map[string]int) map[string]int {
	out := make(map[string]int, len(kinds)+3)
	out["version"] = 1
	out["command"] = 1
	out["problem"] = 1
	for kind := range kinds {
		out[kind] = RecordVersion
	}
	return out
}
