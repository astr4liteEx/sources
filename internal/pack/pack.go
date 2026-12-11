// Package pack parses and validates the declarative YAML source-pack
// authoring format. A pack is data: it never executes code, chooses its own
// trust or carries a secret value.
package pack

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"

	"github.com/astr4liteEx/sources/internal/jsonx"
	"github.com/astr4liteEx/sources/internal/schema"
)

// Pack is one source pack. Unknown members are captured in Extra on every
// level and must use the x- prefix.
type Pack struct {
	SchemaVersion int            `yaml:"schema_version"`
	ID            string         `yaml:"id"`
	Version       string         `yaml:"version"`
	Name          string         `yaml:"name"`
	Description   string         `yaml:"description"`
	Maintainer    string         `yaml:"maintainer"`
	License       string         `yaml:"license"`
	TermsURL      string         `yaml:"terms_url"`
	Homepage      string         `yaml:"homepage"`
	Tags          []string       `yaml:"tags"`
	Inputs        []Input        `yaml:"inputs"`
	Outputs       []Output       `yaml:"outputs"`
	Request       Request        `yaml:"request"`
	Extract       Extract        `yaml:"extract"`
	Normalization Normalization  `yaml:"normalization"`
	Policy        Policy         `yaml:"policy"`
	Fixtures      []Fixture      `yaml:"fixtures"`
	Extra         map[string]any `yaml:",inline"`

	// ContentHash and PolicyHash are computed from the parsed document, not
	// authored. The content hash covers every member including x-* extension
	// data; the policy hash covers only the policy section.
	ContentHash string `yaml:"-"`
	PolicyHash  string `yaml:"-"`
}

// Input is one declared query input.
type Input struct {
	Name        string         `yaml:"name"`
	Type        string         `yaml:"type"`
	Required    bool           `yaml:"required"`
	MaxLength   int            `yaml:"max_length"`
	Pattern     string         `yaml:"pattern"`
	Description string         `yaml:"description"`
	Extra       map[string]any `yaml:",inline"`
}

// Output is one predicate a pack may produce at one entity kind and
// granularity.
type Output struct {
	Predicate   string         `yaml:"predicate"`
	EntityKind  string         `yaml:"entity_kind"`
	Granularity string         `yaml:"granularity"`
	Unit        string         `yaml:"unit"`
	Description string         `yaml:"description"`
	Extra       map[string]any `yaml:",inline"`
}

// Request is the declarative transport. It is validated here and executed by
// the bounded fetch client.
type Request struct {
	Mode      string            `yaml:"mode"`
	Method    string            `yaml:"method"`
	URL       string            `yaml:"url"`
	Headers   map[string]string `yaml:"headers"`
	Auth      *Auth             `yaml:"auth"`
	RateLimit *RateLimit        `yaml:"rate_limit"`
	TimeoutMS int               `yaml:"timeout_ms"`
	MaxBytes  int               `yaml:"max_bytes"`
	Extra     map[string]any    `yaml:",inline"`
}

// RateLimit declares one source's request limit. KeyedRequests replaces
// Requests when an auth reference is present. A source without a declaration
// is still paused by a Retry-After response.
type RateLimit struct {
	Requests      int            `yaml:"requests"`
	WindowSeconds int            `yaml:"window_seconds"`
	KeyedRequests int            `yaml:"keyed_requests"`
	Extra         map[string]any `yaml:",inline"`
}

// Auth names a secret source; its value is never in the pack. Required is
// true when absent, so an auth reference is required unless the pack says
// otherwise. Header and Scheme describe how the value is sent; the defaults
// are Authorization and Bearer.
type Auth struct {
	Type     string         `yaml:"type"`
	Name     string         `yaml:"name"`
	Required *bool          `yaml:"required"`
	Header   string         `yaml:"header"`
	Scheme   string         `yaml:"scheme"`
	Extra    map[string]any `yaml:",inline"`
}

// RequiredValue reports whether the auth reference must resolve.
func (a *Auth) RequiredValue() bool { return a == nil || a.Required == nil || *a.Required }

// Extract maps source fields to vocabulary predicates with a bounded JSON
// Pointer subset. Nested describes one optional child array in each record;
// fields with At "nested" are read from that child.
type Extract struct {
	RecordPath      string                    `yaml:"record_path"`
	EntityKey       string                    `yaml:"entity_key"`
	Name            string                    `yaml:"name"`
	Fields          []Field                   `yaml:"fields"`
	Identifiers     map[string]string         `yaml:"identifiers"`
	Nested          *Nested                   `yaml:"nested"`
	AsOf            *AsOf                     `yaml:"as_of"`
	UpstreamVersion *VersionPath              `yaml:"upstream_version"`
	IdentifierLists map[string]IdentifierList `yaml:"identifier_lists"`
	Extra           map[string]any            `yaml:",inline"`
}

