package match

import (
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"sort"
	"strconv"
	"time"

	"github.com/astr4liteEx/sources/internal/jsonx"
	"github.com/astr4liteEx/sources/internal/records"
	"github.com/astr4liteEx/sources/internal/source"
	"github.com/astr4liteEx/sources/internal/store"
)

// ApplyOptions selects the subject and, optionally, one source release to
// evaluate. Empty SourceReleaseID evaluates the latest enabled release of
// every source.
type ApplyOptions struct {
	SubjectID       string
	SourceReleaseID string
	Now             time.Time
}

// Apply evaluates one subject against stored source entities and appends
// proposed matches. A manual confirmation or rejection stays authoritative
// until the subject revision or source release changes; a changed subject or
// release marks the manual decision stale and proposes fresh candidates. It
// never confirms anything itself.
func Apply(ctx context.Context, s *store.Store, opt ApplyOptions) ([]*records.Match, error) {
	subject, err := s.Subject(ctx, opt.SubjectID)
	if err != nil {
		return nil, err
	}
	aliases, err := s.ActiveAliases(ctx, subject.ID)
	if err != nil {
		return nil, err
	}
	releases, err := s.SourceReleases(ctx)
	if err != nil {
		return nil, err
	}
	allEntities, err := s.SourceEntities(ctx, "")
	if err != nil {
		return nil, err
	}
	entityRelease := map[string]string{}
	for _, entity := range allEntities {
		entityRelease[entity.ID] = entity.SourceReleaseID
	}
	selected := selectReleases(releases, opt.SourceReleaseID)
	previous, err := s.Matches(ctx, store.MatchQuery{SubjectID: subject.ID, Current: true})
	if err != nil {
		return nil, err
	}
	now := opt.Now.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}
	var out []*records.Match
	seen := map[string]bool{}
	add := func(match *records.Match) {
		if match == nil || seen[match.ID] {
			return
		}
		seen[match.ID] = true
		out = append(out, match)
	}
	for i := range previous {
		prev := &previous[i]
		releaseID := matchRelease(*prev, entityRelease)
		if releaseID == "" {
			continue
		}
		if _, ok := selected[releaseID]; ok {
			continue
		}
		add(staleMatch(prev, "source_release_changed", now))
	}
	releaseIDs := make([]string, 0, len(selected))
	for releaseID := range selected {
		releaseIDs = append(releaseIDs, releaseID)
	}
	sort.Strings(releaseIDs)
	for _, releaseID := range releaseIDs {
		release := selected[releaseID]
		var entities []records.SourceEntity
		entityByID := map[string]records.SourceEntity{}
		for _, entity := range allEntities {
			if entity.SourceReleaseID == releaseID {
				entities = append(entities, entity)
				entityByID[entity.ID] = entity
			}
		}
		sort.Slice(entities, func(i, j int) bool { return entities[i].ID < entities[j].ID })
		var forRelease []*records.Match
		for i := range previous {
			if matchRelease(previous[i], entityRelease) == releaseID {
				forRelease = append(forRelease, &previous[i])
			}
		}
		var manual *records.Match
		var previousEval *records.Match
		for _, match := range forRelease {
			if match.Status == "stale" {
				continue
			}
			if match.Override != nil {
				if manual == nil {
					manual = match
				}
				continue
			}
			if previousEval == nil {
				previousEval = match
			}
		}
		if manual != nil {
			if manual.SubjectRevision != subject.Revision {
				add(staleMatch(manual, "subject_revision_changed", now))
				manual = nil
			} else if _, ok := entityByID[manual.SourceEntityID]; !ok {
				add(staleMatch(manual, "source_release_changed", now))
				manual = nil
			}
		}
		if manual != nil && (manual.Status == "confirmed" || manual.Status == "rejected") {
			continue
		}
		draft := Evaluate(*subject, aliases, entities)
		if draft == nil {
			if previousEval != nil {
				add(staleMatch(previousEval, "no_candidate", now))
			}
			continue
		}
		key, err := ReevaluationKey(*subject, release, entities, aliases)
		if err != nil {
			return nil, err
		}
		if previousEval != nil {
			if previousEval.ReEvaluationKey == key && previousEval.SourceEntityID == draft.EntityID &&
				previousEval.Tier == draft.Tier && previousEval.Status == draft.Status {
				continue
			}
			if previousEval.Status == "confirmed" && previousEval.SourceEntityID == draft.EntityID &&
				previousEval.Tier <= draft.Tier {
				continue
			}
		}
		supersedes := ""
		if previousEval != nil {
			supersedes = previousEval.ID
		}
		match, err := buildMatch(*subject, release, draft, key, supersedes, now)
		if err != nil {
			return nil, err
		}
		add(match)
	}
	if len(out) == 0 {
		return nil, nil
	}
	batch := make([]any, 0, len(out))
	for _, match := range out {
		batch = append(batch, match)
	}
	if err := s.PutRecords(ctx, batch); err != nil {
		return nil, err
	}
	return out, nil
}

