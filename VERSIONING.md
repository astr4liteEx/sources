# Versioning

The repository has no remote and nothing is pushed, tagged or published.
`scripts/release.sh --snapshot` builds local Linux amd64 and arm64 archives
with `SHA256SUMS`; a non-snapshot run requires HEAD to be on a `v*` tag, and
the archive name omits the leading `v`. Archives contain `bin/sources`,
`install.sh`, `.chainkit/package.sh`, the README, LICENSE, AGENTS.md,
VERSIONING.md, `schema/`, `docs/` and a `VERSION` file.

`internal/version.Version` is `dev` in a checkout. Release builds stamp it at
link time:

```sh
version=0.1.0
go build -trimpath \
  -ldflags "-X github.com/astr4liteEx/sources/internal/version.Version=$version" \
  -o bin/sources ./cmd/sources
```

`scripts/install.sh` builds from a checkout; an archive's `install.sh` copies
the stamped binary. Both accept `--bin-dir`.

Record-schema versions are separate from the tool version. `sources version`
advertises the shared `version`, `command` and `problem` kinds plus every
source-platform record kind at schema version 1. When a command first emits a
kind this repository owns, add the kind to `cli.Tool.SchemaVersions` and bump it
only by the protocol's compatibility rules (chainkit `docs/protocol.md` P1.5).

The source-pack schema and the fact vocabulary have their own versions:
`internal/schema.PackVersion` and `internal/schema.VocabularyVersion`. They are
published as [`schema/pack.schema.json`](schema/pack.schema.json) and
[`schema/vocabulary.json`](schema/vocabulary.json). Adding a predicate or
changing an existing pack meaning needs a new version and a compatibility
note; do not change a published version in place.

Step 03.3 adds optional extraction and transport members to pack schema
version 1: `rate_limit`, auth `required`/`header`/`scheme`, `nested`,
`identifier_lists`, `as_of`, `upstream_version`, and field
`optional`/`values`/`default`/`at`/`valid_from`/`valid_to`/`cases`. They are
optional, do not change the meaning of an existing pack, and a pack that uses
them gets a new content hash. A validator that does not know them refuses the
pack rather than guessing; this is the ordinary unknown-member rule, not a
silent schema change.

A pack's canonical form is deterministic JSON of the complete parsed document,
including `x-*` members. Its content hash is `sha256:` plus the digest of those
bytes; its policy hash covers only the `policy` member. Hash algorithm or
canonicalization changes are a packaging change and need a compatibility note,
because an installed release and its cache keys are identified by them.
