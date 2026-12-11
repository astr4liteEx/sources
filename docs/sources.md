# Source workflow, install and trust

A source pack is declarative data. It describes where one source lives, which
inventory inputs it accepts, how a bounded extraction maps the source payload
to vocabulary predicates, and how the answer is cached and stored. It does not
execute code, choose its own trust or carry a secret. The authoring format is
in [packs.md](packs.md); the wire records are in [records.md](records.md).

The hand-written custom example is
[testdata/packs/custom/acme-observatory/](../testdata/packs/custom/acme-observatory/acme-observatory.yaml).
Every product and address is invented (`example.test`) and its fixture is
replayed offline. It is the worked example for this page.

## List, describe, validate and import

| Task | Command | Effect |
| --- | --- | --- |
| Validate | `sources pack validate <file>` | Structural, vocabulary, secret, URL and fixture-replay checks; no network, no store change. |
| Describe a file | `sources pack describe <file>` | Validate, then emit one `sources-source-definition` with both hashes. It does not install. |
| Import | `sources pack import <file> [--trust <tier>]` | Validate, then commit the definition and a **disabled** `sources-source-release` to the local store. No fetch, egress or execution. |
| List installed | `sources pack list [--source <id>]` | Emit installed release records in install order. |
| Show installed | `sources pack show <source-id>` | Emit the stored definition and every release for one source. |

```sh
sources pack validate testdata/packs/custom/acme-observatory/acme-observatory.yaml
sources pack describe testdata/packs/custom/acme-observatory/acme-observatory.yaml
sources pack import testdata/packs/custom/acme-observatory/acme-observatory.yaml --trust local
sources pack list
sources pack show acme-observatory
```

`sources validate <file>` accepts both pack files and record streams and runs
the same offline checks. `sources fetch --pack <file> --fixture <name>` replays
the fixture without a store write; `--live --save` is the explicit network and
store path. `sources import <bundle.jsonl>` imports a complete exported bundle;
it is not a pack import and it never imports a trust decision from the bundle.

## Pack authoring in one page

Copy the example and change the declarations; do not add code or a new
predicate.

1. **Metadata** — stable `id`, semver-looking `version`, name, description,
   maintainer, license and a `terms_url` (the attribution/permission anchor).
   Tags are namespaced (`domain:hardware`). Unknown non-`x-` members are
   rejected; `x-` members are preserved in the canonical hash.
2. **Inputs** — only declared product/model/CPE/PURL/version/edition/vendor/
   release names. Never an asset id, hostname, path or free text. Bound the
   length and use a pattern when the source has a fixed shape.
3. **Outputs** — one vocabulary predicate per field, with entity kind and
   granularity. A pack cannot invent a predicate or value shape.
4. **Request** — one HTTPS GET, a declared host and only `{input}`
   placeholders. `auth` is a reference, never a value. Declare a rate limit,
   timeout and byte cap.
5. **Extract** — a bounded JSON Pointer subset, one optional nested child
   array, format checks, `values`/`cases` mapping and validity dates. No loop,
   expression, eval, shell or template.
6. **Fixtures** — at least one request, response and expected observation
   set. `pack validate` replays every fixture from local files before any
   install or fetch.

The canonical JSON form and its content/policy hashes are computed from the
parsed document. A changed extraction or normalization meaning is a new pack
version and a new release; old releases and facts stay.

## Trust tiers and self-promotion

Trust belongs to the installed `sources-source-release`, not the pack:

| Tier | Meaning |
| --- | --- |
| `built-in` | Shipped and reviewed by the source platform. Only a built-in origin may claim it. |
| `verified` | A person reviewed this exact content hash and attestation. |
| `local` | A user-authored pack kept on this machine. |
| `community` | Shared content from outside the project, reviewed before use. |
| `unknown` | The default for a fresh import; no trust decision has been made. |

- A pack that declares `trust` or `enabled` is rejected with a specific
  problem. It cannot promote or enable itself.
- Importing defaults to `unknown` and `enabled: false`. `--trust local`,
  `--trust community` or `--trust verified` is the user's explicit local
  decision; `--trust built-in` is refused.
