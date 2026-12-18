#!/bin/sh
# Extract from a stopped container to a NEW version directory, then verify all files.
set -eu
image=${1:?image}
dest=${2:?destination}
mkdir -p "$(dirname "$dest")"
mkdir "$dest"
id=$(docker create "$image")
trap 'docker rm "$id" >/dev/null' EXIT
docker cp "$id:/www/." "$dest"
(
  cd "$dest"
  if command -v sha256sum >/dev/null; then sha256sum -c SHA256SUMS
  else shasum -a 256 -c SHA256SUMS; fi
  test -s shell.html && test -s proof.wasm && test ! -e index.html
)
find "$dest" -type d -exec chmod 0555 {} +
find "$dest" -type f -exec chmod 0444 {} +
