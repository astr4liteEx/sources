# Agent notes

Follow the suite rules in [`../AGENTS.md`](../AGENTS.md). Read
[`chainkit/docs/protocol.md`](../chainkit/docs/protocol.md) and
[`chainkit/docs/style.md`](../chainkit/docs/style.md) before changing a command
or a record. This repository was created by step 03.1; keep a change inside the
step that names it.

## Boundaries

- `sources` is the inventory-facing source and fact platform. It owns source
  packs, network egress, raw payloads, observations, durable facts, snapshots,
  caches, matches, conflicts and provenance. It does not own the inventory
  (assetlist), verdicts (assetcheck), report content or knowledgebase content,
  and it must not depend on knowledgebase.
- Local-first and Linux-only. One binary, local files and a local SQLite store;
  no server, daemon or hosted dependency.
- JSON Lines records on the process boundary. Every record has `kind` and
  `schema_version`; unknown members are preserved and filters pass through
  records they do not own.
- **No network in tests or the default check.** Use fixtures and fake services;
  a live source check is explicit and opt-in. Never make a test depend on a
  real source, a real scan, a report or client data.
- Source packs are data with explicit trust. Declarative packs do not execute
  code, and a pack cannot raise its own trust. See
  [`docs/packs.md`](docs/packs.md) and [`docs/records.md`](docs/records.md).
- Secrets come from environment variables or a file, never argv, a pack, a
  fixture, a log, an export or a record.
- Fixtures use documentation addresses (`192.0.2.0/24`, `198.51.100.0/24`,
  `2001:db8::/32`) and `example.test` names.

## Working rules

- Step 03.2 defines the pack schema, records, vocabulary and validation.
  Step 03.3 adds the two built-in packs, bounded HTTPS egress, rate
  limits/auth references and the `sources fetch` fixture/live surface. Step
  03.4 adds the local durable store, request cache, snapshots, per-predicate
  policy and versioned export/import. 03.5 adds canonical subjects and
  aliases, tiered matching, review queues, manual decisions and re-evaluation.
  03.6 adds the assetcheck query contract. 03.7 adds the hand-written custom
  pack in `testdata/packs/custom/acme-observatory/`, the local
  list/describe/validate/import surface and `docs/sources.md`. Do not turn
  packs into a scraper, DAG or registry, and do not add a process-extension
  loader before plan 06.
- `scripts/check.sh` is CI and must pass. It runs `gofmt`, `go vet`, `go test`,
  a static build, the command smoke tests and ShellCheck when it is installed.
- Do not weaken, skip or delete a test to make a check pass. Fix the code.
- Add a test with every behaviour change. Keep `internal/version` the only
  version source.
- Do not add a remote, push, publish or tag. Local snapshot archives are built
  by `scripts/release.sh`; see [`VERSIONING.md`](VERSIONING.md).
