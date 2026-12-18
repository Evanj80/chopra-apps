#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
docker buildx build --builder "$(docker context show)" --load -t chopra-apps:local .
