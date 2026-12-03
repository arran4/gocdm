#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
# Keep the generator's Go 1.26 toolchain and dependencies outside GoCDM's module.
# To upgrade, change this pin, regenerate, review the diff, then regenerate again.
GOTOOLCHAIN=auto go run github.com/arran4/go-subcommand/cmd/gosubc@v0.0.35 generate \
  --path cli --cli-parser go-flag --timestamp=false --project-provenance=false \
  --emit-go-generate=false --regenerate-command 'go generate ./internal/generate' \
  --replace-template internal/generate
