#!/usr/bin/env bash
set -euo pipefail

# Build every Dockerfile the toolchain-manager's golden files hold and run
# giantswarm/agent-toolchains' toolchain contract check on it beside each
# Harness image it declares.
#
# Usage: scripts/check-golden-toolchains.sh <agent-toolchains checkout> [<dir>...]
#   (default: every golden toolchain and init_source's example)

if [[ $# -lt 1 ]]; then
  echo "usage: $0 <agent-toolchains checkout> [<dir>...]" >&2
  exit 2
fi
contract="$1"
shift
root="$(cd "$(dirname "$0")/.." && pwd)"
golden="${root}/internal/api/testdata/golden"

if [[ $# -gt 0 ]]; then
  dirs=("$@")
else
  mapfile -t dirs < <(find "${golden}/toolchains" "${golden}/init/toolchains" -mindepth 2 -maxdepth 2 -name Dockerfile -printf '%h\n' | sort)
fi

build_toolchain() {
  local dir="$1" image="$2"
  local -a build_args=(-t "$image")
  if [[ -n ${ALPINE_IMAGE_MIRROR:-} ]]; then
    local instruction base
    while read -r instruction base _; do
      if [[ "$instruction" == FROM && "$base" =~ ^docker\.io/library/alpine:[^@]+@sha256:[0-9a-f]{64}$ ]]; then
        build_args+=(--build-context "$base=docker-image://${ALPINE_IMAGE_MIRROR}@${base##*@}")
      fi
    done < "$dir/Dockerfile"
  fi
  if [[ "$(realpath "$dir")" == "${golden}/toolchains/go" ]]; then
    # Alpine replaces old Go patches in its stable repository. Keep the
    # exact pin for the generator's golden tests and let apk choose a patch
    # in the same Go minor series for this runtime check.
    sed -E 's/^( +)go=([0-9]+\.[0-9]+)\.[0-9]+-r[0-9]+( +\\)$/\1go~\2\3/' "$dir/Dockerfile" |
      docker build "${build_args[@]}" -f - "$dir"
  else
    docker build "${build_args[@]}" "$dir"
  fi
}

failed=0
for dir in "${dirs[@]}"; do
  name=$(basename "$dir")
  image="toolchain-manager-golden/${name}:check"
  echo "::group::${dir#"${root}"/}"
  if ! build_toolchain "$dir" "$image"; then
    echo "FAIL  ${dir#"${root}"/}: the build failed"
    failed=1
  elif ! "${contract}/scripts/toolchain-contract.sh" "$image" "${contract}/harnesses"; then
    failed=1
  fi
  echo "::endgroup::"
done

exit "$failed"
