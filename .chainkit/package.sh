# shellcheck shell=bash
# Sourced by chainkit's shared release and install scripts.
# shellcheck disable=SC2034
package_name=sources
# shellcheck disable=SC2034
package_strip_v=1
# shellcheck disable=SC2034
package_version_var=github.com/astr4liteEx/sources/internal/version.Version
# shellcheck disable=SC2034
package_builds=("bin/sources=./cmd/sources")
# shellcheck disable=SC2034
package_files=("README.md=README.md" "LICENSE=LICENSE" "AGENTS.md=AGENTS.md" \
	"VERSIONING.md=VERSIONING.md" "schema=schema" "docs=docs")

package_stage() {
	local stage=$1 version=$3
	find "$stage" -type d -exec chmod 755 {} +
	printf '%s\n' "$version" >"$stage/VERSION"
	chmod 644 "$stage/VERSION"
}
