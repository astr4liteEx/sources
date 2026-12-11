package pack

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readPack(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "packs", "valid", "acme-lifecycle.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func hasError(problems []Problem) bool {
	for _, p := range problems {
		if p.Level == LevelError {
			return true
		}
	}
	return false
}

func hasRule(problems []Problem, rule string) bool {
	for _, p := range problems {
		if p.Rule == rule && p.Level == LevelError {
			return true
		}
	}
	return false
}

func TestValidPackFixtures(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "..", "testdata", "packs", "valid", "*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Fatal("no valid pack fixtures")
	}
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if _, problems := Validate(data); hasError(problems) {
				t.Fatalf("valid pack has errors: %+v", problems)
			}
		})
	}
}

func TestInvalidPackFixtures(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "..", "testdata", "packs", "invalid", "*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Fatal("no invalid pack fixtures")
	}
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			if _, problems := ValidateFile(path); !hasError(problems) {
				t.Fatalf("invalid pack passed: %+v", problems)
			}
		})
	}
}

func TestPackRejectsSelfTrustAndEnablement(t *testing.T) {
	data := append(readPack(t), []byte("\ntrust: built-in\n")...)
	if _, problems := Validate(data); !hasRule(problems, RuleTrust) {
		t.Fatalf("trust member = %+v", problems)
	}
	data = append(readPack(t), []byte("\nenabled: true\n")...)
	if _, problems := Validate(data); !hasRule(problems, RuleTrust) {
		t.Fatalf("enabled member = %+v", problems)
	}
}

func TestPackRejectsSecretHeader(t *testing.T) {
	data := strings.Replace(string(readPack(t)), "Accept: application/json",
		"Authorization: Bearer ghp_abcdefghijklmnopqrstuvwxyz012345", 1)
	if _, problems := Validate([]byte(data)); !hasError(problems) {
		t.Fatal("secret header pack passed")
	}
}

func TestPackRejectsHTTPAndPrivateURLs(t *testing.T) {
	for _, replacement := range []string{
		"http://docs.example.test/acme/lifecycle?product={product}",
		"https://127.0.0.1/acme/lifecycle?product={product}",
		"https://localhost/acme/lifecycle?product={product}",
	} {
		data := strings.Replace(string(readPack(t)),
			"https://docs.example.test/acme/lifecycle?product={product}", replacement, 1)
		if _, problems := Validate([]byte(data)); !hasRule(problems, RuleURL) {
			t.Errorf("%s = %+v", replacement, problems)
		}
	}
}

func TestPackRejectsDuplicateYAMLKey(t *testing.T) {
	data := strings.Replace(string(readPack(t)),
		"name: Acme lifecycle reference", "name: Acme lifecycle reference\nname: Duplicate", 1)
	if _, problems := Validate([]byte(data)); !hasError(problems) {
		t.Fatal("duplicate YAML key passed")
	}
}

func TestPackRejectsUnknownNestedMember(t *testing.T) {
	data := strings.Replace(string(readPack(t)),
		"  method: GET\n", "  method: GET\n  bogus: true\n", 1)
	if _, problems := Validate([]byte(data)); !hasRule(problems, RuleUnknownField) {
		t.Fatalf("unknown nested member = %+v", problems)
	}
}

func TestPackAllowsExtensionMember(t *testing.T) {
	data := append(readPack(t), []byte("\nx-note: kept\n")...)
	if _, problems := Validate(data); hasError(problems) {
		t.Fatalf("x- member failed: %+v", problems)
	}
}

func TestPackValues(t *testing.T) {
	data := strings.Replace(string(readPack(t)), "  ttl_seconds: 900", "  ttl_seconds: 0", 1)
	if _, problems := Validate([]byte(data)); !hasError(problems) {
		t.Fatal("zero TTL passed")
	}
	data = strings.Replace(string(readPack(t)), "format: date", "format: string", 1)
	if _, problems := Validate([]byte(data)); !hasError(problems) {
		t.Fatal("date predicate with string format passed")
	}
	data = strings.Replace(string(readPack(t)), "{product}&vendor={vendor}", "{product}", 1)
	if _, problems := Validate([]byte(data)); hasError(problems) {
		t.Fatalf("unexpected error for declared placeholder only: %+v", problems)
	}
}

func TestValidPackFixturesReplay(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "..", "testdata", "packs", "valid", "*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			p, problems := ValidateFile(path)
			if p == nil || hasError(problems) {
				t.Fatalf("fixture replay failed: %+v", problems)
			}
			if !strings.HasPrefix(p.ContentHash, "sha256:") || !strings.HasPrefix(p.PolicyHash, "sha256:") {
				t.Fatalf("hashes = %q, %q", p.ContentHash, p.PolicyHash)
			}
		})
	}
}

