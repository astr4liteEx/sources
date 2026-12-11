# Records

Source-platform records are JSON Lines with `kind` and `schema_version`. The
wire kinds carry the `sources-` domain prefix so they cannot collide with
chainkit's shared kinds or another tool's records:

| Conceptual record | Wire kind |
| --- | --- |
| source_definition | `sources-source-definition` |
| source_release | `sources-source-release` |
| source_entity | `sources-source-entity` |
| subject | `sources-subject` |
| subject_alias | `sources-subject-alias` |
| raw_observation | `sources-raw-observation` |
| observation | `sources-observation` |
| fact | `sources-fact` |
| match | `sources-match` |
| conflict | `sources-conflict` |
| cache_entry | `sources-cache-entry` |
| snapshot | `sources-snapshot` |
| ingest_run | `sources-ingest-run` |
| bundle | `sources-bundle` |
| answer | `sources-answer` |

Each published schema is `schema/<kind>.schema.json`; the fact vocabulary is
[schema/vocabulary.json](../schema/vocabulary.json). All are schema version 1.
`sources-answer` is an output-only record: `query` writes it and the store never
keeps it.
A missing `schema_version` means 1, as chainkit's protocol requires. Unknown
members are preserved; extension members use the `x-` prefix. The validator
rejects other unknown members so a typo does not become silent data.

## Common rules

- IDs are local lowercase identifiers (`[a-z0-9][a-z0-9._-]{2,95}`). Assetlist
  supplies a subject's opaque ID and revision; the source platform does not
  open the inventory.
- Times are RFC 3339 UTC ending in `Z`. `valid_from`, `valid_to` and `as_of`
  may also be `YYYY-MM-DD` when the source states a date.
- URLs are HTTPS and must not contain userinfo or a private host.
- A raw observation has a SHA-256 payload digest. A fact or observation has a
  provenance block naming its raw observation, URL, fetch time, source trust
  (where it applies) and upstream version.
- **Fetched time and assertion time are separate.** `fetched_at` is when this
  process retrieved the payload; `as_of` is when the source believed the fact.
  `valid_from`/`valid_to` are the period the fact applies to. A future `as_of`
  after `fetched_at` is rejected.
- **Trust is not confidence.** `trust` belongs to the source release
  (`built-in`, `verified`, `local`, `community`, `unknown`); match and
  observation confidence is `high`, `medium`, `low` or `none`. Neither
  overwrites the other.

## Fetch output

`sources fetch` writes a self-contained stream in this order: one
`source_release`, one `raw_observation`, the distinct `source_entity` records,
then `observation` records. The raw record carries the request URL, method,
status, declared params, `fetched_at`, content type, byte count and the
SHA-256 of the raw payload. Each observation names that raw record and its
source entity, uses the predicate's fixed unit, and carries `as_of`,
`valid_from`/`valid_to` where the source states them and the source release's
trust. An observation's `as_of` is the source's assertion time (or the fetch
time when the source states none); it is never after `provenance.fetched_at`.

One raw payload can produce many observations. The `source_entity` records
keep the source's own identity (for hardware a model/product id; for a
software dataset a product and release cycle). A built-in source's release is
`origin: built-in` and `trust: built-in`, assigned locally; the pack cannot
set either. The release is disabled by default and a fetch needs an explicit
`--enable`. A run writes only the record stream; add `--save` to commit the
records, raw payload, ingest run and a live cache entry to the local store.

## Fact vocabulary, version 1

| Predicate | Value | Unit | Granularity | Notes |
| --- | --- | --- | --- | --- |
| `eol_date` | date | `date` | family, product, release, version | Source's end-of-life date. |
| `support_status` | enum | `status` | family, product, release, version | `supported`, `unsupported`, `announced`, `end_of_sale`, `end_of_life`, `unknown`. |
| `release_date` | date | `date` | product, release, version | Source's release date. |
| `cve` | string | `identifier` | release, version | CVE identifier. |
| `affected_range` | string | `version-range` | release, version | Kept as source text; not a local version comparison. |
| `fixed_version` | string | `version` | release, version | First source-stated fixed version. |
| `severity` | enum | `severity` | release, version | `none`, `low`, `medium`, `high`, `critical`, `unknown`. |
| `kev` | bool | `boolean` | release, version | Known exploited per the source. |
| `epss` | number | `probability` | release, version | 0 to 1. |

