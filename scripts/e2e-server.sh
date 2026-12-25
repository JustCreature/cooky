#!/bin/sh
# Runs the built binary with an empty temporary database, for Playwright.
set -eu
DATA_DIR=$(mktemp -d)
export DATA_DIR
trap 'rm -rf "$DATA_DIR"' EXIT
trap 'kill -TERM "$pid" 2>/dev/null' TERM INT
./bin/cooky &
pid=$!
wait "$pid" || true
wait "$pid" 2>/dev/null || true
