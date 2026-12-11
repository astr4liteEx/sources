package records

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"regexp"
	"strings"

	chainrecord "github.com/astr4liteEx/chainkit/record"

	"github.com/astr4liteEx/sources/internal/schema"
)

// Problem is one validation finding. The validate command maps it to a
// chainkit problem record and a stderr line.
type Problem struct {
	File    string
	Line    int
	Field   string
	Rule    string
	Level   string
	Message string
}

// Problem levels and the stable rule names.
const (
	LevelError   = "error"
	LevelWarning = "warning"

	RuleMissingField     = "record.missing_field"
	RuleInvalidValue     = "record.invalid_value"
	RuleUnknownField     = "record.unknown_field"
	RuleUnknownPredicate = "record.unknown_predicate"
	RuleUnknownKind      = "record.unknown_kind"
	RuleSchemaVersion    = "record.schema_version"
	RuleDuplicateID      = "record.duplicate_id"
	RuleSupersedes       = "record.supersedes"
	RuleReference        = "record.reference"
	RuleSecret           = "record.secret"
)

type checker struct {
	line     int
	field    string
	problems []Problem
}

func (c *checker) at(field string) *checker {
	c.field = field
	return c
}

func (c *checker) add(rule, format string, args ...any) {
	c.problems = append(c.problems, Problem{
		Line: c.line, Field: c.field, Rule: rule, Level: LevelError,
		Message: fmt.Sprintf(format, args...),
	})
}

func (c *checker) warn(rule, format string, args ...any) {
	c.problems = append(c.problems, Problem{
		Line: c.line, Field: c.field, Rule: rule, Level: LevelWarning,
		Message: fmt.Sprintf(format, args...),
	})
}

func (c *checker) required(field, value string) bool {
	c.field = field
	if strings.TrimSpace(value) == "" {
		c.add(RuleMissingField, "is required")
		return false
	}
	return true
}

func (c *checker) id(field, value string) {
	if value == "" {
		c.required(field, value)
		return
	}
	c.field = field
	if !schema.ValidID(value) {
		c.add(RuleInvalidValue, "%q is not a valid identifier", value)
	}
}

func (c *checker) oneOf(field, value string, allowed []string) {
	c.field = field
	if !schema.Contains(allowed, value) {
		c.add(RuleInvalidValue, "%q is not one of %s", value, strings.Join(allowed, ", "))
	}
}

func (c *checker) url(field, value string, required bool) {
	if value == "" {
		if required {
			c.required(field, value)
		}
		return
	}
	c.field = field
	if !schema.SafeURL(value) {
		c.add(RuleInvalidValue, "must be an HTTPS URL without userinfo or a private host")
	}
	if schema.SecretText(value) {
		c.add(RuleSecret, "looks like it contains a secret")
	}
}

func (c *checker) time(field, value string, required bool) {
	if value == "" {
		if required {
			c.required(field, value)
		}
		return
	}
	c.field = field
	if !schema.ValidTime(value) {
		c.add(RuleInvalidValue, "must be an RFC 3339 UTC timestamp ending in Z")
	}
}

func (c *checker) dateOrTime(field, value string, required bool) {
	if value == "" {
		if required {
			c.required(field, value)
		}
		return
	}
	c.field = field
	if !schema.ValidDateOrTime(value) {
		c.add(RuleInvalidValue, "must be YYYY-MM-DD or an RFC 3339 UTC timestamp ending in Z")
	}
}

func (c *checker) sha256(field, value string) {
	c.field = field
	if !schema.ValidSHA256(value) {
		c.add(RuleInvalidValue, "must be a lowercase SHA-256 hex digest")
	}
}

func (c *checker) extras(extra map[string]jsontext.Value) {
	for key := range extra {
		if strings.HasPrefix(key, "x-") {
			continue
		}
		c.field = key
		c.add(RuleUnknownField, "unknown member; extension members use the x- prefix")
	}
}

func (c *checker) rangeOrder(from, to string) {
	if from == "" || to == "" {
		return
	}
	fromTime, okFrom := schema.TimeValue(from)
	toTime, okTo := schema.TimeValue(to)
	if okFrom && okTo && fromTime.After(toTime) {
		c.field = "valid_to"
		c.add(RuleInvalidValue, "must not be before valid_from")
	}
}

func checkPredicate(c *checker, predicate string) (schema.Predicate, bool) {
	c.field = "predicate"
	p, ok := schema.PredicateByName(predicate)
	if !ok {
		c.add(RuleUnknownPredicate, "%q is not in vocabulary version %d", predicate, schema.VocabularyVersion)
		return schema.Predicate{}, false
	}
	return p, true
}

