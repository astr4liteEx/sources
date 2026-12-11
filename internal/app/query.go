package app

import (
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"fmt"
	"sort"
	"time"

	"github.com/spf13/cobra"

	"github.com/astr4liteEx/chainkit/cli"
	chainrecord "github.com/astr4liteEx/chainkit/record"

	"github.com/astr4liteEx/sources/internal/match"
	"github.com/astr4liteEx/sources/internal/records"
	"github.com/astr4liteEx/sources/internal/schema"
	"github.com/astr4liteEx/sources/internal/store"
)

// queryLifecyclePredicates are the predicates assetcheck asks about. A query
// may name others, but these decide whether a source covers the answer.
var queryLifecyclePredicates = []string{"eol_date", "support_status", "release_date"}

func queryCommand() *cobra.Command {
	var offline bool
	var asOf string
	cmd := &cobra.Command{
		Use:   "query [--offline] [--as-of <time>]",
		Short: "Answer a batch of subject queries with current facts and matches",
		Long: "Read sources-subject records as queries on stdin and write one\n" +
			"sources-answer for each, preserving the query id. The command never\n" +
			"fetches: it reads the local store only. --offline makes the intent\n" +
			"explicit and reports stale or missing local data as offline instead of\n" +
			"as a fresh answer.\n\n" +
			"A query looks up a stored subject by its x-subject_id extension, by\n" +
			"its record id, or by canonical identity. A matched or stale answer\n" +
			"carries current facts; an ambiguous answer names the tied entities so\n" +
			"an interactive caller can ask a person.",
		Annotations: map[string]string{
			cli.InputAnnotation:  "jsonl/sources-subject",
			cli.OutputAnnotation: "records",
			cli.RolesAnnotation:  chainrecord.RoleSource,
			cli.EmitsAnnotation:  records.KindAnswer + "," + chainrecord.KindProblem,
		},
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openStore(cmd, false)
			if err != nil {
				return cli.Exit(cli.ExitUnavailable, err)
			}
			defer s.Close()
			out := cli.NewOutput(cmd.OutOrStdout(), cmd.ErrOrStderr(), "sources")
			now := time.Now().UTC()
			cutoff := now.Format(time.RFC3339)
			if asOf != "" {
				if _, ok := schema.TimeValue(asOf); !ok {
					return cli.Usagef("--as-of must be YYYY-MM-DD or an RFC 3339 UTC timestamp")
				}
				cutoff = asOf
			}
			for rec, readErr := range chainrecord.Records(cmd.InOrStdin()) {
				if readErr != nil {
					if err := out.Errorf("-", "input", rec.Line, "%v", readErr); err != nil {
						return cli.Exit(cli.ExitUnavailable, err)
					}
					continue
				}
				var query records.Subject
				if err := rec.Decode(&query, schema.RecordVersion); err != nil {
					answer := errorAnswer(queryID(rec.Raw), now, fmt.Sprintf("query is not readable: %v", err))
					if err := out.Write(answer); err != nil {
						return cli.Exit(cli.ExitUnavailable, err)
					}
					if err := out.Errorf("-", "query", rec.Line, "query %s is not readable: %v", answer.ID, err); err != nil {
						return cli.Exit(cli.ExitUnavailable, err)
					}
					continue
				}
				if query.Kind != records.KindSubject {
					answer := errorAnswer(query.ID, now, "query must be a sources-subject record")
					if err := out.Write(answer); err != nil {
						return cli.Exit(cli.ExitUnavailable, err)
					}
					if err := out.Errorf("-", "query", rec.Line, "query %s is not a sources-subject record", answer.ID); err != nil {
						return cli.Exit(cli.ExitUnavailable, err)
					}
					continue
				}
				answer, err := answerQuery(cmd.Context(), s, &query, now, cutoff, offline)
				if err != nil {
					answer = errorAnswer(query.ID, now, err.Error())
				}
				if err := out.Write(answer); err != nil {
					return cli.Exit(cli.ExitUnavailable, err)
				}
			}
			if out.Errors() > 0 {
				return cli.ErrProblems
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&offline, "offline", false, "answer from local data only and mark stale or missing data offline")
	cmd.Flags().StringVar(&asOf, "as-of", "", "answer as of YYYY-MM-DD or RFC 3339 using stored facts")
	return cmd
}

func queryID(raw []byte) string {
	var head struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(raw, &head) == nil && head.ID != "" {
		return head.ID
	}
	return "query-unknown"
}

func errorAnswer(id string, now time.Time, reason string) *records.Answer {
	if id == "" {
		id = "query-unknown"
	}
	return &records.Answer{
		Kind: records.KindAnswer, SchemaVersion: schema.RecordVersion,
		ID: id, Status: "error", CheckedAt: now.UTC().Format(time.RFC3339),
		Reason: reason,
	}
}

func answerQuery(ctx context.Context, s *store.Store, query *records.Subject, now time.Time, cutoff string, offline bool) (*records.Answer, error) {
	answer := &records.Answer{
		Kind: records.KindAnswer, SchemaVersion: schema.RecordVersion,
		ID: query.ID, CheckedAt: now.UTC().Format(time.RFC3339),
	}
	for _, problem := range records.Validate(query) {
		if problem.Level == records.LevelError {
			answer.Status = "error"
			answer.Reason = fmt.Sprintf("query: %s: %s", problem.Field, problem.Message)
			return answer, nil
		}
	}
	stored, err := findSubject(ctx, s, query)
	if err != nil {
		return nil, err
	}
	if stored == nil {
		answer.Status = "unmatched"
		answer.Reason = "no stored subject matches the query identity"
		return answer, nil
	}
	answer.SubjectID = stored.ID
	answer.SubjectRevision = stored.Revision

	facts, err := s.Facts(ctx, store.FactQuery{SubjectID: stored.ID, Current: true, AsOf: cutoff})
	if err != nil {
		return nil, err
	}
	stale := false
	for i := range facts {
		fresh, err := s.FactFreshness(ctx, &facts[i], now)
		if err != nil {
			return nil, err
		}
		if fresh.RefreshDueAt != "" {
			if facts[i].Extra == nil {
				facts[i].Extra = map[string]jsontext.Value{}
			}
			marker(facts[i].Extra, "x-stale", fmt.Sprintf("%t", fresh.Stale))
			marker(facts[i].Extra, "x-refresh_due_at", quoted(fresh.RefreshDueAt))
			marker(facts[i].Extra, "x-policy_refresh_seconds", fmt.Sprintf("%d", int64(fresh.Refresh/time.Second)))
			stale = stale || fresh.Stale
		}
	}
	facts = currentLifecycleFacts(facts)
	answer.Facts = facts

	matches, err := s.Matches(ctx, store.MatchQuery{SubjectID: stored.ID, Current: true})
	if err != nil {
		return nil, err
	}
	answer.Matches = matches

	if len(facts) > 0 {
		if stale {
			answer.Status = "stale"
			answer.Reason = staleReason(facts, now)
			if offline {
				answer.Status = "offline"
				answer.Reason = "offline: " + answer.Reason
			}
		} else {
			answer.Status = "matched"
		}
		return answer, nil
	}

	candidates, err := ambiguousCandidates(ctx, s, matches)
	if err != nil {
		return nil, err
	}
	if len(candidates) > 0 {
		answer.Status = "ambiguous"
		answer.Candidates = candidates
		answer.Reason = "more than one source entity is tied; a person must choose one or override the match"
		return answer, nil
	}

	enabled, err := enabledReleaseCount(ctx, s)
	if err != nil {
		return nil, err
	}
	switch {
	case enabled == 0:
		answer.Status = "not-covered"
		answer.Reason = "no enabled source covers the requested facts"
	case offline:
		answer.Status = "offline"
		answer.Reason = "offline: no local facts are stored; refresh is disabled"
	default:
		answer.Status = "unavailable"
		answer.Reason = "an enabled source covers the query but no current local fact is stored"
	}
	return answer, nil
}

func findSubject(ctx context.Context, s *store.Store, query *records.Subject) (*records.Subject, error) {
	if id := extraString(query.Extra, "x-subject_id"); id != "" {
		if stored, err := s.Subject(ctx, id); err == nil {
			return stored, nil
		}
	}
	if stored, err := s.Subject(ctx, query.ID); err == nil {
		return stored, nil
	}
	subjects, err := s.Subjects(ctx)
	if err != nil {
		return nil, err
	}
	want := match.CanonicalKey(*query)
	for i := range subjects {
		if match.CanonicalKey(subjects[i]) == want {
			return &subjects[i], nil
		}
	}
	return nil, nil
}

func extraString(extra map[string]jsontext.Value, name string) string {
	raw, ok := extra[name]
	if !ok {
		return ""
	}
	var value string
	if json.Unmarshal(raw, &value) != nil {
		return ""
	}
	return value
}

func currentLifecycleFacts(facts []records.Fact) []records.Fact {
	out := make([]records.Fact, 0, len(facts))
	for _, fact := range facts {
		if schema.Contains(queryLifecyclePredicates, fact.Predicate) {
			out = append(out, fact)
		}
	}
	return out
}

func staleReason(facts []records.Fact, now time.Time) string {
	oldest := ""
	for _, fact := range facts {
		if fact.AsOf == "" {
			continue
		}
		if oldest == "" || fact.AsOf < oldest {
			oldest = fact.AsOf
		}
	}
	if oldest == "" {
		return "the local facts are stale past their refresh interval"
	}
	if at, ok := schema.TimeValue(oldest); ok {
		days := int(now.Sub(at).Hours() / 24)
		if days < 0 {
			days = 0
		}
		return fmt.Sprintf("the local facts are stale: asserted %s (%d days old)", oldest, days)
	}
	return "the local facts are stale: asserted " + oldest
}

func ambiguousCandidates(ctx context.Context, s *store.Store, matches []records.Match) ([]records.AnswerCandidate, error) {
	var out []records.AnswerCandidate
	for _, item := range matches {
		if item.Status != "ambiguous" {
			continue
		}
		ids := match.StringList(item.Extra["x-candidates"])
		if len(ids) == 0 && item.SourceEntityID != "" {
			ids = []string{item.SourceEntityID}
		}
		for _, id := range ids {
			entity, err := s.SourceEntity(ctx, id)
			if err != nil {
				continue
			}
			out = append(out, records.AnswerCandidate{
				EntityID: entity.ID, Name: entity.Name,
				Version: entity.Version, Release: entity.Release,
				CPE: entity.CPE, ProductID: entity.ProductID,
				MatchID: item.ID, Tier: item.Tier, Confidence: item.Confidence,
				Reasons: append([]string(nil), item.Reasons...),
			})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		if out[i].Release != out[j].Release {
			return out[i].Release < out[j].Release
		}
		return out[i].EntityID < out[j].EntityID
	})
	return out, nil
}

func enabledReleaseCount(ctx context.Context, s *store.Store) (int, error) {
	releases, err := s.SourceReleases(ctx)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, release := range releases {
		if release.Enabled != nil && *release.Enabled {
			count++
		}
	}
	return count, nil
}
