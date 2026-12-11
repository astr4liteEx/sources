package pack

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/astr4liteEx/sources/internal/jsonx"
	"github.com/astr4liteEx/sources/internal/schema"
)

// DefaultFixtureFetchedAt is the fixed fetch time used by fixture replay. A
// fixture can override it, but a replay never reads the wall clock, so the
// same pack and fixture always produce the same observations.
const DefaultFixtureFetchedAt = "2026-12-11T00:00:00Z"

// FixtureRequest is the request fixture format. It carries only the declared
// inputs and the expected rendered request, never a header or credential.
// FetchedAt, Status and ContentType make offline replay deterministic.
type FixtureRequest struct {
	Inputs      map[string]string `json:"inputs"`
	Method      string            `json:"method"`
	URL         string            `json:"url"`
	FetchedAt   string            `json:"fetched_at,omitempty"`
	Status      int               `json:"status,omitempty"`
	ContentType string            `json:"content_type,omitempty"`
}

// Claim is one normalized observation produced by extraction. It is fixture
// data, not a wire kind; the fetch step builds the observation record.
type Claim struct {
	EntityKey       string            `json:"entity_key"`
	Name            string            `json:"name,omitempty"`
	Predicate       string            `json:"predicate"`
	Value           any               `json:"value"`
	Unit            string            `json:"unit,omitempty"`
	Identifiers     map[string]string `json:"identifiers,omitempty"`
	AsOf            string            `json:"as_of,omitempty"`
	ValidFrom       string            `json:"valid_from,omitempty"`
	ValidTo         string            `json:"valid_to,omitempty"`
	EntityKind      string            `json:"-"`
	UpstreamVersion string            `json:"-"`
}

// Replay runs each declared fixture using local files under dir. It never
// resolves a URL or opens a network connection.
func Replay(p *Pack, dir string) []Problem {
	if p == nil {
		return nil
	}
	var problems []Problem
	for i, fixture := range p.Fixtures {
		prefix := fmt.Sprintf("fixtures[%d]", i)
		read := func(name string) ([]byte, error) { return os.ReadFile(filepath.Join(dir, name)) }
		caseProblems := replayOne(p, prefix, fixture, read)
		problems = append(problems, caseProblems...)
	}
	return problems
}

// ReplayFS replays fixtures from a filesystem root, used by built-in packs
// embedded in the binary. The paths inside a pack stay relative to the pack
// file.
func ReplayFS(p *Pack, fsys fs.FS, dir string) []Problem {
	if p == nil {
		return nil
	}
	read := func(name string) ([]byte, error) { return fs.ReadFile(fsys, path.Join(dir, name)) }
	var problems []Problem
	for i, fixture := range p.Fixtures {
		prefix := fmt.Sprintf("fixtures[%d]", i)
		caseProblems := replayOne(p, prefix, fixture, read)
		problems = append(problems, caseProblems...)
	}
	return problems
}

type readFunc func(string) ([]byte, error)

