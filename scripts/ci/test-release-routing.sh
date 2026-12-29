#!/usr/bin/env bash
# Exercise the actual inline CI router rather than a separate implementation.
set -euo pipefail
root=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT

# The route step is kept inline so routing a closed fork PR needs no checkout.
# Extract only its Bash run block; fail if the step cannot be found.
awk '
  /^      - id: decide$/ { step=1; next }
  step && /^        run: \|$/ { body=1; next }
  body && /^          / { sub(/^          /, ""); print; next }
  body && /^$/ { print; next }
  body { exit }
' "$root/.github/workflows/ci.yml" > "$work/route.sh"
[[ -s "$work/route.sh" ]]

check() {
  local event=$1 action=$2 ref=$3 mode=$4 schedule=$5 code=$6 build=$7 release=$8
  : > "$work/output"
  GITHUB_EVENT_NAME="$event" EVENT_ACTION="$action" GITHUB_REF="$ref" \
    MODE="$mode" EVENT_SCHEDULE="$schedule" GITHUB_OUTPUT="$work/output" \
    bash "$work/route.sh"
  printf 'run_code_checks=%s\nrun_build=%s\nrun_release=%s\n' "$code" "$build" "$release" > "$work/expected"
  if ! diff -u "$work/expected" "$work/output"; then
    printf 'Routing failed: event=%s action=%s ref=%s mode=%s schedule=%s\n' "$event" "$action" "$ref" "$mode" "$schedule" >&2
    exit 1
  fi
}

check release published refs/tags/v0.0.32 '' '' true false false
check release published refs/tags/test-1 '' '' true false false
check push '' refs/tags/v0.0.32 '' '' true true true
check push '' refs/tags/v0.0.32-rc.1 '' '' true true true
check push '' refs/tags/test-1 '' '' true true false
check push '' refs/heads/master '' '' true false false
check pull_request opened refs/pull/1/merge '' '' true false false
check pull_request closed refs/heads/master '' '' false false false
check workflow_dispatch '' refs/heads/master release-patch '' true true true
check workflow_dispatch '' refs/heads/master release-rc '' true true true
check workflow_dispatch '' refs/heads/master build '' true true false
check workflow_dispatch '' refs/heads/master lint-fix '' true false false
check schedule '' refs/heads/master '' '17 3 1 * *' true true false
check schedule '' refs/heads/master '' '41 2 * * *' true false false
echo 'Release routing regression checks passed'
