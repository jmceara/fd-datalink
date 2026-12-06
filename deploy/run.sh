#!/usr/bin/env bash
# Starts FD Datalink from the folder of this script (Linux and macOS).
#
#   ./run.sh [-- receiver arguments]    start (default)
#   ./run.sh check                      only look for the binary and the USB tools; exit 1 if the binary is missing
#
# Receiver arguments go after "--", for example: ./run.sh -- -listen :8092
set -euo pipefail
DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
CMD="run"
if [ "${1:-}" = "check" ] || [ "${1:-}" = "run" ]; then CMD="$1"; shift; fi
[ "${1:-}" = "--" ] && shift
case "$(uname -s)-$(uname -m)" in
  Linux-x86_64) NAME="fd-datalink-linux-amd64" ;;
  Linux-aarch64|Linux-arm64) NAME="fd-datalink-linux-arm64" ;;
  Darwin-x86_64) NAME="fd-datalink-darwin-amd64" ;;
  Darwin-arm64) NAME="fd-datalink-darwin-arm64" ;;
  *) echo "error: unsupported system $(uname -s)-$(uname -m)" >&2; exit 1 ;;
esac
BIN="$DIR/$NAME"
[ -x "$BIN" ] || BIN="$DIR/../$NAME"
[ -x "$BIN" ] || BIN="$DIR/fd-datalink"
if [ ! -x "$BIN" ]; then echo "error: $NAME not found beside this script" >&2; exit 1; fi
if [ "$CMD" = "check" ]; then
  echo "binary: $BIN"
  command -v lsusb >/dev/null 2>&1 && echo "usb: lsusb available" || echo "usb: lsusb not installed (optional)"
  exit 0
fi
exec "$BIN" -config "$DIR/datalink.json" "$@"
