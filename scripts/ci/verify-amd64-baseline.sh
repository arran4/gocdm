#!/usr/bin/env bash
# Check the actual PAM-enabled binary before GoReleaser publishes it.
set -euo pipefail
export LC_ALL=C
target=${1:?build target}
binary=${2:?built executable}
case "$target" in
  linux_amd64 | linux_amd64_*) ;;
  *) exit 0 ;;
esac

notes=$(readelf -nW "$binary")
printf '%s\n' "$notes"
if grep -E 'x86 ISA needed:.*x86-64-v[234]' <<< "$notes"; then
  echo "Generic amd64 binary must not require x86-64-v2 or newer." >&2
  exit 1
fi
# The ELF declaration alone cannot prove that no newer instruction is used.
# The hosted release and snapshot jobs install QEMU; ordinary local builds
# need no emulator. These are only process-start checks, not PAM login tests.
if [[ ${GITHUB_ACTIONS:-} == true ]]; then
  timeout 30s qemu-x86_64 -cpu SandyBridge "$binary" version
fi
