#!/bin/sh
# check.sh is CI: required files, docs links, format, vet, tests, build and
# command smoke tests. It uses no network.
set -eu
cd "$(dirname "$0")/.." || exit 1

fail() {
	printf 'FAIL: %s\n' "$*" >&2
	exit 1
}

echo "== required files"
for file in README.md AGENTS.md VERSIONING.md LICENSE go.mod go.sum \
	cmd/sources/main.go internal/app/app.go internal/app/validate.go \
	internal/schema/schema.go internal/schema/check.go \
	internal/records/records.go internal/records/validate.go internal/records/stream.go \
	internal/pack/pack.go internal/pack/validate.go internal/pack/replay.go \
	internal/jsonx/jsonx.go internal/validate/validate.go \
	internal/egress/egress.go internal/ratelimit/ratelimit.go \
	internal/fetch/fetch.go internal/source/source.go internal/builtin/builtin.go \
	internal/app/fetch.go internal/app/store.go internal/app/match.go \
	internal/match/normalize.go internal/match/version.go internal/match/identifiers.go \
	internal/match/evaluate.go internal/match/apply.go internal/store/identity.go \
	docs/matching.md \
	internal/blob/blob.go internal/cache/cache.go internal/policy/policy.go \
	internal/store/store.go internal/store/commit.go internal/store/facts.go \
	internal/store/cache.go internal/store/snapshots.go internal/store/state.go \
	internal/store/bundle.go internal/store/files.go internal/store/policy.go \
	internal/builtin/packs/eol-network.yaml internal/builtin/packs/endoflife-date.yaml \
	internal/builtin/packs/fixtures/eol-network/request.json \
	internal/builtin/packs/fixtures/eol-network/response.json \
	internal/builtin/packs/fixtures/eol-network/observations.jsonl \
	internal/builtin/packs/fixtures/endoflife-date/request.json \
	internal/builtin/packs/fixtures/endoflife-date/response.json \
	internal/builtin/packs/fixtures/endoflife-date/observations.jsonl \
	internal/version/version.go docs/packs.md docs/records.md docs/fetching.md \
	docs/storage.md docs/sources.md internal/store/sources.go \
	testdata/packs/custom/acme-observatory/acme-observatory.yaml \
	testdata/packs/custom/acme-observatory/request.json \
	testdata/packs/custom/acme-observatory/response.json \
	testdata/packs/custom/acme-observatory/observations.jsonl \
	testdata/golden/fetch-eol-network.jsonl testdata/golden/fetch-endoflife-date.jsonl \
	schema/pack.schema.json schema/vocabulary.json \
	schema/sources-source-definition.schema.json schema/sources-source-release.schema.json \
	schema/sources-source-entity.schema.json schema/sources-subject.schema.json \
	schema/sources-subject-alias.schema.json schema/sources-raw-observation.schema.json \
	schema/sources-observation.schema.json schema/sources-fact.schema.json \
	schema/sources-match.schema.json schema/sources-conflict.schema.json \
	schema/sources-cache-entry.schema.json schema/sources-snapshot.schema.json \
	schema/sources-ingest-run.schema.json schema/sources-bundle.schema.json \
	testdata/packs/valid/acme-lifecycle.yaml testdata/packs/valid/request.json \
	testdata/packs/valid/response.json testdata/packs/valid/observations.jsonl \
	testdata/records/valid/all.jsonl \
	testdata/records/matching/release.jsonl testdata/records/matching/subjects.jsonl \
	scripts/check.sh scripts/release.sh scripts/install.sh \
	scripts/test-packaging.sh .chainkit/package.sh; do
	[ -s "$file" ] || fail "missing or empty $file"
done

echo "== documentation links"
PYTHONDONTWRITEBYTECODE=1 python3 -I - <<'PY'
import pathlib
import re
import sys

root = pathlib.Path(".")
skip = {".git", "bin", "dist", ".tmp"}
pages = sorted(
    path for path in root.rglob("*.md")
    if not skip.intersection(path.parts)
)
linked = set()
problems = []
for path in pages:
    for target in re.findall(r"\]\(([^)]+)\)", path.read_text(encoding="utf-8")):
        target = target.split("#", 1)[0].strip()
        if not target or "://" in target or target.startswith(("mailto:", "#")):
            continue
        if target.startswith("<") and target.endswith(">"):
            target = target[1:-1]
        resolved = (path.parent / target).resolve()
        # A suite-level link such as ../AGENTS.md exists in the main
        # checkout but not in a step worktree; do not fail on a target that
        # leaves this repository's root.
        try:
            resolved.relative_to(root.resolve())
        except ValueError:
            continue
        if not resolved.exists():
            problems.append(f"{path}: missing link target {target}")
        linked.add(resolved)
for path in pages:
    if path.name in ("README.md", "AGENTS.md"):
        continue
    if path.resolve() not in linked:
        problems.append(f"{path}: not linked from README.md or AGENTS.md")
if problems:
    print("\n".join(problems), file=sys.stderr)
    sys.exit(1)
PY

echo "== format"
unformatted=$(gofmt -l .)
if [ -n "$unformatted" ]; then
	printf 'gofmt needed:\n%s\n' "$unformatted" >&2
	exit 1
fi

echo "== vet"
go vet ./...

echo "== tests"
go test -count=1 ./...

echo "== build"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
CGO_ENABLED=0 go build -trimpath -o "$tmp/sources" ./cmd/sources

