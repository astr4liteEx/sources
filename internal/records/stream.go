package records

import (
	"fmt"

	"github.com/astr4liteEx/sources/internal/schema"
)

// Stream tracks the append-only view of one input file or JSONL stream. It
// checks duplicate ids, supersedes/superseded_by links and the fact-to-match
// evidence rules that a single record cannot see.
type Stream struct {
	entries []entry
	byID    map[string]entry
}

type entry struct {
	id              string
	kind            string
	line            int
	subject         string
	subjectRevision string
	predicate       string
	sourceID        string
	sourceEntity    string
	value           any
}

// NewStream starts an empty stream.
func NewStream() *Stream { return &Stream{byID: map[string]entry{}} }

// Add indexes one validated record. Per-record problems stay with Validate;
// this only records the fields needed for cross-record checks.
func (s *Stream) Add(v any, line int) []Problem {
	e := entry{line: line, value: v}
	switch r := v.(type) {
	case *SourceDefinition:
		e.id, e.kind, e.sourceID = r.ID, r.Kind, r.SourceID
	case *SourceRelease:
		e.id, e.kind, e.sourceID = r.ID, r.Kind, r.SourceID
	case *SourceEntity:
		e.id, e.kind, e.sourceEntity = r.ID, r.Kind, r.SourceReleaseID
	case *Subject:
		e.id, e.kind = r.ID, r.Kind
	case *SubjectAlias:
		e.id, e.kind, e.subject = r.ID, r.Kind, r.SubjectID
	case *RawObservation:
		e.id, e.kind, e.sourceEntity = r.ID, r.Kind, r.SourceReleaseID
	case *Observation:
		e.id, e.kind = r.ID, r.Kind
		e.predicate, e.sourceEntity = r.Predicate, r.SourceReleaseID
	case *Fact:
		e.id, e.kind, e.subject = r.ID, r.Kind, r.SubjectID
		e.subjectRevision = r.SubjectRevision
		e.predicate, e.sourceEntity = r.Predicate, r.SourceReleaseID
	case *Match:
		e.id, e.kind, e.subject = r.ID, r.Kind, r.SubjectID
		e.subjectRevision = r.SubjectRevision
		e.sourceEntity = r.SourceEntityID
	case *Conflict:
		e.id, e.kind, e.subject = r.ID, r.Kind, r.SubjectID
		e.predicate = r.Predicate
	case *Snapshot:
		e.id, e.kind, e.sourceEntity = r.ID, r.Kind, r.SourceReleaseID
	case *IngestRun:
		e.id, e.kind, e.sourceEntity = r.ID, r.Kind, r.SourceReleaseID
	default:
		return nil
	}
	if e.id == "" {
		return nil
	}
	if _, exists := s.byID[e.id]; exists {
		return []Problem{{
			Line: line, Field: "id", Rule: RuleDuplicateID, Level: LevelError,
			Message: fmt.Sprintf("duplicate record id %q", e.id),
		}}
	}
	s.entries = append(s.entries, e)
	s.byID[e.id] = e
	return nil
}

// Finish checks references that may be forward or absent in a partial
// export. A missing supersedes target is a warning; a wrong kind, a later
// target or a mismatched subject is an error.
func (s *Stream) Finish() []Problem {
	var problems []Problem
	for _, e := range s.entries {
		problems = append(problems, s.checkLinks(e)...)
		switch r := e.value.(type) {
		case *Fact:
			problems = append(problems, s.checkFact(e, r)...)
		case *Observation:
			problems = append(problems, s.checkReleaseRef(e, "provenance.raw_observation_id", r.Provenance.RawObservationID, r.SourceReleaseID)...)
		}
	}
	return problems
}

func (s *Stream) checkLinks(e entry) []Problem {
	var problems []Problem
	switch r := e.value.(type) {
	case *SourceDefinition:
		problems = append(problems, s.supersedes(e, r.Supersedes, "source definition", func(t entry) bool { return t.sourceID == r.SourceID })...)
	case *Observation:
		problems = append(problems, s.supersedes(e, r.Supersedes, "observation", func(t entry) bool {
			return t.sourceEntity == e.sourceEntity && t.predicate == e.predicate
		})...)
	case *Fact:
		problems = append(problems, s.supersedes(e, r.Supersedes, "fact", func(t entry) bool {
			return t.subject == r.SubjectID && t.predicate == r.Predicate
		})...)
		problems = append(problems, s.supersededBy(e, r.SupersededBy, r.SubjectID, r.Predicate)...)
	case *Match:
		problems = append(problems, s.supersedes(e, r.Supersedes, "match", func(t entry) bool {
			return t.subject == r.SubjectID
		})...)
	case *Conflict:
		problems = append(problems, s.supersedes(e, r.Supersedes, "conflict", func(t entry) bool {
			return t.subject == r.SubjectID && t.predicate == r.Predicate
		})...)
	}
	return problems
}