func replayOne(p *Pack, prefix string, fixture Fixture, readFile readFunc) []Problem {
	var problems []Problem
	add := func(rule, field, format string, args ...any) {
		problems = append(problems, Problem{Field: field, Rule: rule, Level: LevelError, Message: fmt.Sprintf(format, args...)})
	}
	read := func(field, name string) ([]byte, bool) {
		if !schema.RelativePath(name) {
			add(RuleFixture, field, "must be a clean relative path inside the pack")
			return nil, false
		}
		data, err := readFile(filepath.FromSlash(name))
		if err != nil {
			add(RuleFixture, field, "cannot read fixture: %v", err)
			return nil, false
		}
		if len(data) > schema.MaxPackBytes {
			add(RuleFixture, field, "fixture is larger than %d bytes", schema.MaxPackBytes)
			return nil, false
		}
		if schema.SecretText(string(data)) {
			add(RuleSecret, field, "fixture contains what looks like a secret value")
			return nil, false
		}
		return data, true
	}

	requestData, ok := read(prefix+".request", fixture.Request)
	if !ok {
		return problems
	}
	var request FixtureRequest
	if err := json.Unmarshal(requestData, &request); err != nil {
		add(RuleFixture, prefix+".request", "is not a JSON object: %v", err)
		return problems
	}
	if errs := CheckInputs(p, request.Inputs); len(errs) > 0 {
		for _, err := range errs {
			add(RuleFixture, prefix+".request", "%v", err)
		}
		return problems
	}
	if request.Method != "GET" {
		add(RuleFixture, prefix+".request", "method must be GET")
	}
	rendered := RenderURL(p.Request.URL, request.Inputs)
	if request.URL != rendered {
		add(RuleFixture, prefix+".request", "url is %q; the request declaration renders %q", request.URL, rendered)
	}
	fetchedAt := request.FetchedAt
	if fetchedAt == "" {
		fetchedAt = DefaultFixtureFetchedAt
	}
	if !schema.ValidTime(fetchedAt) {
		add(RuleFixture, prefix+".request", "fetched_at must be an RFC 3339 UTC timestamp ending in Z")
		return problems
	}

	responseData, ok := read(prefix+".response", fixture.Response)
	if !ok {
		return problems
	}
	var response any
	if err := json.Unmarshal(responseData, &response); err != nil {
		add(RuleFixture, prefix+".response", "is not JSON: %v", err)
		return problems
	}

	claims, err := ExtractClaims(p, response, fetchedAt)
	if err != nil {
		add(RuleFixture, prefix+".response", "%v", err)
		return problems
	}

	expectedData, ok := read(prefix+".observations", fixture.Observations)
	if !ok {
		return problems
	}
	expected, err := decodeExpected(expectedData)
	if err != nil {
		add(RuleFixture, prefix+".observations", "%v", err)
		return problems
	}
	if err := compareClaims(expected, claims); err != nil {
		add(RuleFixture, prefix+".observations", "%v", err)
	}
	return problems
}

// CheckInputs validates declared query inputs against one pack.
func CheckInputs(p *Pack, inputs map[string]string) []error {
	declared := map[string]Input{}
	for _, in := range p.Inputs {
		declared[in.Name] = in
	}
	var errs []error
	for name, value := range inputs {
		in, ok := declared[name]
		if !ok {
			errs = append(errs, fmt.Errorf("input %q is not declared", name))
			continue
		}
		if in.MaxLength > 0 && len(value) > in.MaxLength {
			errs = append(errs, fmt.Errorf("input %q is longer than %d bytes", name, in.MaxLength))
		}
		if in.Pattern != "" {
			re, err := regexp.Compile(in.Pattern)
			if err != nil || !re.MatchString(value) {
				errs = append(errs, fmt.Errorf("input %q does not match its pattern", name))
			}
		}
	}
	for _, in := range p.Inputs {
		if in.Required {
			if _, ok := inputs[in.Name]; !ok {
				errs = append(errs, fmt.Errorf("required input %q is missing", in.Name))
			}
		}
	}
	return errs
}

// RenderURL fills declared placeholders with query-escaped input values.
func RenderURL(template string, inputs map[string]string) string {
	out := template
	for name, value := range inputs {
		out = strings.ReplaceAll(out, "{"+name+"}", url.QueryEscape(value))
	}
	return out
}

// pointer walks the supported JSON Pointer subset: object members and array
// indexes, with ~0 and ~1 escapes.
func pointer(value any, path string) (any, bool) {
	if path == "" {
		return value, true
	}
	if !strings.HasPrefix(path, "/") {
		return nil, false
	}
	current := value
	for _, raw := range strings.Split(path[1:], "/") {
		token := strings.ReplaceAll(strings.ReplaceAll(raw, "~1", "/"), "~0", "~")
		switch node := current.(type) {
		case map[string]any:
			next, ok := node[token]
			if !ok {
				return nil, false
			}
			current = next
		case []any:
			var index int
			if _, err := fmt.Sscanf(token, "%d", &index); err != nil || index < 0 || index >= len(node) {
				return nil, false
			}
			current = node[index]
		default:
			return nil, false
		}
	}
	return current, true
}

