# Source packs

A source pack is declarative data, not code. YAML is the authoring form; a
canonical JSON form or hash can be installed later. Pack schema version **1**
lives in [schema/pack.schema.json](../schema/pack.schema.json). The validator
reads YAML and also accepts a JSON object, because YAML 1.2 is a superset.

A pack is checked before any fetch or store step. It cannot assign its own
trust, enable itself, carry a secret value or execute code. Trust is a local
`source_release` decision; see [records.md](records.md).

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
  - {predicate: eol_date, granularity: product}
request:
  mode: query
  method: GET
  url: https://docs.example.test/acme/lifecycle?product={product}
  auth: {type: env, name: ACME_DOCS_TOKEN}
  timeout_ms: 10000
  max_bytes: 1048576
extract:
  record_path: /items
  entity_key: /name
  name: /name
  fields:
    - {predicate: eol_date, path: /eol, format: date}
policy:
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
| `outputs` | One vocabulary predicate per entry plus a `granularity` (`family`, `product`, `release`, `version`). A pack cannot invent a predicate or a value shape. |
| `request` | `mode` (`query` or `dataset`), `method` (GET only in v1), HTTPS `url`, optional static `headers`, optional `auth` reference, `timeout_ms` (100-600000) and `max_bytes` (1 KiB-64 MiB). Query mode needs declared `{input}` placeholders; dataset mode takes none. |
| `extract` | A bounded JSON Pointer subset: `record_path`, `entity_key`, `name`, one `field` per declared output (`string`, `date`, `number`, `bool` or `version`) and optional identifiers (`cpe`, `purl`, `product_id`, `version`, `release`). No loops, expressions, eval or shell. |
| `policy` | Per-source `ttl_seconds`, `negative_ttl_seconds`, `refresh_seconds`, `store` (`fact`, `snapshot`, `cache-only`), `retain_days`, `offline`, `on_miss`, `on_stale` and `failure`. |
| `fixtures` | At least one offline self-test: `name`, `request`, `response`, `observations`, all clean relative paths inside the pack bundle. 03.2 validates the structure; 03.3 replays the fixtures. |

Unknown top-level or nested members are rejected. Members beginning `x-` are
preserved as extension data and otherwise ignored. `trust` and `enabled` are
rejected with a specific message: a pack cannot promote or enable itself.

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

The check is `sources validate <file>...`; see [records.md](records.md). 03.2
does not fetch, parse a response, cache, store, match or import a pack, and it
does not add built-in sources.
