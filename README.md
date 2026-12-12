<div align="center">

# sources

**Fetch inventory source facts, keep their provenance and answer asset questions with dated evidence.**

[![CI](https://github.com/astr4liteEx/sources/actions/workflows/ci.yml/badge.svg)](https://github.com/astr4liteEx/sources/actions/workflows/ci.yml)
![Go 1.27](https://img.shields.io/badge/go-1.27-00ADD8?logo=go&logoColor=white)
![Linux amd64/arm64](https://img.shields.io/badge/platform-linux%20amd64%20%7C%20arm64-lightgrey)
[![License: MIT](https://img.shields.io/badge/license-MIT-yellow.svg)](LICENSE)

[Overview](#overview) • [Install](#install) • [Quick start](#quick-start) • [Commands](#commands) • [Records](#records) • [Extensions](#extensions) • [Settings](#settings) • [Exit codes](#exit-codes) • [Recipes](#recipes) • [Development](#development) • [License](#license)

</div>

## Overview

`sources` is the inventory-facing source and fact platform for the suite. It reads declared source packs, keeps provenance and answers inventory questions with dated facts instead of a live knowledgebase lookup.

- **Local-first.** One binary, local files and a local SQLite store. No server, daemon, hosted service or shared database is required.
- **Packs are data with explicit trust.** Packs are declarative YAML for authoring and JSON/JSONL for records, validated before use. A pack cannot set its own trust, carry a secret or execute code. Arbitrary code is allowed only as an explicitly trusted extension.
- **Egress is bounded and opt-in.** A fetch is either a local fixture replay or one declared live request. Fixtures are the default self-test; no command opens a source unless the run says `--live`.
- **Facts keep their history.** Observations and facts are append-only; a correction is a new record naming `supersedes`. Snapshots are immutable and caches are disposable.
- **A pure local query for assetcheck.** `sources query --offline` reads the store and never fetches, prompts or opens a network connection.

It is not the inventory, the verdict or the report. [assetlist](https://github.com/astr4liteEx/assetlist) owns assets and components, [assetcheck](https://github.com/astr4liteEx/assetcheck) owns verdicts, [report](https://github.com/astr4liteEx/report) owns report content and [knowledgebase](https://github.com/astr4liteEx/knowledgebase) owns KB content. `sources` owns source packs, egress, raw payloads, observations, durable facts, snapshots, caches, matches and provenance.

## Install

This release is `v0.1.0`. **From a release archive:** download `sources_0.1.0_linux_amd64.tar.gz` (or `sources_0.1.0_linux_arm64.tar.gz`) and `SHA256SUMS`, check the checksum, extract the archive and run its installer:

```sh
sha256sum --check --ignore-missing SHA256SUMS
tar xzf sources_0.1.0_linux_amd64.tar.gz
sh sources_0.1.0_linux_amd64/install.sh --bin-dir "$HOME/.local/bin"
```

The archive carries `bin/sources`, `install.sh`, `schema/`, `docs/`, `README.md`, `LICENSE`, `AGENTS.md`, `VERSIONING.md` and a `VERSION` file.

**From a checkout** (Go 1.27 or newer):

```sh
scripts/install.sh --bin-dir "$HOME/.local/bin"
```

The source installer builds `sources` and installs the binary; an archive's `install.sh` copies the stamped binary. Both accept `--bin-dir`. `scripts/release.sh --snapshot` builds the local Linux archives with `SHA256SUMS` and no tag or publication.

Part of the [suite](https://github.com/astr4liteEx/suite); once the first release is published, install it with `suite install sources`.

> [!IMPORTANT]
> sources is developed and tested on Linux, and releases are Linux only.

## Quick start

A fixture fetch is offline and deterministic. Save it, then read the current facts:

```sh
sources store init
sources fetch --builtin eol-network --fixture exact-and-similar --enable --save
sources facts list --current
```

The real consumer path is a local query from the inventory:

```sh
assetlist component get | assetcheck check --sources sources
```

Under the hood, `assetcheck` sends `sources-subject` records and reads one `sources-answer` per question:

```sh
sources query --offline < queries.jsonl
```

Every command writes JSON Lines on a pipe. The built-in packs are disabled by default; a fetch needs `--enable`, and a run writes nothing to the store unless it also passes `--save`.

## Commands

| Command | Reads | Does |
| --- | --- | --- |
| `sources pack validate\|describe\|import\|list\|show\|remove` | a pack file or the installed registry | validate, describe, import as a disabled install, list, show and remove source packs |
| `sources validate` | pack files and record streams | checks packs and records offline |
| `sources fetch` | one pack or built-in, a fixture or a live request | emits one self-contained record stream; `--save` commits it |
| `sources store init\|backup` | | creates the local store, or writes a consistent backup |
| `sources facts list\|get` | the local store | current facts, with `--as-of` for an assertion time |
| `sources cache list\|verify\|clear\|pause` | the request cache | inspects, checks, clears and pauses the disposable cache |
| `sources snapshot list\|show\|current\|pin\|prune` | the local store | reads and manages immutable snapshots and pins |
| `sources export\|import\|ingest` | the store or a bundle | moves bundles and ingests a fetch stream |
| `sources subject put\|list\|show\|history` | the local store | stores canonical subjects and reads their history |
| `sources alias add\|withdraw\|list` | the local store | adds, withdraws and lists subject aliases |
| `sources match subject\|list\|ambiguous\|unmatched\|conflicts\|show\|conflict\|confirm\|reject\|override\|re-evaluate` | the local store | matches, reviews and decides source entities and conflicts |
| `sources query` | `sources-subject` records on stdin | one `sources-answer` per query; `--offline` reads local facts only |
| `sources version`, `sources --describe`, `sources help` | | the version record, one tool description, or the command surface |

```sh
sources fetch --builtin endoflife-date --fixture full-dataset --enable
sources fetch --pack my-pack.yaml --input product=widget --fixture sample
sources fetch --pack my-pack.yaml --input product=widget --live \
  --user-agent "Example inventory (+https://ops.example.test/contact)"
sources store init --data /tmp/example-sources
sources facts list --current --as-of 2026-12-01
sources match ambiguous
sources match confirm match-acme-widgetrouter-1 --actor operator
```

A bare `sources` prints usage to stderr and exits 2. `sources --describe` prints one object with `summary`, `usage` and `version`, then exits 0 without reading input or touching the network.

## Records

Every record has `kind` and `schema_version`. The wire kinds carry the `sources-` domain prefix: `sources-source-definition`, `sources-source-release`, `sources-source-entity`, `sources-subject`, `sources-subject-alias`, `sources-raw-observation`, `sources-observation`, `sources-fact`, `sources-match`, `sources-conflict`, `sources-cache-entry`, `sources-snapshot`, `sources-ingest-run`, `sources-bundle` and `sources-answer`. The published schemas are in [`schema/`](schema); the fact vocabulary is [`schema/vocabulary.json`](schema/vocabulary.json).

A durable fact looks like this (trimmed):

```json
{"kind":"sources-fact","schema_version":1,"id":"fact-acme-eol-1",
 "subject_id":"subj-inventory-0001","subject_revision":"rev-7","match_id":"match-acme-widgetrouter-1",
 "predicate":"eol_date","value":"2027-09-30","unit":"date","as_of":"2026-12-01",
 "confidence":"high","source_release_id":"srel-acme-lifecycle-1",
 "provenance":{"raw_observation_id":"raw-acme-widgetrouter-200",
               "url":"https://docs.example.test/acme/lifecycle/widgetrouter-4000",
               "generated_at":"2026-12-01T00:00:00Z","fetched_at":"2026-12-02T00:00:00Z","trust":"local"},
 "status":"current"}
```

- `predicate` and `value` are the fact: `eol_date`, `support_status`, `release_date` or `cve` in vocabulary version 1; `unit` fixes the value's shape.
- `fetched_at`, `as_of`, `valid_from` and `valid_to` stay separate. A fact is true as of its `as_of`, not forever, and a future `as_of` is rejected.
- `provenance` names the raw observation, URL, generation and fetch times, and the source release's trust. Trust is not confidence: trust belongs to the source release, confidence to the evidence.
- `sources-answer` is output only. `query` writes it and the store never keeps it.

## Extensions

sources ships no extensions. chainkit's dispatch runs a `sources-<verb>` on `PATH` as `sources <verb>`, with the same arguments, stdin, stdout and a `SOURCES_BIN` path. An extension is trusted code that runs with your permissions; a pack cannot add one, and no sandbox is claimed.

## Settings

sources reads no separate settings file. The data directory is chosen by `--data`, then `SOURCES_DATA`, then `$XDG_DATA_HOME/sources`:

```sh
export SOURCES_DATA="$HOME/.local/share/sources"
sources store init
sources facts list --current
```

Policy comes from each installed source release and a per-predicate override replaces only the members it names:

```yaml
policy:
  ttl_seconds: 3600
  negative_ttl_seconds: 300
  refresh_seconds: 86400
  store: fact
  retain_days: 90
  offline: false
  on_miss: unavailable
  on_stale: serve-stale-marked
  failure: keep-old
```

The data directory is mode 0700; the database and blobs are mode 0600. One process holds the writer lock; readers use SQLite WAL and take no lock.

## Exit codes

- `0`: success
- `1`: data or input problems, such as an invalid pack, record or query
- `2`: usage error
- `3`: the command could not do the work, such as a store or write failure

`sources validate` prints chainkit `problem` records on stdout and lines on stderr; warnings alone exit 0. A bare `sources` is a usage error, exit 2. `query` exits 0 when every question got an answer, including `unmatched` and `offline`, and 1 when a query line was malformed while still writing its `error` answer.

## Recipes

Replay a built-in fixture, then query the saved facts offline:

```sh
sources store init
sources fetch --builtin endoflife-date --fixture full-dataset --enable --save
sources query --offline < queries.jsonl | jq -c 'select(.kind == "sources-answer")'
```

Fetch a live source with a project and contact in the User-Agent. An `EOL_NETWORK_API_KEY` from the environment or a `0600` file raises the rate limit and is never read from the pack:

```sh
sources fetch --builtin eol-network --input product="WidgetRouter 4000" --live --save \
  --user-agent "Example inventory (+https://ops.example.test/contact)"
```

Move the local store between machines, or keep a snapshot:

```sh
sources export --out bundle.jsonl
sources import bundle.jsonl
sources store backup --out backup.sqlite --blobs
```

Review an ambiguous match and record the decision:

```sh
sources match ambiguous
sources match override match-acme-widgetrouter-1 --entity ent-acme-widgetrouter-4000 --actor operator \
  --note "model label matches the rack inventory"
```

### Trust and security

- Packs are declarative data. A pack cannot promote itself: trust is assigned locally, and a built-in source stays disabled until a run passes `--enable`.
- Secrets come from environment variables or a file, never from argv, a pack, a fixture, a log, a record or a cache key.
- The default check is offline and deterministic. Tests use fixtures and fake services; live sources are opt-in and never part of `scripts/check.sh`.
- Raw payloads, facts and snapshots keep provenance. Clearing or corrupting the cache never touches facts, snapshots or history.

## Development

```sh
scripts/check.sh
```

The check verifies required files, documentation links, `gofmt`, `go vet`, `go test`, a static build, the command smoke tests and ShellCheck when it is installed. No test or smoke command contacts a real source. `go build ./cmd/sources` builds the binary; `internal/version` is the only version source.

The pack, record, fetch, store, matching and query contracts are in [docs/packs.md](docs/packs.md), [docs/records.md](docs/records.md), [docs/fetching.md](docs/fetching.md), [docs/storage.md](docs/storage.md), [docs/matching.md](docs/matching.md), [docs/query.md](docs/query.md) and [docs/sources.md](docs/sources.md). Local archives follow [VERSIONING.md](VERSIONING.md).

## License

MIT. See [LICENSE](LICENSE).
