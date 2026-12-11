package match

import (
	"regexp"
	"strconv"
	"strings"

	goversion "github.com/hashicorp/go-version"

	"github.com/astr4liteEx/sources/internal/records"
)

// VersionInCycle reports whether subject belongs to a source release cycle.
// A standard semantic version is compared by its parsed core; a simple
// numeric version with an optional vendor letter suffix falls back to the
// component rule, so 8.5.62 is in 8.5 but not in 8.50, and 9.0 is not in 8.5.
// A cycle may not be more specific than the subject. A distro epoch is
// packaging, so it is removed before the cycle comparison. A form outside the
// declared grammar is not in the cycle; it is never ordered by a guess.
func VersionInCycle(subject, cycle string) bool {
	subject, subjectOK := cleanVersion(subject)
	cycle, cycleOK := cleanVersion(cycle)
	if !subjectOK || !cycleOK {
		return false
	}
	if subject == cycle {
		return true
	}
	if subjectVersion, err := goversion.NewSemver(subject); err == nil {
		if cycleVersion, err := goversion.NewSemver(cycle); err == nil {
			return semverInCycle(subject, cycle, subjectVersion, cycleVersion)
		}
	}
	subjectParts, subjectOK := parseSimpleVersion(subject)
	cycleParts, cycleOK := parseSimpleVersion(cycle)
	if !subjectOK || !cycleOK {
		return false
	}
	return simpleInCycle(subjectParts, cycleParts)
}

// cleanVersion lowercases a version, drops one leading v and an optional
// numeric distro epoch. A colon outside the epoch position is unsupported.
func cleanVersion(value string) (string, bool) {
	value = strings.ToLower(strings.TrimSpace(value))
	value = strings.TrimPrefix(value, "v")
	colon := strings.IndexByte(value, ':')
	if colon < 0 {
		return value, value != ""
	}
	if colon == 0 || colon == len(value)-1 || strings.Contains(value[colon+1:], ":") {
		return "", false
	}
	if _, err := strconv.ParseUint(value[:colon], 10, 64); err != nil {
		return "", false
	}
	rest := value[colon+1:]
	return rest, rest != ""
}

// semverInCycle compares the constituent core segments the author wrote,
// not the parser's zero padding, and treats a named pre-release as more
// specific than the release it precedes.
func semverInCycle(subjectText, cycleText string, subject, cycle *goversion.Version) bool {
	subjectSegments := subject.Segments()
	cycleSegments := cycle.Segments()
	subjectCount := coreSegmentCount(subjectText)
	cycleCount := coreSegmentCount(cycleText)
	if cycleCount > subjectCount {
		return false
	}
	for i := 0; i < cycleCount; i++ {
		if subjectSegments[i] != cycleSegments[i] {
			return false
		}
	}
	return cycle.Prerelease() == "" || subject.Prerelease() == cycle.Prerelease()
}

func coreSegmentCount(value string) int {
	core := value
	if end := strings.IndexAny(core, "-+"); end >= 0 {
		core = core[:end]
	}
	return strings.Count(core, ".") + 1
}

var simpleVersion = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)*)([A-Za-z])?$`)

type simpleVersionParts struct {
	numbers []string
	suffix  string
}

func parseSimpleVersion(value string) (simpleVersionParts, bool) {
	match := simpleVersion.FindStringSubmatch(value)
	if match == nil {
		return simpleVersionParts{}, false
	}
	return simpleVersionParts{numbers: strings.Split(match[1], "."), suffix: match[2]}, true
}

func simpleInCycle(subject, cycle simpleVersionParts) bool {
	if len(cycle.numbers) > len(subject.numbers) {
		return false
	}
	for i, number := range cycle.numbers {
		if compareNumberPart(subject.numbers[i], number) != 0 {
			return false
		}
	}
	return cycle.suffix == "" || subject.suffix == cycle.suffix
}

func compareNumberPart(a, b string) int {
	a = strings.TrimLeft(a, "0")
	b = strings.TrimLeft(b, "0")
	if len(a) != len(b) {
		if len(a) < len(b) {
			return -1
		}
		return 1
	}
	return strings.Compare(a, b)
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
