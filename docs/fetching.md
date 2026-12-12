# Fetching sources

`sources fetch` reads one declared pack, uses one declared input (or no input
for a dataset), and emits a self-contained JSON Lines stream. It has two
modes: `--fixture <name>` replays a pack fixture from local files, and
`--live` makes one bounded request. A run must choose exactly one.

```sh
sources fetch --builtin eol-network --fixture exact-and-similar --enable
sources fetch --builtin endoflife-date --fixture full-dataset --enable
sources fetch --pack my-pack.yaml --input product=widget --fixture sample
sources fetch --pack my-pack.yaml --input product=widget --live \
  --user-agent "Example inventory (+https://ops.example.test/contact)"
```

`--fetched-at` overrides the recorded fetch time with an RFC 3339 UTC
timestamp. A fixture replay otherwise uses the fixture request's `fetched_at`
or the fixed default `2026-12-11T00:00:00Z`, so the same pack and fixture
always produce the same bytes. `--user-agent` names the caller and a contact;
the default is `sources/<version> (+https://github.com/astr4liteEx/sources)`.
An operator using a live source should set a real project name and contact.

## Built-in packs

The two built-in packs are embedded from
[`internal/builtin/packs/`](../internal/builtin/packs/):

| Id | Mode | Endpoint | Trust/enablement |
| --- | --- | --- | --- |
| `eol-network` | query, input `product` | `GET https://eol.network/api/v1/search?q={product}&per_page=50` | Origin `built-in`, trust `built-in`, disabled by default |
| `endoflife-date` | dataset, no inputs | `GET https://endoflife.date/api/v1/products/full` | Origin `built-in`, trust `built-in`, disabled by default |

Trust is assigned locally by the binary; a pack cannot set it. A built-in
source stays disabled until a run passes `--enable`. The explicit run emits a
source-release record with `enabled: true`; this is a one-shot permission. The
run writes no store record unless it also passes `--save`.

The pack fixtures are the offline self-test:
[schema/pack.schema.json](../schema/pack.schema.json) validates the structure
and [docs/packs.md](packs.md) describes the format. `sources pack validate`
replays the fixtures without a network connection.

## eol.network

The search path used here is keyless. eol.network allows 10 requests per
minute per address without a key and 60 with a free key; the pack declares
both limits and the client uses the keyed limit when
`EOL_NETWORK_API_KEY` is set. Send the key as `Authorization: Bearer ...`;
the client does that from the environment or a `0600` file, never from the
pack. A generic `curl/` User-Agent is refused, so pass a project name and
contact.

The source returns `{data: [...], meta: {total}}`. Each row is a hardware
model or family. The vocabulary version 1 mapping is:

| Source field | Record | Notes |
| --- | --- | --- |
| `product_id` | source entity key and `product_id` | The source's own identity; no CPE is invented. |
| `product_name` | source entity `name` | Trimmed; not used as an identity. |
| `last_date_of_support` | `eol_date` | Omitted when the source has no date. |
| `lifecycle_status` | `support_status` | `aging`/`approaching_eol` -> `supported`; known vocabulary words pass through; `legacy`, `vintage`, `discontinued`, `unverified` and unknown words -> `unknown`. |
| `announcement_date` | `valid_from` | The period the source claim applies from. |
| `last_date_of_support` | `valid_to` | Empty when the source has no end date. |
| `source.fetched_at` | `as_of`, provenance `generated_at` | When eol.network collected the record; `fallback: fetched_at` if absent. |

`end_of_sale_date`, `end_of_sw_maintenance_date` and
`end_of_vuln_security_support_date` are source milestones with no vocabulary
version 1 predicate. They are not copied into a new predicate and are not
silently folded into `eol_date`; the source release and raw payload preserve
the payload. A missing row does not mean a product is supported: eol.network
mostly lists products with announced end dates and has little server coverage.
The source's terms are at <https://eol.network/aup>; the product page is the
attribution link.

## endoflife.date

The dataset request sends no inventory query and no asset identifier. API v1
`/products/full` returns:

```text
schema_version, generated_at, total,
result[]: name, label, identifiers[], labels{}, releases[]
releases[]: name, label, releaseDate, isLts, ltsFrom, isEol, eolFrom,
            isEoes, eoesFrom, isMaintained, latest{}
```

The pack iterates each product's `releases` array. A product and release form
one source entity key (`tomcat/9.0`). The mapping is:

