package match

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/astr4liteEx/chainkit/cpe"
)

type cpeForm struct {
	Input   string `json:"input"`
	Parsed  bool   `json:"parsed"`
	OK      bool   `json:"ok"`
	Key     string `json:"key"`
	Part    string `json:"part"`
	Vendor  string `json:"vendor"`
	Product string `json:"product"`
}

// TestCPEFormTable runs the shared CPE form table through the sources parser
// and the one chainkit product key. Sources still matches a wildcard vendor
// when the product is specific; the shared key is the stricter identity rule.
func TestCPEFormTable(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "cpe", "forms.json"))
	if err != nil {
		t.Fatalf("read form table: %v", err)
	}
	var cases []cpeForm
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatalf("decode form table: %v", err)
	}
	for _, tc := range cases {
		parts, ok := parseCPE(tc.Input)
		if ok != tc.Parsed {
			t.Errorf("parseCPE(%q) ok = %v, want %v", tc.Input, ok, tc.Parsed)
			continue
		}
		if ok && (parts.Part != tc.Part || parts.Vendor != tc.Vendor || parts.Product != tc.Product) {
			t.Errorf("parseCPE(%q) = %+v, want part %q vendor %q product %q", tc.Input, parts, tc.Part, tc.Vendor, tc.Product)
		}
		key, keyOK := cpe.ProductKey(tc.Input)
		if key != tc.Key || keyOK != tc.OK {
			t.Errorf("ProductKey(%q) = %q, %v, want %q, %v", tc.Input, key, keyOK, tc.Key, tc.OK)
		}
	}
}

func TestCPECompareIgnoresSyntaxAndKeepsVersion(t *testing.T) {
	got := compareCPE("cpe:/a:apache:tomcat:8.5.62", "cpe:2.3:a:apache:tomcat:8.5.62:*:*:*:*:*:*:*")
	if !got.Matched || !got.VersionOK {
		t.Fatalf("equivalent 2.2/2.3 names did not match: %+v", got)
	}
	if got := compareCPE("cpe:/a:apache:tomcat:8.5.62", "cpe:/a:apache:tomcat:8.5.63"); len(got.Mismatch) == 0 {
		t.Fatalf("different versions did not mismatch: %+v", got)
	}
	if got := compareCPE("cpe:/a:apache:http_server:2.4.58", "cpe:/a:apache:tomcat:8.5.62"); got.Matched {
		t.Fatalf("two products from one vendor matched: %+v", got)
	}
}
