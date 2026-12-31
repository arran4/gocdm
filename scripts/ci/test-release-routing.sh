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
cd "$root"
mkdir "$work/bin"
cat > "$work/bin/gh" <<'MOCK'
#!/usr/bin/env bash
set -euo pipefail
[[ "$*" == "api --paginate repos/fixture/gocdm/releases?per_page=100" ]]
case "${FIXTURE_RELEASE:-absent}" in
  absent) printf '%s\n' '[{"tag_name":"v0.0.31","draft":false}]' '[]' ;;
  published) printf '%s\n' '[]' '[{"tag_name":"v0.0.32","draft":false}]' ;;
  draft) printf '%s\n' '[{"tag_name":"v0.0.32","draft":true}]' ;;
  duplicate) printf '%s\n' '[{"tag_name":"v0.0.32","draft":false},{"tag_name":"v0.0.32","draft":true}]' ;;
  malformed) printf '%s\n' '{"message":"bad response"}' ;;
  error) exit 1 ;;
esac
MOCK
chmod +x "$work/bin/gh"
export PATH="$work/bin:$PATH" GITHUB_REPOSITORY=fixture/gocdm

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
FIXTURE_RELEASE=published check push '' refs/tags/v0.0.32 '' '' false false false
# Existing draft and ambiguous/failed lookup must not route into any build.
for fixture in draft duplicate malformed error; do
  : > "$work/output"
  if FIXTURE_RELEASE="$fixture" GITHUB_EVENT_NAME=push EVENT_ACTION='' GITHUB_REF=refs/tags/v0.0.32 \
      MODE='' EVENT_SCHEDULE='' GITHUB_OUTPUT="$work/output" bash "$work/route.sh"; then
    echo "Unexpected success for $fixture release" >&2; exit 1
  fi
  [[ ! -s "$work/output" ]]
done
# The same helper is used under the producer's immutable-tag concurrency lock.
[[ $(FIXTURE_RELEASE=published bash scripts/ci/release-state.sh v0.0.32) == published ]]
[[ $(FIXTURE_RELEASE=draft bash scripts/ci/release-state.sh v0.0.32) == draft ]]
[[ $(bash scripts/ci/release-state.sh v0.0.32) == absent ]]
check push '' refs/tags/v0.0.32-rc.1 '' '' true true true
check push '' refs/tags/test-1 '' '' true true false
check push '' refs/heads/master '' '' true false false
check pull_request opened refs/pull/1/merge '' '' true false false
check pull_request closed refs/heads/master '' '' false false false
check workflow_dispatch '' refs/heads/master release-patch '' true true true
check workflow_dispatch '' refs/heads/master release-rc '' true true true
check workflow_dispatch '' refs/heads/master release-test '' true true true
check workflow_dispatch '' refs/heads/master release-alpha '' true true true
check workflow_dispatch '' refs/heads/master release-minor '' true true true
check workflow_dispatch '' refs/heads/master release-major '' true true true
check workflow_dispatch '' refs/heads/master build '' true true false
check workflow_dispatch '' refs/heads/master lint-fix '' true false false
check schedule '' refs/heads/master '' '17 3 1 * *' true true false
check schedule '' refs/heads/master '' '41 2 * * *' true false false
echo 'Release routing regression checks passed'
