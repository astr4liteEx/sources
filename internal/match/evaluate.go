package match

import (
	"sort"
	"strings"

	"github.com/astr4liteEx/sources/internal/records"
)

// Draft is one evaluated match before it has an id, subject revision and
// supersedes link. Apply turns it into an append-only sources-match record.
type Draft struct {
	EntityID     string
	Tier         int
	Method       string
	Confidence   string
	Status       string
	Granularity  string
	Reasons      []string
	Evidence     records.MatchEvidence
	CandidateIDs []string
}

type candidate struct {
	entity      records.SourceEntity
	tier        int
	confidence  string
	granularity string
	reasons     []string
	evidence    records.MatchEvidence
	version     versionState
}

// Evaluate proposes at most one match per source release. It never confirms:
// exact and alias results are proposed, fuzzy results stay low, and a tie is
// an ambiguous queue row. A nil draft means the release has no entities.
func Evaluate(subject records.Subject, aliases []records.SubjectAlias, entities []records.SourceEntity) *Draft {
	if len(entities) == 0 {
		return nil
	}
	terms := SubjectTermsOf(subject)
	var viable []candidate
	var rejected []candidate
	for _, entity := range entities {
		item, usable := classify(subject, terms, entity, aliases)
		if usable {
			viable = append(viable, item)
		} else if item.tier == 6 {
			rejected = append(rejected, item)
		}
	}
	if len(viable) == 0 {
		reasons := []string{"no_candidate"}
		var considered *candidate
		for i := range rejected {
			if considered == nil {
				considered = &rejected[i]
			}
			for _, reason := range rejected[i].reasons {
				if reason != "no_candidate" {
					reasons = appendUnique(reasons, reason)
				}
			}
		}
		draft := &Draft{
			Tier: 6, Method: "none", Confidence: "none", Status: "rejected",
			Granularity: "product", Reasons: uniqueSorted(reasons),
		}
		if considered != nil {
			draft.EntityID = considered.entity.ID
			draft.Evidence = considered.evidence
		}
		return draft
	}
	bestTier := 7
	for _, item := range viable {
		if item.tier < bestTier {
			bestTier = item.tier
		}
	}
	best := make([]candidate, 0, len(viable))
	for _, item := range viable {
		if item.tier == bestTier {
			best = append(best, item)
		}
	}
	best = mostSpecific(best)
	if len(best) > 1 {
		candidates := make([]string, 0, len(best))
		reasons := []string{"multiple_candidates"}
		for _, item := range best {
			candidates = append(candidates, item.entity.ID)
			for _, reason := range item.reasons {
				reasons = appendUnique(reasons, reason)
			}
		}
		sort.Strings(candidates)
		return &Draft{
			EntityID: best[0].entity.ID, Tier: 6, Method: "none", Confidence: "none",
			Status: "ambiguous", Granularity: best[0].granularity,
			Reasons: uniqueSorted(reasons), Evidence: best[0].evidence,
			CandidateIDs: candidates,
		}
	}
	item := best[0]
	status := "proposed"
	confidence := item.confidence
	if item.tier == 5 {
		status = "proposed"
		confidence = "low"
	}
	return &Draft{
		EntityID: item.entity.ID, Tier: item.tier, Method: methodForTier(item.tier),
		Confidence: confidence, Status: status, Granularity: item.granularity,
		Reasons: uniqueSorted(item.reasons), Evidence: item.evidence,
	}
}

func methodForTier(tier int) string {
	switch tier {
	case 0:
		return "manual"
	case 1:
		return "exact_identifier"
	case 2:
		return "exact_identity"
	case 3:
		return "alias"
	case 4:
		return "family"
	case 5:
		return "fuzzy"
	default:
		return "none"
	}
}

func mostSpecific(candidates []candidate) []candidate {
	rank := func(granularity string) int {
		switch granularity {
		case "version":
			return 4
		case "release":
			return 3
		case "product":
			return 2
		case "family":
			return 1
		}
		return 0
	}
	bestRank := 0
	for _, item := range candidates {
		if rank(item.granularity) > bestRank {
			bestRank = rank(item.granularity)
		}
	}
	out := make([]candidate, 0, len(candidates))
	for _, item := range candidates {
		if rank(item.granularity) == bestRank {
			out = append(out, item)
		}
	}
	return out
}

