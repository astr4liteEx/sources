# Source packs

A source pack is declarative data, not code. YAML is the authoring form; the
validator also accepts a JSON object, because YAML 1.2 is a superset. Pack
schema version **1** lives in
[schema/pack.schema.json](../schema/pack.schema.json). The canonical JSON form
and its content/policy hashes are computed by the validator; the YAML comments
and source order are not part of the hash.

A pack is checked before any fetch or store step. It cannot assign its own
trust, enable itself, carry a secret value or execute code. Trust is a local
`source_release` decision; see [sources.md](sources.md) for the install,
list/describe/validate/import workflow and the trust/security rules, and
[records.md](records.md) for the record shapes.

## Example

The full annotated example is
[testdata/packs/valid/acme-lifecycle.yaml](../testdata/packs/valid/acme-lifecycle.yaml):

```yaml
schema_version: 1
id: acme-lifecycle
version: 1.0.0
name: Acme lifecycle reference
description: Invented end-of-life documentation used by the fixtures.
maintainer: Acme documentation team
license: CC-BY-4.0
terms_url: https://docs.example.test/acme/terms
tags: [domain:hardware, predicate:eol]
inputs:
  - {name: product, type: product, required: true, max_length: 120}
outputs:
  - {predicate: eol_date, entity_kind: product, granularity: product}
request:
  mode: query
  method: GET
  url: https://docs.example.test/acme/lifecycle?product={product}
  auth: {type: env, name: ACME_DOCS_TOKEN}
  timeout_ms: 10000
  max_bytes: 1048576
extract:
  record_path: /items
  entity_key: /id
  name: /name
  fields:
    - {predicate: eol_date, path: /eol, format: date}
normalization:
  case_fold: false
  trim_space: true
  date_format: YYYY-MM-DD
  version_values: raw
policy:
  predicates:
    eol_date: {refresh_seconds: 604800}
  ttl_seconds: 900
  negative_ttl_seconds: 300
  refresh_seconds: 2592000
  store: fact
  retain_days: 90
  offline: true
  on_miss: unavailable
  on_stale: serve-stale-marked
  failure: keep-old
fixtures:
  - name: widgetrouter
    request: request.json
    response: response.json
    observations: observations.jsonl
```

All names and addresses are invented (`example.test`). This file is validated
offline and is not fetched.

## Sections

| Section | Purpose |
| --- | --- |
| Metadata | `schema_version`, `id`, `version`, `name`, `description`, `maintainer`, `license`, `terms_url`, optional `homepage`, `tags`. The terms URL is required so a pack has an attribution and permission anchor. |
| `inputs` | Declared input classes only: `product`, `model`, `cpe`, `purl`, `version`, `edition`, `vendor`, `release`, with `name`, `type`, `required`, optional `max_length` (1-512) and `pattern`. Asset IDs, hostnames, paths and free text are not input classes. |
| `outputs` | One vocabulary predicate per entry plus an `entity_kind` (`product`, `release`, `series`, `hardware_model`, `vulnerability`, `dataset_row`) and a `granularity` (`family`, `product`, `release`, `version`). A pack cannot invent a predicate or a value shape. |
| `request` | `mode` (`query` or `dataset`), `method` (GET only in v1), HTTPS `url`, optional static `headers`, optional `auth` reference (`required`, `header`, `scheme`), optional `rate_limit` (`requests`, `window_seconds`, `keyed_requests`), `timeout_ms` (100-600000) and `max_bytes` (1 KiB-64 MiB). Query mode needs declared `{input}` placeholders; dataset mode takes none. |
| `extract` | A bounded JSON Pointer subset: `record_path`, `entity_key`, `name`, one `field` per declared output (`string`, `date`, `number`, `bool` or `version`), optional identifiers (`cpe`, `purl`, `product_id`, `version`, `release`), optional `identifier_lists`, one optional `nested` child array, `as_of` and `upstream_version`. A field can be optional, map source spellings with `values`/`default`, carry `valid_from`/`valid_to`, select `at: record|nested`, or evaluate an ordered `cases` list. No loops beyond one child array, no expressions, eval or shell. |
| `normalization` | Optional `case_fold`, `trim_space`, `date_format` (`YYYY-MM-DD`) and `version_values` (`raw`). It changes the normalized claim and source key only; the raw observation keeps the source text. |
| `policy` | Per-source `ttl_seconds`, `negative_ttl_seconds`, `refresh_seconds`, `store` (`fact`, `snapshot`, `cache-only`), `retain_days`, `offline`, `on_miss`, `on_stale` and `failure`, plus a `predicates` map that overrides any of those fields for one declared predicate. |
| `fixtures` | At least one offline self-test: `name`, `request`, `response`, `observations`, all clean relative paths inside the pack bundle. `sources pack validate` and `sources validate` replay every case from local files; no network is used. |

Unknown top-level or nested members are rejected. Members beginning `x-` are
preserved in the canonical form and content hash and otherwise ignored.
`trust` and `enabled` are rejected with a specific message: a pack cannot
promote or enable itself.

## Nested records, optional fields and vocabulary mapping

A dataset such as endoflife.date nests releases under each product. One
`nested` child array is supported; fields with `at: nested` are read from the
child, and the entity key becomes `parent/child`:

