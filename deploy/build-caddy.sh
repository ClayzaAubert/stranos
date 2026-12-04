#!/usr/bin/env bash
# Build Caddy with a DNS provider module for wildcard certificates.
#
# Usage: ./deploy/build-caddy.sh [provider] [output]
#   provider  caddy-dns module name, default cloudflare
#   output    target binary, default /usr/bin/caddy
#
# Requires Go 1.22+ and network access. install.sh does not call this
# automatically because building on a 1 GB server is slow; build the binary in
# CI or on another machine and copy it to /usr/bin/caddy.
set -euo pipefail

PROVIDER="${1:-${DNS_PROVIDER:-cloudflare}}"
OUTPUT="${2:-/usr/bin/caddy}"
GOBIN="$(mktemp -d)"
trap 'rm -rf "$GOBIN"' EXIT
export GOBIN

go install github.com/caddyserver/xcaddy/cmd/xcaddy@latest
"$GOBIN/xcaddy" build \
  --with "github.com/caddy-dns/${PROVIDER}" \
  --output "$OUTPUT"
chmod 0755 "$OUTPUT"
"$OUTPUT" version