func (s *Stream) supersedes(cur entry, targetID, label string, same func(entry) bool) []Problem {
	if targetID == "" {
		return nil
	}
	target, ok := s.byID[targetID]
	if !ok {
		return []Problem{{
			Line: cur.line, Field: "supersedes", Rule: RuleSupersedes, Level: LevelWarning,
			Message: fmt.Sprintf("%s %q is not in this input; a whole-store check verifies it", label, targetID),
		}}
	}
	if target.kind != cur.kind {
		return []Problem{{
			Line: cur.line, Field: "supersedes", Rule: RuleSupersedes, Level: LevelError,
			Message: fmt.Sprintf("names %q of kind %q, not %q", targetID, target.kind, cur.kind),
		}}
	}
	if target.line >= cur.line {
		return []Problem{{
			Line: cur.line, Field: "supersedes", Rule: RuleSupersedes, Level: LevelError,
			Message: fmt.Sprintf("must name an earlier record, not line %d", target.line),
		}}
	}
	if same != nil && !same(target) {
		return []Problem{{
			Line: cur.line, Field: "supersedes", Rule: RuleSupersedes, Level: LevelError,
			Message: "must supersede a record with the same subject and predicate",
		}}
	}
	return nil
}

func (s *Stream) supersededBy(cur entry, targetID, subject, predicate string) []Problem {
	if targetID == "" {
		return nil
	}
	target, ok := s.byID[targetID]
	if !ok {
		return []Problem{{
			Line: cur.line, Field: "superseded_by", Rule: RuleSupersedes, Level: LevelWarning,
			Message: fmt.Sprintf("fact %q is not in this input; a whole-store check verifies it", targetID),
		}}
	}
	if target.kind != KindFact {
		return []Problem{{
			Line: cur.line, Field: "superseded_by", Rule: RuleSupersedes, Level: LevelError,
			Message: fmt.Sprintf("names %q of kind %q, not a fact", targetID, target.kind),
		}}
	}
	if target.line <= cur.line {
		return []Problem{{
			Line: cur.line, Field: "superseded_by", Rule: RuleSupersedes, Level: LevelError,
			Message: "must name a later fact",
		}}
	}
	if target.subject != subject || target.predicate != predicate {
		return []Problem{{
			Line: cur.line, Field: "superseded_by", Rule: RuleSupersedes, Level: LevelError,
			Message: "must name a fact with the same subject and predicate",
		}}
	}
	return nil
}

func (s *Stream) checkFact(e entry, f *Fact) []Problem {
	var problems []Problem
	matchEntry, hasMatch := s.byID[f.MatchID]
	if hasMatch {
		if matchEntry.kind != KindMatch {
			problems = append(problems, Problem{
				Line: e.line, Field: "match_id", Rule: RuleReference, Level: LevelError,
				Message: fmt.Sprintf("%q is not a match record", f.MatchID),
			})
		} else if m, ok := matchEntry.value.(*Match); ok {
			if m.SubjectID != f.SubjectID || m.SubjectRevision != f.SubjectRevision {
				problems = append(problems, Problem{
					Line: e.line, Field: "match_id", Rule: RuleReference, Level: LevelError,
					Message: "match is for a different subject or revision",
				})
			}
			if schema.HighStakesPredicates[f.Predicate] && f.Status != "rejected" {
				if m.Status != "confirmed" && m.Tier > 2 {
					problems = append(problems, Problem{
						Line: e.line, Field: "match_id", Rule: RuleReference, Level: LevelError,
						Message: "a high-stakes fact needs a confirmed or exact match",
					})
				}
			}
			if entity, ok := s.byID[m.SourceEntityID]; ok && entity.kind == KindSourceEntity && entity.sourceEntity != f.SourceReleaseID {
				problems = append(problems, Problem{
					Line: e.line, Field: "source_release_id", Rule: RuleReference, Level: LevelError,
					Message: "does not match the source release of the matched entity",
				})
			}
		}
	}
	problems = append(problems, s.checkReleaseRef(e, "provenance.raw_observation_id", f.Provenance.RawObservationID, f.SourceReleaseID)...)
	return problems
}

func (s *Stream) checkReleaseRef(e entry, field, rawID, releaseID string) []Problem {
	if rawID == "" {
		return nil
	}
	raw, ok := s.byID[rawID]
	if !ok {
		return nil
	}
	if raw.kind != KindRawObservation {
		return []Problem{{
			Line: e.line, Field: field, Rule: RuleReference, Level: LevelError,
			Message: fmt.Sprintf("%q is not a raw observation", rawID),
		}}
	}
	if raw.sourceEntity != releaseID {
		return []Problem{{
			Line: e.line, Field: "source_release_id", Rule: RuleReference, Level: LevelError,
			Message: "does not match the raw observation's source release",
		}}
	}
	return nil
}
