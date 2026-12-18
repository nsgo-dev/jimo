#!/usr/bin/env bash
set -euo pipefail

# Install the NSGo CLI at the version go.mod pins.
module=github.com/nsgo-dev/nsgo
go install "$module/cmd/nsgo@$(go list -m -f '{{.Version}}' "$module")"