| Source field | Record | Notes |
| --- | --- | --- |
| `result[].name` | `product_id`; parent of the entity key | Canonical endoflife.date product id. |
| `identifiers[]` with `type: cpe` | source entity `cpe` | The first matching identifier; a CPE is never synthesized. |
| `releases[].name` | `release` and `version` | The cycle; `version` is kept as raw source text. |
| `releases[].label` | source entity `name` | |
| `releases[].releaseDate` | `release_date`, `valid_from` | Omitted if null. |
| `releases[].eolFrom` | `eol_date`, `valid_to` | Omitted if null; not inferred from `isEol`. |
| `isEol == true` | `support_status: end_of_life` | First matching rule. |
| `isEol != true` and `isMaintained == true` | `support_status: supported` | |
| `isEol != true` and `isMaintained == false` | `support_status: unsupported` | |
| otherwise | `support_status: unknown` | Null or missing flags. |
| `generated_at` | `as_of`, provenance `generated_at` | Dataset generation time. |
| `schema_version` | provenance `upstream_version` | For example `1.2.1`. |

The source is a dataset, so an observation's `source_entity_id` names a
release, and `valid_from` is the release date. `eolFrom` is kept as a date,
not converted to a boolean. The terms and API documentation are at
<https://endoflife.date/docs/api/v1/>.

## Egress contract

A live request is one `GET` with no body, to the exact host declared in the
pack. The client:

- accepts HTTPS only and rejects userinfo, `localhost`, `.local`, `.internal`
  and literal private, loopback, link-local, multicast or unspecified
  addresses;
- resolves the host before the request and again when dialing, and rejects
  every private candidate; it does not use an environment proxy;
- follows a redirect only when it stays on the declared host, and rejects a
  cross-host or private-host redirect;
- enforces the pack's `timeout_ms` and `max_bytes`, closes the body at the
  limit and rejects a truncated/oversized answer;
- requires a JSON `Content-Type` and a `200` status;
- sends `Accept: application/json`, a `User-Agent`, and auth from an
  environment variable or an owner-only `0600` file reference;
- waits for the pack's token bucket before sending. eol.network is 10/minute
  keyless and 60/minute keyed; a `429` or `503` `Retry-After` (delta seconds
  or HTTP date) pauses the source until that time. A source without a
  declared limit still honors `Retry-After`.

Errors carry a stable rule (`fetch.auth`, `fetch.egress`, `fetch.http`,
`fetch.limit`, `fetch.parse`, `fetch.record`, `fetch.timeout`, `fetch.input`)
and never print a secret or the query. The response is read into memory for
the run; `--save` writes it to the content-addressed raw blob directory.

## Output and provenance

A run writes, in order:

1. `sources-source-release` — pack content hash, origin, locally assigned
   trust, explicit enablement and policy.
2. `sources-raw-observation` — request URL, method, status, declared params,
   `fetched_at`, content type, byte count and the SHA-256 of the raw payload.
3. `sources-source-entity` — the source's product/release identity, with CPE,
   PURL, product ID, version and release when the source states them.
4. `sources-observation` — one vocabulary predicate with its fixed unit,
   `as_of`, validity, source entity and provenance. The provenance names the
   raw observation, URL, upstream version (where stated), `generated_at`,
   `fetched_at` and trust.

Fetched time and assertion time are separate. `fetched_at` is when this run
retrieved the payload; `as_of` is when the source believed it. `valid_from`
and `valid_to` are the source's period, not local times. The record stream is
deterministic: IDs are content hashes, observations are sorted by entity and
predicate, and fixture replay uses a fixed clock.

## Tests and the no-network rule

`scripts/check.sh` and every test are offline. Fixtures use invented or
documentation data and fake services; the egress tests use `httptest` TLS
servers and fake round trips. No test calls eol.network or endoflife.date, and
`fetch` requires an explicit `--live` for a real request. A live check, if one
is ever added, is separate, opt-in and not part of the default gate. The
checks cover both packs' goldens, malformed and partial payloads, missing
auth, timeout and size limits, rate-limit/`Retry-After`, cross-host and
private-host rejection, and repeated-run byte equality.

An opt-in `--save` path writes the fetched records, raw blob, ingest run and a
live request-cache entry to the local store. See [storage.md](storage.md).
Matching and assetcheck integration are in [matching.md](matching.md) and
[query.md](query.md).
