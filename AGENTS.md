# Agent notes

Follow the rebuild rules in [`../AGENTS.md`](../AGENTS.md). This repository was
created by step 03.1; keep a change inside the step that names it. Do not add
source packs, fetching, storage, matching, report pins or assetcheck
integration before their steps (03.2+).

## Boundaries

- Local-first and Linux-only. One binary, `sources`; no server, daemon or
  hosted dependency.
- JSON Lines records on the process boundary. Every record has `kind` and
  `schema_version`; unknown members are preserved and filters pass through
  records they do not own.
- No network in the default check or default tests. Use fixtures and fake
  services; live-source tests are opt-in.
- Secrets come from environment variables or a `0600` file, never argv, a
  pack, a fixture, a log, an export or a record.
- Source packs are data with explicit trust. Declarative packs do not execute
  code, and a pack cannot raise its own trust.
- Never commit real inventories, scans, client data, tokens or private paths.
  Fixtures use documentation addresses and invented products.

## Working rules

- `scripts/check.sh` is the gate and must pass. It runs the required-file and
  docs-link check, `gofmt`, `go vet`, `go test`, a static build and the
  `--describe`/`help`/`version` smoke tests.
- Do not weaken, skip or delete a test to make a check pass. Fix the code.
- Add a test with every behaviour change. Keep `internal/version` the only
  version source.
- Do not add a remote, push, tag or release. The repository stays local.
- Keep every relative documentation link working; README.md and AGENTS.md must
  link every other tracked page.
