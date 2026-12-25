#!/bin/sh
# Installs a pinned golangci-lint into ./bin after verifying its checksum.
set -eu
version="$1"
os=$(uname -s | tr '[:upper:]' '[:lower:]')
case "$(uname -m)" in
  x86_64) arch=amd64 ;;
  arm64 | aarch64) arch=arm64 ;;
  *) echo "unsupported architecture: $(uname -m)" >&2; exit 1 ;;
esac
name="golangci-lint-$version-$os-$arch"
url="https://github.com/golangci/golangci-lint/releases/download/v$version"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

curl -fsSL -o "$tmp/$name.tar.gz" "$url/$name.tar.gz"
curl -fsSL -o "$tmp/all.txt" "$url/golangci-lint-$version-checksums.txt"
awk -v f="$name.tar.gz" '$2 == f' "$tmp/all.txt" > "$tmp/sum.txt"
test -s "$tmp/sum.txt" || { echo "no checksum for $name" >&2; exit 1; }
(cd "$tmp" && shasum -a 256 -c sum.txt)
tar -xzf "$tmp/$name.tar.gz" -C "$tmp"
mkdir -p bin
mv "$tmp/$name/golangci-lint" bin/golangci-lint