func TestCanonicalPreservesExtensionMembers(t *testing.T) {
	data := append(readPack(t), []byte("\nx-note: kept\n")...)
	canonical, err := Canonical(data)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(canonical), `"x-note":"kept"`) {
		t.Fatalf("canonical form lost x- member: %s", canonical)
	}
	base, err := Canonical(readPack(t))
	if err != nil {
		t.Fatal(err)
	}
	if string(base) == string(canonical) {
		t.Fatal("x- member did not affect the canonical form")
	}
}

func hashes(t *testing.T, data []byte) (string, string) {
	t.Helper()
	content, policy, err := Hashes(data)
	if err != nil {
		t.Fatal(err)
	}
	return content, policy
}

func TestContentAndPolicyHashes(t *testing.T) {
	baseContent, basePolicy := hashes(t, readPack(t))
	againContent, againPolicy := hashes(t, readPack(t))
	if baseContent != againContent || basePolicy != againPolicy {
		t.Fatalf("hashes drifted: %q/%q != %q/%q", baseContent, basePolicy, againContent, againPolicy)
	}
	extendedContent, extendedPolicy := hashes(t, append(readPack(t), []byte("\nx-note: kept\n")...))
	if extendedContent == baseContent {
		t.Fatal("content hash ignored x- member")
	}
	if extendedPolicy != basePolicy {
		t.Fatal("policy hash changed for a non-policy x- member")
	}
	policyChanged := strings.Replace(string(readPack(t)), "  ttl_seconds: 900", "  ttl_seconds: 901", 1)
	changedContent, changedPolicy := hashes(t, []byte(policyChanged))
	if changedPolicy == basePolicy {
		t.Fatal("policy hash ignored a policy change")
	}
	_ = changedContent
}