The high-stakes predicates (`eol_date`, `support_status`, the CVE family,
`severity`, `kev`, `epss`) need a confirmed or exact match before a subject
fact is accepted. A source cannot invent another predicate; a vocabulary
change gets a new version.

## Match tiers, confidence and reasons

| Tier | Method | Typical confidence | Use |
| --- | --- | --- | --- |
| 0 | `manual` | high | A person confirmed or corrected the match; an override actor and time are required. |
| 1 | `exact_identifier` | high | Same CPE, PURL or product ID. Requires an exact-identifier reason. |
| 2 | `exact_identity` | high/medium | Normalized vendor/product/release identity. |
| 3 | `alias` | medium/high | A confirmed, local or community alias. |
| 4 | `family` | low | Family/series containment; family-level facts only. |
| 5 | `fuzzy` | low | Queue only; never confirmed automatically and never auto-applied to EoL or CVE. |
| 6 | `none` | none | Ambiguous or rejected; no fact. |

Reason codes are closed: `cpe_exact`, `purl_exact`, `product_id_exact`,
`vendor_product_exact`, `normalized_identity_exact`, `alias_confirmed`,
`alias_local`, `alias_community`, `family_containment`, `fuzzy_tokens`,
`manual_confirmed`, `manual_rejected`, `multiple_candidates`, `no_candidate`,
`version_mismatch`, `edition_mismatch`, `source_release_changed`,
`subject_revision_changed`. A match always has at least one reason.

Match status is `proposed`, `confirmed`, `rejected`, `ambiguous` or `stale`.
A tier-6 record is `ambiguous` (with `multiple_candidates`) or `rejected`
(with `no_candidate` or `manual_rejected`). Tier 5 is not auto-confirmed.

## Record shapes

- **source_definition** — `id`, stable `source_id`, name, description,
  version, mode, tags, inputs, outputs, license, terms URL, maintainer,
  content/policy hashes and fixtures. A definition is versioned; a correction
  is a new record.
- **source_release** — one installed definition: `definition_id`, pack schema
  version, pack version, content hash, `installed_at`, `origin`, `trust`,
  explicit `enabled` and the policy, including per-predicate overrides. A
  non-built-in origin cannot claim `built-in` trust. Importing does not enable
  a source.
- **source_entity** — the source's own product/release/series/model/
  vulnerability/dataset-row identity, with an optional CPE, PURL or product ID.
- **subject / subject_alias** — inventory identity facets supplied by
  assetlist, and append-only alias records. A withdrawn alias is a new record;
  a subject record never carries a hostname or private path. A new subject
  revision replaces the current row and keeps the previous revision in local
  store history; the wire record stays immutable in shape.
- **raw_observation** — untouched response reference: source release, request
  URL/method/status/params, fetch time, content type, byte count, SHA-256 and
  optional blob reference. No headers or credentials.
- **observation** — one normalized claim before a subject match: source entity,
  predicate/value, the predicate's fixed unit, optional snapshot, `as_of`,
  validity, confidence and provenance.
- **fact** — an observation linked to a subject through a match. The
  provenance must name the raw observation, and a high-stakes fact must have a
  confirmed or exact match. An optional `snapshot_id` names the immutable
  dataset the claim came from; a store refresh fills it when the refresh
  produced one. Status is `current`, `superseded`, `disputed`,
  `stale` or `rejected`.