// ExtractClaims applies one pack's bounded extraction to a decoded JSON
// payload. fetchedAt is the fallback assertion time and the upper bound for a
// source-stated as_of.
func ExtractClaims(p *Pack, response any, fetchedAt string) ([]Claim, error) {
	if p == nil {
		return nil, fmt.Errorf("nil pack")
	}
	target, ok := pointer(response, p.Extract.RecordPath)
	if !ok {
		return nil, fmt.Errorf("record_path %q is not present", p.Extract.RecordPath)
	}
	var records []any
	switch value := target.(type) {
	case []any:
		records = value
	case map[string]any:
		records = []any{value}
	default:
		return nil, fmt.Errorf("record_path %q is not an object or array", p.Extract.RecordPath)
	}
	fields := map[string]Field{}
	for _, field := range p.Extract.Fields {
		fields[field.Predicate] = field
	}
	var claims []Claim
	for i, record := range records {
		object, ok := record.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("record %d is not an object", i)
		}
		rootKey, err := requiredString(object, p.Extract.EntityKey, "entity_key")
		if err != nil {
			return nil, fmt.Errorf("record %d: %w", i, err)
		}
		rootKey = normalizeText(p.Normalization, rootKey)
		rootName, _ := stringPointer(object, p.Extract.Name)
		rootName = normalizeText(p.Normalization, rootName)
		rootIDs := directIdentifiers(object, p.Extract.Identifiers, p.Normalization)
		for key, list := range p.Extract.IdentifierLists {
			if value := listIdentifier(object, list); value != "" {
				if rootIDs == nil {
					rootIDs = map[string]string{}
				}
				rootIDs[key] = normalizeText(p.Normalization, value)
			}
		}
		asOf, err := asOfValue(p, response, object, fetchedAt)
		if err != nil {
			return nil, fmt.Errorf("record %d: %w", i, err)
		}
		upstream := upstreamValue(p, response, object)
		type targetRecord struct {
			object map[string]any
			key    string
			name   string
			ids    map[string]string
			nested bool
		}
		targets := []targetRecord{{object: object, key: rootKey, name: rootName, ids: rootIDs}}
		if p.Extract.Nested != nil {
			value, ok := pointer(object, p.Extract.Nested.Path)
			if ok && value != nil {
				children, ok := value.([]any)
				if !ok {
					return nil, fmt.Errorf("record %d: nested path %q is not an array", i, p.Extract.Nested.Path)
				}
				for j, child := range children {
					childObject, ok := child.(map[string]any)
					if !ok {
						return nil, fmt.Errorf("record %d: nested record %d is not an object", i, j)
					}
					childKey, err := requiredString(childObject, p.Extract.Nested.EntityKey, "nested.entity_key")
					if err != nil {
						return nil, fmt.Errorf("record %d: nested record %d: %w", i, j, err)
					}
					childName, _ := stringPointer(childObject, p.Extract.Nested.Name)
					childIDs := directIdentifiers(childObject, p.Extract.Nested.Identifiers, p.Normalization)
					targets = append(targets, targetRecord{
						object: childObject,
						key:    rootKey + "/" + normalizeText(p.Normalization, childKey),
						name:   normalizeText(p.Normalization, childName),
						ids:    mergeIdentifiers(rootIDs, childIDs),
						nested: true,
					})
				}
			}
		}
		for _, output := range p.Outputs {
			field, ok := fields[output.Predicate]
			if !ok {
				continue
			}
			at := field.At
			if at == "" {
				at = "record"
			}
			for _, target := range targets {
				if (at == "nested") != target.nested {
					continue
				}
				value, present, err := fieldValue(target.object, field, p.Normalization)
				if err != nil {
					return nil, fmt.Errorf("record %d: %s: %w", i, output.Predicate, err)
				}
				if !present {
					if field.Optional {
						continue
					}
					return nil, fmt.Errorf("record %d: field %q pointer %q is not present", i, output.Predicate, field.Path)
				}
				unit, err := claimUnit(output.Predicate, value)
				if err != nil {
					return nil, fmt.Errorf("record %d: %w", i, err)
				}
				validFrom, validTo, err := validity(target.object, field)
				if err != nil {
					return nil, fmt.Errorf("record %d: %s: %w", i, output.Predicate, err)
				}
				claim := Claim{
					EntityKey: target.key, Name: target.name, Predicate: output.Predicate,
					Value: value, Unit: unit, Identifiers: target.ids,
					AsOf: asOf, ValidFrom: validFrom, ValidTo: validTo,
					EntityKind: output.EntityKind, UpstreamVersion: upstream,
				}
				claims = append(claims, claim)
			}
		}
	}
	if len(records) > 0 && len(claims) == 0 {
		return nil, fmt.Errorf("response has %d record(s) but no claims", len(records))
	}
	sort.Slice(claims, func(i, j int) bool {
		if claims[i].EntityKey != claims[j].EntityKey {
			return claims[i].EntityKey < claims[j].EntityKey
		}
		if claims[i].Predicate != claims[j].Predicate {
			return claims[i].Predicate < claims[j].Predicate
		}
		return fmt.Sprint(claims[i].Value) < fmt.Sprint(claims[j].Value)
	})
	return claims, nil
}

