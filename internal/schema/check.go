package schema

import (
	"net"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	idPattern       = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{2,95}$`)
	versionPattern  = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(?:[-+][0-9A-Za-z.-]+)?$`)
	tagPattern      = regexp.MustCompile(`^[a-z][a-z0-9-]*:[a-z0-9][a-z0-9._-]*$`)
	inputName       = regexp.MustCompile(`^[a-z][a-z0-9_]{1,31}$`)
	envName         = regexp.MustCompile(`^[A-Z][A-Z0-9_]{2,63}$`)
	headerName      = regexp.MustCompile(`^[A-Za-z0-9!#$%&'*+.^_` + "`" + `|~-]+$`)
	cvePattern      = regexp.MustCompile(`^CVE-[0-9]{4}-[0-9]{4,}$`)
	secretAssign    = regexp.MustCompile(`(?i)(api[_-]?key|access[_-]?token|auth[_-]?token|client[_-]?secret|token|secret|password)\s*["']?\s*[:=]\s*["']?[A-Za-z0-9_./+=-]{16,}`)
	secretToken     = regexp.MustCompile(`(?:ghp_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|sk-[A-Za-z0-9]{20,}|AKIA[0-9A-Z]{16}|xox[baprs]-[A-Za-z0-9-]{10,}|-----BEGIN [A-Z ]*PRIVATE KEY-----)`)
	placeholder     = regexp.MustCompile(`\{([a-z][a-z0-9_]*)\}`)
	sha256Pattern   = regexp.MustCompile(`^[0-9a-f]{64}$`)
	contentHashExpr = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
)

// ValidID reports whether s is a local record, source or fixture identifier.
func ValidID(s string) bool { return idPattern.MatchString(s) }

// ValidVersion reports whether s is a simple semantic version for a pack or
// source definition.
func ValidVersion(s string) bool { return versionPattern.MatchString(s) }

// ValidTag reports whether s is a namespaced selection tag.
func ValidTag(s string) bool { return tagPattern.MatchString(s) }

// ValidInputName reports whether s is a declared input name.
func ValidInputName(s string) bool { return inputName.MatchString(s) }

// ValidEnvName reports whether s looks like an environment variable name.
func ValidEnvName(s string) bool { return envName.MatchString(s) }

// ValidHeaderName reports an HTTP token header name.
func ValidHeaderName(s string) bool { return headerName.MatchString(s) }

// ValidSHA256 reports a bare lowercase SHA-256 hex digest.
func ValidSHA256(s string) bool { return sha256Pattern.MatchString(s) }

// ValidContentHash reports the sha256:<hex> form used by installed releases.
func ValidContentHash(s string) bool { return contentHashExpr.MatchString(s) }

// ValidCVE reports a CVE identifier.
func ValidCVE(s string) bool { return cvePattern.MatchString(s) }

// ValidCPE accepts the 2.2 and 2.3 forms used by inventory tools.
func ValidCPE(s string) bool {
	if strings.HasPrefix(s, "cpe:/") {
		return strings.Count(s, ":") >= 3 && !strings.ContainsAny(s, " \t\r\n")
	}
	if strings.HasPrefix(s, "cpe:2.3:") {
		// The API feeds often use the short formatted string with only
		// part, vendor and product; a full 13-component string also passes.
		return strings.Count(s, ":") >= 4 && !strings.ContainsAny(s, " \t\r\n")
	}
	return false
}

// ValidPURL accepts a package URL with a type and name.
func ValidPURL(s string) bool {
	if !strings.HasPrefix(s, "pkg:") || strings.ContainsAny(s, " \t\r\n") {
		return false
	}
	rest := strings.TrimPrefix(s, "pkg:")
	typ, name, ok := strings.Cut(rest, "/")
	return ok && typ != "" && name != ""
}

// SecretText reports whether text contains a likely secret value. It is a
// guard for packs, fixtures and records, not a complete secret scanner.
func SecretText(text string) bool {
	return secretAssign.MatchString(text) || secretToken.MatchString(text)
}

// SafeURL checks a source URL: HTTPS, a host, no userinfo and no literal
// private, loopback, link-local, multicast or unspecified address. DNS is not
// resolved here; the fetch step must re-check after resolution.
func SafeURL(raw string) bool {
	if raw == "" || strings.ContainsAny(raw, "\r\n\t ") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
			ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
			return false
		}
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return false
		}
	}
	return true
}

// ValidTime reports an RFC 3339 UTC timestamp. A trailing Z is required so a
// source record cannot quietly carry an offset.
func ValidTime(s string) bool {
	if s == "" || !strings.HasSuffix(s, "Z") {
		return false
	}
	_, err := time.Parse(time.RFC3339, s)
	return err == nil
}

// ValidDate reports a calendar date in YYYY-MM-DD form.
func ValidDate(s string) bool {
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

// ValidDateOrTime accepts either a source assertion date or an RFC 3339 UTC
// timestamp.
func ValidDateOrTime(s string) bool { return ValidDate(s) || ValidTime(s) }

// TimeValue parses a date or timestamp, treating a date as midnight UTC.
func TimeValue(s string) (time.Time, bool) {
	if ValidDate(s) {
		t, err := time.Parse("2006-01-02", s)
		return t, err == nil
	}
	if ValidTime(s) {
		t, err := time.Parse(time.RFC3339, s)
		return t, err == nil
	}
	return time.Time{}, false
}

// RelativePath reports a clean relative fixture path that cannot leave the
// pack directory.
func RelativePath(s string) bool {
	if s == "" || strings.ContainsAny(s, "\\\x00") || strings.HasPrefix(s, "/") {
		return false
	}
	cleaned := path.Clean(s)
	return cleaned == s && cleaned != "." && cleaned != ".." && !strings.HasPrefix(cleaned, "../")
}

// JSONPointer reports a JSON Pointer subset: empty only when allowed, or a
// path beginning with "/" and using valid ~ escapes.
func JSONPointer(s string, allowEmpty bool) bool {
	if s == "" {
		return allowEmpty
	}
	if !strings.HasPrefix(s, "/") {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] == '~' {
			if i+1 >= len(s) || (s[i+1] != '0' && s[i+1] != '1') {
				return false
			}
			i++
		}
	}
	return true
}

// Placeholders returns the {name} placeholders in a request URL.
func Placeholders(s string) []string {
	matches := placeholder.FindAllStringSubmatch(s, -1)
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		out = append(out, m[1])
	}
	return out
}

// Contains reports whether values contains want.
func Contains(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}