- A non-built-in origin can never claim built-in trust. The record validator
  enforces the same rule, not just the command.
- Importing grants no egress and no execution. Fetch remains an explicit
  command with its own fixture/live choice and `--save`.
- Trust is not confidence. A high-trust source with a weak match is still a
  weak match; match confidence and reasons are recorded separately in
  [matching.md](matching.md).

## Secrets

- A secret is a reference: `auth.type` is `env` or `file` and `auth.name`
  names the environment variable or owner-only `0600` file. `auth.header` and
  `auth.scheme` say how it is sent.
- Never put a key in the pack, a fixture, a URL, a header name, a log, a
  record, an export or a cache key. The validator scans pack metadata,
  headers, URLs and fixtures and names the field without printing a value.
- An auth reference may be optional (`required: false`) for a keyless source;
  the eol.network pack uses this. A missing required reference is an auth
  error, never a silent unauthenticated request.
- Diagnostics and problem records name the reference, never its value.

## URL allowlist and SSRF bounds

- Request URLs are HTTPS only, need a host, and reject userinfo, `localhost`,
  `.local`, `.internal`, and literal loopback, private, link-local, multicast,
  unspecified or cloud-metadata addresses.
- The pack declares one host; the client pins it as the allowlist. The request
  path and query come only from the declared template and declared inputs, so
  an inventory field cannot choose a base URL or a header.
- The client resolves the host and re-checks every candidate at dial time. It
  rejects a private candidate, follows a redirect only within the declared
  host, bounds redirects, and rejects a cross-host redirect.
- The pack's timeout, byte cap, `Retry-After` and optional token bucket apply.
  The client requires a JSON content type and a `200`; it does not use an
  environment proxy.
- Fixture replay exercises the extraction without a network. The default
  check and every test use fixtures or fake services; a live request is always
  explicit.

## Arbitrary code and extensions

Declarative packs are data. There is no `eval`, shell, template loop, network
callback or plugin ABI, and this repository has no process-extension loader in
the current MVP. A source that needs multiple requests, signing, pagination
with state or a non-JSON protocol does not get a more powerful pack language.

Arbitrary code would be allowed only through an explicitly installed and
trusted process extension: a `<tool>-<name>` program on `PATH` with
`--describe`, a versioned request/JSONL contract, an explicit trust and network
decision, timeout, scrubbed environment, working-directory isolation, a
response cap and no direct fact-store access. The host would own cache, rate
limit, provenance and storage; the extension would fetch/parse one request and
could not write facts or set trust. That is a future extension host, not a
sandbox claim. The extension project and its safety rules are scheduled in plan
06; no pack may smuggle code into the current data path.

## Install, use and remove

Installing a pack is a local file operation plus an explicit import:

```sh
# 1. Put the YAML and its fixtures in a local folder.
# 2. Check it offline.
sources pack validate ./my-pack/my-pack.yaml
# 3. Record the install. This makes it visible to list/show.
sources pack import ./my-pack/my-pack.yaml --trust local
# 4. Use it. Fixture replay is offline; live fetch is explicit.
sources fetch --pack ./my-pack/my-pack.yaml --fixture sample
sources fetch --pack ./my-pack/my-pack.yaml --input product=widget --live --save
```

Removal depends on whether the source produced data:

- **Imported but unused:** `sources pack remove my-pack` deletes the stored
  definition and release. Facts, entities, raw payloads, snapshots and runs do
  not exist, so nothing is orphaned.
- **Used:** removal is refused while provenance names the release. Facts are
  append-only and keep their source release, version, content hash and
  `as_of`. Delete the pack file to stop using it; the release stays visible in
  `sources pack list` and the history stays readable. There is no central
  registry to unregister from.
- **Built-in:** never removed by this command. Built-ins are embedded and
  disabled until an explicit `--enable`.

`sources pack list` is the check after either path: an empty list means the
local install registry has no release for that source. Deleting a pack file
does not delete facts, and importing a newer pack version adds a new release
rather than rewriting an old one.