func selectReleases(releases []records.SourceRelease, only string) map[string]records.SourceRelease {
	selected := map[string]records.SourceRelease{}
	if only != "" {
		for _, release := range releases {
			if release.ID == only {
				selected[only] = release
			}
		}
		return selected
	}
	for _, release := range releases {
		if release.Enabled != nil && !*release.Enabled {
			continue
		}
		current, ok := selected[release.SourceID]
		if !ok || release.InstalledAt > current.InstalledAt ||
			(release.InstalledAt == current.InstalledAt && release.ID > current.ID) {
			selected[release.SourceID] = release
		}
	}
	out := map[string]records.SourceRelease{}
	for _, release := range selected {
		out[release.ID] = release
	}
	return out
}

func matchRelease(match records.Match, entityRelease map[string]string) string {
	if value, ok := match.Extra["x-source_release_id"]; ok {
		var id string
		if err := json.Unmarshal(value, &id); err == nil && id != "" {
			return id
		}
	}
	if value, ok := entityRelease[match.SourceEntityID]; ok {
		return value
	}
	return ""
}

func staleMatch(previous *records.Match, reason string, now time.Time) *records.Match {
	if previous.Status == "stale" {
		return nil
	}
	copy := *previous
	copy.SchemaVersion = 1
	copy.ID = source.ID("mat-", previous.ID, "stale", reason)
	copy.Status = "stale"
	copy.Supersedes = previous.ID
	copy.Reasons = uniqueSorted(append(append([]string{}, previous.Reasons...), reason))
	if copy.Override != nil {
		override := *copy.Override
		copy.Override = &override
	}
	copy.Extra = cloneExtra(previous.Extra)
	return &copy
}

func buildMatch(subject records.Subject, release records.SourceRelease, draft *Draft, key, supersedes string, now time.Time) (*records.Match, error) {
	match := &records.Match{
		Kind:            records.KindMatch,
		SchemaVersion:   1,
		SubjectID:       subject.ID,
		SubjectRevision: subject.Revision,
		SourceEntityID:  draft.EntityID,
		Tier:            draft.Tier,
		Method:          draft.Method,
		Confidence:      draft.Confidence,
		Status:          draft.Status,
		Granularity:     draft.Granularity,
		Reasons:         append([]string{}, draft.Reasons...),
		Evidence:        draft.Evidence,
		ReEvaluationKey: key,
		Supersedes:      supersedes,
		Extra:           map[string]jsontext.Value{},
	}
	setExtra(match.Extra, "x-source_release_id", release.ID)
	if len(draft.CandidateIDs) > 0 {
		encoded, err := json.Marshal(draft.CandidateIDs)
		if err != nil {
			return nil, err
		}
		match.Extra["x-candidates"] = jsontext.Value(encoded)
	}
	match.ID = source.ID("mat-", subject.ID, subject.Revision, release.ID, draft.EntityID,
		draft.Status, draft.Tier, draft.Reasons, draft.CandidateIDs, key, supersedes)
	return match, nil
}

func setExtra(extra map[string]jsontext.Value, name, value string) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return
	}
	extra[name] = jsontext.Value(encoded)
}

func cloneExtra(extra map[string]jsontext.Value) map[string]jsontext.Value {
	if extra == nil {
		return map[string]jsontext.Value{}
	}
	out := make(map[string]jsontext.Value, len(extra))
	for key, value := range extra {
		out[key] = jsontext.Value(append([]byte(nil), value...))
	}
	return out
}

// ReevaluationKey hashes everything that can change a proposal for one
// subject and source release: subject revision, release content, entity
// identities and active aliases.
func ReevaluationKey(subject records.Subject, release records.SourceRelease, entities []records.SourceEntity, aliases []records.SubjectAlias) (string, error) {
	type keyEntity struct {
		ID         string `json:"id"`
		Kind       string `json:"kind"`
		Name       string `json:"name"`
		Normalized string `json:"normalized_key"`
		CPE        string `json:"cpe"`
		PURL       string `json:"purl"`
		ProductID  string `json:"product_id"`
		Version    string `json:"version"`
		Release    string `json:"release"`
	}
	type keyAlias struct {
		ID         string `json:"id"`
		Alias      string `json:"alias"`
		Kind       string `json:"alias_kind"`
		Confidence string `json:"confidence"`
		Status     string `json:"status"`
	}
	entityKeys := make([]keyEntity, 0, len(entities))
	for _, entity := range entities {
		entityKeys = append(entityKeys, keyEntity{
			ID: entity.ID, Kind: entity.EntityKind, Name: entity.Name,
			Normalized: entity.NormalizedKey, CPE: entity.CPE, PURL: entity.PURL,
			ProductID: entity.ProductID, Version: entity.Version, Release: entity.Release,
		})
	}
	sort.Slice(entityKeys, func(i, j int) bool { return entityKeys[i].ID < entityKeys[j].ID })
	aliasKeys := make([]keyAlias, 0, len(aliases))
	for _, alias := range aliases {
		aliasKeys = append(aliasKeys, keyAlias{
			ID: alias.ID, Alias: alias.Alias, Kind: alias.AliasKind,
			Confidence: alias.Confidence, Status: alias.Status,
		})
	}
	sort.Slice(aliasKeys, func(i, j int) bool { return aliasKeys[i].ID < aliasKeys[j].ID })
	return jsonx.Hash(struct {
		SubjectID   string      `json:"subject_id"`
		Revision    string      `json:"revision"`
		ReleaseID   string      `json:"source_release_id"`
		ContentHash string      `json:"content_hash"`
		Entities    []keyEntity `json:"entities"`
		Aliases     []keyAlias  `json:"aliases"`
	}{
		SubjectID: subject.ID, Revision: subject.Revision,
		ReleaseID: release.ID, ContentHash: release.ContentHash,
		Entities: entityKeys, Aliases: aliasKeys,
	})
}

