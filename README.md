# sources

`sources` is the inventory-facing source and fact platform for the rebuilt tool
suite. It will read declared source packs, keep provenance and answer inventory
questions with dated facts instead of a live knowledgebase lookup.

## Status

This is step 03.3. It defines the versioned source-pack authoring schema with
canonical content/policy hashes and offline fixture replay, the source-platform
records (including cache and ingest run), the fact vocabulary, the two built-in
packs (`eol-network` and `endoflife-date`) and a bounded `sources fetch`
surface. Fetching is one explicit request or one deterministic fixture replay;
storage, caching, matching and assetcheck integration arrive in later plan 03
steps. The default check uses no network and there is no knowledgebase
dependency.

- Pack format, canonical hashes and fixture replay:
  [docs/packs.md](docs/packs.md)
- Fetching, built-in sources, egress bounds, auth and provenance:
  [docs/fetching.md](docs/fetching.md)
- Records, vocabulary and append-only rules:
  [docs/records.md](docs/records.md)
- Machine schemas: [schema/](schema/) with
  [pack.schema.json](schema/pack.schema.json) and
  [vocabulary.json](schema/vocabulary.json)

## Boundaries

- **Local-first and Linux-only.** One binary, local files, and local storage
  later. No server, daemon, hosted service or shared database is required.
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
- **No remote, push, tag or release.** The repository is checkout-only. See
  [VERSIONING.md](VERSIONING.md).

## Commands

```sh
sources version     # one version record
sources --version   # the same record
sources --describe  # one JSON description of the tool
sources pack validate <file>...  # validate a pack and replay its fixtures
sources pack describe <file>     # emit the validated source_definition record
sources validate <file>...       # check packs and records offline
sources fetch --builtin eol-network --fixture exact-and-similar --enable
sources fetch --builtin endoflife-date --fixture full-dataset --enable
sources fetch --pack <file> --input name=value (--fixture <name>|--live)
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
schema/               published JSON Schemas and the vocabulary
docs/                 pack, record and fetch documentation
testdata/             invented packs, golden fetch output and records
scripts/check.sh      the gate and CI
```

See [AGENTS.md](AGENTS.md) for the working rules and [LICENSE](LICENSE) for the
license. Do not add a remote, tag or release artifact.
