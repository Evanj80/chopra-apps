#!/bin/sh
# Tests only. Use a disposable password supplied by the test runner.
set -eu
cd "$(dirname "$0")/.."
compose() { docker compose -f deploy/local/compose.yaml "$@"; }
if [ "${1:-}" = down ]; then compose down; exit; fi
image=${APP_IMAGE:-chopra-apps:local}
base=.build/stack
mkdir -p "$base"
chmod 700 "$base"
if [ -e "$base/www" ]; then
  compose down
  chmod -R u+w "$base/www"
  rm -rf "$base/www"
fi
scripts/extract.sh "$image" "$base/www"
docker run --rm -i --network none "$image" hash > "$base/new.hash"
chmod 400 "$base/new.hash"
mv -f "$base/new.hash" "$base/password.hash"
chmod 444 "$base/password.hash"
openssl req -x509 -newkey rsa:2048 -nodes -days 2 -subj /CN=localhost \
  -addext "subjectAltName=DNS:localhost,IP:127.0.0.1" \
  -keyout "$base/server.key" -out "$base/server.crt" 2>/dev/null
compose up -d
compose exec -T proxy nginx -t
for site in localhost:8843 127.0.0.1:8844; do
  curl -4fsSL --retry 5 --retry-all-errors --cacert "$base/server.crt" "https://$site/" | grep -q signin.js
done
