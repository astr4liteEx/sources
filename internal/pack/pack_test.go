package pack

import (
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
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if _, problems := Validate(data); !hasError(problems) {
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