func classify(subject records.Subject, terms SubjectTerms, entity records.SourceEntity, aliases []records.SubjectAlias) (candidate, bool) {
	item := candidate{entity: entity, tier: 6}
	entityTerms := EntityTermsOf(entity)
	version := compareVersion(subject, entity)

	// Identifiers are the strongest claim. A version disagreement still
	// rejects the candidate rather than falling through to a weaker tier.
	if result := compareCPE(terms.CPE, entityTerms.CPE); result.Matched || len(result.Mismatch) > 0 {
		item.reasons = result.Mismatch
		if result.Matched {
			item.tier = 1
			item.confidence = "high"
			item.granularity = result.Granularity
			item.reasons = append(item.reasons, result.Reasons...)
			item.evidence.CPE = result.Evidence
			if version.Granularity == "release" || version.Granularity == "version" {
				item.granularity = version.Granularity
			}
			item.evidence.Version = evidenceVersion(entity)
			return item, true
		}
		return item, false
	}
	if result := comparePURL(terms.PURL, entityTerms.PURL); result.Matched || len(result.Mismatch) > 0 {
		item.reasons = result.Mismatch
		if result.Matched {
			item.tier = 1
			item.confidence = "high"
			item.granularity = result.Granularity
			item.reasons = append(item.reasons, result.Reasons...)
			item.evidence.PURL = result.Evidence
			if version.Granularity == "release" || version.Granularity == "version" {
				item.granularity = version.Granularity
			}
			item.evidence.Version = evidenceVersion(entity)
			return item, true
		}
		return item, false
	}
	if terms.ID != "" && entityTerms.ID != "" && strings.EqualFold(terms.ID, entityTerms.ID) {
		item.tier = 1
		item.confidence = "high"
		item.granularity = version.Granularity
		if !version.Constrained {
			item.granularity = "product"
		}
		item.reasons = []string{"product_id_exact"}
		item.evidence.ProductID = terms.ID
		item.evidence.Version = evidenceVersion(entity)
		return item, true
	}

	identityExact, vendorExact := identityEqual(terms, entityTerms)
	if identityExact {
		if vendorExact {
			item.reasons = []string{"vendor_product_exact"}
		} else {
			item.reasons = []string{"normalized_identity_exact"}
		}
		if !version.Compatible {
			item.reasons = append(item.reasons, "version_mismatch")
			return item, false
		}
		item.tier = 2
		item.confidence = "medium"
		item.granularity = version.Granularity
		if version.Compatible && version.Constrained {
			item.confidence = "high"
		}
		if !version.Constrained {
			item.granularity = "product"
		}
		item.evidence.Version = evidenceVersion(entity)
		if terms.Edition != "" {
			item.evidence.Edition = terms.Edition
		}
		return item, true
	}

	if alias, matched := aliasMatch(terms, entityTerms, entity, aliases); matched {
		item.reasons = []string{aliasReason(alias)}
		if !version.Compatible {
			item.reasons = append(item.reasons, "version_mismatch")
			return item, false
		}
		item.tier = 3
		item.confidence = aliasConfidence(alias)
		item.granularity = version.Granularity
		if !version.Constrained {
			item.granularity = "product"
		}
		item.evidence.Alias = alias.Alias
		item.evidence.Version = evidenceVersion(entity)
		return item, true
	}

	if family, matched := familyMatch(terms, entityTerms, entity); matched {
		item.tier = 4
		item.confidence = "low"
		item.granularity = "family"
		item.reasons = []string{"family_containment"}
		if family != "" {
			item.evidence.Alias = family
		}
		return item, true
	}

	entityTokens := entityTerms.Product
	if len(entityTokens) == 0 {
		entityTokens = withoutVersionTokens(append(Tokens(entity.Name), Tokens(entity.NormalizedKey)...))
	}
	if len(entityTerms.Vendor) == 0 && len(terms.Vendor) > 0 {
		entityTokens = withoutTokens(entityTokens, terms.Vendor)
	}
	score := Jaccard(terms.Target, entityTokens)
	if score >= 0.6 && sharedTokens(terms.Target, entityTokens) >= 2 {
		item.tier = 5
		item.confidence = "low"
		item.granularity = "product"
		item.reasons = []string{"fuzzy_tokens"}
		if !version.Compatible && version.Constrained {
			item.reasons = append(item.reasons, "version_mismatch")
		}
		item.evidence.Version = evidenceVersion(entity)
		return item, true
	}
	return item, false
}

