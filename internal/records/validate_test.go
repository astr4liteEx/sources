package records

import (
	"bytes"
	"encoding/json/jsontext"
	"os"
	"path/filepath"
	"strings"
	"testing"

	chainrecord "github.com/astr4liteEx/chainkit/record"
)

func validateFixture(t *testing.T, path string) []Problem {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	stream := NewStream()
	var problems []Problem
	for rec, err := range chainrecord.Records(bytes.NewReader(data)) {
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		value, decodeProblems := Decode(rec)
		problems = append(problems, decodeProblems...)
		if value == nil {
			continue
		}
		problems = append(problems, Validate(value)...)
		problems = append(problems, stream.Add(value, rec.Line)...)
	}
	return append(problems, stream.Finish()...)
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

func TestValidRecordFixtures(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "..", "testdata", "records", "valid", "*.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Fatal("no valid record fixtures")
	}
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			problems := validateFixture(t, path)
			if hasError(problems) {
				t.Fatalf("valid fixture has errors: %+v", problems)
			}
		})
	}
}

func TestInvalidRecordFixtures(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "..", "testdata", "records", "invalid", "*.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Fatal("no invalid record fixtures")
	}
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			problems := validateFixture(t, path)
			if !hasError(problems) {
				t.Fatalf("invalid fixture passed: %+v", problems)
			}
		})
	}
}

func fixtureValue(t *testing.T, kind string) any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "records", "valid", "all.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	for rec, err := range chainrecord.Records(bytes.NewReader(data)) {
		if err != nil {
			t.Fatal(err)
		}
		if rec.Kind != kind {
			continue
		}
		value, problems := Decode(rec)
		if len(problems) > 0 || value == nil {
			t.Fatalf("decode %s: %+v", kind, problems)
		}
		return value
	}
	t.Fatalf("no %s fixture", kind)
	return nil
}

func TestSourceReleaseCannotPromoteTrust(t *testing.T) {
	release := *fixtureValue(t, KindSourceRelease).(*SourceRelease)
	release.Origin = "local-file"
	release.Trust = "built-in"
	if problems := Validate(&release); !hasError(problems) {
		t.Fatalf("trust self-promotion passed: %+v", problems)
	}
	release.Origin = "built-in"
	if problems := Validate(&release); hasError(problems) {
		t.Fatalf("built-in origin with built-in trust failed: %+v", problems)
	}
}

func TestMatchTierAndReasonRules(t *testing.T) {
	match := *fixtureValue(t, KindMatch).(*Match)
	match.Tier = 9
	if problems := Validate(&match); !hasError(problems) {
		t.Fatal("tier 9 passed")
	}
	match = *fixtureValue(t, KindMatch).(*Match)
	match.Reasons = []string{"family_containment"}
	if problems := Validate(&match); !hasError(problems) {
		t.Fatal("tier 1 without an exact reason passed")
	}
	match = *fixtureValue(t, KindMatch).(*Match)
	match.Tier, match.Method, match.Status, match.Confidence = 6, "none", "ambiguous", "none"
	match.Reasons = []string{"multiple_candidates"}
	match.Evidence = MatchEvidence{}
	if problems := Validate(&match); hasError(problems) {
		t.Fatalf("valid ambiguous match failed: %+v", problems)
	}
}

func TestHighStakesFactNeedsConfirmedOrExactMatch(t *testing.T) {
	match := *fixtureValue(t, KindMatch).(*Match)
	match.Tier, match.Method, match.Status = 5, "fuzzy", "proposed"
	match.Confidence = "low"
	match.Reasons = []string{"fuzzy_tokens"}
	fact := *fixtureValue(t, KindFact).(*Fact)
	if problems := Validate(&match); hasError(problems) {
		t.Fatalf("fixture fuzzy match invalid: %+v", problems)
	}
	stream := NewStream()
	stream.Add(&match, 1)
	stream.Add(&fact, 2)
	if problems := stream.Finish(); !hasError(problems) {
		t.Fatal("high-stakes fact with a fuzzy match passed")
	}
}