func checkValue(c *checker, predicate string, value jsontext.Value, unit string) {
	p, ok := checkPredicate(c, predicate)
	if !ok {
		return
	}
	if len(value) == 0 {
		c.field = "value"
		c.add(RuleMissingField, "is required")
		return
	}
	c.field = "value"
	var text string
	switch p.ValueType {
	case schema.ValueDate:
		if err := json.Unmarshal(value, &text); err != nil || !schema.ValidDate(text) {
			c.add(RuleInvalidValue, "must be a YYYY-MM-DD date for %s", predicate)
		}
	case schema.ValueString:
		if err := json.Unmarshal(value, &text); err != nil || strings.TrimSpace(text) == "" {
			c.add(RuleInvalidValue, "must be a non-empty string for %s", predicate)
			break
		}
		if predicate == "cve" && !schema.ValidCVE(text) {
			c.add(RuleInvalidValue, "must be a CVE identifier")
		}
		if len(text) > 4096 {
			c.add(RuleInvalidValue, "is longer than 4096 bytes")
		}
	case schema.ValueEnum:
		if err := json.Unmarshal(value, &text); err != nil || !schema.Contains(p.Values, text) {
			c.add(RuleInvalidValue, "%q is not one of %s", text, strings.Join(p.Values, ", "))
		}
	case schema.ValueBool:
		var b bool
		if err := json.Unmarshal(value, &b); err != nil {
			c.add(RuleInvalidValue, "must be a JSON boolean")
		}
	case schema.ValueNumber:
		var n float64
		if err := json.Unmarshal(value, &n); err != nil {
			c.add(RuleInvalidValue, "must be a JSON number")
		} else if predicate == "epss" && (n < 0 || n > 1) {
			c.add(RuleInvalidValue, "EPSS must be between 0 and 1")
		}
	}
	c.field = "unit"
	if p.Unit == "" {
		if unit != "" {
			c.add(RuleInvalidValue, "%s does not take a unit", predicate)
		}
	} else if unit == "" {
		c.add(RuleMissingField, "is required for %s", predicate)
	} else if unit != p.Unit {
		c.add(RuleInvalidValue, "must be %q", p.Unit)
	}
}

func (c *checker) provenance(p Provenance, requiredRaw bool) {
	c.field = "provenance"
	if requiredRaw {
		c.required("provenance.raw_observation_id", p.RawObservationID)
	} else if p.RawObservationID != "" {
		c.field = "provenance.raw_observation_id"
		if !schema.ValidID(p.RawObservationID) {
			c.add(RuleInvalidValue, "%q is not a valid identifier", p.RawObservationID)
		}
	}
	c.url("provenance.url", p.URL, true)
	c.time("provenance.fetched_at", p.FetchedAt, true)
	c.time("provenance.generated_at", p.GeneratedAt, false)
	c.oneOf("provenance.trust", p.Trust, schema.TrustTiers)
	c.extras(p.Extra)
	if p.FetchedAt != "" && p.GeneratedAt != "" {
		gen, okGen := schema.TimeValue(p.GeneratedAt)
		fetched, okFetched := schema.TimeValue(p.FetchedAt)
		if okGen && okFetched && gen.After(fetched) {
			c.field = "provenance.generated_at"
			c.add(RuleInvalidValue, "must not be after fetched_at")
		}
	}
}

func (c *checker) assertionBeforeFetch(asOf string, p Provenance) {
	if asOf == "" || p.FetchedAt == "" {
		return
	}
	asserted, okAsserted := schema.TimeValue(asOf)
	fetched, okFetched := schema.TimeValue(p.FetchedAt)
	if okAsserted && okFetched && asserted.After(fetched) {
		c.field = "as_of"
		c.add(RuleInvalidValue, "must not be after provenance.fetched_at")
	}
}

// Decode checks one JSONL record's kind and version and decodes it into the
// matching typed value. A missing schema_version means version 1.
func Decode(rec chainrecord.Rec) (any, []Problem) {
	if schema.SecretText(string(rec.Raw)) {
		return nil, []Problem{{Line: rec.Line, Rule: RuleSecret, Level: LevelError, Message: "record text contains what looks like a secret value"}}
	}
	if rec.Kind == "" {
		return nil, []Problem{{Line: rec.Line, Field: "kind", Rule: RuleMissingField, Level: LevelError, Message: "is required"}}
	}
	var v any
	switch rec.Kind {
	case KindSourceDefinition:
		v = &SourceDefinition{}
	case KindSourceRelease:
		v = &SourceRelease{}
	case KindSourceEntity:
		v = &SourceEntity{}
	case KindSubject:
		v = &Subject{}
	case KindSubjectAlias:
		v = &SubjectAlias{}
	case KindRawObservation:
		v = &RawObservation{}
	case KindObservation:
		v = &Observation{}
	case KindFact:
		v = &Fact{}
	case KindMatch:
		v = &Match{}
	case KindConflict:
		v = &Conflict{}
	case KindCacheEntry:
		v = &CacheEntry{}
	case KindSnapshot:
		v = &Snapshot{}
	case KindIngestRun:
		v = &IngestRun{}
	case KindBundle:
		v = &Bundle{}
	case KindAnswer:
		v = &Answer{}
	default:
		return nil, []Problem{{Line: rec.Line, Field: "kind", Rule: RuleUnknownKind, Level: LevelError, Message: fmt.Sprintf("%q is not a sources record kind", rec.Kind)}}
	}
	if err := rec.Decode(v, schema.RecordVersion); err != nil {
		return nil, []Problem{{Line: rec.Line, Rule: RuleSchemaVersion, Level: LevelError, Message: err.Error()}}
	}
	return v, nil
}

