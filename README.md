# sources

`sources` is the local-first inventory source and fact platform for the rebuilt
tool suite. It will read declared source packs, keep provenance, and answer
inventory questions with dated facts instead of a live knowledgebase lookup.

This repository is the 03.1 scaffold. It contains the binary, the version
package and the check only. Source packs, fetching, storage, matching and
assetcheck integration arrive in later steps; no source command works yet.

## Boundaries

- **Local-first.** One Linux binary, local files, and local storage later. No
  server, daemon, hosted service or shared database is required.
- **Linux-only.** Built and tested on Linux. There is no Windows or macOS
  support.
- **JSON Lines on the process boundary.** Commands speak records with `kind`
  and `schema_version`, one JSON object per line, following the suite's
  chainable-tools convention. Human help goes to the terminal, records go to
  pipes.
- **No network in the default check.** `scripts/check.sh` is offline and
  deterministic. Tests use fixtures and fake services; live sources are opt-in
  and never part of the default check.
- **Secrets come from environment variables or a file only.** Never from argv,
  a pack, a fixture, a log, a record or a cache key. Secret references are
  reported as present or absent, never printed.
- **Source packs are data with explicit trust.** Packs are declarative YAML
  authoring and JSON/JSONL records, validated before use. Trust is assigned
  locally; a pack cannot promote itself. Arbitrary code is allowed only as an
  explicitly trusted extension, never inside a declarative pack.
- **No remote.** This repository has no remote and does not push, tag or
  release. Those actions need a separate, explicit decision.

## Commands

The scaffold has three entry points:

```sh
sources help        # usage and the current command surface
sources version     # one version record
sources --describe  # one JSON description of the tool
```

`sources version` prints one record:

```json
{"kind":"version","schema_version":1,"version":"0.0.0-dev","schema_versions":{}}
```

`sources --describe` prints one object with `summary`, `usage` and `version`,
then exits 0 without reading input or touching the network. The version is
`0.0.0-dev` in a development checkout; a release build may set it with
`-ldflags "-X github.com/astr4liteEx/sources/internal/version.Version=..."`.

The command exits 0 on success, 1 for data or input problems, 2 for usage
errors and 3 when it cannot do the work. The scaffold currently uses 0, 2 and
3; the record/problem path arrives with the first source commands.

## Development

```sh
scripts/check.sh
```

The check requires Go 1.27 or newer. It runs:

1. a required-file check and a relative-docs-link check;
2. `gofmt -l`, `go vet` and `go test`;
3. a static build of `sources`;
4. `--describe`, `help` and `version` smoke tests.

It uses no network and leaves no build output in the tree. When the host Go is
older, run it through the repository container runner.

## Layout

```text
cmd/sources/          the binary
internal/app/         command dispatch and help
internal/version/     the build version
scripts/check.sh      the gate
```

See [AGENTS.md](AGENTS.md) for the working rules and [LICENSE](LICENSE) for the
license.
