package match

import (
	"net/url"
	"strings"

	"github.com/astr4liteEx/chainkit/cpe"
)

// cpeParts is the identity-relevant part of a CPE name. The parse, unescape,
// lower-case and wildcard rules are chainkit/cpe's; sources only decides how
// much of a key a match needs.
type cpeParts = cpe.Name

func parseCPE(raw string) (cpeParts, bool) {
	return cpe.Parse(raw)
}

// purlParts is the identity-relevant part of a package URL.
type purlParts struct {
	Type      string
	Namespace string
	Name      string
	Version   string
}

func parsePURL(raw string) (purlParts, bool) {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "pkg:") {
		return purlParts{}, false
	}
	rest := strings.TrimPrefix(raw, "pkg:")
	if index := strings.IndexAny(rest, "?#"); index >= 0 {
		rest = rest[:index]
	}
	slash := strings.Index(rest, "/")
	if slash <= 0 || slash == len(rest)-1 {
		return purlParts{}, false
	}
	parts := purlParts{Type: strings.ToLower(rest[:slash])}
	path := rest[slash+1:]
	segments := strings.Split(path, "/")
	last := segments[len(segments)-1]
	if at := strings.LastIndex(last, "@"); at >= 0 {
		parts.Version = last[at+1:]
		last = last[:at]
	}
	parts.Name = last
	if len(segments) > 1 {
		parts.Namespace = strings.Join(segments[:len(segments)-1], "/")
	}
	parts.Name = decodePURL(parts.Name)
	parts.Namespace = decodePURL(parts.Namespace)
	parts.Version = decodePURL(parts.Version)
	return parts, true
}

func decodePURL(value string) string {
	decoded, err := url.PathUnescape(value)
	if err != nil {
		return value
	}
	return strings.ToLower(decoded)
}

// identifierResult is one identifier comparison.
type identifierResult struct {
	Matched     bool
	Reasons     []string
	VersionOK   bool
	Mismatch    []string
	Granularity string
	Evidence    string
}

func compareCPE(subjectCPE, entityCPE string) identifierResult {
	subject, okSubject := parseCPE(subjectCPE)
	entity, okEntity := parseCPE(entityCPE)
	if !okSubject || !okEntity {
		return identifierResult{}
	}
	if subject.Product == "" || entity.Product == "" || subject.Product != entity.Product {
		return identifierResult{}
	}
	if subject.Vendor != "" && entity.Vendor != "" && subject.Vendor != entity.Vendor {
		return identifierResult{}
	}
	if subject.Part != "" && entity.Part != "" && subject.Part != entity.Part {
		return identifierResult{}
	}
	if subject.Version != "" && entity.Version != "" {
		if subject.Version != entity.Version {
			return identifierResult{Mismatch: []string{"version_mismatch"}}
		}
		return identifierResult{Matched: true, Reasons: []string{"cpe_exact"}, VersionOK: true, Granularity: "version", Evidence: subjectCPE}
	}
	return identifierResult{Matched: true, Reasons: []string{"cpe_exact"}, VersionOK: true, Granularity: "product", Evidence: subjectCPE}
}

func comparePURL(subjectPURL, entityPURL string) identifierResult {
	subject, okSubject := parsePURL(subjectPURL)
	entity, okEntity := parsePURL(entityPURL)
	if !okSubject || !okEntity {
		return identifierResult{}
	}
	if subject.Type != entity.Type || subject.Name != entity.Name {
		return identifierResult{}
	}
	if subject.Namespace != "" && entity.Namespace != "" && subject.Namespace != entity.Namespace {
		return identifierResult{}
	}
	if subject.Version != "" && entity.Version != "" {
		if subject.Version != entity.Version {
			return identifierResult{Mismatch: []string{"version_mismatch"}}
		}
		return identifierResult{Matched: true, Reasons: []string{"purl_exact"}, VersionOK: true, Granularity: "version", Evidence: subjectPURL}
	}
	return identifierResult{Matched: true, Reasons: []string{"purl_exact"}, VersionOK: true, Granularity: "product", Evidence: subjectPURL}
}