// Validate checks one typed record's required fields, enums, values, times and
// secret rules. Referential and append-only checks need a Stream.
func Validate(v any) []Problem {
	c := &checker{}
	switch r := v.(type) {
	case *SourceDefinition:
		c.extras(r.Extra)
		c.id("id", r.ID)
		c.id("source_id", r.SourceID)
		c.required("name", r.Name)
		c.required("description", r.Description)
		c.required("version", r.Version)
		c.field = "version"
		if r.Version != "" && !schema.ValidVersion(r.Version) {
			c.add(RuleInvalidValue, "must look like 1.2.3")
		}
		c.oneOf("mode", r.Mode, schema.DefinitionModes)
		seenTag := map[string]bool{}
		for i, tag := range r.Tags {
			c.field = fmt.Sprintf("tags[%d]", i)
			if !schema.ValidTag(tag) {
				c.add(RuleInvalidValue, "%q is not a namespaced tag", tag)
			}
			if seenTag[tag] {
				c.add(RuleInvalidValue, "duplicate tag")
			}
			seenTag[tag] = true
		}
		seenInput := map[string]bool{}
		for i, in := range r.Inputs {
			prefix := fmt.Sprintf("inputs[%d]", i)
			c.extras(in.Extra)
			c.field = prefix + ".name"
			if !schema.ValidInputName(in.Name) {
				c.add(RuleInvalidValue, "%q is not a valid input name", in.Name)
			}
			if seenInput[in.Name] {
				c.add(RuleInvalidValue, "duplicate input name")
			}
			seenInput[in.Name] = true
			c.oneOf(prefix+".type", in.Type, schema.InputTypes)
			if in.MaxLength < 0 || in.MaxLength > 512 {
				c.field = prefix + ".max_length"
				c.add(RuleInvalidValue, "must be between 1 and 512 when set")
			}
			if in.Pattern != "" {
				c.field = prefix + ".pattern"
				if _, err := regexp.Compile(in.Pattern); err != nil {
					c.add(RuleInvalidValue, "is not a valid regular expression")
				}
			}
		}
		if len(r.Outputs) == 0 {
			c.field = "outputs"
			c.add(RuleMissingField, "at least one output is required")
		}
		seenOutput := map[string]bool{}
		for i, out := range r.Outputs {
			prefix := fmt.Sprintf("outputs[%d]", i)
			c.extras(out.Extra)
			c.field = prefix + ".predicate"
			p, ok := schema.PredicateByName(out.Predicate)
			if !ok {
				c.add(RuleUnknownPredicate, "%q is not in vocabulary version %d", out.Predicate, schema.VocabularyVersion)
			}
			c.oneOf(prefix+".entity_kind", out.EntityKind, schema.EntityKinds)
			c.oneOf(prefix+".granularity", out.Granularity, schema.Granularities)
			if ok && !schema.Contains(p.Granularity, out.Granularity) {
				c.add(RuleInvalidValue, "%s does not support %s granularity", out.Predicate, out.Granularity)
			}
			if out.Unit != "" && ok && p.Unit == "" {
				c.add(RuleInvalidValue, "%s does not take a unit", out.Predicate)
			}
			key := out.Predicate + "\x00" + out.Granularity
			if seenOutput[key] {
				c.add(RuleInvalidValue, "duplicate predicate and granularity")
			}
			seenOutput[key] = true
		}
		c.required("license", r.License)
		c.url("terms_url", r.TermsURL, true)
		c.url("homepage", r.Homepage, false)
		c.required("maintainer", r.Maintainer)
		c.field = "content_hash"
		if !schema.ValidContentHash(r.ContentHash) {
			c.add(RuleInvalidValue, "must be sha256:<64 lowercase hex>")
		}
		c.field = "policy_hash"
		if !schema.ValidContentHash(r.PolicyHash) {
			c.add(RuleInvalidValue, "must be sha256:<64 lowercase hex>")
		}
		if len(r.Fixtures) == 0 {
			c.field = "fixtures"
			c.add(RuleMissingField, "at least one fixture is required")
		}
		seenFixture := map[string]bool{}
		for i, f := range r.Fixtures {
			prefix := fmt.Sprintf("fixtures[%d]", i)
			c.extras(f.Extra)
			c.field = prefix + ".name"
			if !schema.ValidID(f.Name) {
				c.add(RuleInvalidValue, "%q is not a valid fixture name", f.Name)
			}
			if seenFixture[f.Name] {
				c.add(RuleInvalidValue, "duplicate fixture name")
			}
			seenFixture[f.Name] = true
			for _, p := range []struct{ name, value string }{{"request", f.Request}, {"response", f.Response}, {"observations", f.Observations}} {
				c.field = prefix + "." + p.name
				if !schema.RelativePath(p.value) {
					c.add(RuleInvalidValue, "must be a clean relative path inside the pack")
				}
			}
		}
		c.checkSupersedesSelf(r.ID, r.Supersedes)
	case *SourceRelease:
		c.extras(r.Extra)
		c.id("id", r.ID)
		c.id("source_id", r.SourceID)
		c.id("definition_id", r.DefinitionID)
		c.field = "pack_schema_version"
		if r.PackSchemaVersion != schema.PackVersion {
			c.add(RuleSchemaVersion, "want %d", schema.PackVersion)
		}
		c.required("pack_version", r.PackVersion)
		c.field = "pack_version"
		if r.PackVersion != "" && !schema.ValidVersion(r.PackVersion) {
			c.add(RuleInvalidValue, "must look like 1.2.3")
		}
		c.field = "content_hash"
		if !schema.ValidContentHash(r.ContentHash) {
			c.add(RuleInvalidValue, "must be sha256:<64 lowercase hex>")
		}
		c.time("installed_at", r.InstalledAt, true)
		c.oneOf("origin", r.Origin, schema.ReleaseOrigins)
		c.oneOf("trust", r.Trust, schema.TrustTiers)
		if r.Trust == "built-in" && r.Origin != "built-in" {
			c.field = "trust"
			c.add(RuleInvalidValue, "a non-built-in origin cannot claim built-in trust")
		}
		if r.Enabled == nil {
			c.field = "enabled"
			c.add(RuleMissingField, "is required and states the local enablement")
		}
		c.policy(&r.Policy)
	case *SourceEntity:
		c.extras(r.Extra)
		c.id("id", r.ID)
		c.id("source_release_id", r.SourceReleaseID)
		c.oneOf("entity_kind", r.EntityKind, schema.EntityKinds)
		if strings.TrimSpace(r.Name) == "" && strings.TrimSpace(r.NormalizedKey) == "" {
			c.field = "name"
			c.add(RuleMissingField, "name or normalized_key is required")
		}
		if r.CPE != "" {
			c.field = "cpe"
			if !schema.ValidCPE(r.CPE) {
				c.add(RuleInvalidValue, "must be a CPE 2.2 or 2.3 identifier")
			}
		}
		if r.PURL != "" {
			c.field = "purl"
			if !schema.ValidPURL(r.PURL) {
				c.add(RuleInvalidValue, "must be a package URL")
			}
		}
		c.url("url", r.URL, false)
	case *Subject:
		c.extras(r.Extra)
		c.id("id", r.ID)
		c.required("revision", r.Revision)
		i := r.Identity
		c.extras(i.Extra)
		if i.Manufacturer == "" && i.Model == "" && i.Product == "" && i.CPE == "" && i.PURL == "" && i.ProductID == "" {
			c.field = "identity"
			c.add(RuleMissingField, "manufacturer, model, product, cpe, purl or product_id is required")
		}
		if i.CPE != "" {
			c.field = "identity.cpe"
			if !schema.ValidCPE(i.CPE) {
				c.add(RuleInvalidValue, "must be a CPE 2.2 or 2.3 identifier")
			}
		}
		if i.PURL != "" {
			c.field = "identity.purl"
			if !schema.ValidPURL(i.PURL) {
				c.add(RuleInvalidValue, "must be a package URL")
			}
		}
		if len(i.Product) > 512 || len(i.Model) > 512 {
			c.field = "identity"
			c.add(RuleInvalidValue, "product and model are limited to 512 bytes")
		}
	case *SubjectAlias:
		c.extras(r.Extra)
		c.id("id", r.ID)
		c.id("subject_id", r.SubjectID)
		c.required("alias", r.Alias)
		c.oneOf("alias_kind", r.AliasKind, schema.AliasKinds)
		c.required("provenance", r.Provenance)
		c.oneOf("confidence", r.Confidence, schema.ConfidenceLevels)
		c.time("created_at", r.CreatedAt, true)
		c.required("actor", r.Actor)
		c.oneOf("status", r.Status, schema.AliasStatuses)
		c.time("withdrawn_at", r.WithdrawnAt, false)
		if r.Status == "withdrawn" && r.WithdrawnAt == "" {
			c.field = "withdrawn_at"
			c.add(RuleMissingField, "is required for a withdrawn alias")
		}
		if r.Status == "active" && r.WithdrawnAt != "" {
			c.field = "withdrawn_at"
			c.add(RuleInvalidValue, "must be empty while the alias is active")
		}
	case *RawObservation:
		c.extras(r.Extra)
		c.id("id", r.ID)
		c.id("source_release_id", r.SourceReleaseID)
		if r.SourceEntityID != "" {
			c.id("source_entity_id", r.SourceEntityID)
		}
		c.extras(r.Request.Extra)
		c.url("request.url", r.Request.URL, true)
		c.field = "request.method"
		if r.Request.Method != "GET" {
			c.add(RuleInvalidValue, "only GET is allowed in pack schema version 1")
		}
		c.field = "request.status"
		if r.Request.Status < 100 || r.Request.Status > 599 {
			c.add(RuleInvalidValue, "must be an HTTP status from 100 to 599")
		}
		for key, value := range r.Request.Params {
			c.field = "request.params"
			if schema.SecretText(key+"="+value) || strings.Contains(strings.ToLower(key), "token") ||
				strings.Contains(strings.ToLower(key), "secret") || strings.Contains(strings.ToLower(key), "key") {
				c.add(RuleSecret, "request parameters must not contain secrets")
				break
			}
		}
		c.time("fetched_at", r.FetchedAt, true)
		c.required("content_type", r.ContentType)
		c.field = "byte_count"
		if r.ByteCount == nil {
			c.add(RuleMissingField, "is required")
		} else if *r.ByteCount < 0 || *r.ByteCount > 1<<30 {
			c.add(RuleInvalidValue, "must be between 0 and 1 GiB")
		}
		c.sha256("payload_sha256", r.PayloadSHA256)
		if r.BlobRef != "" {
			c.field = "blob_ref"
			if len(r.BlobRef) > 512 || strings.ContainsAny(r.BlobRef, "\r\n\x00") {
				c.add(RuleInvalidValue, "must be a single path or reference up to 512 bytes")
			}
		}
	case *Observation:
		c.extras(r.Extra)
		c.id("id", r.ID)
		c.id("source_release_id", r.SourceReleaseID)
		if r.SnapshotID != "" {
			c.id("snapshot_id", r.SnapshotID)
		}
		c.id("source_entity_id", r.SourceEntityID)
		checkValue(c, r.Predicate, r.Value, r.Unit)
		c.dateOrTime("as_of", r.AsOf, true)
		c.dateOrTime("valid_from", r.ValidFrom, false)
		c.dateOrTime("valid_to", r.ValidTo, false)
		c.rangeOrder(r.ValidFrom, r.ValidTo)
		c.oneOf("confidence", r.Confidence, schema.ConfidenceLevels)
		c.provenance(r.Provenance, true)
		c.assertionBeforeFetch(r.AsOf, r.Provenance)
		c.checkSupersedesSelf(r.ID, r.Supersedes)
	case *Fact:
		c.extras(r.Extra)
		c.id("id", r.ID)
		c.id("subject_id", r.SubjectID)
		c.required("subject_revision", r.SubjectRevision)
		c.id("match_id", r.MatchID)
		checkValue(c, r.Predicate, r.Value, r.Unit)
		c.dateOrTime("as_of", r.AsOf, true)
		c.dateOrTime("valid_from", r.ValidFrom, false)
		c.dateOrTime("valid_to", r.ValidTo, false)
		c.rangeOrder(r.ValidFrom, r.ValidTo)
		c.oneOf("confidence", r.Confidence, schema.ConfidenceLevels)
		c.id("source_release_id", r.SourceReleaseID)
		if r.SnapshotID != "" {
			c.id("snapshot_id", r.SnapshotID)
		}
		c.provenance(r.Provenance, true)
		c.assertionBeforeFetch(r.AsOf, r.Provenance)
		c.oneOf("status", r.Status, schema.FactStatuses)
		c.checkSupersedesSelf(r.ID, r.Supersedes)
		if r.SupersededBy != "" {
			c.id("superseded_by", r.SupersededBy)
			if r.Status != "superseded" {
				c.field = "superseded_by"
				c.add(RuleInvalidValue, "is only allowed when status is superseded")
			}
		}
		if r.Status == "superseded" && r.SupersededBy == "" {
			c.field = "superseded_by"
			c.add(RuleMissingField, "is required when status is superseded")
		}
	case *IngestRun:
		c.extras(r.Extra)
		c.id("id", r.ID)
		c.id("source_release_id", r.SourceReleaseID)
		c.time("started_at", r.StartedAt, true)
		c.time("ended_at", r.EndedAt, true)
		if r.StartedAt != "" && r.EndedAt != "" {
			started, okS := schema.TimeValue(r.StartedAt)
			ended, okE := schema.TimeValue(r.EndedAt)
			if okS && okE && ended.Before(started) {
				c.field = "ended_at"
				c.add(RuleInvalidValue, "must not be before started_at")
			}
		}
		for _, count := range []struct {
			name  string
			value int64
		}{{"request_count", int64(r.RequestCount)}, {"bytes", r.Bytes}, {"parse_errors", int64(r.ParseErrors)}, {"observation_count", int64(r.ObservationCount)}} {
			if count.value < 0 {
				c.field = count.name
				c.add(RuleInvalidValue, "must not be negative")
			}
		}
		c.oneOf("status", r.Status, schema.IngestStatuses)
		if r.SnapshotID != "" {
			c.id("snapshot_id", r.SnapshotID)
		}
		if r.PreviousSnapshotID != "" {
			c.id("previous_snapshot_id", r.PreviousSnapshotID)
		}
		if r.Status == "failed" && r.SnapshotID != "" {
			c.field = "snapshot_id"
			c.add(RuleInvalidValue, "a failed run commits nothing and names no new snapshot")
		}
	case *Match:
		c.extras(r.Extra)
		c.id("id", r.ID)
		c.id("subject_id", r.SubjectID)
		c.required("subject_revision", r.SubjectRevision)
		c.id("source_entity_id", r.SourceEntityID)
		c.extras(r.Evidence.Extra)
		if r.Override != nil {
			c.extras(r.Override.Extra)
		}
		c.field = "tier"
		method, okTier := schema.MatchTiers[r.Tier]
		if !okTier {
			c.add(RuleInvalidValue, "must be 0 through 6")
		} else if r.Method != method {
			c.add(RuleInvalidValue, "tier %d is %q, not %q", r.Tier, method, r.Method)
		}
		c.oneOf("confidence", r.Confidence, schema.ConfidenceLevels)
		c.oneOf("status", r.Status, schema.MatchStatuses)
		c.oneOf("granularity", r.Granularity, schema.Granularities)
		if len(r.Reasons) == 0 {
			c.field = "reasons"
			c.add(RuleMissingField, "at least one reason is required")
		}
		seenReason := map[string]bool{}
		for i, reason := range r.Reasons {
			c.field = fmt.Sprintf("reasons[%d]", i)
			if !schema.Contains(schema.MatchReasons, reason) {
				c.add(RuleInvalidValue, "%q is not a match reason", reason)
			}
			if seenReason[reason] {
				c.add(RuleInvalidValue, "duplicate reason")
			}
			seenReason[reason] = true
		}
		if r.Tier == 0 {
			if r.Override == nil {
				c.field = "override"
				c.add(RuleMissingField, "a manual match needs an actor and time")
			} else {
				c.required("override.actor", r.Override.Actor)
				c.time("override.at", r.Override.At, true)
			}
		}
		if r.Override != nil && r.Tier != 0 {
			c.required("override.actor", r.Override.Actor)
			c.time("override.at", r.Override.At, true)
		}
		if r.Tier == 6 {
			if r.Status != "ambiguous" && r.Status != "rejected" {
				c.field = "status"
				c.add(RuleInvalidValue, "tier 6 is ambiguous or rejected, not %q", r.Status)
			}
			if r.Status == "ambiguous" && !hasReason(r.Reasons, "multiple_candidates") {
				c.field = "reasons"
				c.add(RuleMissingField, "an ambiguous match needs multiple_candidates")
			}
			if r.Status == "rejected" && !hasReason(r.Reasons, "no_candidate") && !hasReason(r.Reasons, "manual_rejected") {
				c.field = "reasons"
				c.add(RuleMissingField, "a rejected tier-6 match needs no_candidate or manual_rejected")
			}
			if r.Confidence != "none" {
				c.field = "confidence"
				c.add(RuleInvalidValue, "tier 6 confidence is none")
			}
		} else if r.Confidence == "none" {
			c.field = "confidence"
			c.add(RuleInvalidValue, "only tier 6 may have no confidence")
		}
		if r.Tier > 0 && r.Tier < 6 && r.Confidence == "none" {
			c.field = "confidence"
			c.add(RuleInvalidValue, "a mapped tier needs a confidence")
		}
		if r.Tier == 5 && r.Status == "confirmed" {
			c.field = "status"
			c.add(RuleInvalidValue, "fuzzy matches may not be confirmed automatically")
		}
		if r.Tier == 1 && !hasAny(r.Reasons, "cpe_exact", "purl_exact", "product_id_exact") {
			c.field = "reasons"
			c.add(RuleMissingField, "tier 1 needs an exact identifier reason")
		}
		if r.Tier == 2 && !hasAny(r.Reasons, "vendor_product_exact", "normalized_identity_exact") {
			c.field = "reasons"
			c.add(RuleMissingField, "tier 2 needs an exact normalized identity reason")
		}
		if r.Tier == 3 && !hasAny(r.Reasons, "alias_confirmed", "alias_local", "alias_community") {
			c.field = "reasons"
			c.add(RuleMissingField, "tier 3 needs an alias reason")
		}
		if r.Tier == 4 && !hasReason(r.Reasons, "family_containment") {
			c.field = "reasons"
			c.add(RuleMissingField, "tier 4 needs family_containment")
		}
		if r.Tier == 5 && !hasReason(r.Reasons, "fuzzy_tokens") {
			c.field = "reasons"
			c.add(RuleMissingField, "tier 5 needs fuzzy_tokens")
		}
		if r.Status == "confirmed" && r.Tier <= 4 && r.Evidence.Empty() {
			c.field = "evidence"
			c.warn(RuleMissingField, "a confirmed exact/alias/family match should name the evidence used")
		}
		c.checkSupersedesSelf(r.ID, r.Supersedes)
	case *Conflict:
		c.extras(r.Extra)
		c.id("id", r.ID)
		c.id("subject_id", r.SubjectID)
		checkPredicate(c, r.Predicate)
		if len(r.FactIDs) < 2 {
			c.field = "fact_ids"
			c.add(RuleMissingField, "at least two fact ids are required")
		}
		seenFact := map[string]bool{}
		for i, id := range r.FactIDs {
			c.field = fmt.Sprintf("fact_ids[%d]", i)
			if !schema.ValidID(id) {
				c.add(RuleInvalidValue, "%q is not a valid identifier", id)
			}
			if seenFact[id] {
				c.add(RuleInvalidValue, "duplicate fact id")
			}
			seenFact[id] = true
		}
		c.dateOrTime("as_of", r.AsOf, true)
		if r.Resolution != nil {
			c.extras(r.Resolution.Extra)
		}
		c.oneOf("severity", r.Severity, schema.ConflictSeverities)
		c.oneOf("status", r.Status, schema.ConflictStatuses)
		if r.Status == "resolved" {
			if r.Resolution == nil {
				c.field = "resolution"
				c.add(RuleMissingField, "is required when the conflict is resolved")
			} else {
				c.oneOf("resolution.kind", r.Resolution.Kind, schema.ResolutionKinds)
				c.required("resolution.actor", r.Resolution.Actor)
				c.time("resolution.at", r.Resolution.At, true)
				if r.Resolution.Kind != "suppress" {
					c.field = "resolution.chosen_fact_id"
					if !seenFact[r.Resolution.ChosenFactID] {
						c.add(RuleInvalidValue, "must name one of fact_ids")
					}
				}
			}
		} else if r.Resolution != nil {
			c.oneOf("resolution.kind", r.Resolution.Kind, schema.ResolutionKinds)
			c.required("resolution.actor", r.Resolution.Actor)
			c.time("resolution.at", r.Resolution.At, true)
		}
		c.checkSupersedesSelf(r.ID, r.Supersedes)
	case *CacheEntry:
		c.extras(r.Extra)
		if r.Key.Query == nil {
			c.field = "key.query"
			c.add(RuleMissingField, "is required; use {} for a dataset request")
		}
		c.id("key.source_id", r.Key.SourceID)
		c.id("key.source_release_id", r.Key.SourceReleaseID)
		for name, value := range r.Key.Query {
			c.field = "key.query." + name
			if !schema.ValidInputName(name) {
				c.add(RuleInvalidValue, "%q is not a declared input name", name)
			}
			if len(value) > 512 || strings.ContainsAny(value, "\r\n\x00") {
				c.add(RuleInvalidValue, "must be at most 512 bytes on one line")
			}
			if schema.SecretText(name + "=" + value) {
				c.add(RuleSecret, "cache keys must not contain secrets")
			}
		}
		c.sha256("key.request_sha256", r.Key.RequestSHA256)
		c.field = "key.policy_hash"
		if !schema.ValidContentHash(r.Key.PolicyHash) {
			c.add(RuleInvalidValue, "must be sha256:<64 lowercase hex>")
		}
		c.oneOf("status", r.Status, schema.CacheStatuses)
		if r.Status == "negative" && !r.Negative {
			c.field = "negative"
			c.add(RuleInvalidValue, "must be true when status is negative")
		}
		if r.Status != "negative" && r.Negative {
			c.field = "negative"
			c.add(RuleInvalidValue, "must be false unless status is negative")
		}
		if r.Negative {
			if r.ResponseSHA256 != "" || r.BlobRef != "" {
				c.field = "response_sha256"
				c.add(RuleInvalidValue, "a negative cache entry has no response body")
			}
		} else {
			c.sha256("response_sha256", r.ResponseSHA256)
		}
		if r.BlobRef != "" {
			c.field = "blob_ref"
			if len(r.BlobRef) > 512 || strings.ContainsAny(r.BlobRef, "\r\n\x00") {
				c.add(RuleInvalidValue, "must be one line up to 512 bytes")
			}
		}
		c.time("fetched_at", r.FetchedAt, true)
		c.time("expires_at", r.ExpiresAt, true)
		if r.FetchedAt != "" && r.ExpiresAt != "" {
			fetched, okF := schema.TimeValue(r.FetchedAt)
			expires, okE := schema.TimeValue(r.ExpiresAt)
			if okF && okE && expires.Before(fetched) {
				c.field = "expires_at"
				c.add(RuleInvalidValue, "must not be before fetched_at")
			}
		}
		for _, field := range []struct{ name, value string }{{"etag", r.ETag}, {"last_modified", r.LastModified}, {"retry_after", r.RetryAfter}} {
			if field.value != "" && (len(field.value) > 512 || strings.ContainsAny(field.value, "\r\n\x00")) {
				c.field = field.name
				c.add(RuleInvalidValue, "must be one line up to 512 bytes")
			}
		}
		if r.HitCount < 0 {
			c.field = "hit_count"
			c.add(RuleInvalidValue, "must not be negative")
		}
	case *Answer:
		c.extras(r.Extra)
		c.id("id", r.ID)
		c.oneOf("status", r.Status, schema.AnswerStatuses)
		if r.SubjectID != "" {
			c.field = "subject_id"
			if strings.ContainsAny(r.SubjectID, "\r\n\x00") || len(r.SubjectID) > 512 {
				c.add(RuleInvalidValue, "must be one line up to 512 bytes")
			}
		}
		if r.SubjectRevision != "" {
			c.field = "subject_revision"
			if strings.ContainsAny(r.SubjectRevision, "\r\n\x00") || len(r.SubjectRevision) > 512 {
				c.add(RuleInvalidValue, "must be one line up to 512 bytes")
			}
		}
		c.time("checked_at", r.CheckedAt, true)
		for i := range r.Facts {
			c.field = fmt.Sprintf("facts[%d].kind", i)
			if r.Facts[i].Kind != KindFact && r.Facts[i].Kind != "" {
				c.add(RuleInvalidValue, "must be %q", KindFact)
			}
			if r.Facts[i].ID == "" {
				c.add(RuleMissingField, "is required")
			}
		}
		for i := range r.Matches {
			c.field = fmt.Sprintf("matches[%d].kind", i)
			if r.Matches[i].Kind != KindMatch && r.Matches[i].Kind != "" {
				c.add(RuleInvalidValue, "must be %q", KindMatch)
			}
			if r.Matches[i].ID == "" {
				c.add(RuleMissingField, "is required")
			}
		}
		for i, candidate := range r.Candidates {
			c.extras(candidate.Extra)
			c.field = fmt.Sprintf("candidates[%d].entity_id", i)
			c.id("entity_id", candidate.EntityID)
			if candidate.Confidence != "" {
				c.oneOf(fmt.Sprintf("candidates[%d].confidence", i), candidate.Confidence, schema.ConfidenceLevels)
			}
			if candidate.Reasons != nil {
				for _, reason := range candidate.Reasons {
					if !schema.Contains(schema.MatchReasons, reason) {
						c.add(RuleInvalidValue, "%q is not a match reason", reason)
					}
				}
			}
		}
	case *Bundle:
		c.extras(r.Extra)
		c.field = "bundle_version"
		if r.BundleVersion != 1 {
			c.add(RuleSchemaVersion, "want 1")
		}
		c.field = "tool_version"
		c.required("tool_version", r.ToolVersion)
		c.time("exported_at", r.ExportedAt, true)
		if !r.Complete {
			c.field = "complete"
			c.add(RuleInvalidValue, "an exported bundle must be complete")
		}
		if r.Counts == nil {
			c.field = "counts"
			c.add(RuleMissingField, "is required")
		}
		for kind, count := range r.Counts {
			if _, ok := Kinds()[kind]; !ok || kind == KindBundle || kind == KindAnswer {
				c.field = "counts"
				c.add(RuleUnknownKind, "%q is not an exportable record kind", kind)
			}
			if count < 0 {
				c.field = "counts." + kind
				c.add(RuleInvalidValue, "must not be negative")
			}
		}
	case *Snapshot:
		c.extras(r.Extra)
		c.id("id", r.ID)
		c.id("source_release_id", r.SourceReleaseID)
		c.required("dataset_version", r.DatasetVersion)
		c.dateOrTime("as_of", r.AsOf, false)
		c.time("generated_at", r.GeneratedAt, true)
		c.time("fetched_at", r.FetchedAt, true)
		c.sha256("payload_sha256", r.PayloadSHA256)
		c.field = "row_count"
		if r.RowCount == nil {
			c.add(RuleMissingField, "is required")
		} else if *r.RowCount < 0 {
			c.add(RuleInvalidValue, "must not be negative")
		}
		c.required("coverage", r.Coverage)
		c.oneOf("status", r.Status, schema.SnapshotStatuses)
		c.time("retention_until", r.RetentionUntil, false)
		if r.GeneratedAt != "" && r.FetchedAt != "" {
			generated, okGen := schema.TimeValue(r.GeneratedAt)
			fetched, okFetched := schema.TimeValue(r.FetchedAt)
			if okGen && okFetched && generated.After(fetched) {
				c.field = "generated_at"
				c.add(RuleInvalidValue, "must not be after fetched_at")
			}
		}
		if r.AsOf != "" && r.FetchedAt != "" {
			asserted, okAsserted := schema.TimeValue(r.AsOf)
			fetched, okFetched := schema.TimeValue(r.FetchedAt)
			if okAsserted && okFetched && asserted.After(fetched) {
				c.field = "as_of"
				c.add(RuleInvalidValue, "must not be after fetched_at")
			}
		}
	default:
		c.add(RuleUnknownKind, "unknown record type %T", v)
	}
	return c.problems
}