func requiredString(object map[string]any, pointerPath, label string) (string, error) {
	value, ok := stringPointer(object, pointerPath)
	if !ok || strings.TrimSpace(value) == "" {
		return "", fmt.Errorf("%s %q is not a non-empty string", label, pointerPath)
	}
	return value, nil
}

func directIdentifiers(object map[string]any, pointers map[string]string, n Normalization) map[string]string {
	identifiers := map[string]string{}
	for _, identifier := range []string{"cpe", "purl", "product_id", "version", "release"} {
		pointerPath, ok := pointers[identifier]
		if !ok {
			continue
		}
		value, ok := stringPointer(object, pointerPath)
		if !ok || value == "" {
			continue
		}
		identifiers[identifier] = normalizeText(n, value)
	}
	if len(identifiers) == 0 {
		return nil
	}
	return identifiers
}

func listIdentifier(object map[string]any, list IdentifierList) string {
	value, ok := pointer(object, list.Path)
	if !ok {
		return ""
	}
	items, ok := value.([]any)
	if !ok {
		return ""
	}
	for _, item := range items {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		kind, _ := stringPointer(entry, list.TypePath)
		if kind != list.Type {
			continue
		}
		value, _ := stringPointer(entry, list.ValuePath)
		if value != "" {
			return value
		}
	}
	return ""
}

func mergeIdentifiers(parent, child map[string]string) map[string]string {
	if len(parent) == 0 && len(child) == 0 {
		return nil
	}
	out := map[string]string{}
	for key, value := range parent {
		out[key] = value
	}
	for key, value := range child {
		out[key] = value
	}
	return out
}

func asOfValue(p *Pack, response any, record map[string]any, fetchedAt string) (string, error) {
	asOf := p.Extract.AsOf
	if asOf == nil {
		return "", nil
	}
	source := any(response)
	if asOf.Scope != "root" {
		source = record
	}
	value, ok := pointer(source, asOf.Path)
	if !ok || value == nil {
		if asOf.Fallback == "fetched_at" {
			return fetchedAt, nil
		}
		return "", nil
	}
	text, ok := value.(string)
	if !ok {
		return "", fmt.Errorf("as_of %q is not a string", asOf.Path)
	}
	switch asOf.Format {
	case "date":
		if !schema.ValidDate(text) {
			return "", fmt.Errorf("as_of %q is not a YYYY-MM-DD date", asOf.Path)
		}
	case "datetime":
		if !schema.ValidTime(text) {
			return "", fmt.Errorf("as_of %q is not an RFC 3339 UTC timestamp", asOf.Path)
		}
	default:
		return "", fmt.Errorf("as_of format %q is not supported", asOf.Format)
	}
	if fetchedAt != "" {
		asserted, okAsserted := schema.TimeValue(text)
		fetched, okFetched := schema.TimeValue(fetchedAt)
		if okAsserted && okFetched && asserted.After(fetched) {
			return "", fmt.Errorf("as_of %q is after fetched_at", asOf.Path)
		}
	}
	return text, nil
}

