package pack

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/astr4liteEx/sources/internal/jsonx"
	"github.com/astr4liteEx/sources/internal/schema"
)

// FixtureRequest is the request fixture format. It carries only the declared
// inputs and the expected rendered request, never a header or credential.
type FixtureRequest struct {
	Inputs map[string]string `json:"inputs"`
	Method string            `json:"method"`
	URL    string            `json:"url"`
}

// Claim is one normalized observation produced by fixture replay. It is
// fixture data, not a wire kind; the installed observation record is built by
// the fetch step.
type Claim struct {
	EntityKey   string            `json:"entity_key"`
	Name        string            `json:"name,omitempty"`
	Predicate   string            `json:"predicate"`
	Value       any               `json:"value"`
	Unit        string            `json:"unit,omitempty"`
	Identifiers map[string]string `json:"identifiers,omitempty"`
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
		caseProblems := replayOne(p, dir, prefix, fixture)
		problems = append(problems, caseProblems...)
	}
	return problems
}

func replayOne(p *Pack, dir, prefix string, fixture Fixture) []Problem {
	var problems []Problem
	add := func(rule, field, format string, args ...any) {
		problems = append(problems, Problem{Field: field, Rule: rule, Level: LevelError, Message: fmt.Sprintf(format, args...)})
	}
	read := func(field, name string) ([]byte, bool) {
		path, ok := fixturePath(dir, name)
		if !ok {
			add(RuleFixture, field, "must be a clean relative path inside the pack")
			return nil, false
		}
		data, err := os.ReadFile(path)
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
	if errs := checkFixtureInputs(p, request.Inputs); len(errs) > 0 {
		for _, err := range errs {
			add(RuleFixture, prefix+".request", "%v", err)
		}
		return problems
	}
	if request.Method != "GET" {
		add(RuleFixture, prefix+".request", "method must be GET")
	}
	rendered := renderURL(p.Request.URL, request.Inputs)
	if request.URL != rendered {
		add(RuleFixture, prefix+".request", "url is %q; the request declaration renders %q", request.URL, rendered)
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

	claims, err := extractClaims(p, response)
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

func fixturePath(dir, name string) (string, bool) {
	if !schema.RelativePath(name) {
		return "", false
	}
	return filepath.Join(dir, filepath.FromSlash(name)), true
}

func checkFixtureInputs(p *Pack, inputs map[string]string) []error {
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

func renderURL(template string, inputs map[string]string) string {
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

func extractClaims(p *Pack, response any) ([]Claim, error) {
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
		key, ok := stringPointer(record, p.Extract.EntityKey)
		if !ok || key == "" {
			return nil, fmt.Errorf("record %d: entity_key %q is not a non-empty string", i, p.Extract.EntityKey)
		}
		key = normalizeText(p.Normalization, key)
		name, _ := stringPointer(record, p.Extract.Name)
		name = normalizeText(p.Normalization, name)
		identifiers := map[string]string{}
		for _, identifier := range []string{"cpe", "purl", "product_id", "version", "release"} {
			path, ok := p.Extract.Identifiers[identifier]
			if !ok {
				continue
			}
			value, ok := stringPointer(record, path)
			if !ok || value == "" {
				continue
			}
			identifiers[identifier] = normalizeText(p.Normalization, value)
		}
		if len(identifiers) == 0 {
			identifiers = nil
		}
		for _, predicate := range p.Outputs {
			field, ok := fields[predicate.Predicate]
			if !ok {
				continue
			}
			raw, ok := pointer(record, field.Path)
			if !ok {
				return nil, fmt.Errorf("record %d: field %q pointer %q is not present", i, predicate.Predicate, field.Path)
			}
			value, err := convertValue(raw, field)
			if err != nil {
				return nil, fmt.Errorf("record %d: %s: %w", i, predicate.Predicate, err)
			}
			if text, ok := value.(string); ok {
				value = normalizeText(p.Normalization, text)
			}
			unit, err := claimUnit(predicate.Predicate, value)
			if err != nil {
				return nil, fmt.Errorf("record %d: %w", i, err)
			}
			claims = append(claims, Claim{
				EntityKey: key, Name: name, Predicate: predicate.Predicate,
				Value: value, Unit: unit, Identifiers: identifiers,
			})
		}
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