// Nested is a child array under each extracted record. The child key is
// joined to the parent key so a release entity is unique within its product.
type Nested struct {
	Path        string            `yaml:"path"`
	EntityKey   string            `yaml:"entity_key"`
	Name        string            `yaml:"name"`
	Identifiers map[string]string `yaml:"identifiers"`
	Extra       map[string]any    `yaml:",inline"`
}

// AsOf selects the source assertion time. Scope is "record" (the default,
// read from the outer record) or "root" (read from the whole payload).
// Fallback is "fetched_at" when the source does not state a time.
type AsOf struct {
	Path     string         `yaml:"path"`
	Format   string         `yaml:"format"`
	Scope    string         `yaml:"scope"`
	Fallback string         `yaml:"fallback"`
	Extra    map[string]any `yaml:",inline"`
}

// VersionPath selects one string member for provenance.
type VersionPath struct {
	Path  string         `yaml:"path"`
	Scope string         `yaml:"scope"`
	Extra map[string]any `yaml:",inline"`
}

// IdentifierList selects one member of an array of {type,id} style
// identifier objects.
type IdentifierList struct {
	Path      string         `yaml:"path"`
	TypePath  string         `yaml:"type_path"`
	Type      string         `yaml:"type"`
	ValuePath string         `yaml:"value_path"`
	Extra     map[string]any `yaml:",inline"`
}

// Field is one predicate extraction rule. A field either reads one pointer
// or evaluates an ordered list of Cases. Optional skips a missing or null
// value instead of failing the response. Values maps source spellings to
// vocabulary spellings; Default is used for an unmapped value.
type Field struct {
	Predicate string            `yaml:"predicate"`
	Path      string            `yaml:"path"`
	Format    string            `yaml:"format"`
	Optional  bool              `yaml:"optional"`
	Values    map[string]string `yaml:"values"`
	Default   string            `yaml:"default"`
	At        string            `yaml:"at"`
	ValidFrom string            `yaml:"valid_from"`
	ValidTo   string            `yaml:"valid_to"`
	Cases     []Case            `yaml:"cases"`
	Extra     map[string]any    `yaml:",inline"`
}

// Case is one ordered condition. An empty Path is the unconditional
// fallback. Equals compares the JSON scalar at Path; Value is the vocabulary
// value the case produces.
type Case struct {
	Path   string         `yaml:"path"`
	Equals any            `yaml:"equals"`
	Value  string         `yaml:"value"`
	Extra  map[string]any `yaml:",inline"`
}

// Normalization says how extracted strings are compared. The source value is
// still kept in the raw observation; these flags affect the normalized claim
// and source entity key only. Empty date_format/version_values mean the
// documented defaults, YYYY-MM-DD and raw.
type Normalization struct {
	CaseFold      bool           `yaml:"case_fold"`
	TrimSpace     bool           `yaml:"trim_space"`
	DateFormat    string         `yaml:"date_format"`
	VersionValues string         `yaml:"version_values"`
	Extra         map[string]any `yaml:",inline"`
}

// Policy is the per-source cache, durable-store and failure policy.
type Policy struct {
	TTLSeconds         int                        `yaml:"ttl_seconds"`
	NegativeTTLSeconds int                        `yaml:"negative_ttl_seconds"`
	RefreshSeconds     int                        `yaml:"refresh_seconds"`
	Store              string                     `yaml:"store"`
	RetainDays         int                        `yaml:"retain_days"`
	Offline            *bool                      `yaml:"offline"`
	OnMiss             string                     `yaml:"on_miss"`
	OnStale            string                     `yaml:"on_stale"`
	Failure            string                     `yaml:"failure"`
	Predicates         map[string]PredicatePolicy `yaml:"predicates"`
	Extra              map[string]any             `yaml:",inline"`
}

// PredicatePolicy overrides one policy field for one declared predicate.
type PredicatePolicy struct {
	TTLSeconds         *int           `yaml:"ttl_seconds"`
	NegativeTTLSeconds *int           `yaml:"negative_ttl_seconds"`
	RefreshSeconds     *int           `yaml:"refresh_seconds"`
	Store              *string        `yaml:"store"`
	RetainDays         *int           `yaml:"retain_days"`
	Offline            *bool          `yaml:"offline"`
	OnMiss             *string        `yaml:"on_miss"`
	OnStale            *string        `yaml:"on_stale"`
	Failure            *string        `yaml:"failure"`
	Extra              map[string]any `yaml:",inline"`
}