func upstreamValue(p *Pack, response any, record map[string]any) string {
	version := p.Extract.UpstreamVersion
	if version == nil {
		return ""
	}
	source := any(response)
	if version.Scope == "record" {
		source = record
	}
	value, _ := stringPointer(source, version.Path)
	return value
}

func fieldValue(record map[string]any, field Field, n Normalization) (any, bool, error) {
	if len(field.Cases) > 0 {
		for _, item := range field.Cases {
			if item.Path == "" {
				return item.Value, true, nil
			}
			raw, ok := pointer(record, item.Path)
			if !ok || raw == nil {
				continue
			}
			if sameJSON(raw, item.Equals) {
				return item.Value, true, nil
			}
		}
		return nil, false, fmt.Errorf("no case matched")
	}
	raw, ok := pointer(record, field.Path)
	if !ok || raw == nil {
		return nil, false, nil
	}
	if text, ok := raw.(string); ok && strings.TrimSpace(text) == "" {
		return nil, false, nil
	}
	value, err := convertValue(raw, field)
	if err != nil {
		return nil, false, err
	}
	if len(field.Values) > 0 || field.Default != "" {
		key, err := scalarKey(raw)
		if err != nil {
			return nil, false, err
		}
		mapped, ok := field.Values[key]
		if !ok {
			mapped = field.Default
		}
		if mapped == "" {
			return nil, false, fmt.Errorf("value %q is not mapped", key)
		}
		value = mapped
	}
	if text, ok := value.(string); ok {
		value = normalizeText(n, text)
	}
	return value, true, nil
}

func scalarKey(value any) (string, error) {
	switch v := value.(type) {
	case string:
		return v, nil
	case bool:
		return strconv.FormatBool(v), nil
	case float64:
		return strconv.FormatFloat(v, 'g', -1, 64), nil
	case int:
		return strconv.Itoa(v), nil
	case int64:
		return strconv.FormatInt(v, 10), nil
	default:
		return "", fmt.Errorf("value is not a JSON scalar")
	}
}

func sameJSON(a, b any) bool {
	left, err := jsonx.Marshal(a)
	if err != nil {
		return false
	}
	right, err := jsonx.Marshal(b)
	if err != nil {
		return false
	}
	return bytes.Equal(left, right)
}

func validity(record map[string]any, field Field) (string, string, error) {
	from, err := optionalDateOrTime(record, field.ValidFrom)
	if err != nil {
		return "", "", fmt.Errorf("valid_from: %w", err)
	}
	to, err := optionalDateOrTime(record, field.ValidTo)
	if err != nil {
		return "", "", fmt.Errorf("valid_to: %w", err)
	}
	if from != "" && to != "" {
		fromTime, okFrom := schema.TimeValue(from)
		toTime, okTo := schema.TimeValue(to)
		if okFrom && okTo && fromTime.After(toTime) {
			return "", "", fmt.Errorf("valid_to must not be before valid_from")
		}
	}
	return from, to, nil
}

func optionalDateOrTime(record map[string]any, pointerPath string) (string, error) {
	if pointerPath == "" {
		return "", nil
	}
	value, ok := pointer(record, pointerPath)
	if !ok || value == nil {
		return "", nil
	}
	text, ok := value.(string)
	if !ok {
		return "", fmt.Errorf("%q is not a string", pointerPath)
	}
	if text == "" {
		return "", nil
	}
	if !schema.ValidDateOrTime(text) {
		return "", fmt.Errorf("%q is not YYYY-MM-DD or RFC 3339 UTC", pointerPath)
	}
	return text, nil
}

func normalizeText(n Normalization, value string) string {
	if n.TrimSpace {
		value = strings.TrimSpace(value)
	}
	if n.CaseFold {
		value = strings.ToLower(value)
	}
	return value
}

func stringPointer(value any, path string) (string, bool) {
	v, ok := pointer(value, path)
	if !ok {
		return "", false
	}
	s, ok := v.(string)
	return s, ok
}

