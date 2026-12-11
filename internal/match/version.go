package match

import (
	"strings"
	"unicode"

	"github.com/astr4liteEx/sources/internal/records"
)

// VersionInCycle reports whether subject belongs to a source release cycle.
// Comparison is component-wise, so 8.5.62 is in 8.5 but not in 8.50, and 9.0
// is not in 8.5. A cycle may not be more specific than the subject.
func VersionInCycle(subject, cycle string) bool {
	subject = cleanVersion(subject)
	cycle = cleanVersion(cycle)
	if subject == "" || cycle == "" {
		return false
	}
	if subject == cycle {
		return true
	}
	subjectParts := versionParts(subject)
	cycleParts := versionParts(cycle)
	if len(cycleParts) == 0 || len(cycleParts) > len(subjectParts) {
		return false
	}
	for i := range cycleParts {
		if !strings.EqualFold(subjectParts[i], cycleParts[i]) {
			return false
		}
	}
	return true
}

func cleanVersion(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	value = strings.TrimPrefix(value, "v")
	return value
}

func versionParts(value string) []string {
	return strings.FieldsFunc(cleanVersion(value), func(r rune) bool {
		return !(unicode.IsLetter(r) || unicode.IsDigit(r))
	})
}

// versionState is the identity result of comparing the subject's installed
// version or release with the source entity's release or version.
type versionState struct {
	Compatible  bool
	Constrained bool
	Granularity string
}

func compareVersion(subject records.Subject, entity records.SourceEntity) versionState {
	terms := SubjectTermsOf(subject)
	entityVersion := strings.TrimSpace(entity.Version)
	entityRelease := strings.TrimSpace(entity.Release)
	subjectVersions := []string{terms.Version, terms.Release}
	if entityRelease != "" {
		for _, candidate := range subjectVersions {
			if candidate != "" && VersionInCycle(candidate, entityRelease) {
				granularity := "release"
				if strings.EqualFold(candidate, entityRelease) {
					granularity = "release"
				}
				if terms.Version != "" && entityVersion != "" && strings.EqualFold(terms.Version, entityVersion) {
					granularity = "version"
				}
				return versionState{Compatible: true, Constrained: true, Granularity: granularity}
			}
		}
		if terms.Version == "" && terms.Release == "" {
			return versionState{Constrained: true, Granularity: "product"}
		}
		return versionState{Constrained: true, Granularity: "product"}
	}
	if entityVersion != "" {
		for _, candidate := range subjectVersions {
			if candidate != "" && strings.EqualFold(candidate, entityVersion) {
				return versionState{Compatible: true, Constrained: true, Granularity: "version"}
			}
		}
		if entity.EntityKind == "release" && terms.Version != "" &&
			VersionInCycle(terms.Version, entityVersion) {
			return versionState{Compatible: true, Constrained: true, Granularity: "release"}
		}
		if terms.Version == "" && terms.Release == "" {
			return versionState{Constrained: true, Granularity: "product"}
		}
		return versionState{Constrained: true, Granularity: "product"}
	}
	return versionState{Compatible: true, Constrained: false, Granularity: "product"}
}