// Fixture names one offline self-test input, response and expected
// observations. The paths are relative to the pack file.
type Fixture struct {
	Name         string         `yaml:"name"`
	Request      string         `yaml:"request"`
	Response     string         `yaml:"response"`
	Observations string         `yaml:"observations"`
	Extra        map[string]any `yaml:",inline"`
}

// Parse reads exactly one YAML or JSON document into a Pack. It does not
// validate semantics; Validate does.
func Parse(data []byte) (*Pack, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var p Pack
	if err := dec.Decode(&p); err != nil {
		return nil, err
	}
	var extra any
	switch err := dec.Decode(&extra); {
	case errors.Is(err, io.EOF):
	case err != nil:
		return nil, err
	default:
		return nil, errors.New("a pack file contains exactly one YAML document")
	}
	return &p, nil
}

// Problem is one pack validation finding.
type Problem struct {
	Field   string
	Rule    string
	Level   string
	Message string
}

// Levels and stable pack rule names.
const (
	LevelError   = "error"
	LevelWarning = "warning"

	RuleParse            = "pack.parse"
	RuleSchemaVersion    = "pack.schema_version"
	RuleMissingField     = "pack.missing_field"
	RuleInvalidValue     = "pack.invalid_value"
	RuleUnknownField     = "pack.unknown_field"
	RuleUnknownPredicate = "pack.unknown_predicate"
	RuleDuplicate        = "pack.duplicate"
	RuleSecret           = "pack.secret"
	RuleTrust            = "pack.trust"
	RuleURL              = "pack.url"
	RuleFixture          = "pack.fixture"
)

// Validate parses and checks one pack's structure. The returned Pack is nil
// when parsing fails. Use ValidateFile to also replay its fixtures.
func Validate(data []byte) (*Pack, []Problem) {
	if len(data) > schema.MaxPackBytes {
		return nil, []Problem{{Field: "", Rule: RuleInvalidValue, Level: LevelError, Message: fmt.Sprintf("pack is larger than %d bytes", schema.MaxPackBytes)}}
	}
	if schema.SecretText(string(data)) {
		return nil, []Problem{{Field: "", Rule: RuleSecret, Level: LevelError, Message: "pack text contains what looks like a secret value"}}
	}
	p, err := Parse(data)
	if err != nil {
		return nil, []Problem{{Field: "", Rule: RuleParse, Level: LevelError, Message: err.Error()}}
	}
	if content, policy, err := Hashes(data); err != nil {
		return p, []Problem{{Field: "", Rule: RuleParse, Level: LevelError, Message: err.Error()}}
	} else {
		p.ContentHash, p.PolicyHash = content, policy
	}
	return p, p.Validate()
}

// ValidateFile reads one pack file, validates its structure and replays every
// declared fixture with local files only. It never opens a network connection.
func ValidateFile(path string) (*Pack, []Problem) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, []Problem{{Field: "", Rule: RuleParse, Level: LevelError, Message: err.Error()}}
	}
	p, problems := Validate(data)
	if p == nil {
		return nil, problems
	}
	for _, problem := range problems {
		if problem.Level == LevelError {
			return p, problems
		}
	}
	return p, append(problems, Replay(p, filepath.Dir(path))...)
}

// Canonical returns the deterministic JSON form of the complete YAML
// document. It preserves x-* extension members and rejects a document that is
// not a single mapping.
func Canonical(data []byte) ([]byte, error) {
	var raw any
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	object, ok := raw.(map[string]any)
	if !ok {
		return nil, errors.New("a pack document must be a YAML mapping")
	}
	return jsonx.Marshal(object)
}

// Hashes returns the content and policy hashes of the canonical form.
func Hashes(data []byte) (content, policy string, err error) {
	canonical, err := Canonical(data)
	if err != nil {
		return "", "", err
	}
	content = jsonx.HashBytes(canonical)
	var raw map[string]any
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return "", "", err
	}
	policyRaw, ok := raw["policy"]
	if !ok {
		policyRaw = nil
	}
	policyBytes, err := jsonx.Marshal(policyRaw)
	if err != nil {
		return "", "", err
	}
	return content, jsonx.HashBytes(policyBytes), nil
}
