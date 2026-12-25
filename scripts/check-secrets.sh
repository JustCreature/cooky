#!/bin/sh
# Fails if anything git tracks or has staged looks like a key, or contains a value from .env.
set -eu
cd "$(dirname "$0")/.."
patterns=$(mktemp)
trap 'rm -f "$patterns"' EXIT
cat > "$patterns" <<'PATTERNS'
AQ\.[A-Za-z0-9_-]{30,}
AIza[A-Za-z0-9_-]{30,}
[0-9]{8,10}:[A-Za-z0-9_-]{35}
-----BEGIN [A-Z ]*PRIVATE KEY-----
PATTERNS
if [ -f .env ]; then
  awk -F= '/^[A-Z_]*(KEY|TOKEN|SECRET)=./ {sub(/^[^=]*=/, ""); gsub(/[][\\.*^$+?(){}|]/, "\\\\&"); print}' .env >> "$patterns"
fi
status=0
git grep --cached -lIE -f "$patterns" -- . || status=$?
case "$status" in
  0) echo "possible secret in the files above" >&2; exit 1 ;;
  1) echo "no secrets found" ;;
  *) echo "scan failed" >&2; exit "$status" ;;
esac
