package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sort"
	"time"

	"github.com/astr4liteEx/sources/internal/records"
	"github.com/astr4liteEx/sources/internal/schema"
)

// FactQuery filters the append-only fact history or its current derived view.
type FactQuery struct {
	SubjectID       string
	Predicate       string
	SourceReleaseID string
	// Current selects the newest unsuperseded fact per subject and predicate.
	Current bool
	// AsOf selects current as it stood at that source assertion time. Empty
	// means now for Current and the whole history otherwise.
	AsOf string
}

type factAt struct {
	seq  int64
	fact records.Fact
	at   time.Time
}

// Facts returns facts in stored order for history, or one current fact per
// subject and predicate when Current is set. A fact superseded by a later
// fact with supersedes is omitted; the old record is never edited.
func (s *Store) Facts(ctx context.Context, query FactQuery) ([]records.Fact, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT seq, body FROM records WHERE kind=? ORDER BY seq", records.KindFact)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var all []factAt
	for rows.Next() {
		var seq int64
		var body []byte
		if err := rows.Scan(&seq, &body); err != nil {
			return nil, err
		}
		var fact records.Fact
		if err := json.Unmarshal(body, &fact); err != nil {
			return nil, err
		}
		at, _ := schema.TimeValue(fact.AsOf)
		all = append(all, factAt{seq: seq, fact: fact, at: at})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	cutoff := s.now()
	if query.AsOf != "" {
		parsed, ok := schema.TimeValue(query.AsOf)
		if !ok {
			return nil, errors.New("as_of must be YYYY-MM-DD or an RFC 3339 UTC timestamp")
		}
		cutoff = parsed
	}
	matches := func(fact records.Fact) bool {
		if query.SubjectID != "" && fact.SubjectID != query.SubjectID {
			return false
		}
		if query.Predicate != "" && fact.Predicate != query.Predicate {
			return false
		}
		if query.SourceReleaseID != "" && fact.SourceReleaseID != query.SourceReleaseID {
			return false
		}
		return true
	}
	if !query.Current {
		out := make([]records.Fact, 0, len(all))
		for _, item := range all {
			if matches(item.fact) {
				out = append(out, item.fact)
			}
		}
		return out, nil
	}
	// A successor only hides its target at or before the query time. A
	// correction asserted later does not rewrite what was current then.
	superseded := map[string]bool{}
	for _, item := range all {
		if item.fact.Supersedes == "" {
			continue
		}
		if !item.at.IsZero() && item.at.After(cutoff) {
			continue
		}
		superseded[item.fact.Supersedes] = true
	}
	best := map[string]factAt{}
	for _, item := range all {
		if !matches(item.fact) {
			continue
		}
		if !item.at.IsZero() && item.at.After(cutoff) {
			continue
		}
		if item.fact.Status == "superseded" || item.fact.Status == "rejected" || superseded[item.fact.ID] {
			continue
		}
		key := item.fact.SubjectID + "\x00" + item.fact.Predicate
		previous, ok := best[key]
		if !ok || item.at.After(previous.at) || (item.at.Equal(previous.at) && item.seq > previous.seq) {
			best[key] = item
		}
	}
	out := make([]records.Fact, 0, len(best))
	for _, item := range best {
		out = append(out, item.fact)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].SubjectID != out[j].SubjectID {
			return out[i].SubjectID < out[j].SubjectID
		}
		return out[i].Predicate < out[j].Predicate
	})
	return out, nil
}

// Fact returns one fact record, including a superseded historical record.
func (s *Store) Fact(ctx context.Context, id string) (*records.Fact, error) {
	body, ok, err := s.recordBody(ctx, records.KindFact, id)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, sql.ErrNoRows
	}
	var fact records.Fact
	if err := json.Unmarshal(body, &fact); err != nil {
		return nil, err
	}
	return &fact, nil
}
