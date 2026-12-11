package jsonx

import (
	"bytes"
	"strings"
	"testing"
)

func TestMarshalIsDeterministicAndCompact(t *testing.T) {
	v := map[string]any{
		"z": "last",
		"a": "first",
		"m": map[string]any{"b": 2, "a": 1},
	}
	first, err := Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first, second) {
		t.Fatalf("not deterministic:\n%s\n%s", first, second)
	}
	if strings.ContainsAny(string(first), "\n\t") {
		t.Fatalf("not compact: %q", first)
	}
	if got, want := string(first), `{"a":"first","m":{"a":1,"b":2},"z":"last"}`; got != want {
		t.Fatalf("Marshal = %s, want %s", got, want)
	}
}

func TestHashIsStableAndPrefixed(t *testing.T) {
	one, err := Hash(map[string]any{"a": 1})
	if err != nil {
		t.Fatal(err)
	}
	two, err := Hash(map[string]any{"a": 1})
	if err != nil {
		t.Fatal(err)
	}
	if one != two {
		t.Fatalf("hash drifted: %q != %q", one, two)
	}
	if !strings.HasPrefix(one, "sha256:") || len(one) != len("sha256:")+64 {
		t.Fatalf("hash = %q", one)
	}
	other, err := Hash(map[string]any{"a": 2})
	if err != nil {
		t.Fatal(err)
	}
	if one == other {
		t.Fatal("different values have the same hash")
	}
}

func TestWriteLines(t *testing.T) {
	var b bytes.Buffer
	if err := WriteLines(&b, map[string]any{"b": 2, "a": 1}, map[string]any{"c": 3}); err != nil {
		t.Fatal(err)
	}
	want := "{\"a\":1,\"b\":2}\n{\"c\":3}\n"
	if b.String() != want {
		t.Fatalf("WriteLines = %q, want %q", b.String(), want)
	}
}
