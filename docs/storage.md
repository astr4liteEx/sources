# Durable store, cache and snapshots

`sources` keeps a local store under a data directory. It is one SQLite file
with WAL and transactions plus a content-addressed `blobs/` directory. The
store is local-first and works offline; no command opens a source unless the
run explicitly says `--live`.

The directory is chosen by `--data`, then `SOURCES_DATA`, then
`$XDG_DATA_HOME/sources`, then `~/.local/share/sources`. The directory is
mode `0700`; the database and blobs are mode `0600`. One process holds the
advisory writer lock (`sources.lock`); readers use SQLite WAL and take no lock.
The SQLite driver is pure Go, so the CGO-free static build still works.

```sh
sources store init
sources fetch --builtin eol-network --fixture exact-and-similar --enable --save
sources facts list --current
sources cache verify
sources snapshot current --source-release <id>
sources export --out bundle.jsonl
sources import bundle.jsonl
sources store backup --out backup.sqlite --blobs
```

## Records and history

The store keeps every source-platform record: source definitions, releases,
source entities, subjects, aliases, raw observations, observations, facts,
matches, conflicts, snapshots and ingest runs. Facts and observations are
append-only: a correction is a new record naming `supersedes`; the old record
is never edited. `sources facts list --current` derives one current fact per
subject and predicate. `--as-of` evaluates that view at a source assertion
time, not at a local fetch time.

`fetched_at`, `as_of`, `valid_from`/`valid_to` and the consumer's scan time
stay separate. A fact is true as of its `as_of`, not forever. The current view
does not rewrite a later correction into an earlier answer.

Every stored fact keeps its source release, raw observation reference, match,
confidence, trust and provenance. The source platform never writes the
inventory subject; assetlist supplies its opaque ID and revision.

## Refresh and stale markers

A fact is marked stale when its `as_of` plus the effective refresh interval has
passed. `facts list --current` adds `x-stale`, `x-refresh_due_at` and
`x-policy_refresh_seconds` to the output copy only; the stored record stays
unchanged and `on_stale: serve-stale-marked` is never served unmarked. A
missing source release leaves the fact unmarked rather than inventing a stale
or fresh answer.

Policy comes from the installed source release and a per-predicate override
replaces only the members it names:

| Policy | Default | Meaning |
| --- | --- | --- |
| `ttl` | 15 minutes | Request-cache lifetime. |
| `negative_ttl` | 5 minutes, `0` disables | Definite not-found cache lifetime. |
| `refresh` | 30 days | Durable fact refresh interval. |
| `store` | `fact` | `fact`, `snapshot` or `cache-only`. |
| `retain` | 90 days | Raw payload and snapshot retention, plus pins. |
| `offline` | false | May answer from local data without network. |
| `on_miss` | `unavailable` | `unavailable`, `not-found` or `stale`. |
| `on_stale` | `serve-stale-marked` | `serve-stale-marked`, `error` or `refresh`. |
| `failure` | `keep-old` | `keep-old`, `empty` or `fail-run`. |

The eol.network pack overrides `eol_date` to a 7-day refresh. A predicate
override replaces every member it names, but the effective use follows the
question: one request can yield several predicates, so the request cache uses
the source TTL; fact freshness uses the predicate `refresh`; snapshot retention
uses the source `retain`. The built-in packs remain disabled until a run
passes `--enable`; importing a release does not enable it.

## Short-TTL request cache

The cache is disposable. It exists for accidental repeated commands and source
courtesy, never as truth. Its key is the source release, normalized declared
query, request digest and policy hash. It never contains a subject, asset,
hostname, path, report ID or secret.

A positive entry stores the response hash, a content-addressed blob, fetch and
expiry times, and optional validators. A negative entry has no body and a
short TTL. An empty answer is cached as a negative only when the source
documents `on_miss: not-found`; a transport or parse error is never cached as
"not found". A zero `negative_ttl` disables negative caching. A fresh entry is
served without a request; a stale entry falls through to a refetch.

A `Retry-After` pause is stored per source (`sources cache pause`) so the next
process does not start a retry storm. The cache is written only after the
durable fact transaction commits: a cache failure is a warning, not a lost
fact. A failed fact write never leaves a cache entry that implies a fact
exists.

```sh
sources cache list
sources cache verify        # shape, hash and expiry; expiry is a warning
sources cache clear         # only cache entries
sources cache clear --expired
```

Clearing or corrupting the cache never touches facts, snapshots or provenance.

## Snapshots and retention

A snapshot is one immutable dataset at an `as_of`. A refresh writes a new
snapshot; it does not overwrite the old one. Observations and facts from that
refresh name it with `snapshot_id`, so a later snapshot cannot silently
relabel the evidence. `as_of` is filled from the
dataset generation time (or the fetch time when the source states none), and
retention is filled from the source policy when the pack states none.

The current snapshot is an explicit pointer, never an implicit "latest". A
committed complete snapshot moves the pointer; a partial or failed refresh
keeps the previous snapshot and marks the source stale. A failed run commits
no records. A pin protects a snapshot past retention; pruning removes only
unpinned, non-current snapshots whose `retention_until` has passed and never
touches facts.

```sh
sources snapshot list [--source-release <id>]
sources snapshot current --source-release <id>
sources snapshot pin <id> --owner report:r1
sources snapshot prune --source-release <id>
```

## Export, import and backup

`export` writes one complete bundle: a `sources-bundle` header with exact
per-kind counts, then deterministic JSON Lines. Raw observations and payload
blobs are opt-in with `--raw`; cache entries are never exported. The sidecar
is `<file>.blobs`.

`import` validates the whole bundle first: header version, schema, exact
counts, append-only links and conflicting existing IDs. It writes every
record in one transaction, so a bad line, missing record or conflict writes
nothing. It replays the bundle's ingest runs to restore each source's current
and previous snapshot pointer and stale state. Pins are local state and are
not exported. Import never enables a source.

```json
{"kind":"sources-bundle","schema_version":1,"bundle_version":1,"tool_version":"dev","exported_at":"2026-12-11T00:00:00Z","complete":true,"counts":{"sources-source-release":2,"sources-fact":1}}
```

`store backup` writes a consistent SQLite copy including history, aliases,
matches, conflicts, snapshots, pins and cache; `--blobs` copies the
content-addressed raw payload directory beside it. A backup or bundle target
must not already exist.

The store schema is version 2 and migrates by appending a version, never
rewriting an applied migration. Version 2 adds the local `subject_history`
table for replaced inventory subject revisions; the wire `sources-subject`
record and every record schema version stay at 1. Adding the bundle record
kind and the optional snapshot `as_of` was additive in version 1. See
[records.md](records.md) for the wire shapes and
[matching.md](matching.md) for subject revisions and matches.

## Failure behavior

If there is no cache and no fact, or the source is disabled or offline, the
answer is `unavailable`, not `not-found` and not "supported". A fresh cache is
served without a request. A stale cache with a reachable source is refetched
and updated only on success. A stale cache with an unreachable source is
served marked stale or errors by policy, never silently. A definite not-found
is exposed as "not found", not "unaffected". Two disagreeing sources keep both
facts and a conflict rather than a silent winner.

`scripts/check.sh` and the tests are offline: they use temporary data
directories, fixtures and fake services. No test contacts eol.network or
endoflife.date.
