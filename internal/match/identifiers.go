package match

import (
	"net/url"
	"strings"
)

// cpeParts is the identity-relevant part of a CPE 2.2 or 2.3 string.
type cpeParts struct {
	Part    string
	Vendor  string
	Product string
	Version string
}

func parseCPE(raw string) (cpeParts, bool) {
	raw = strings.TrimSpace(raw)
	var fields []string
	switch {
	case strings.HasPrefix(raw, "cpe:2.3:"):
		fields = strings.Split(raw, ":")
		if len(fields) < 4 {
			return cpeParts{}, false
		}
		parts := cpeParts{Part: fields[2], Vendor: fields[3], Product: fields[4]}
		if len(fields) > 5 {
			parts.Version = fields[5]
		}
		return normalizeCPE(parts), true
	case strings.HasPrefix(raw, "cpe:/"):
		fields = strings.Split(strings.TrimPrefix(raw, "cpe:/"), ":")
		if len(fields) < 3 {
			return cpeParts{}, false
		}
		parts := cpeParts{Part: fields[0], Vendor: fields[1], Product: fields[2]}
		if len(fields) > 3 {
			parts.Version = fields[3]
		}
		return normalizeCPE(parts), true
	default:
		return cpeParts{}, false
	}
}

func normalizeCPE(parts cpeParts) cpeParts {
	parts.Part = cpeValue(parts.Part)
	parts.Vendor = cpeValue(parts.Vendor)
	parts.Product = cpeValue(parts.Product)
	parts.Version = cpeValue(parts.Version)
	return parts
}

func cpeValue(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	switch value {
	case "*", "-":
		return ""
	}
	replacer := strings.NewReplacer(
		`\%`, "%", `\!`, "!", `\"`, `"`, `\#`, "#", `\$`, "$", `\'`, "'",
		`\(`, "(", `\)`, ")", `\*`, "*", `\+`, "+", `\,`, ",", `\/`, "/",
		`\:`, ":", `\;`, ";", `\<`, "<", `\=`, "=", `\>`, ">", `\?`, "?",
		`\@`, "@", `\[`, "[", `\\`, `\`, `\]`, "]", `\^`, "^", "\\`", "`",
		`\{`, "{", `\|`, "|", `\}`, "}", `\~`, "~", `\_`, "_", `\-`, "-", `\.`, ".",
	)
	return replacer.Replace(value)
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