- **match** — subject/revision, source entity, tier, method, confidence,
  status, granularity, reasons, optional evidence and override, and an
  optional re-evaluation key. Generated matches also carry
  `x-source_release_id` and, for the ambiguous queue, `x-candidates` listing
  the tied entity ids. These are extension members, not a schema change.
- **conflict** — two or more fact IDs for one subject and predicate, with
  severity and status. A resolution is a new record with actor and time.
- **cache_entry** — a disposable request-cache entry: a key of source release,
  declared query values, request digest and policy hash; status
  `fresh`/`stale`/`negative`; fetch/expiry times; optional response digest,
  blob reference, validators and hit count. The key never contains a subject,
  asset, hostname, path or report identifier.
- **snapshot** — an immutable dataset at one `as_of`: dataset version,
  assertion/generated/fetched times, payload digest, row count, coverage,
  status and optional retention. The store fills `as_of` from the dataset
  generation time when the source states none. A snapshot is not a fact.
- **ingest_run** — one refresh transaction: start/end, request and byte
  counts, parse errors, observation count, new and previous snapshot IDs and
  status `committed`/`failed`/`partial`. A failed run commits nothing and
  names no new snapshot.
- **bundle** — the first record of one versioned export: bundle version, tool
  version, export time, whether raw observations and payloads are included,
  and exact per-kind counts. It is never stored as a durable record; import
  validates the counts before writing anything. See
  [storage.md](storage.md).
- **answer** — one response to a batch subject query: the preserved query id,
  `status`, checked time, optional subject id/revision and reason, the current
  facts and matches, and the tied candidates of an ambiguous match. Status is
  `matched`, `ambiguous`, `unmatched`, `not-covered`, `stale`, `unavailable`,
  `offline` or `error`. Only `matched` and `stale` carry facts; `ambiguous`
  names source entities with the product id and release an interactive caller
  may save. The record is output-only and never stored.

## Append-only and supersedes

Facts and observations are append-only. A correction is a new record with
`schema_version` 1 and `supersedes` naming the earlier record; the old value is
never edited. A current fact may be marked `superseded` with `superseded_by`,
but the preferred whole-history view is the old record plus the new record that
names it. The validator checks that `supersedes` names an earlier record of the
same kind and, for facts, the same subject and predicate. A missing target is a
warning because an export can be partial; a wrong kind, a later target or a
mismatched subject is an error.

Matches and conflicts use the same pattern: a re-evaluation, confirmation or
resolution appends a record rather than replacing history. A conflict is closed
by a resolution record. Snapshots are immutable; retention may prune an
unpinned snapshot but never rewrites it.

## Trust and security

- A pack cannot set trust or enablement; a `source_release` records the local
  assignment. Built-in trust requires built-in origin.
- Secrets are environment/file references only and are never printed in a
  record, message, export or cache key.
- Trust and match confidence render as separate fields. A trusted source with a
  weak match is still a weak match.

## Validating

```sh
sources pack validate testdata/packs/valid/acme-lifecycle.yaml
sources pack describe testdata/packs/valid/acme-lifecycle.yaml
sources validate testdata/packs/valid/acme-lifecycle.yaml
sources validate testdata/records/valid/all.jsonl
sources validate - < records.jsonl
```

`pack validate` replays fixtures; `pack describe` additionally emits one
`sources-source-definition` record. `validate` detects packs by `.yaml`/`.yml`
and records by `.jsonl` or a top-level `kind`. It emits chainkit `problem` records on stdout and
`<path>:<line>: <message>` on stderr. Exit 0 means no errors (warnings are
allowed), 1 means at least one error, 2 is a usage error and 3 means the output
could not be written or the tool could not run. It does not fetch, store or
change anything.

Valid examples are in `testdata/records/valid/`; invalid cases cover a bad
predicate value, CVE, trust tier, status, match reason, subject field, time,
secret URL, duplicate ID, wrong reference, a high-stakes fact with a fuzzy
match, a cache entry with an inconsistent negative flag and a failed ingest
that names a new snapshot.
