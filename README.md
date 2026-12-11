# sources

`sources` is the inventory-facing source and fact platform for the rebuilt tool
suite. It will read declared source packs, keep provenance and answer inventory
questions with dated facts instead of a live knowledgebase lookup.

## Status

This is step 03.7. It defines the source-pack schema and offline fixture
replay, the source-platform records and fact vocabulary, the two built-in
packs, a bounded `sources fetch` surface, a local durable store with
append-only fact history, short-TTL cache, immutable snapshots and
export/import, canonical subjects, aliases, tiered matching with confidence
and reasons, review queues and manual overrides, a local `sources query`
answer contract for assetcheck, and one hand-written custom pack with the
complete list/describe/validate/import and trust/security workflow. The
default check uses no network and there is no knowledgebase dependency.

- Pack format, canonical hashes and fixture replay:
  [docs/packs.md](docs/packs.md)
- Fetching, built-in sources, egress bounds, auth and provenance:
  [docs/fetching.md](docs/fetching.md)
- Records, vocabulary and append-only rules:
  [docs/records.md](docs/records.md)
- Durable facts, request cache, snapshots, policy and bundles:
  [docs/storage.md](docs/storage.md)
- Subjects, aliases, tiers, review queues and manual decisions:
  [docs/matching.md](docs/matching.md)
- The assetcheck query contract:
  [docs/query.md](docs/query.md)
- Source list/describe/validate/import, pack authoring, trust and security:
  [docs/sources.md](docs/sources.md)
- Machine schemas: [schema/](schema/) with
  [pack.schema.json](schema/pack.schema.json) and
  [vocabulary.json](schema/vocabulary.json)

## Boundaries

- **Local-first and Linux-only.** One binary, local files and a local SQLite
  store. No server, daemon, hosted service or shared database is required.
- **JSON Lines on the process boundary.** Commands speak chainkit records with
  `kind` and `schema_version`, one JSON object per line. Help is text; records
  go to pipes.
- **The source platform does not own the inventory.** assetlist owns assets and
  components, assetcheck owns verdicts, report owns report content and
  knowledgebase owns KB content. `sources` owns source packs, egress, raw
  payloads, observations, durable facts, snapshots, caches, matches and
  provenance.
- **No network in tests.** `scripts/check.sh` is offline and deterministic.
  Tests use fixtures and fake services; live sources are opt-in and never part
  of the default check.
- **Secrets come from environment variables or a file.** Never from argv, a
  pack, a fixture, a log, a record or a cache key.
- **Source packs are data with explicit trust.** Packs are declarative YAML for
  authoring and JSON/JSONL for records, validated before use. Trust is assigned
  locally; a pack cannot promote itself. Arbitrary code is allowed only as an
  explicitly trusted extension.
- **No remote, push, tag or publication.** Local archives and installs are
  built by `scripts/release.sh` and `scripts/install.sh`. See
  [VERSIONING.md](VERSIONING.md).

## Commands

```sh
sources version     # one version record
sources --version   # the same record
sources --describe  # one JSON description of the tool
sources pack validate <file>...  # validate a pack and replay its fixtures
sources pack describe <file>     # emit the validated source_definition record
sources pack import <file> [--trust <tier>]  # record a disabled local install
sources pack list [--source <id>]  # list installed releases
sources pack show <source-id>      # describe an installed source
sources pack remove <source-id>    # remove an unused install
sources validate <file>...       # check packs and records offline
sources fetch --builtin eol-network --fixture exact-and-similar --enable
sources fetch --builtin endoflife-date --fixture full-dataset --enable
sources fetch --pack <file> --input name=value (--fixture <name>|--live)
sources fetch ... --save  # commit records, raw payload, run and live cache
sources store init [--data <dir>]
sources facts list --current [--as-of <time>]
sources cache list|verify|clear|pause
sources snapshot list|show|current|pin|prune
sources export --out <file> [--raw]
sources import <file>
sources ingest <fetch.jsonl>
sources subject put <file> | list | show <id> | history <id>
sources alias add <subject-id> --alias <text> --actor <name>
sources alias withdraw <alias-id> --actor <name>
sources alias list [--subject <id>] [--all]
sources match subject <subject-id> [--source-release <id>]
sources match list|ambiguous|unmatched|conflicts|show|conflict
sources match confirm|reject <match-id> --actor <name> [--note <text>]
sources match override <match-id> --entity <id> --actor <name>
sources match re-evaluate [--subject <id>] [--source-release <id>]
sources query [--offline] [--as-of <time>]  # answer subject queries on stdin
sources store backup --out <file> [--blobs]
sources help        # usage and the current command surface
sources --help      # usage on stdout
```

`sources version` prints one record:

```json
{"kind":"version","schema_version":1,"version":"dev","schema_versions":{"command":1,"problem":1,"sources-fact":1,"sources-match":1,"version":1}}
```

The real `schema_versions` map names every record kind this repository owns and
advertises at version 1.

`sources --describe` prints one object with `summary`, `usage` and `version`,
then exits 0 without reading input or touching the network. A bare `sources`
prints usage to stderr and exits 2. The command exit codes are 0 for success, 1
for data or input problems, 2 for usage errors and 3 when it cannot do the
work. `sources validate` prints chainkit `problem` records on stdout and lines
on stderr; warnings alone exit 0.

## Development

```sh
scripts/check.sh
```

The check requires Go 1.27 or newer. It verifies required files, runs `gofmt`,
`go vet`, `go test`, a static build of `sources`, `--describe`/`help`/`version`
smoke tests, valid/invalid `validate` smoke tests, deterministic built-in
fixture fetches and ShellCheck on the check script when ShellCheck is
installed. No test or smoke command contacts a real source. When the host Go is
older, run it through the repository container runner.

```sh
go build ./cmd/sources
```

## Layout

```text
cmd/sources/          the binary
internal/app/         command tree and the in-process entry point
internal/jsonx/       deterministic JSON and content hashing
internal/schema/      versions, fact vocabulary and shared checks
internal/records/     record types, validation and append-only stream checks
internal/pack/        YAML pack parsing and validation
internal/validate/    file detection and the validate result
internal/version/     the build version
internal/egress/      bounded HTTPS egress and auth references
internal/ratelimit/   per-source token bucket and Retry-After pause
internal/fetch/       fetch/replay pipeline and record assembly
internal/builtin/     embedded built-in packs (eol.network, endoflife.date)
internal/source/      pack-to-source-release and deterministic ids
internal/blob/        content-addressed raw payload directory
internal/cache/       request-cache key, TTL and verification rules
internal/policy/      source and per-predicate policy resolution
internal/match/       canonical subjects, tiers, aliases and re-evaluation
internal/store/       SQLite facts, cache, snapshots, bundles and backups
schema/               published JSON Schemas and the vocabulary
docs/                 pack, record, fetch and storage documentation
testdata/             invented packs, golden fetch output and records
scripts/check.sh      the gate and CI
```

See [AGENTS.md](AGENTS.md) for the working rules and [LICENSE](LICENSE) for the
license. Do not add a remote, tag or release artifact.
