#!/bin/sh
# Install the matching release and sup manifest after verifying the archive.
set -eu
os=$(uname -s | tr '[:upper:]' '[:lower:]')
case "$(uname -m)" in
  arm64|aarch64) arch=arm64 ;;
  x86_64|amd64) arch=amd64 ;;
  *) echo "Unsupported architecture" >&2; exit 1 ;;
esac
case "$os" in
  darwin|linux) ;;
  *) echo "Unsupported OS: $os" >&2; exit 1 ;;
esac
base=https://github.com/KurtPreston/tunneld/releases
if [ -n "${TUNNELD_VERSION:-}" ]; then
  base="$base/download/$TUNNELD_VERSION"
else
  base="$base/latest/download"
fi
bin="$HOME/.local/bin"
tools="${XDG_CONFIG_HOME:-$HOME/.config}/sup/tools.d"
mkdir -p "$bin" "$tools"
tmp=$(mktemp -d "$bin/.tunneld.XXXXXXXX")
trap 'rm -f "$tmp/$archive" "$tmp/checksums.txt" "$tmp/tunneld" "$tmp/sup.json"; rmdir "$tmp"' EXIT
archive="tunneld_${os}_${arch}.tar.gz"
cd "$tmp"
curl -fsSL "$base/checksums.txt" -o checksums.txt
curl -fsSL "$base/$archive" -o "$archive"
if command -v sha256sum >/dev/null; then
  digest=$(sha256sum "$archive")
else
  digest=$(shasum -a 256 "$archive")
fi
grep -Fxq "$digest" checksums.txt || { echo "Checksum mismatch" >&2; exit 1; }
tar -xzf "$archive" tunneld sup.json
install -m 644 sup.json "$tools/tunneld.json"
mv -f tunneld "$bin/tunneld"
"$bin/tunneld" version