func (c *checker) policy(p *SourcePolicy) {
	c.extras(p.Extra)
	c.field = "policy.ttl_seconds"
	if p.TTLSeconds <= 0 {
		c.add(RuleInvalidValue, "must be a positive number of seconds")
	}
	c.field = "policy.negative_ttl_seconds"
	if p.NegativeTTLSeconds < 0 {
		c.add(RuleInvalidValue, "must not be negative")
	}
	c.field = "policy.refresh_seconds"
	if p.RefreshSeconds <= 0 {
		c.add(RuleInvalidValue, "must be a positive number of seconds")
	}
	c.oneOf("policy.store", p.Store, schema.StorePolicies)
	c.field = "policy.retain_days"
	if p.RetainDays < 0 {
		c.add(RuleInvalidValue, "must not be negative")
	}
	c.field = "policy.offline"
	if p.Offline == nil {
		c.add(RuleMissingField, "is required")
	}
	c.oneOf("policy.on_miss", p.OnMiss, schema.OnMissPolicies)
	c.oneOf("policy.on_stale", p.OnStale, schema.OnStalePolicies)
	c.oneOf("policy.failure", p.Failure, schema.FailurePolicies)
	for name, override := range p.Predicates {
		if !schema.Contains(schema.PredicateNames(), name) {
			c.field = "policy.predicates." + name
			c.add(RuleUnknownPredicate, "%q is not in vocabulary version %d", name, schema.VocabularyVersion)
		}
		c.predicatePolicy("policy.predicates."+name, override)
	}
}

