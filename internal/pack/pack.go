// Package pack parses and validates the declarative YAML source-pack
// authoring format. A pack is data: it never executes code, chooses its own
// trust or carries a secret value.
package pack

import (
	"bytes"
	"errors"
	"fmt"
	"io"

	"gopkg.in/yaml.v3"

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
	Policy        Policy         `yaml:"policy"`
	Fixtures      []Fixture      `yaml:"fixtures"`
	Extra         map[string]any `yaml:",inline"`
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

// Output is one predicate a pack may produce at one granularity.
type Output struct {
	Predicate   string         `yaml:"predicate"`
	Granularity string         `yaml:"granularity"`
	Unit        string         `yaml:"unit"`
	Description string         `yaml:"description"`
	Extra       map[string]any `yaml:",inline"`
}

// Request is the declarative transport. It is validated here and executed
// only by a later fetching step.
type Request struct {
	Mode      string            `yaml:"mode"`
	Method    string            `yaml:"method"`
	URL       string            `yaml:"url"`
	Headers   map[string]string `yaml:"headers"`
	Auth      *Auth             `yaml:"auth"`
	TimeoutMS int               `yaml:"timeout_ms"`
	MaxBytes  int               `yaml:"max_bytes"`
	Extra     map[string]any    `yaml:",inline"`
}

// Auth names a secret source; its value is never in the pack.
type Auth struct {
	Type  string         `yaml:"type"`
	Name  string         `yaml:"name"`
	Extra map[string]any `yaml:",inline"`
}

// Extract maps source fields to vocabulary predicates with a bounded JSON
// Pointer subset.
type Extract struct {
	RecordPath  string            `yaml:"record_path"`
	EntityKey   string            `yaml:"entity_key"`
	Name        string            `yaml:"name"`
	Fields      []Field           `yaml:"fields"`
	Identifiers map[string]string `yaml:"identifiers"`
	Extra       map[string]any    `yaml:",inline"`
}

// Field is one predicate extraction rule.
type Field struct {
	Predicate string         `yaml:"predicate"`
	Path      string         `yaml:"path"`
	Format    string         `yaml:"format"`
	Extra     map[string]any `yaml:",inline"`
}

// Policy is the per-source cache, durable-store and failure policy.
type Policy struct {
	TTLSeconds         int            `yaml:"ttl_seconds"`
	NegativeTTLSeconds int            `yaml:"negative_ttl_seconds"`
	RefreshSeconds     int            `yaml:"refresh_seconds"`
	Store              string         `yaml:"store"`
	RetainDays         int            `yaml:"retain_days"`
	Offline            *bool          `yaml:"offline"`
	OnMiss             string         `yaml:"on_miss"`
	OnStale            string         `yaml:"on_stale"`
	Failure            string         `yaml:"failure"`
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

// Validate parses and checks one pack. The returned Pack is nil when parsing
// fails.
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
	return p, p.Validate()
}
