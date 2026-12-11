package pack

import (
	"fmt"
	"path"
	"regexp"
	"strings"

	"github.com/astr4liteEx/sources/internal/schema"
)

type checker struct {
	field    string
	problems []Problem
}

func (c *checker) add(rule, format string, args ...any) {
	c.problems = append(c.problems, Problem{
		Field: c.field, Rule: rule, Level: LevelError,
		Message: fmt.Sprintf(format, args...),
	})
}

func (c *checker) warn(rule, format string, args ...any) {
	c.problems = append(c.problems, Problem{
		Field: c.field, Rule: rule, Level: LevelWarning,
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

func (c *checker) oneOf(field, value string, allowed []string) {
	c.field = field
	if !schema.Contains(allowed, value) {
		c.add(RuleInvalidValue, "%q is not one of %s", value, strings.Join(allowed, ", "))
	}
}

func (c *checker) extras(extra map[string]any) {
	for key := range extra {
		c.field = key
		switch {
		case key == "trust" || key == "enabled":
			c.add(RuleTrust, "a pack cannot assign its own trust or enablement")
		case strings.HasPrefix(key, "x-"):
		default:
			c.add(RuleUnknownField, "unknown member; extension members use the x- prefix")
		}
	}
}

func (c *checker) safeURL(field, value string) {
	c.field = field
	if !schema.SafeURL(value) {
		c.add(RuleURL, "must be an HTTPS URL without userinfo or a private host")
	}
}

// Validate checks the parsed pack.
func (p *Pack) Validate() []Problem {
	c := &checker{}
	c.extras(p.Extra)
	c.field = "schema_version"
	if p.SchemaVersion == 0 {
		c.add(RuleMissingField, "is required")
	} else if p.SchemaVersion != schema.PackVersion {
		c.add(RuleSchemaVersion, "want %d, got %d", schema.PackVersion, p.SchemaVersion)
	}
	c.field = "id"
	if !schema.ValidID(p.ID) {
		c.add(RuleInvalidValue, "%q is not a valid pack id", p.ID)
	}
	c.required("version", p.Version)
	c.field = "version"
	if p.Version != "" && !schema.ValidVersion(p.Version) {
		c.add(RuleInvalidValue, "must look like 1.2.3")
	}
	c.required("name", p.Name)
	c.required("description", p.Description)
	c.required("maintainer", p.Maintainer)
	c.required("license", p.License)
	c.required("terms_url", p.TermsURL)
	if p.TermsURL != "" {
		c.safeURL("terms_url", p.TermsURL)
	}
	if p.Homepage != "" {
		c.safeURL("homepage", p.Homepage)
	}
	seenTag := map[string]bool{}
	for i, tag := range p.Tags {
		c.field = fmt.Sprintf("tags[%d]", i)
		if !schema.ValidTag(tag) {
			c.add(RuleInvalidValue, "%q is not a namespaced tag", tag)
		}
		if seenTag[tag] {
			c.add(RuleDuplicate, "duplicate tag")
		}
		seenTag[tag] = true
	}
	c.inputs(p.Inputs)
	outputs := c.outputs(p.Outputs)
	c.request(&p.Request)
	c.inputsAndPlaceholders(p.Inputs, &p.Request)
	c.extract(&p.Extract, outputs)
	c.normalization(&p.Normalization)
	c.policy(&p.Policy, outputs)
	c.fixtures(p.Fixtures)
	return c.problems
}

func (c *checker) inputs(inputs []Input) {
	seen := map[string]bool{}
	for i, in := range inputs {
		prefix := fmt.Sprintf("inputs[%d]", i)
		c.extras(in.Extra)
		c.field = prefix + ".name"
		if !schema.ValidInputName(in.Name) {
			c.add(RuleInvalidValue, "%q is not a valid input name", in.Name)
		}
		if seen[in.Name] {
			c.add(RuleDuplicate, "duplicate input name")
		}
		seen[in.Name] = true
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
}

func (c *checker) outputs(outputs []Output) map[string]Output {
	if len(outputs) == 0 {
		c.field = "outputs"
		c.add(RuleMissingField, "at least one output is required")
	}
	byPredicate := map[string]Output{}
	for i, out := range outputs {
		prefix := fmt.Sprintf("outputs[%d]", i)
		c.extras(out.Extra)
		c.field = prefix + ".predicate"
		p, ok := schema.PredicateByName(out.Predicate)
		if !ok {
			c.add(RuleUnknownPredicate, "%q is not in vocabulary version %d", out.Predicate, schema.VocabularyVersion)
		}
		if _, exists := byPredicate[out.Predicate]; exists {
			c.add(RuleDuplicate, "a pack declares each predicate once")
		}
		byPredicate[out.Predicate] = out
		c.oneOf(prefix+".entity_kind", out.EntityKind, schema.EntityKinds)
		c.oneOf(prefix+".granularity", out.Granularity, schema.Granularities)
		if ok && !schema.Contains(p.Granularity, out.Granularity) {
			c.add(RuleInvalidValue, "%s does not support %s granularity", out.Predicate, out.Granularity)
		}
		if out.Unit != "" {
			c.field = prefix + ".unit"
			if !ok || p.Unit == "" {
				c.add(RuleInvalidValue, "%s does not take a unit", out.Predicate)
			} else if out.Unit != p.Unit {
				c.add(RuleInvalidValue, "must be %q", p.Unit)
			}
		}
	}
	return byPredicate
}

func (c *checker) request(r *Request) {
	c.extras(r.Extra)
	c.oneOf("request.mode", r.Mode, schema.DefinitionModes)
	c.field = "request.method"
	if r.Method != "GET" {
		c.add(RuleInvalidValue, "only GET is allowed in pack schema version 1")
	}
	c.safeURL("request.url", r.URL)
	if schema.SecretText(r.URL) {
		c.field = "request.url"
		c.add(RuleSecret, "must not contain a secret")
	}
	c.field = "request.timeout_ms"
	if r.TimeoutMS < 100 || r.TimeoutMS > 600000 {
		c.add(RuleInvalidValue, "must be between 100 and 600000 milliseconds")
	}
	c.field = "request.max_bytes"
	if r.MaxBytes < 1024 || r.MaxBytes > 64<<20 {
		c.add(RuleInvalidValue, "must be between 1 KiB and 64 MiB")
	}
	c.headers(r)
	if r.Auth != nil {
		c.auth(r.Auth)
	}
	if r.RateLimit != nil {
		c.rateLimit(r.RateLimit)
	}
}

func (c *checker) inputsAndPlaceholders(inputs []Input, r *Request) {
	declared := map[string]Input{}
	for _, in := range inputs {
		declared[in.Name] = in
	}
	used := map[string]bool{}
	for _, name := range schema.Placeholders(r.URL) {
		used[name] = true
		c.field = "request.url"
		if _, ok := declared[name]; !ok {
			c.add(RuleInvalidValue, "placeholder {%s} is not a declared input", name)
		}
	}
	rest := r.URL
	for _, name := range schema.Placeholders(r.URL) {
		rest = strings.ReplaceAll(rest, "{"+name+"}", "")
	}
	if strings.ContainsAny(rest, "{}") {
		c.field = "request.url"
		c.add(RuleInvalidValue, "contains an unmatched brace; placeholders are {input_name}")
	}
	switch r.Mode {
	case "query":
		if len(inputs) == 0 {
			c.field = "inputs"
			c.add(RuleMissingField, "query mode needs at least one input")
		}
		for _, in := range inputs {
			if !used[in.Name] {
				c.field = "request.url"
				c.add(RuleInvalidValue, "declared input %q is not used in the URL template", in.Name)
			}
		}
	case "dataset":
		if len(inputs) != 0 {
			c.field = "inputs"
			c.add(RuleInvalidValue, "dataset mode does not take query inputs")
		}
		if len(schema.Placeholders(r.URL)) != 0 {
			c.field = "request.url"
			c.add(RuleInvalidValue, "dataset mode does not take URL placeholders")
		}
	}
}

func (c *checker) headers(r *Request) {
	for name, value := range r.Headers {
		c.field = "request.headers." + name
		if !schema.ValidHeaderName(name) {
			c.add(RuleInvalidValue, "is not a valid HTTP header name")
		}
		switch strings.ToLower(name) {
		case "authorization", "proxy-authorization", "cookie", "set-cookie", "x-api-key":
			c.add(RuleSecret, "use the auth reference, not a secret header")
		}
		if strings.ContainsAny(value, "\r\n\x00") {
			c.add(RuleInvalidValue, "must be one line")
		}
		if schema.SecretText(name + ": " + value) {
			c.add(RuleSecret, "header value looks like a secret")
		}
	}
}

func (c *checker) auth(a *Auth) {
	c.extras(a.Extra)
	c.oneOf("request.auth.type", a.Type, []string{"env", "file"})
	c.required("request.auth.name", a.Name)
	switch a.Type {
	case "env":
		c.field = "request.auth.name"
		if !schema.ValidEnvName(a.Name) {
			c.add(RuleInvalidValue, "must be an environment variable name")
		}
	case "file":
		c.field = "request.auth.name"
		if !schema.RelativePath(a.Name) && !path.IsAbs(a.Name) {
			c.add(RuleInvalidValue, "must be a clean file path")
		}
		if strings.ContainsAny(a.Name, "\r\n\x00") || strings.Contains(a.Name, "..") {
			c.add(RuleInvalidValue, "must be a clean file path")
		}
	}
	if a.Header != "" {
		c.field = "request.auth.header"
		if !schema.ValidHeaderName(a.Header) {
			c.add(RuleInvalidValue, "is not a valid HTTP header name")
		}
	}
	if a.Scheme != "" {
		c.field = "request.auth.scheme"
		if len(a.Scheme) > 32 || strings.ContainsAny(a.Scheme, "\r\n\x00 ") {
			c.add(RuleInvalidValue, "must be one short word")
		}
	}
	if schema.SecretText(a.Name) {
		c.field = "request.auth.name"
		c.add(RuleSecret, "must name a secret source, not hold a value")
	}
}

func (c *checker) rateLimit(r *RateLimit) {
	c.extras(r.Extra)
	c.field = "request.rate_limit.requests"
	if r.Requests < 1 || r.Requests > 10000 {
		c.add(RuleInvalidValue, "must be between 1 and 10000")
	}
	c.field = "request.rate_limit.window_seconds"
	if r.WindowSeconds < 1 || r.WindowSeconds > 86400 {
		c.add(RuleInvalidValue, "must be between 1 and 86400 seconds")
	}
	c.field = "request.rate_limit.keyed_requests"
	if r.KeyedRequests < 0 || r.KeyedRequests > 10000 {
		c.add(RuleInvalidValue, "must be between 1 and 10000 when set")
	}
}

func (c *checker) extract(e *Extract, outputs map[string]Output) {
	c.extras(e.Extra)
	c.field = "extract.record_path"
	if !schema.JSONPointer(e.RecordPath, true) {
		c.add(RuleInvalidValue, "must be empty or a JSON Pointer beginning with /")
	}
	c.field = "extract.entity_key"
	if !schema.JSONPointer(e.EntityKey, false) {
		c.add(RuleInvalidValue, "must be a JSON Pointer beginning with /")
	}
	c.field = "extract.name"
	if !schema.JSONPointer(e.Name, false) {
		c.add(RuleInvalidValue, "must be a JSON Pointer beginning with /")
	}
	if e.Nested != nil {
		c.nested(e.Nested)
	}
	if e.AsOf != nil {
		c.asOf(e.AsOf)
	}
	if e.UpstreamVersion != nil {
		c.versionPath(e.UpstreamVersion)
	}
	for key, list := range e.IdentifierLists {
		c.identifierList(key, list)
	}
	if len(e.Fields) == 0 {
		c.field = "extract.fields"
		c.add(RuleMissingField, "at least one field mapping is required")
	}
	seen := map[string]bool{}
	nestedFields := 0
	for i, f := range e.Fields {
		prefix := fmt.Sprintf("extract.fields[%d]", i)
		c.extras(f.Extra)
		c.field = prefix + ".predicate"
		out, ok := outputs[f.Predicate]
		if !ok {
			c.add(RuleUnknownPredicate, "%q is not a declared output", f.Predicate)
		}
		if seen[f.Predicate] {
			c.add(RuleDuplicate, "duplicate predicate mapping")
		}
		seen[f.Predicate] = true
		at := f.At
		if at == "" {
			at = "record"
		}
		c.field = prefix + ".at"
		if !schema.Contains([]string{"record", "nested"}, at) {
			c.add(RuleInvalidValue, "must be record or nested")
		}
		if at == "nested" {
			nestedFields++
			if e.Nested == nil {
				c.add(RuleInvalidValue, "needs extract.nested to name the child array")
			}
		}
		if len(f.Cases) > 0 {
			if f.Optional {
				c.field = prefix + ".optional"
				c.add(RuleInvalidValue, "cases always produce a value; optional does not apply")
			}
			if f.Path != "" {
				c.field = prefix + ".path"
				c.add(RuleInvalidValue, "cases and path are alternatives")
			}
			if len(f.Values) > 0 || f.Default != "" {
				c.field = prefix + ".values"
				c.add(RuleInvalidValue, "cases and values/default are alternatives")
			}
			c.cases(prefix+".cases", f.Cases, f.Predicate, out, ok)
		} else {
			c.field = prefix + ".path"
			if !schema.JSONPointer(f.Path, false) {
				c.add(RuleInvalidValue, "must be a JSON Pointer beginning with /")
			}
			c.oneOf(prefix+".format", f.Format, []string{"string", "date", "number", "bool", "version"})
			if ok {
				c.checkFormat(prefix+".format", f.Format, f.Predicate)
			}
			if len(f.Values) > 0 || f.Default != "" {
				c.valueMap(prefix, f, out, ok)
			}
		}
		if f.ValidFrom != "" {
			c.field = prefix + ".valid_from"
			if !schema.JSONPointer(f.ValidFrom, false) {
				c.add(RuleInvalidValue, "must be a JSON Pointer beginning with /")
			}
		}
		if f.ValidTo != "" {
			c.field = prefix + ".valid_to"
			if !schema.JSONPointer(f.ValidTo, false) {
				c.add(RuleInvalidValue, "must be a JSON Pointer beginning with /")
			}
		}
	}
	if e.Nested != nil && nestedFields == 0 {
		c.field = "extract.nested"
		c.warn(RuleInvalidValue, "no field uses at: nested")
	}
	for predicate := range outputs {
		if !seen[predicate] {
			c.field = "extract.fields"
			c.add(RuleMissingField, "output %q has no field mapping", predicate)
		}
	}
	for key, pointer := range e.Identifiers {
		c.field = "extract.identifiers." + key
		if !schema.Contains([]string{"cpe", "purl", "product_id", "version", "release"}, key) {
			c.add(RuleInvalidValue, "unknown identifier class")
		}
		if !schema.JSONPointer(pointer, false) {
			c.add(RuleInvalidValue, "must be a JSON Pointer beginning with /")
		}
	}
}

func (c *checker) nested(n *Nested) {
	c.extras(n.Extra)
	c.field = "extract.nested.path"
	if !schema.JSONPointer(n.Path, false) {
		c.add(RuleInvalidValue, "must be a JSON Pointer beginning with /")
	}
	c.field = "extract.nested.entity_key"
	if !schema.JSONPointer(n.EntityKey, false) {
		c.add(RuleInvalidValue, "must be a JSON Pointer beginning with /")
	}
	c.field = "extract.nested.name"
	if !schema.JSONPointer(n.Name, false) {
		c.add(RuleInvalidValue, "must be a JSON Pointer beginning with /")
	}
	for key, pointer := range n.Identifiers {
		c.field = "extract.nested.identifiers." + key
		if !schema.Contains([]string{"cpe", "purl", "product_id", "version", "release"}, key) {
			c.add(RuleInvalidValue, "unknown identifier class")
		}
		if !schema.JSONPointer(pointer, false) {
			c.add(RuleInvalidValue, "must be a JSON Pointer beginning with /")
		}
	}
}

func (c *checker) asOf(a *AsOf) {
	c.extras(a.Extra)
	c.field = "extract.as_of.path"
	if !schema.JSONPointer(a.Path, false) {
		c.add(RuleInvalidValue, "must be a JSON Pointer beginning with /")
	}
	c.oneOf("extract.as_of.format", a.Format, []string{"date", "datetime"})
	scope := a.Scope
	if scope == "" {
		scope = "record"
	}
	c.field = "extract.as_of.scope"
	if !schema.Contains([]string{"record", "root"}, scope) {
		c.add(RuleInvalidValue, "must be record or root")
	}
	c.field = "extract.as_of.fallback"
	if a.Fallback != "" && a.Fallback != "fetched_at" {
		c.add(RuleInvalidValue, "only fetched_at is supported")
	}
}

func (c *checker) versionPath(v *VersionPath) {
	c.extras(v.Extra)
	c.field = "extract.upstream_version.path"
	if !schema.JSONPointer(v.Path, false) {
		c.add(RuleInvalidValue, "must be a JSON Pointer beginning with /")
	}
	scope := v.Scope
	if scope == "" {
		scope = "root"
	}
	c.field = "extract.upstream_version.scope"
	if !schema.Contains([]string{"record", "root"}, scope) {
		c.add(RuleInvalidValue, "must be record or root")
	}
}

func (c *checker) identifierList(key string, list IdentifierList) {
	c.extras(list.Extra)
	c.field = "extract.identifier_lists." + key
	if !schema.Contains([]string{"cpe", "purl", "product_id", "version", "release"}, key) {
		c.add(RuleInvalidValue, "unknown identifier class")
	}
	c.field = "extract.identifier_lists." + key + ".path"
	if !schema.JSONPointer(list.Path, false) {
		c.add(RuleInvalidValue, "must be a JSON Pointer beginning with /")
	}
	c.field = "extract.identifier_lists." + key + ".type_path"
	if !schema.JSONPointer(list.TypePath, false) {
		c.add(RuleInvalidValue, "must be a JSON Pointer beginning with /")
	}
	c.field = "extract.identifier_lists." + key + ".type"
	if strings.TrimSpace(list.Type) == "" {
		c.add(RuleMissingField, "is required")
	}
	c.field = "extract.identifier_lists." + key + ".value_path"
	if !schema.JSONPointer(list.ValuePath, false) {
		c.add(RuleInvalidValue, "must be a JSON Pointer beginning with /")
	}
}

func (c *checker) valueMap(prefix string, f Field, out Output, known bool) {
	if !known {
		return
	}
	p, ok := schema.PredicateByName(f.Predicate)
	if !ok {
		return
	}
	switch p.ValueType {
	case schema.ValueEnum:
		for source, target := range f.Values {
			c.field = prefix + ".values." + source
			if !schema.Contains(p.Values, target) {
				c.add(RuleInvalidValue, "%q is not one of %s", target, strings.Join(p.Values, ", "))
			}
		}
		if f.Default != "" {
			c.field = prefix + ".default"
			if !schema.Contains(p.Values, f.Default) {
				c.add(RuleInvalidValue, "%q is not one of %s", f.Default, strings.Join(p.Values, ", "))
			}
		}
	case schema.ValueString:
		for source, target := range f.Values {
			c.field = prefix + ".values." + source
			if strings.TrimSpace(target) == "" {
				c.add(RuleInvalidValue, "must be a non-empty string")
			}
		}
		if f.Default != "" && strings.TrimSpace(f.Default) == "" {
			c.field = prefix + ".default"
			c.add(RuleInvalidValue, "must be a non-empty string")
		}
	default:
		c.field = prefix + ".values"
		c.add(RuleInvalidValue, "values/default are only for string or enum predicates")
	}
	_ = out
}

func (c *checker) cases(prefix string, cases []Case, predicate string, out Output, known bool) {
	p, ok := schema.PredicateByName(predicate)
	if known && ok && p.ValueType != schema.ValueEnum && p.ValueType != schema.ValueString {
		c.field = prefix
		c.add(RuleInvalidValue, "cases are only for string or enum predicates")
	}
	if len(cases) == 0 {
		c.field = prefix
		c.add(RuleMissingField, "at least one case is required")
		return
	}
	for i, item := range cases {
		field := fmt.Sprintf("%s[%d]", prefix, i)
		c.extras(item.Extra)
		if item.Path != "" {
			c.field = field + ".path"
			if !schema.JSONPointer(item.Path, false) {
				c.add(RuleInvalidValue, "must be a JSON Pointer beginning with /")
			}
			if i == len(cases)-1 {
				c.field = field + ".path"
				c.add(RuleInvalidValue, "the last case must be unconditional")
			}
		} else if i != len(cases)-1 {
			c.field = field + ".path"
			c.add(RuleInvalidValue, "only the last case may be unconditional")
		}
		c.field = field + ".value"
		if strings.TrimSpace(item.Value) == "" {
			c.add(RuleMissingField, "is required")
		} else if known && ok {
			switch p.ValueType {
			case schema.ValueEnum:
				if !schema.Contains(p.Values, item.Value) {
					c.add(RuleInvalidValue, "%q is not one of %s", item.Value, strings.Join(p.Values, ", "))
				}
			case schema.ValueString:
				if strings.TrimSpace(item.Value) == "" {
					c.add(RuleInvalidValue, "must be a non-empty string")
				}
			}
		}
	}
	_ = out
}

func (c *checker) checkFormat(field, format, predicate string) {
	c.field = field
	p, ok := schema.PredicateByName(predicate)
	if !ok {
		return
	}
	switch p.ValueType {
	case schema.ValueDate:
		if format != "date" {
			c.add(RuleInvalidValue, "%s takes date, not %s", predicate, format)
		}
	case schema.ValueBool:
		if format != "bool" {
			c.add(RuleInvalidValue, "%s takes bool, not %s", predicate, format)
		}
	case schema.ValueNumber:
		if format != "number" {
			c.add(RuleInvalidValue, "%s takes number, not %s", predicate, format)
		}
	case schema.ValueString, schema.ValueEnum:
		if format != "string" && format != "version" {
			c.add(RuleInvalidValue, "%s takes string or version, not %s", predicate, format)
		}
	}
}

func (c *checker) normalization(n *Normalization) {
	c.extras(n.Extra)
	c.field = "normalization.date_format"
	if n.DateFormat != "" && n.DateFormat != "YYYY-MM-DD" {
		c.add(RuleInvalidValue, "only YYYY-MM-DD is supported in pack schema version 1")
	}
	c.field = "normalization.version_values"
	if n.VersionValues != "" && n.VersionValues != "raw" {
		c.add(RuleInvalidValue, "only raw is supported in pack schema version 1")
	}
}

func (c *checker) policy(p *Policy, outputs map[string]Output) {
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
		if _, ok := outputs[name]; !ok {
			c.field = "policy.predicates." + name
			c.add(RuleUnknownPredicate, "%q is not a declared output predicate", name)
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

func (c *checker) fixtures(fixtures []Fixture) {
	if len(fixtures) == 0 {
		c.field = "fixtures"
		c.add(RuleMissingField, "at least one fixture is required")
	}
	seen := map[string]bool{}
	for i, f := range fixtures {
		prefix := fmt.Sprintf("fixtures[%d]", i)
		c.extras(f.Extra)
		c.field = prefix + ".name"
		if !schema.ValidID(f.Name) {
			c.add(RuleInvalidValue, "%q is not a valid fixture name", f.Name)
		}
		if seen[f.Name] {
			c.add(RuleDuplicate, "duplicate fixture name")
		}
		seen[f.Name] = true
		for _, item := range []struct{ name, value string }{{"request", f.Request}, {"response", f.Response}, {"observations", f.Observations}} {
			c.field = prefix + "." + item.name
			if !schema.RelativePath(item.value) {
				c.add(RuleFixture, "must be a clean relative path inside the pack")
			}
		}
	}
}
