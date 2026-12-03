# GoCDM

A terminal-based Linux session selector and PAM-aware login manager for console,
X11 and Wayland. Ordinary users can choose a session after login without authenticating again.

Start with the [user guide](https://arran4.github.io/gocdm/) for installation,
configuration, autostart, spare-VT login testing, troubleshooting and recovery.
The guide follows development; the latest published release is v0.0.26 and predates
the merged login repairs. Security/PAM work and real-system validation remain open.

```sh
go build -o build/gocdm ./cmd/gocdm
# Run from an already-authenticated interactive console:
./build/gocdm -mode=user
```

A normal Linux build needs Go 1.22+, a C compiler and PAM development headers.
For a selector without PAM, build with `CGO_ENABLED=0 go build -tags=nopam
-o build/gocdm-nopam ./cmd/gocdm`. You do not need the original CDM or an external
`dialog` program. Configuration is optional; `go build` installs no system files.

Use `gocdm help` for options and `gocdm version` for build information on the
development branch. This replaces the published version's `-version` flag.

See [getting started](https://arran4.github.io/gocdm/docs/getting-started/),
[releases](https://github.com/arran4/gocdm/releases),
[issues](https://github.com/arran4/gocdm/issues) and
[Go API documentation](https://pkg.go.dev/github.com/arran4/gocdm).
GoCDM is a Go port and extension of [CDM](https://github.com/evertiro/cdm).
See [license.txt](license.txt) for the GPL v2 license.
