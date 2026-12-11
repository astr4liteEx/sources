# Subject queries

`sources query` is the process boundary assetcheck uses. It is a pure local
filter: it reads the store, never fetches, prompts or opens a network
connection, and writes one `sources-answer` for every `sources-subject` input
record.

```sh
assetlist component get | assetcheck check --sources sources
# under the hood, a batch of sources-subject query records on stdin:
sources query --offline
```

## Input

A query is a `sources-subject` record used as a question:

- `id` is local to the batch; the answer keeps it even when the query fails.
- `identity` carries the inventory facets (`manufacturer`, `model`, `product`,
  `version`, `edition`, `build`, `cpe`, `purl`, `product_id`, `release`).
- `x-subject_id`, when present, names the stored subject explicitly. Without
  it the query is looked up by record id, then by canonical identity.
- `x-subject_revision` is optional; it is copied to the answer when the query
  named a revision.

A query never carries an asset path, hostname, tag, report id or secret.

## Answer

`sources-answer` has `id`, `status`, `checked_at`, optional `subject_id`,
`subject_revision` and `reason`, then `facts`, `matches` and `candidates` as
they apply.

| Status | Facts | Meaning |
| --- | --- | --- |
| `matched` | yes | Current local facts answer the query. |
| `stale` | yes | The only local facts are past their refresh interval; they are marked and not fresh evidence. |
| `offline` | maybe | `--offline` was named and fresh data would need a refresh, or no local fact exists. |
| `ambiguous` | no | More than one source entity is tied; `candidates` names them. |
| `unmatched` | no | No stored subject matches the query identity. |
| `not-covered` | no | No enabled source covers the requested facts. |
| `unavailable` | no | An enabled source covers the query but no current local fact is stored. |
| `error` | no | The query record was not readable or valid; the id is still preserved. |

An ambiguous candidate carries `entity_id`, `name`, `version`, `release`,
`cpe`, `product_id`, `match_id`, `tier`, `confidence` and the match reasons.
`product_id` and `release` are the values an interactive resolver may save on
the inventory component; selecting a source-side entity is a separate
`sources match confirm|override` decision.

`--as-of` evaluates stored facts at a source assertion time. It changes the
answer, never history. `--offline` is explicit so a caller can distinguish a
deliberate local-only answer from an unavailable source.

## Exit status

- `0`: every query got an answer, including `matched`, `stale`, `ambiguous`,
  `unmatched`, `not-covered`, `unavailable` and `offline`.
- `1`: at least one query line was malformed or failed validation. The answer
  for that line is still written with `status: error` and the line's problem is
  reported.
- `2`: usage error.
- `3`: the store could not be opened or an answer could not be written.

Tests use a temporary data directory and hand-written records. No test contacts
a real source.
