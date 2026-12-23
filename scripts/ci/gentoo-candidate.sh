#!/usr/bin/env bash
# Install a staged GoCDM candidate in a disposable Gentoo container.
set -euo pipefail

candidate=$(realpath -- "${1:?candidate directory}")
version=${2:?stable version}
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]
pkg="gocdm-bin-$version"
work=$(mktemp -d)
container=
cleanup() {
  if [[ -n "$container" ]]; then docker rm -v "$container" >/dev/null || true; fi
  rm -rf "$work"
}
trap cleanup EXIT
overlay="$work/overlay"
distfiles="$work/distfiles"
mkdir -p "$overlay/profiles" "$overlay/metadata" "$overlay/app-misc/gocdm-bin" "$distfiles"
printf '%s\n' gocdm-smoke > "$overlay/profiles/repo_name"
printf '%s\n' 8 > "$overlay/profiles/eapi"
printf '%s\n' app-misc > "$overlay/profiles/categories"
printf '%s\n' 'masters = gentoo' 'thin-manifests = true' 'manifest-hashes = BLAKE2B SHA512' 'manifest-required-hashes = BLAKE2B SHA512' > "$overlay/metadata/layout.conf"
cp -- "$candidate/$pkg.ebuild" "$overlay/app-misc/gocdm-bin/"
for arch in amd64 arm64; do
  archive="gocdm_${version}_linux_${arch}.tar.gz"
  if [[ -f "$candidate/$archive" ]]; then
    cp -- "$candidate/$archive" "$distfiles/$pkg-$archive"
  else
    gh release download "v$version" --repo arran4/gocdm --pattern "$archive" --output "$distfiles/$pkg-$archive"
  fi
done
# Use the same two pinned images as the Pull Packager Gentoo smoke tests.
stage3=gentoo/stage3@sha256:b49a69efcf22e141a2cc5e6a08fe75d651463d8ecec0ec055c2da4b97056ec89
portage=gentoo/portage@sha256:ba123797c5c0f8b5c3de0af4cddbaf5878e9d277161dbdb45e740c7d449f7058
container=$(docker create -v /var/db/repos/gentoo "$portage" /bin/true)
docker run --rm --network none --volumes-from "$container:ro" \
  --mount "type=bind,src=$overlay,dst=/candidate-overlay,readonly" \
  --mount "type=bind,src=$distfiles,dst=/candidate-distfiles,readonly" \
  "$stage3" /bin/bash -euc '
    pkg=$1
    mkdir -p /etc/portage/repos.conf /etc/portage/package.accept_keywords
    printf "%s\n" "[gentoo]" "location = /var/db/repos/gentoo" "auto-sync = no" > /etc/portage/repos.conf/gentoo.conf
    printf "%s\n" "[gocdm-smoke]" "location = /var/db/repos/smoke" "masters = gentoo" "auto-sync = no" > /etc/portage/repos.conf/smoke.conf
    printf "%s\n" "app-misc/gocdm-bin ~amd64" > /etc/portage/package.accept_keywords/gocdm
    # Keep the host artifacts read-only; all Portage writes stay inside.
    mkdir -p /var/db/repos/smoke /var/cache/distfiles
    cp -R /candidate-overlay/. /var/db/repos/smoke/
    cp -R /candidate-distfiles/. /var/cache/distfiles/
    # Only filesystem/package operations run; no login, getty or services.
    chown -R portage:portage /var/cache/distfiles /var/db/repos/smoke/app-misc/gocdm-bin
    ebuild "/var/db/repos/smoke/app-misc/gocdm-bin/$pkg.ebuild" manifest
    emerge --color=n --ask=n --oneshot "=app-misc/$pkg::gocdm-smoke"
    test -d "/var/db/pkg/app-misc/$pkg"
    test "$(readlink -f /opt/bin/gocdm)" = /usr/bin/gocdm
    /usr/bin/gocdm --help
    doc="/usr/share/doc/$pkg"
    for name in README.md license.txt profile.sh cdmrc.example; do
      test -f "$doc/$name" || test -f "$doc/$name.bz2" || test -f "$doc/$name.gz"
    done
    test -f /usr/share/gocdm/themes/default
  ' bash "$pkg"
