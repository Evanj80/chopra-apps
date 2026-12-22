#!/bin/sh
# Build a deployment kit locally. The release digest never grants registry access.
set -eu
cd "$(dirname "$0")/.."
digest=${1:?Provide the published sha256 digest from the Actions summary}
test "${#digest}" -eq 71 || exit 1
printf '%s\n' "$digest" | grep -Eq '^sha256:[0-9a-f]{64}$' || exit 1
out=.build/chopra-unraid
mkdir -p .build
mkdir "$out"
cp -R deploy/unraid deploy/swag deploy/turn "$out/"
cp scripts/extract.sh DEPLOYMENT.md "$out/"
for app in chat share; do
  template="unraid/my-chopra$app.xml"
  sed -E "s|<Repository>.*</Repository>|<Repository>ghcr.io/evanj80/chopra-apps@$digest</Repository>|" "deploy/$template" > "$out/$template"
done
echo "ghcr.io/evanj80/chopra-apps@$digest" > "$out/image.txt"
tar -C .build -czf .build/chopra-unraid.tar.gz chopra-unraid