func TestAppendOnlyLinks(t *testing.T) {
	old := *fixtureValue(t, KindFact).(*Fact)
	newFact := old
	old.ID, old.Supersedes, old.SupersededBy = "fact-old", "", ""
	newFact.ID, newFact.Supersedes = "fact-new", "fact-old"
	newFact.Value = jsontext.Value(`"2028-01-01"`)

	stream := NewStream()
	stream.Add(&old, 1)
	stream.Add(&newFact, 2)
	if problems := stream.Finish(); hasError(problems) {
		t.Fatalf("valid supersedes chain failed: %+v", problems)
	}

	stream = NewStream()
	stream.Add(&newFact, 1)
	stream.Add(&old, 2)
	if problems := stream.Finish(); !hasError(problems) {
		t.Fatal("forward supersedes reference passed")
	}

	other := newFact
	other.SubjectID = "subj-inventory-0002"
	stream = NewStream()
	stream.Add(&old, 1)
	stream.Add(&other, 2)
	if problems := stream.Finish(); !hasError(problems) {
		t.Fatal("supersedes with a different subject passed")
	}

	missing := newFact
	missing.Supersedes = "fact-absent"
	stream = NewStream()
	stream.Add(&missing, 1)
	if problems := stream.Finish(); hasError(problems) {
		t.Fatalf("a partial export with a missing target should warn, not fail: %+v", problems)
	}
}

func TestSupersededByLink(t *testing.T) {
	old := *fixtureValue(t, KindFact).(*Fact)
	newFact := old
	old.ID, old.SupersededBy, old.Status = "fact-old", "fact-new", "superseded"
	newFact.ID, newFact.SupersededBy, newFact.Supersedes = "fact-new", "", "fact-old"
	stream := NewStream()
	stream.Add(&old, 1)
	stream.Add(&newFact, 2)
	if problems := stream.Finish(); hasError(problems) {
		t.Fatalf("valid superseded_by failed: %+v", problems)
	}

	stream = NewStream()
	stream.Add(&newFact, 1)
	stream.Add(&old, 2)
	if problems := stream.Finish(); !hasError(problems) {
		t.Fatal("superseded_by pointing backwards passed")
	}
}

func TestUnknownMemberAndSecret(t *testing.T) {
	subject := *fixtureValue(t, KindSubject).(*Subject)
	subject.Extra = map[string]jsontext.Value{"hostname": jsontext.Value(`"router.example.test"`)}
	if problems := Validate(&subject); !hasRule(problems, RuleUnknownField) {
		t.Fatalf("unknown hostname member passed: %+v", problems)
	}
	subject.Extra = map[string]jsontext.Value{"x-note": jsontext.Value(`"kept"`)}
	if problems := Validate(&subject); hasError(problems) {
		t.Fatalf("x- extension member failed: %+v", problems)
	}

	fact := *fixtureValue(t, KindFact).(*Fact)
	fact.Provenance.URL = "https://docs.example.test/acme?token=abcdefghijklmnop"
	if problems := Validate(&fact); !hasRule(problems, RuleSecret) {
		t.Fatalf("secret URL passed: %+v", problems)
	}
}

func TestValueAndStatusRules(t *testing.T) {
	fact := *fixtureValue(t, KindFact).(*Fact)
	fact.Predicate, fact.Value = "epss", jsontext.Value("1.5")
	if problems := Validate(&fact); !hasError(problems) {
		t.Fatal("EPSS above 1 passed")
	}
	fact = *fixtureValue(t, KindFact).(*Fact)
	fact.Status, fact.SupersededBy = "superseded", ""
	if problems := Validate(&fact); !hasError(problems) {
		t.Fatal("superseded fact without superseded_by passed")
	}
}

func TestDecodeUnknownKindAndVersion(t *testing.T) {
	_, problems := Decode(chainrecord.Rec{Kind: "sources-unknown", Line: 4})
	if !hasRule(problems, RuleUnknownKind) {
		t.Fatalf("unknown kind = %+v", problems)
	}
	_, problems = Decode(chainrecord.Rec{Kind: KindFact, Line: 5, Raw: []byte(`{"kind":"sources-fact","schema_version":2}`)})
	if !hasRule(problems, RuleSchemaVersion) {
		t.Fatalf("schema version 2 = %+v", problems)
	}
}

func TestEveryKindHasSchemaName(t *testing.T) {
	for kind := range Kinds() {
		if !strings.HasPrefix(kind, "sources-") {
			t.Errorf("kind %q lacks the sources- prefix", kind)
		}
	}
}