func TestFixtureReplayMismatch(t *testing.T) {
	dir := t.TempDir()
	entries, err := os.ReadDir(filepath.Join("..", "..", "testdata", "packs", "valid"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() || strings.HasPrefix(entry.Name(), "acme-") && strings.HasSuffix(entry.Name(), ".yaml") {
			if entry.Name() != "acme-lifecycle.yaml" {
				continue
			}
		}
		data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "packs", "valid", entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, entry.Name()), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	expected := filepath.Join(dir, "observations.jsonl")
	if err := os.WriteFile(expected, []byte(`{"entity_key":"widgetrouter","predicate":"eol_date","value":"2020-01-01"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, problems := ValidateFile(filepath.Join(dir, "acme-lifecycle.yaml")); !hasRule(problems, RuleFixture) {
		t.Fatalf("mismatch = %+v", problems)
	}
}

func TestOutputEntityKindAndPredicatePolicy(t *testing.T) {
	data := strings.Replace(string(readPack(t)), "    entity_kind: product\n", "", 1)
	if _, problems := Validate([]byte(data)); !hasError(problems) {
		t.Fatal("output without entity_kind passed")
	}
	data = strings.Replace(string(readPack(t)), "    eol_date:\n", "    made_up:\n", 1)
	if _, problems := Validate([]byte(data)); !hasError(problems) {
		t.Fatal("predicate policy for an undeclared predicate passed")
	}
	data = strings.Replace(string(readPack(t)), "date_format: YYYY-MM-DD", "date_format: DD/MM/YYYY", 1)
	if _, problems := Validate([]byte(data)); !hasError(problems) {
		t.Fatal("unsupported normalization date format passed")
	}
}

func TestExtractClaimsPartialAndMissingIdentity(t *testing.T) {
	p, problems := ValidateFile(filepath.Join("..", "..", "internal", "builtin", "packs", "eol-network.yaml"))
	if p == nil || hasError(problems) {
		t.Fatalf("pack: %+v", problems)
	}
	decode := func(body string) any {
		var value any
		if err := json.Unmarshal([]byte(body), &value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	claims, err := ExtractClaims(p, decode(`{"data":[{"product_id":"ACME-1","product_name":"Acme One","lifecycle_status":"aging"}]}`), DefaultFixtureFetchedAt)
	if err != nil {
		t.Fatal(err)
	}
	if len(claims) != 1 || claims[0].Predicate != "support_status" || claims[0].Value != "supported" {
		t.Fatalf("claims = %+v", claims)
	}
	if claims[0].AsOf != DefaultFixtureFetchedAt {
		t.Fatalf("fallback as_of = %q", claims[0].AsOf)
	}
	claims, err = ExtractClaims(p, decode(`{"data":[{"product_id":"ACME-2","product_name":"Acme Two","lifecycle_status":"aging","last_date_of_support":""}]}`), DefaultFixtureFetchedAt)
	if err != nil || len(claims) != 1 {
		t.Fatalf("empty optional date = %+v, %v", claims, err)
	}
	if _, err := ExtractClaims(p, decode(`{"data":[{"product_name":"No ID","lifecycle_status":"aging"}]}`), DefaultFixtureFetchedAt); err == nil {
		t.Fatal("missing identity did not fail")
	}
	claims, err = ExtractClaims(p, decode(`{"data":[]}`), DefaultFixtureFetchedAt)
	if err != nil || len(claims) != 0 {
		t.Fatalf("empty data = %+v, %v", claims, err)
	}
	if _, err := ExtractClaims(p, decode(`{"data":{}}`), DefaultFixtureFetchedAt); err == nil {
		t.Fatal("non-array data did not fail")
	}
}

func TestNestedExtraction(t *testing.T) {
	p, problems := ValidateFile(filepath.Join("..", "..", "internal", "builtin", "packs", "endoflife-date.yaml"))
	if p == nil || hasError(problems) {
		t.Fatalf("pack: %+v", problems)
	}
	var response any
	body := `{
	  "schema_version": "1.2.1",
	  "generated_at": "2026-12-01T00:00:00Z",
	  "result": [{
	    "name": "demo", "label": "Demo",
	    "identifiers": [{"type": "cpe", "id": "cpe:2.3:a:demo:demo"}],
	    "releases": [
	      {"name": "1", "label": "1.x", "releaseDate": "2024-01-01", "isEol": false, "eolFrom": null, "isMaintained": false},
	      {"name": "2", "label": "2.x", "releaseDate": "2024-06-01", "isEol": false, "eolFrom": "2027-01-01", "isMaintained": true}
	    ]
	  }]
	}`
	if err := json.Unmarshal([]byte(body), &response); err != nil {
		t.Fatal(err)
	}
	claims, err := ExtractClaims(p, response, "2026-12-11T00:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	if len(claims) != 5 {
		t.Fatalf("claims = %+v", claims)
	}
	byKey := map[string]map[string]Claim{}
	for _, claim := range claims {
		if byKey[claim.EntityKey] == nil {
			byKey[claim.EntityKey] = map[string]Claim{}
		}
		byKey[claim.EntityKey][claim.Predicate] = claim
	}
	if _, ok := byKey["demo/1"]["eol_date"]; ok {
		t.Fatal("null eolFrom produced an eol_date")
	}
	if byKey["demo/1"]["support_status"].Value != "unsupported" {
		t.Fatalf("demo/1 status = %+v", byKey["demo/1"]["support_status"])
	}
	if byKey["demo/2"]["support_status"].Value != "supported" || byKey["demo/2"]["eol_date"].Value != "2027-01-01" {
		t.Fatalf("demo/2 = %+v", byKey["demo/2"])
	}
	claim := byKey["demo/2"]["eol_date"]
	if claim.AsOf != "2026-12-01T00:00:00Z" || claim.ValidFrom != "2024-06-01" || claim.ValidTo != "2027-01-01" {
		t.Fatalf("claim = %+v", claim)
	}
	if claim.EntityKind != "release" || claim.UpstreamVersion != "1.2.1" {
		t.Fatalf("kind/version = %q/%q", claim.EntityKind, claim.UpstreamVersion)
	}
	if claim.Identifiers["cpe"] != "cpe:2.3:a:demo:demo" || claim.Identifiers["release"] != "2" {
		t.Fatalf("identifiers = %+v", claim.Identifiers)
	}
	missing := map[string]any{"generated_at": "2026-12-01T00:00:00Z", "result": []any{map[string]any{"name": "empty", "label": "Empty", "releases": []any{}}}}
	if _, err := ExtractClaims(p, missing, "2026-12-11T00:00:00Z"); err == nil {
		t.Fatal("no releases did not fail")
	}
}

func TestNewPackValidationRules(t *testing.T) {
	eol := filepath.Join("..", "..", "internal", "builtin", "packs", "eol-network.yaml")
	eolData, err := os.ReadFile(eol)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		old  string
		new  string
	}{
		{"nested without child", "    - predicate: eol_date\n      path: /last_date_of_support", "    - predicate: eol_date\n      at: nested\n      path: /last_date_of_support"},
		{"unmapped enum target", "        aging: supported", "        aging: made_up"},
		{"zero rate limit", "    requests: 10", "    requests: 0"},
		{"bad auth header", "    header: Authorization", "    header: \"Bad Header\""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := strings.Replace(string(eolData), tc.old, tc.new, 1)
			if data == string(eolData) {
				t.Fatalf("replacement %q did not apply", tc.old)
			}
			if _, problems := Validate([]byte(data)); !hasError(problems) {
				t.Fatalf("invalid pack passed: %+v", problems)
			}
		})
	}
	endoflifeData, err := os.ReadFile(filepath.Join("..", "..", "internal", "builtin", "packs", "endoflife-date.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	data := strings.Replace(string(endoflifeData), "        - value: unknown", "        - path: /isEol\n          equals: false\n          value: unknown", 1)
	if _, problems := Validate([]byte(data)); !hasError(problems) {
		t.Fatalf("cases without an unconditional last case passed: %+v", problems)
	}
}
