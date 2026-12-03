---
title: GoCDM
---
# Choose a session from your terminal

GoCDM is a terminal session selector for console shells, X11 and Wayland. As an
ordinary user, run it after login to choose a desktop or shell without authenticating
again. A PAM-enabled build can also serve as a Linux getty login manager.

[Install and choose your first session](docs/getting-started/) ·
[Configure GoCDM](docs/configuration/) · [Recover from a failed login](docs/recovery/)

This site follows the development branch. The latest published binary is v0.0.26,
which predates the merged login repairs. Security and PAM work remains open;
normal-release readiness and real-VT login validation are still being assessed.
Use the [issue tracker](https://github.com/arran4/gocdm/issues) for current status.
Instructions for direct getty use are for controlled testing with a recovery console.

Linux is the primary platform. BSD support is secondary; the direct login and X11
paths have platform restrictions. Headless tests do not prove a working graphical
or real-console login on your system.

GoCDM is a Go port and extension of [CDM](https://github.com/evertiro/cdm).
The repository includes the [GPL v2 license](https://github.com/arran4/gocdm/blob/master/license.txt).
