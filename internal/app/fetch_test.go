package app

import (
	"os"
	"strings"
	"testing"
)

func TestFetchGoldenFixtures(t *testing.T) {
	cases := []struct {
		id      string
		fixture string
		golden  string
	}{
		{id: "eol-network", fixture: "exact-and-similar", golden: "fetch-eol-network.jsonl"},
		{id: "endoflife-date", fixture: "full-dataset", golden: "fetch-endoflife-date.jsonl"},
	}
	for _, tc := range cases {
		t.Run(tc.id, func(t *testing.T) {
			want, err := os.ReadFile("../../testdata/golden/" + tc.golden)
			if err != nil {
				t.Fatal(err)
			}
			code, stdout, stderr := run(t, "fetch", "--builtin", tc.id, "--fixture", tc.fixture, "--enable")
			if code != 0 {
				t.Fatalf("exit %d, stderr %q", code, stderr)
			}
			if stdout != string(want) {
				t.Fatalf("golden mismatch:\nwant:\n%s\ngot:\n%s", want, stdout)
			}
			againCode, again, againErr := run(t, "fetch", "--builtin", tc.id, "--fixture", tc.fixture, "--enable")
			if againCode != 0 || again != stdout || againErr != "" {
				t.Fatalf("second run differs: exit %d, stderr %q", againCode, againErr)
			}
		})
	}
}

func TestFetchBuiltinDisabledByDefault(t *testing.T) {
	code, stdout, stderr := run(t, "fetch", "--builtin", "eol-network", "--fixture", "exact-and-similar")
	if code != 1 {
		t.Fatalf("exit %d, want 1; stdout %q stderr %q", code, stdout, stderr)
	}
	if !strings.Contains(stdout, `"rule":"fetch.disabled"`) {
		t.Fatalf("stdout = %q", stdout)
	}
	if !strings.Contains(stderr, "disabled by default") {
		t.Fatalf("stderr = %q", stderr)
	}
}

func TestFetchCustomPackFixture(t *testing.T) {
	code, stdout, stderr := run(t, "fetch", "--pack", "../../testdata/packs/valid/acme-lifecycle.yaml", "--fixture", "widgetrouter")
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	for _, want := range []string{
		`"kind":"sources-source-release"`, `"origin":"local-file"`, `"trust":"local"`,
		`"kind":"sources-raw-observation"`, `"kind":"sources-observation"`,
		`"predicate":"eol_date"`, `"as_of":"2026-12-11T00:00:00Z"`,
	} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("output does not contain %q:\n%s", want, stdout)
		}
	}
}

func TestFetchFetchedAtOverride(t *testing.T) {
	code, stdout, stderr := run(t, "fetch", "--builtin", "eol-network", "--fixture", "exact-and-similar",
		"--enable", "--fetched-at", "2026-12-12T00:00:00Z")
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	if !strings.Contains(stdout, `"fetched_at":"2026-12-12T00:00:00Z"`) {
		t.Fatalf("fetched_at override missing:\n%s", stdout)
	}
	if !strings.Contains(stdout, `"as_of":"2026-11-07T20:12:53Z"`) {
		t.Fatalf("source as_of changed by fetch override:\n%s", stdout)
	}
	code, _, _ = run(t, "fetch", "--builtin", "eol-network", "--fixture", "exact-and-similar",
		"--enable", "--fetched-at", "2026-12-12")
	if code != 2 {
		t.Fatalf("invalid fetched-at exit %d, want 2", code)
	}
}

func TestFetchUsageAndHelp(t *testing.T) {
	code, stdout, _ := run(t, "fetch", "--help")
	if code != 0 {
		t.Fatalf("help exit %d", code)
	}
	for _, want := range []string{"--pack", "--builtin", "--fixture", "--live", "--enable", "--input", "--user-agent"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("help does not name %q", want)
		}
	}
	code, stdout, _ = run(t, "fetch", "--describe")
	if code != 0 {
		t.Fatalf("describe exit %d", code)
	}
	docs := documents(t, stdout)
	if len(docs) != 1 || docs[0]["kind"] != "command" || docs[0]["name"] != "fetch" {
		t.Fatalf("describe = %v", docs)
	}
	code, _, _ = run(t, "fetch", "--builtin", "eol-network", "--fixture", "exact-and-similar", "--live", "--enable")
	if code != 2 {
		t.Fatalf("both modes exit %d, want 2", code)
	}
	code, _, _ = run(t, "fetch", "--pack", "../../testdata/packs/valid/acme-lifecycle.yaml", "--fixture", "widgetrouter", "--enable")
	if code != 2 {
		t.Fatalf("--enable with a file pack exit %d, want 2", code)
	}
	code, stdout, _ = run(t, "fetch", "--builtin", "eol-network", "--fixture", "exact-and-similar", "--enable", "--input", "product=other")
	if code != 1 || !strings.Contains(stdout, `"rule":"fetch.input"`) {
		t.Fatalf("mismatched input = exit %d, %q", code, stdout)
	}
}
