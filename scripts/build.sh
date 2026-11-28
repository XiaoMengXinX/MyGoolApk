#!/bin/sh
set -eu

cd "$(dirname "$0")/.."
compiled_at=$(date -u +%Y-%m-%dT%H:%M:%SZ)
exec go tool nsgo build -ldflags "-X app/internal/app.buildTimestamp=$compiled_at" "$@"