func (c *checker) predicatePolicy(prefix string, p PredicatePolicy) {
	c.extras(p.Extra)
	if p.TTLSeconds != nil {
		c.field = prefix + ".ttl_seconds"
		if *p.TTLSeconds <= 0 {
			c.add(RuleInvalidValue, "must be a positive number of seconds")
		}
	}
	if p.NegativeTTLSeconds != nil {
		c.field = prefix + ".negative_ttl_seconds"
		if *p.NegativeTTLSeconds < 0 {
			c.add(RuleInvalidValue, "must not be negative")
		}
	}
	if p.RefreshSeconds != nil {
		c.field = prefix + ".refresh_seconds"
		if *p.RefreshSeconds <= 0 {
			c.add(RuleInvalidValue, "must be a positive number of seconds")
		}
	}
	if p.RetainDays != nil {
		c.field = prefix + ".retain_days"
		if *p.RetainDays < 0 {
			c.add(RuleInvalidValue, "must not be negative")
		}
	}
	if p.Store != nil {
		c.oneOf(prefix+".store", *p.Store, schema.StorePolicies)
	}
	if p.OnMiss != nil {
		c.oneOf(prefix+".on_miss", *p.OnMiss, schema.OnMissPolicies)
	}
	if p.OnStale != nil {
		c.oneOf(prefix+".on_stale", *p.OnStale, schema.OnStalePolicies)
	}
	if p.Failure != nil {
		c.oneOf(prefix+".failure", *p.Failure, schema.FailurePolicies)
	}
}

func (c *checker) checkSupersedesSelf(id, supersedes string) {
	if supersedes == "" {
		return
	}
	if supersedes == id {
		c.field = "supersedes"
		c.add(RuleSupersedes, "a record cannot supersede itself")
	}
}

func hasReason(reasons []string, want string) bool { return schema.Contains(reasons, want) }

func hasAny(reasons []string, wants ...string) bool {
	for _, want := range wants {
		if schema.Contains(reasons, want) {
			return true
		}
	}
	return false
}

// FillFile returns the problems with File set, for the command's stderr form.
func FillFile(problems []Problem, file string) []Problem {
	for i := range problems {
		problems[i].File = file
	}
	return problems
}
