# Gentoo binary package

The canonical recipe is [app-misc/gocdm-bin/gocdm-bin-9999.ebuild](app-misc/gocdm-bin/gocdm-bin-9999.ebuild). The 9999 filename is a source placeholder, **not** a live ebuild. Copy or download it under the actual released version (for example `gocdm-bin-0.0.30.ebuild`) before using Portage. Portage derives PV and P from the name, so local -rN revisions use the same upstream distfiles. Do not rewrite the recipe for version bumps.

GoReleaser publishes `gocdm-bin-VERSION.ebuild` beside the Linux binary archives and includes it in checksums.txt. The category header is metadata for an overlay importer; the asset itself is a normal ebuild. Verify the checksum and review the recipe before importing; generate the destination Manifest from the binary distfiles. The overlay owns its metadata.xml, revisions, deduplication and publication policy. No cross-repository credentials are required.

The recipe installs the PAM-enabled binary in /usr/bin, retains /opt/bin/gocdm for existing configurations, declares PAM/glibc, and installs docs and themes. It does not enable a display manager or modify PAM or shell startup files.