// ManualDecision appends a confirmed or rejected override. A rejection is a
// tier-6 record; a confirmation is a tier-0 manual record. The original
// proposal is never edited and remains in history through supersedes.
func ManualDecision(previous *records.Match, status, actor, note string, now time.Time) *records.Match {
	copy := *previous
	copy.SchemaVersion = 1
	copy.ID = source.ID("mat-", previous.ID, status, actor, note, now.UTC().Format(time.RFC3339Nano))
	copy.Supersedes = previous.ID
	copy.Override = &records.MatchOverride{Actor: actor, At: now.UTC().Format(time.RFC3339), Note: note}
	copy.Extra = cloneExtra(previous.Extra)
	switch status {
	case "confirmed":
		copy.Tier = 0
		copy.Method = "manual"
		copy.Confidence = "high"
		copy.Status = "confirmed"
		copy.Reasons = uniqueSorted(append(append([]string{}, previous.Reasons...), "manual_confirmed"))
		setExtra(copy.Extra, "x-confirmed_tier", strconv.Itoa(previous.Tier))
	case "rejected":
		copy.Tier = 6
		copy.Method = "none"
		copy.Confidence = "none"
		copy.Status = "rejected"
		copy.Reasons = uniqueSorted(append(append([]string{}, previous.Reasons...), "manual_rejected"))
		setExtra(copy.Extra, "x-rejected_tier", strconv.Itoa(previous.Tier))
	}
	return &copy
}

// ManualOverride makes a person's chosen source entity canonical for the
// subject. It is always tier 0 and records actor, time and note.
func ManualOverride(previous *records.Match, subject records.Subject, entity records.SourceEntity, actor, note string, now time.Time) *records.Match {
	terms := EntityTermsOf(entity)
	evidence := records.MatchEvidence{
		CPE: terms.CPE, PURL: terms.PURL, ProductID: terms.ID,
		Version: evidenceVersion(entity),
	}
	if subject.Identity.Edition != "" {
		evidence.Edition = subject.Identity.Edition
	}
	granularity := "product"
	if terms.Release != "" || terms.Version != "" {
		granularity = "release"
	}
	match := &records.Match{
		Kind: records.KindMatch, SchemaVersion: 1, ID: "",
		SubjectID: subject.ID, SubjectRevision: subject.Revision, SourceEntityID: entity.ID,
		Tier: 0, Method: "manual", Confidence: "high", Status: "confirmed",
		Granularity: granularity, Reasons: []string{"manual_confirmed"}, Evidence: evidence,
		Override: &records.MatchOverride{Actor: actor, At: now.UTC().Format(time.RFC3339), Note: note},
		Extra:    map[string]jsontext.Value{},
	}
	setExtra(match.Extra, "x-source_release_id", entity.SourceReleaseID)
	setExtra(match.Extra, "x-overridden_match", previous.ID)
	if previous.ReEvaluationKey != "" {
		match.ReEvaluationKey = previous.ReEvaluationKey
	}
	match.Supersedes = previous.ID
	match.ID = source.ID("mat-", subject.ID, subject.Revision, "manual", entity.ID, previous.ID, actor, note, now.UTC().Format(time.RFC3339Nano))
	return match
}

// RevisionChangedOrMissing reports whether a stored decision still speaks for
// the current subject identity and entity set.
func RevisionChangedOrMissing(previous *records.Match, subject records.Subject, entity map[string]records.SourceEntity) bool {
	if previous.SubjectRevision != subject.Revision {
		return true
	}
	_, ok := entity[previous.SourceEntityID]
	return !ok
}

// StringList decodes an x-candidates extension for display and tests.
func StringList(value jsontext.Value) []string {
	var out []string
	if len(value) == 0 {
		return nil
	}
	if err := json.Unmarshal(value, &out); err != nil {
		return nil
	}
	return out
}
