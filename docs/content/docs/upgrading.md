---
title: Releases, upgrades and Gentoo
weight: 80
---
# Releases, upgrades and Gentoo

The [published releases](https://github.com/arran4/gocdm/releases) currently end at
v0.0.26. That version predates the login repairs and this architecture work. Read
release notes and security status before selecting a binary; a new documentation
site does not imply a new stable release.

Release assets include Linux amd64 and arm64 archives and package variants.
For packages built from this development tree, choose one PAM or nopam variant;
the native packages share supplemental file paths and declare a mutual conflict. Match
your architecture and PAM requirements. Verify a downloaded asset against the
release's `checksums.txt`, inspect archive contents before extracting, and check the
runtime loader/PAM dependencies on your distribution. The build-time CLI generator
is not needed to run an installed GoCDM binary.

The PAM release build uses glibc and requires the matching runtime loader and
`libpam.so.0`. For Alpine's musl environment, use the static nopam build for
ordinary session selection or build the PAM variant on the target distribution.
Packaging a glibc binary in an APK archive does not make it a native musl binary.

Before upgrading a login-manager deployment, keep the previous binary and a working
recovery VT. Test the new binary in user mode, then on the spare VT. Keep config and
state backups; if an old version created root-owned state, inspect and repair the
specific paths rather than making the whole home writable. Roll back the binary and
opt-in service changes if validation fails.

## Gentoo

The maintainer's [arrans_overlay](https://github.com/arran4/arrans_overlay) contains
`app-misc/gocdm-bin`. If that overlay is already configured, inspect the proposed
installation with `emerge -pv app-misc/gocdm-bin` before installing it.

Packaging completeness, runtime dependencies, installed examples and the updater
remain tracked in [overlay issue #1053](https://github.com/arran4/arrans_overlay/issues/1053).
Do not assume the current ebuild installs this website, themes or profile examples.
Check the installed binary path with `command -v gocdm` and use that absolute path
in a getty service; a pre-login PATH can differ from your interactive shell.
No verified new Gentoo package release is claimed by this guide.
