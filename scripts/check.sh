#!/bin/sh
# check.sh is CI: format, vet, test, build and the command smoke test.
set -eu
cd "$(dirname "$0")/.." || exit 1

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
"$tmp/sources" --help >/dev/null
"$tmp/sources" help >/dev/null

if command -v shellcheck >/dev/null 2>&1; then
	echo "== shellcheck"
	shellcheck scripts/check.sh
else
	echo "== shellcheck (not installed, skipped)"
fi

echo "all checks passed"
