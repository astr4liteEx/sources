package match

import (
	"encoding/json"
	"os"
	"testing"
)

func TestRepresentativeVersionTable(t *testing.T) {
	data, err := os.ReadFile("../../testdata/versions/s12.json")
	if err != nil {
		t.Fatal(err)
	}
	var table struct {
		Cycles []struct {
			Version string `json:"version"`
			Cycle   string `json:"cycle"`
			Want    bool   `json:"want"`
		} `json:"cycles"`
	}
	if err := json.Unmarshal(data, &table); err != nil {
		t.Fatal(err)
	}
	if len(table.Cycles) == 0 {
		t.Fatal("the version table has no cycle cases")
	}
	for _, test := range table.Cycles {
		if got := VersionInCycle(test.Version, test.Cycle); got != test.Want {
			t.Errorf("VersionInCycle(%q, %q) = %v, want %v", test.Version, test.Cycle, got, test.Want)
		}
	}
}
