# Contributing

Build and test with Go 1.22 or newer. PAM builds on Linux require the PAM
development headers (for example `libpam0g-dev` on Debian). Run:

```sh
go test ./...
go test -tags=nopam ./...
go test -race ./...
```

The CLI is generated from `cli/command.go` using **gosubc v0.0.35**. Committed
generated source has no generator runtime dependency. Users installing GoCDM
do not need gosubc. Regenerate with:

```sh
go generate ./internal/generate
git diff -- cmd
```

The script obtains the exact generator pin with `go run ...@v0.0.35`, separately
from GoCDM's module. The generator requires Go 1.26 and automatic Go toolchain
download access; the generated consumer still targets Go 1.22. To install that
same generator separately, use `GOTOOLCHAIN=auto go install
github.com/arran4/go-subcommand/cmd/gosubc@v0.0.35`.

To upgrade, change the pin in `scripts/generate-cli.sh`, review release notes
and the process template, regenerate, inspect the diff and test both PAM variants
with the minimum supported compiler. Regenerate a second time and require no
change to generated files. Timestamps and project commit provenance are disabled
so regeneration does not depend on the current checkout date or commit.

The process template preserves GoCDM's usage status 2, early state-helper dispatch
and single `cli.Version` linker value. Parser, help, flag presence, typed errors
and version presentation are otherwise generated. New application dependencies
belong in application operations, rather than additional argv parsing.

Real VT, PAM, X11 and Wayland validation requires a disposable test machine or
isolated system. Never change the development host's getty, PAM or shell setup
from a test. See the issue tracker for current release blockers.