```yaml
extract:
  record_path: /result
  entity_key: /name
  name: /label
  identifiers: {product_id: /name}
  identifier_lists:
    cpe: {path: /identifiers, type_path: /type, type: cpe, value_path: /id}
  as_of: {path: /generated_at, format: datetime, scope: root, fallback: fetched_at}
  upstream_version: {path: /schema_version, scope: root}
  nested:
    path: /releases
    entity_key: /name
    name: /label
    identifiers: {release: /name, version: /name}
  fields:
    - predicate: release_date
      at: nested
      path: /releaseDate
      format: date
      optional: true
      valid_from: /releaseDate
    - predicate: support_status
      at: nested
      cases:
        - {path: /isEol, equals: true, value: end_of_life}
        - {path: /isMaintained, equals: true, value: supported}
        - {path: /isMaintained, equals: false, value: unsupported}
        - {value: unknown}
```

`optional: true` skips a missing or null pointer; a missing value on a
required field, a bad format or an unmapped value fails the fetch. `values`
maps a source spelling to a vocabulary value and `default` handles an unknown
spelling. `cases` is the alternative to a single pointer; the last case must
be unconditional and every produced value must be in the vocabulary for that
predicate. A field's `valid_from`/`valid_to` pointers become the observation's
validity; `as_of` is the source assertion time (scope `record` or `root`).
`upstream_version` and `identifier_lists` are optional provenance/identity
helpers. These additions are pack schema version 1: they are optional and an
older pack without them has the same meaning.

## Request limits and auth

`rate_limit` is a per-source token bucket. `keyed_requests` replaces
`requests` when the declared auth reference resolves. The client always honors
`Retry-After`; a declared bucket is an additional bound. `auth.required`
defaults to true, so an explicit `required: false` is how the keyless
eol.network pack says that a missing `EOL_NETWORK_API_KEY` is allowed.
`auth.header` and `auth.scheme` describe how the value is sent; the defaults
are `Authorization` and `Bearer`.

## Built-in packs and fetch

The two built-in packs are
[`internal/builtin/packs/eol-network.yaml`](../internal/builtin/packs/eol-network.yaml)
and
[`internal/builtin/packs/endoflife-date.yaml`](../internal/builtin/packs/endoflife-date.yaml).
They are embedded in the binary, get built-in trust locally and stay disabled
until `sources fetch --enable`. See [fetching.md](fetching.md) for the
endpoints, field mappings, egress bounds, auth and provenance.

## Canonical form and hashes

The canonical form is deterministic JSON of the complete parsed document:
object members sorted, compact, UTF-8, no comments or anchors. It includes
every `x-*` member, so an extension change changes the content hash. The
content hash is `sha256:` plus the hex digest of those bytes; the policy hash
is the same digest over the canonical `policy` member. A `source_release`
records the content hash, and a cache key records the policy hash. The YAML
file itself is the authoring input; the canonical form is what an install or
export compares.

## Secrets

A secret is a reference, never a value. `auth.type` is `env` or `file`, and
`auth.name` names the environment variable or the `0600` file. Header names
`Authorization`, `Proxy-Authorization`, `Cookie`, `Set-Cookie` and `X-Api-Key`
are rejected; use the auth reference. URL userinfo, key-looking query values,
fixture text and key/token/password assignments are scanned for likely secret
values. The error names the field and never prints a value.

## URLs and egress

Pack request URLs are HTTPS only, must have a host, must not contain userinfo
and must not be `localhost` or a literal loopback, private, link-local,
multicast or unspecified address. A later fetch step must resolve DNS and
re-check after resolution, reject redirects to another host and enforce the
declared byte and time limits; those checks are not claimed by 03.2.

## Versioning

- Pack schema version changes only for a breaking meaning change. The current
  version is 1.
- A pack `version` is a semver-looking authoring version. A new installed pack
  is a new `source_release` with its own content hash; old releases and the
  facts from them stay.
- Additive optional members with no semantic change are a minor/patch. A
  changed extraction or normalization meaning is a major change because facts
  can change.
- The predicate vocabulary has its own version in
  [schema/vocabulary.json](../schema/vocabulary.json) and `internal/schema`.
  A pack may use only the predicates in the version it targets.

## Fixture files

A fixture request is one JSON object:

```json
{"inputs": {"product": "widgetrouter"}, "method": "GET",
 "url": "https://docs.example.test/acme/lifecycle?product=widgetrouter"}
```

The response is the source's JSON payload. The observations file is JSON Lines
of normalized claims:

```json
{"entity_key":"widgetrouter","name":"WidgetRouter","predicate":"eol_date","value":"2027-06-30"}
```

Replay checks the rendered URL, every declared input, every field/format, the
vocabulary value, and the exact sorted claim set. A missing, extra or
mistyped claim fails validation. The valid examples are in
[testdata/packs/valid/](../testdata/packs/valid/).

The check is `sources pack validate <file>...` or
`sources validate <file>...`; `sources pack describe <file>` emits the
validated `sources-source-definition` record with both hashes, and
`sources pack import <file>` records a disabled local install. 03.2 defines
the pack and record schema; 03.3 adds the two built-in packs, bounded fetch
and fixture replay; 03.4 adds the local store, cache, snapshots and bundle
import/export; 03.5 adds matching; 03.6 adds the assetcheck query contract;
03.7 adds [sources.md](sources.md) with the workflow, the hand-written custom
pack and the trust/security rules.