func convertValue(value any, field Field) (any, error) {
	switch field.Format {
	case "date":
		s, ok := value.(string)
		if !ok || !schema.ValidDate(s) {
			return nil, fmt.Errorf("value is not a YYYY-MM-DD date")
		}
		return s, nil
	case "string", "version":
		s, ok := value.(string)
		if !ok || strings.TrimSpace(s) == "" {
			return nil, fmt.Errorf("value is not a non-empty string")
		}
		return s, nil
	case "number":
		switch n := value.(type) {
		case float64:
			return n, nil
		case int:
			return float64(n), nil
		}
		return nil, fmt.Errorf("value is not a number")
	case "bool":
		b, ok := value.(bool)
		if !ok {
			return nil, fmt.Errorf("value is not a boolean")
		}
		return b, nil
	default:
		return nil, fmt.Errorf("unsupported format %q", field.Format)
	}
}

func claimUnit(predicate string, value any) (string, error) {
	p, ok := schema.PredicateByName(predicate)
	if !ok {
		return "", fmt.Errorf("unknown predicate %q", predicate)
	}
	switch p.ValueType {
	case schema.ValueDate:
		if s, ok := value.(string); !ok || !schema.ValidDate(s) {
			return "", fmt.Errorf("%s needs a date", predicate)
		}
	case schema.ValueString:
		s, ok := value.(string)
		if !ok || strings.TrimSpace(s) == "" {
			return "", fmt.Errorf("%s needs a string", predicate)
		}
		if predicate == "cve" && !schema.ValidCVE(s) {
			return "", fmt.Errorf("%s is not a CVE", predicate)
		}
	case schema.ValueEnum:
		s, ok := value.(string)
		if !ok || !schema.Contains(p.Values, s) {
			return "", fmt.Errorf("%s %q is not one of %s", predicate, s, strings.Join(p.Values, ", "))
		}
	case schema.ValueBool:
		if _, ok := value.(bool); !ok {
			return "", fmt.Errorf("%s needs a boolean", predicate)
		}
	case schema.ValueNumber:
		n, ok := value.(float64)
		if !ok {
			return "", fmt.Errorf("%s needs a number", predicate)
		}
		if predicate == "epss" && (n < 0 || n > 1) {
			return "", fmt.Errorf("epss must be between 0 and 1")
		}
	}
	return p.Unit, nil
}

func decodeExpected(data []byte) ([]Claim, error) {
	var claims []Claim
	for line, raw := range bytes.Split(data, []byte("\n")) {
		raw = bytes.TrimSpace(raw)
		if len(raw) == 0 {
			continue
		}
		var claim Claim
		if err := json.Unmarshal(raw, &claim); err != nil {
			return nil, fmt.Errorf("line %d: %v", line+1, err)
		}
		unit, err := claimUnit(claim.Predicate, claim.Value)
		if err != nil {
			return nil, fmt.Errorf("line %d: %v", line+1, err)
		}
		claim.Unit = unit
		if claim.AsOf != "" && !schema.ValidDateOrTime(claim.AsOf) {
			return nil, fmt.Errorf("line %d: as_of must be YYYY-MM-DD or RFC 3339 UTC", line+1)
		}
		if claim.ValidFrom != "" && !schema.ValidDateOrTime(claim.ValidFrom) {
			return nil, fmt.Errorf("line %d: valid_from must be YYYY-MM-DD or RFC 3339 UTC", line+1)
		}
		if claim.ValidTo != "" && !schema.ValidDateOrTime(claim.ValidTo) {
			return nil, fmt.Errorf("line %d: valid_to must be YYYY-MM-DD or RFC 3339 UTC", line+1)
		}
		claims = append(claims, claim)
	}
	return claims, nil
}

func compareClaims(expected, got []Claim) error {
	expectedJSON, err := jsonx.Marshal(expected)
	if err != nil {
		return err
	}
	gotJSON, err := jsonx.Marshal(got)
	if err != nil {
		return err
	}
	if !bytes.Equal(expectedJSON, gotJSON) {
		return fmt.Errorf("expected observations do not match replay\nwant: %s\ngot:  %s", expectedJSON, gotJSON)
	}
	return nil
}
