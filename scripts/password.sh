#!/bin/sh
# Read a password from the terminal without echo, or from stdin in a pipeline.
set -eu
cd "$(dirname "$0")/.."
umask 077
target=${1:-secrets/password.hash}
mkdir -p "$(dirname "$target")"
tmp=$(mktemp "$target.XXXXXX")
cleanup() {
  if [ -n "${term:-}" ]; then stty "$term"; printf '\n' >&2; fi
  rm -f "$tmp"
}
trap cleanup EXIT
trap 'exit 1' INT TERM HUP
export GOCACHE="$PWD/.build/go-cache"
go build -o .build/access ./cmd/local
if [ -t 0 ]; then
  term=$(stty -g)
  stty -echo
  printf 'New shared password (10+ characters): ' >&2
fi
.build/access hash > "$tmp"
mv "$tmp" "$target"
