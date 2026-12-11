# Matching, aliases and manual decisions

Matching answers one narrow question: does this source entity denote the same
product, release or version as this inventory subject? It does not decide
support, attach a fact or write the inventory. A match is a record with a
tier, confidence, status and reasons, not a boolean.

## Subjects and revisions

assetlist supplies a subject as an opaque `sources-subject` record: an id, a
revision and identity facets (manufacturer, model, product, version, edition,
build, CPE, PURL, product id, release, backported). The source platform never
opens the inventory and never stores a hostname, asset path or report path.

`sources subject put <file.jsonl>` stores the current snapshot. A different
revision is history: the previous row moves to the local `subject_history`
table and the current row is replaced. The same revision with different
content is refused, so a revision is not silently rewritten. This local
history is store schema version 2; the wire record `sources-subject` stays
version 1. `subject show` adds the derived `x-canonical_key` used for identity
comparison.

## Aliases

An alias is an append-only `sources-subject-alias` record with a kind
(`scanner`, `old_name`, `vendor`, `cpe`, `purl`, `manual`), provenance,
confidence, actor and status. `sources alias withdraw` writes a new record with
status `withdrawn`; the earlier active row stays in history and the active view
drops the subject/kind/text key. Adding or withdrawing an alias re-evaluates
its subject.

## Tiers, confidence and reasons

| Tier | Method | Confidence | When it is proposed |
| --- | --- | --- | --- |
| 0 | `manual` | high | A person confirmed or overrode the candidate. Actor and time are required. |
| 1 | `exact_identifier` | high | Same CPE, PURL or product id after canonical CPE 2.2/2.3 and PURL comparison. The CPE key is chainkit/cpe's one rule, `part:vendor:product`, ignoring version and qualifiers; a wildcard, an address or a malformed name has no key. |
| 2 | `exact_identity` | high/medium | Normalized vendor plus product/model identity, with a compatible version or release cycle. |
| 3 | `alias` | alias confidence | An active subject alias names the source entity. |
| 4 | `family` | low | A series/family entity contains the subject model; family-granularity facts only. |
| 5 | `fuzzy` | low | Normalized token overlap of at least 0.6. Queue only; never auto-confirmed. |
| 6 | `none` | none | `ambiguous` with `multiple_candidates`, or `rejected` with `no_candidate`/`manual_rejected`. |

Reason codes are closed: `cpe_exact`, `purl_exact`, `product_id_exact`,
`vendor_product_exact`, `normalized_identity_exact`, `alias_confirmed`,
`alias_local`, `alias_community`, `family_containment`, `fuzzy_tokens`,
`manual_confirmed`, `manual_rejected`, `multiple_candidates`, `no_candidate`,
`version_mismatch`, `edition_mismatch`, `source_release_changed` and
`subject_revision_changed`. Every match carries at least one.

Version comparison is component-wise. A standard semantic version is parsed
with `hashicorp/go-version`; a distro epoch (`2:1.0`) is packaging and is
removed before the cycle test; a simple numeric version with one vendor letter
suffix (`1.0.2f`) uses the run fallback. Any other form is outside the grammar
and is not in the cycle, so the match is rejected or left for review rather
than ordered by a guess. `8.5.62` belongs to cycle `8.5`, not `8.50`, and `9.0`
does not belong to `8.5`. A version-specific entity that does not contain the
installed version is rejected with `version_mismatch`, not quietly attached to
the product. The same representative table is in `testdata/versions/s12.json`
and is run by `TestRepresentativeVersionTable`.

## What matching never does

- It never confirms a proposal. `sources match subject` stores `proposed`
  matches (including exact identifier and exact identity) and exits; a person
  confirms, rejects or overrides.
- It never chooses between equal candidates. Two equally strong entities in
  one source release produce a tier-6 `ambiguous` record with
  `multiple_candidates` and an `x-candidates` extension listing both ids.
- It never rewrites a manual decision. A confirmed or rejected match remains
  authoritative while the subject revision and source release stay the same.
- It never turns a family or fuzzy result into a high-stakes subject fact.
  Tier 4 is family-granularity only; tier 5 stays low and proposed.

## Review queues and decisions

```sh
sources subject put subjects.jsonl
sources match subject subj-inventory-0001
sources match ambiguous --subject subj-inventory-0001
sources match unmatched
sources match conflicts --open
sources match confirm <match-id> --actor alice --note "checked the 8.5 cycle"
sources match reject <match-id> --actor alice --note "wrong family"
sources match override <match-id> --entity <source-entity-id> --actor alice --note "series page is authoritative"
sources match re-evaluate --subject subj-inventory-0001
```

`confirm` appends a tier-0 manual record with `manual_confirmed`; `reject`
appends a tier-6 record with `manual_rejected`; `override` appends a tier-0
manual record naming the chosen source entity. All three store actor, time and
note and keep the earlier proposal through `supersedes`.

`match unmatched` is subject-oriented: it prints each subject that has no
current proposed or confirmed match, plus its current match ids. `ambiguous`
lists ambiguous proposals and `conflicts` lists stored fact conflicts; `match
conflict <id>` prints one.

## Re-evaluation

A proposal has a `re_evaluation_key` hashing the subject revision, source
release content hash, entity identities and active aliases. It is re-evaluated
when:

- a subject revision is stored (`subject put`),
- an alias is added or withdrawn,
- an ingest adds source entities,
- `match re-evaluate` is run explicitly.

A changed key appends a new proposal that supersedes the old proposal. A
manual decision is not silently reused after its subject revision or source
release changes: a new `stale` record with `subject_revision_changed` or
`source_release_changed` and the original override is appended, and fresh
proposals ask for a decision. A manual rejection suppresses automatic proposals
for that subject and source release until it is overridden.

## Invented failure fixtures

`testdata/records/matching/` uses only invented products. `WidgetApp Server
8.5.62` selects release cycle `8.5` and rejects `9.0`; two equally exact 9.0
rows produce the ambiguous queue. `WidgetRouter 9300` does not become exact
against `WidgetRouter 9200` (wrong family), while an `ACME-WR4K` scanner alias
is a tier-3 proposal. The tests are offline and use no real Cisco or Tomcat
data.
