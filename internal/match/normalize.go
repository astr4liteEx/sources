// Package match turns an inventory subject and a source entity into an
// explicit, reviewable match record. It never confirms a fuzzy candidate and
// never attaches a fact: every tier, confidence and reason is stored so a
// person can confirm, reject or override the proposal.
package match

import (
	"sort"
	"strings"
	"unicode"

	"github.com/astr4liteEx/sources/internal/records"
)

// Tokens lowercases a name and splits it at whitespace, punctuation and
// separators except dots. Dots stay inside a token so "8.5" is one version
// token while "9300" stays a model number.
func Tokens(value string) []string {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		return nil
	}
	fields := strings.FieldsFunc(value, func(r rune) bool {
		return !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '.')
	})
	out := make([]string, 0, len(fields))
	for _, field := range fields {
		field = strings.Trim(field, ".")
		if field != "" {
			out = append(out, field)
		}
	}
	return out
}

// Normalize joins canonical tokens with one space.
func Normalize(value string) string { return strings.Join(Tokens(value), " ") }

// VersionLike reports a token that carries version syntax rather than a model
// number. It keeps "9300" as identity and removes "8.5", "v2", "17.9.4a".
func VersionLike(token string) bool {
	if token == "" {
		return false
	}
	hasDigit, hasDot, hasLetter := false, false, false
	for _, r := range token {
		if unicode.IsDigit(r) {
			hasDigit = true
		}
		if r == '.' {
			hasDot = true
		}
		if unicode.IsLetter(r) {
			hasLetter = true
		}
	}
	if !hasDigit {
		return false
	}
	return hasDot || (hasLetter && (token[0] == 'v' || strings.ContainsAny(token, ".-_")))
}

func withoutVersionTokens(tokens []string) []string {
	out := make([]string, 0, len(tokens))
	for _, token := range tokens {
		if VersionLike(token) {
			continue
		}
		out = append(out, token)
	}
	return out
}

func uniqueSorted(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

func containsAll(have, want []string) bool {
	set := map[string]bool{}
	for _, token := range have {
		set[token] = true
	}
	for _, token := range want {
		if !set[token] {
			return false
		}
	}
	return true
}

func withoutTokens(tokens, remove []string) []string {
	drop := map[string]bool{}
	for _, token := range remove {
		drop[token] = true
	}
	out := make([]string, 0, len(tokens))
	for _, token := range tokens {
		if drop[token] {
			continue
		}
		out = append(out, token)
	}
	return out
}

func sameTokens(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

// SubjectTerms splits an inventory identity into the vendor, the product or
// model name used for identity, and the version and edition facets.
type SubjectTerms struct {
	Vendor   []string
	Target   []string
	Product  []string
	Model    []string
	Version  string
	Release  string
	Edition  string
	CPE      string
	PURL     string
	ID       string
	Backport bool
}

// SubjectTermsOf canonicalizes the inventory facets. A model is more specific
// than a product, so it is the identity name when present.
func SubjectTermsOf(subject records.Subject) SubjectTerms {
	identity := subject.Identity
	terms := SubjectTerms{
		Vendor:  Tokens(identity.Manufacturer),
		Product: Tokens(identity.Product),
		Model:   Tokens(identity.Model),
		Version: strings.TrimSpace(identity.Version),
		Release: strings.TrimSpace(identity.Release),
		Edition: strings.TrimSpace(identity.Edition),
		CPE:     strings.TrimSpace(identity.CPE),
		PURL:    strings.TrimSpace(identity.PURL),
		ID:      strings.TrimSpace(identity.ProductID),
	}
	if identity.Backported != nil {
		terms.Backport = *identity.Backported
	}
	terms.Target = terms.Model
	if len(terms.Target) == 0 {
		terms.Target = terms.Product
	}
	terms.Target = withoutTokens(terms.Target, terms.Vendor)
	if len(terms.Target) == 0 {
		terms.Target = terms.Product
	}
	return terms
}

// EntityTerms splits a source entity into its vendor, product identity and
// version facets. A normalized key such as "acme/widget" has a vendor and a
// product; "tomcat/8.5" is a product and a cycle, not a vendor and product.
type EntityTerms struct {
	Vendor  []string
	Product []string
	Version string
	Release string
	Edition string
	CPE     string
	PURL    string
	ID      string
	Kind    string
	Name    string
	Key     string
}

// EntityTermsOf canonicalizes one source entity.
func EntityTermsOf(entity records.SourceEntity) EntityTerms {
	terms := EntityTerms{
		Version: strings.TrimSpace(entity.Version),
		Release: strings.TrimSpace(entity.Release),
		CPE:     strings.TrimSpace(entity.CPE),
		PURL:    strings.TrimSpace(entity.PURL),
		ID:      strings.TrimSpace(entity.ProductID),
		Kind:    strings.TrimSpace(entity.EntityKind),
		Name:    strings.TrimSpace(entity.Name),
		Key:     strings.TrimSpace(entity.NormalizedKey),
	}
	keySegments := splitKey(entity.NormalizedKey)
	if len(keySegments) >= 2 {
		rest := strings.Join(keySegments[1:], "/")
		restTokens := Tokens(rest)
		if allVersionLike(restTokens) {
			terms.Product = Tokens(keySegments[0])
		} else {
			terms.Vendor = Tokens(keySegments[0])
			terms.Product = restTokens
		}
	} else if len(keySegments) == 1 {
		terms.Product = Tokens(keySegments[0])
	}
	if len(terms.Product) == 0 {
		terms.Product = Tokens(entity.Name)
	}
	terms.Product = withoutVersionTokens(terms.Product)
	terms.Product = withoutTokens(terms.Product, terms.Vendor)
	return terms
}

func splitKey(key string) []string {
	key = strings.Trim(strings.TrimSpace(key), "/")
	if key == "" {
		return nil
	}
	return strings.Split(key, "/")
}

func allVersionLike(tokens []string) bool {
	if len(tokens) == 0 {
		return false
	}
	for _, token := range tokens {
		if !VersionLike(token) {
			return false
		}
	}
	return true
}

// CanonicalKey is the stable identity form of a subject. It deliberately
// excludes the revision: a revision change is new evidence, not a new product.
func CanonicalKey(subject records.Subject) string {
	terms := SubjectTermsOf(subject)
	parts := []string{
		strings.Join(terms.Vendor, " "),
		strings.Join(terms.Target, " "),
		strings.ToLower(strings.TrimSpace(terms.Version)),
		strings.ToLower(strings.TrimSpace(terms.Edition)),
	}
	return strings.Join(parts, "|")
}

// Jaccard returns the token overlap of two names.
func Jaccard(left, right []string) float64 {
	if len(left) == 0 || len(right) == 0 {
		return 0
	}
	leftSet := map[string]bool{}
	for _, token := range left {
		leftSet[token] = true
	}
	rightSet := map[string]bool{}
	for _, token := range right {
		rightSet[token] = true
	}
	shared := 0
	for token := range leftSet {
		if rightSet[token] {
			shared++
		}
	}
	union := len(leftSet) + len(rightSet) - shared
	if union == 0 {
		return 0
	}
	return float64(shared) / float64(union)
}