echo "== smoke"
"$tmp/sources" version | grep -Fq '"kind":"version"'
"$tmp/sources" --describe | grep -Fq '"summary"'
"$tmp/sources" --help | grep -Fq 'fetch'
"$tmp/sources" help >/dev/null
"$tmp/sources" pack validate testdata/packs/valid/acme-lifecycle.yaml
"$tmp/sources" pack describe testdata/packs/valid/acme-lifecycle.yaml | grep -Fq '"kind":"sources-source-definition"'
"$tmp/sources" validate testdata/packs/valid/acme-lifecycle.yaml
custom=testdata/packs/custom/acme-observatory/acme-observatory.yaml
"$tmp/sources" pack validate "$custom"
"$tmp/sources" pack describe "$custom" | grep -Fq '"id":"acme-observatory"'
"$tmp/sources" fetch --pack "$custom" --fixture observatory |
	grep -Fq '"predicate":"support_status"'
cdata="$tmp/custom"
"$tmp/sources" pack import "$custom" --data "$cdata" |
	grep -Fq '"origin":"import"'
"$tmp/sources" pack list --data "$cdata" | grep -Fq '"source_id":"acme-observatory"'
"$tmp/sources" pack show acme-observatory --data "$cdata" |
	grep -Fq '"kind":"sources-source-definition"'
"$tmp/sources" pack remove acme-observatory --data "$cdata"
if "$tmp/sources" pack list --data "$cdata" | grep -Fq 'acme-observatory'; then
	fail "removed pack still listed"
fi
"$tmp/sources" validate testdata/records/valid/all.jsonl
"$tmp/sources" fetch --describe | grep -Fq '"name":"fetch"'
"$tmp/sources" fetch --builtin eol-network --fixture exact-and-similar --enable |
	grep -Fq '"kind":"sources-observation"'
"$tmp/sources" fetch --builtin endoflife-date --fixture full-dataset --enable |
	grep -Fq '"predicate":"support_status"'
data="$tmp/data"
imported="$tmp/imported"
"$tmp/sources" store init --data "$data"
"$tmp/sources" fetch --builtin eol-network --fixture exact-and-similar --enable --save --data "$data" |
	grep -Fq '"kind":"sources-raw-observation"'
"$tmp/sources" cache verify --data "$data"
"$tmp/sources" ingest testdata/records/valid/all.jsonl --data "$data" >/dev/null
"$tmp/sources" facts list --current --data "$data" |
	grep -Fq '"x-stale"'
"$tmp/sources" snapshot current --source-release srel-acme-lifecycle-1 --data "$data" |
	grep -Fq '"kind":"sources-snapshot"'
"$tmp/sources" store backup --out "$tmp/backup.sqlite" --data "$data"
"$tmp/sources" export --out "$tmp/bundle.jsonl" --data "$data"
grep -Fq '"kind":"sources-bundle"' "$tmp/bundle.jsonl"
"$tmp/sources" store init --data "$imported"
"$tmp/sources" import "$tmp/bundle.jsonl" --data "$imported"
"$tmp/sources" facts list --current --data "$imported" |
	grep -Fq '"id":"fact-acme-eol-1"'
"$tmp/sources" cache clear --data "$data"

mdata="$tmp/matching"
"$tmp/sources" store init --data "$mdata"
"$tmp/sources" ingest testdata/records/matching/release.jsonl --data "$mdata" >/dev/null
"$tmp/sources" subject put testdata/records/matching/subjects.jsonl --data "$mdata" >"$tmp/matches.jsonl"
grep -Fq '"subject_id":"subj-widgetapp-85"' "$tmp/matches.jsonl"
grep -Fq '"status":"ambiguous"' "$tmp/matches.jsonl"
"$tmp/sources" match ambiguous --data "$mdata" | grep -Fq '"kind":"sources-match"'
"$tmp/sources" match unmatched --data "$mdata" | grep -Fq '"id":"subj-router-9300"'
"$tmp/sources" alias add subj-router-9300 --alias ACME-WR4K --kind scanner \
	--actor smoke --data "$mdata" | grep -Fq '"tier":3'
match_id=$("$tmp/sources" match list --status proposed --subject subj-widgetapp-85 --data "$mdata" |
	python3 -c 'import json,sys; print(json.loads(sys.stdin.readline())["id"])')
"$tmp/sources" match confirm "$match_id" --actor smoke --note smoke --data "$mdata" |
	grep -Fq '"status":"confirmed"'
"$tmp/sources" match re-evaluate --subject subj-widgetapp-85 --data "$mdata" >/dev/null
"$tmp/sources" match list --status confirmed --data "$mdata" | grep -Fq '"tier":0'
"$tmp/sources" match conflicts --open --data "$data" | grep -Fq '"kind":"sources-conflict"' 

if "$tmp/sources" fetch --builtin eol-network --fixture exact-and-similar >/dev/null 2>&1; then
	fail "disabled built-in fetched without --enable"
fi
if "$tmp/sources" pack validate testdata/packs/invalid/trust-self-promotion.yaml >/dev/null 2>&1; then
	fail "invalid pack passed validation"
fi
if "$tmp/sources" pack validate testdata/packs/invalid/secret-fixture.yaml >/dev/null 2>&1; then
	fail "secret fixture pack passed validation"
fi

echo "== packaging"
scripts/test-packaging.sh

if command -v shellcheck >/dev/null 2>&1; then
	echo "== shellcheck"
	shellcheck scripts/check.sh scripts/release.sh scripts/install.sh \
		scripts/test-packaging.sh
else
	echo "== shellcheck (not installed, skipped)"
fi

echo "all checks passed"
