#!/bin/sh
# The gate every commit passes: required files and docs links, format, vet,
# tests, a static build and the command smoke tests. No network is used.
set -eu
cd "$(dirname "$0")/.."

fail() {
	printf 'FAIL: %s\n' "$*" >&2
	exit 1
}

echo "== required files"
for file in README.md AGENTS.md LICENSE .gitignore go.mod \
	cmd/sources/main.go internal/app/app.go internal/version/version.go \
	scripts/check.sh; do
	[ -s "$file" ] || fail "missing or empty $file"
done

grep -q '^module github.com/astr4liteEx/sources$' go.mod ||
	fail "go.mod has the wrong module path"
grep -q '^go 1\.27' go.mod || fail "go.mod does not require Go 1.27"
grep -q 'scripts/check.sh' AGENTS.md || fail "AGENTS.md does not name scripts/check.sh"
for phrase in 'Local-first' 'Linux-only' 'No network in the default check' \
	'environment variables or a file' 'Source packs are data with explicit trust' \
	'No remote'; do
	grep -Fq "$phrase" README.md || fail "README.md does not state: $phrase"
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
[ -z "$unformatted" ] || fail "not gofmt'd: $unformatted"

echo "== vet"
go vet ./...

echo "== tests"
go test -count=1 ./...

echo "== static build"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o "$tmp/sources" ./cmd/sources

echo "== smoke"
want_describe='{"summary":"Local inventory source and fact platform","usage":"sources <command> [flags]","version":"0.0.0-dev"}'
got_describe=$("$tmp/sources" --describe)
[ "$got_describe" = "$want_describe" ] ||
	fail "describe = $got_describe"

want_version='{"kind":"version","schema_version":1,"version":"0.0.0-dev","schema_versions":{}}'
got_version=$("$tmp/sources" version)
[ "$got_version" = "$want_version" ] || fail "version = $got_version"

"$tmp/sources" help | grep -Fq 'sources <command>' || fail "help has no usage"

echo "all checks passed"
