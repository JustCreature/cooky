#!/bin/sh
# Fails if a file that is not ignored, or its staged version, looks like it holds a key or a value from .env.
set -eu
cd "$(dirname "$0")/.."
patterns=$(mktemp)
trap 'rm -f "$patterns"' EXIT
cat > "$patterns" <<'PATTERNS'
AQ\.[A-Za-z0-9_-]{30,}
AIza[A-Za-z0-9_-]{30,}
[0-9]{8,10}:[A-Za-z0-9_-]{35}
private-[0-9a-f]{20,}/basic\.ics
-----BEGIN [A-Z ]*PRIVATE KEY-----
PATTERNS
if [ -f .env ]; then
  # The value as the shell reads it: without quotes and comments. Short values are placeholders, not keys.
  awk '/^[A-Z_]*(KEY|TOKEN|SECRET)=/ {
    sub(/^[^=]*=[ \t]*/, "")
    quote = substr($0, 1, 1)
    if (quote == "\"" || quote == "\047") {
      $0 = substr($0, 2)
      end = index($0, quote)
    } else {
      end = match($0, /[ \t\r]/)
    }
    if (end) $0 = substr($0, 1, end - 1)
    if (length($0) < 8) next
    gsub(/[][\\.*^$+?(){}|]/, "\\\\&")
    print
  }' .env >> "$patterns"
fi
found=
for where in --untracked --cached; do # the files as they are now, and as they are staged
  status=0
  git grep "$where" -lIE -f "$patterns" -- . || status=$?
  case "$status" in
    0) found=1 ;;
    1) ;;
    *) echo "scan failed" >&2; exit "$status" ;;
  esac
done
if [ -n "$found" ]; then echo "possible secret in the files above" >&2; exit 1; fi
echo "no secrets found"