func identityEqual(terms SubjectTerms, entity EntityTerms) (exact, vendorExact bool) {
	if len(terms.Target) == 0 || len(entity.Product) == 0 {
		return false, false
	}
	entityProduct := entity.Product
	if len(entity.Vendor) == 0 && len(terms.Vendor) > 0 {
		entityProduct = withoutTokens(entityProduct, terms.Vendor)
	}
	if !sameTokens(terms.Target, entityProduct) {
		return false, false
	}
	if len(entity.Vendor) == 0 || len(terms.Vendor) == 0 {
		return true, false
	}
	if !sameTokens(terms.Vendor, entity.Vendor) {
		return false, false
	}
	return true, true
}

func aliasMatch(terms SubjectTerms, entity EntityTerms, raw records.SourceEntity, aliases []records.SubjectAlias) (records.SubjectAlias, bool) {
	for _, alias := range aliases {
		if alias.Status != "active" {
			continue
		}
		value := strings.TrimSpace(alias.Alias)
		if value == "" {
			continue
		}
		switch alias.AliasKind {
		case "cpe":
			if result := compareCPE(value, raw.CPE); result.Matched {
				return alias, true
			}
		case "purl":
			if result := comparePURL(value, raw.PURL); result.Matched {
				return alias, true
			}
		}
		if entity.ID != "" && strings.EqualFold(value, entity.ID) {
			return alias, true
		}
		aliasTokens := Tokens(value)
		if len(aliasTokens) == 0 {
			continue
		}
		entityTokens := append(Tokens(raw.Name), Tokens(raw.NormalizedKey)...)
		entityTokens = withoutVersionTokens(entityTokens)
		productTokens := append([]string{}, entity.Product...)
		if len(entity.Vendor) > 0 {
			productTokens = append(productTokens, entity.Vendor...)
		}
		if sameTokens(aliasTokens, productTokens) || sameTokens(aliasTokens, entityTokens) {
			return alias, true
		}
	}
	return records.SubjectAlias{}, false
}

func aliasReason(alias records.SubjectAlias) string {
	if alias.Confidence == "high" {
		return "alias_confirmed"
	}
	return "alias_local"
}

func aliasConfidence(alias records.SubjectAlias) string {
	switch alias.Confidence {
	case "high":
		return "high"
	case "medium":
		return "medium"
	case "low":
		return "low"
	default:
		return "low"
	}
}

func familyMatch(terms SubjectTerms, entity EntityTerms, raw records.SourceEntity) (string, bool) {
	isFamily := entity.Kind == "series"
	for _, token := range Tokens(raw.Name) {
		if token == "series" || token == "family" {
			isFamily = true
		}
	}
	for _, token := range Tokens(raw.NormalizedKey) {
		if token == "series" || token == "family" {
			isFamily = true
		}
	}
	if !isFamily || len(terms.Target) == 0 {
		return "", false
	}
	entityTokens := append(Tokens(raw.Name), Tokens(raw.NormalizedKey)...)
	entityTokens = withoutVersionTokens(entityTokens)
	if containsAll(entityTokens, terms.Target) {
		return raw.Name, true
	}
	return "", false
}

func sharedTokens(left, right []string) int {
	set := map[string]bool{}
	for _, token := range right {
		set[token] = true
	}
	shared := 0
	for _, token := range left {
		if set[token] {
			shared++
		}
	}
	return shared
}

func evidenceVersion(entity records.SourceEntity) string {
	if strings.TrimSpace(entity.Release) != "" {
		return entity.Release
	}
	return entity.Version
}

func appendUnique(values []string, add string) []string {
	for _, value := range values {
		if value == add {
			return values
		}
	}
	return append(values, add)
}
