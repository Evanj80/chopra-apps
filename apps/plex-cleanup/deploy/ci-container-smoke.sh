#!/usr/bin/env bash
# Synthetic, isolated production checks. No ports are published.
set -euo pipefail
image=${1:?image required}
work=$(mktemp -d)
network="plex-cleanup-ci-$$"
container="plex-cleanup-ci-$$"
mock_pid=""
cleanup() {
  docker rm -f "$container" >/dev/null 2>&1 || true
  docker network rm "$network" >/dev/null 2>&1 || true
  if [[ -n "$mock_pid" ]]; then kill "$mock_pid" 2>/dev/null || true; fi
  rm -rf "$work"
}
trap cleanup EXIT

# The image must refuse to start without the required Plex configuration.
if timeout 15s docker run --rm --network none "$image" >/dev/null 2>&1; then
  echo "Unconfigured image unexpectedly started" >&2
  exit 1
else
  status=$?
  test "$status" -eq 1
fi

docker network create --internal "$network" >/dev/null
gateway=$(docker network inspect --format '{{(index .IPAM.Config 0).Gateway}}' "$network")
chmod 755 "$work"
printf '%s\n' '{"ownerId":"123","approvedIds":["123"]}' > "$work/approvals.json"
chmod 400 "$work/approvals.json"
sudo chown 65532:65532 "$work/approvals.json"

# A local mock records methods only. No external Plex endpoint is contacted.
cat > "$work/mock.cjs" <<'NODE'
const http = require('node:http');
const fs = require('node:fs');
const dir = process.argv[3];
const server = http.createServer((req, res) => {
  fs.appendFileSync(dir + '/requests', req.method + '\n');
  res.writeHead(200, {'Content-Type': 'application/xml'});
  res.end('<MediaContainer machineIdentifier="synthetic-machine"/>');
});
server.listen(0, process.argv[2], () => fs.writeFileSync(dir + '/port', String(server.address().port)));
NODE
node "$work/mock.cjs" "$gateway" "$work" >/dev/null 2>&1 &
mock_pid=$!
for attempt in $(seq 1 30); do
  [[ -s "$work/port" ]] && break
  kill -0 "$mock_pid" 2>/dev/null || exit 1
  sleep 1
done
test -s "$work/port"
port=$(cat "$work/port")
curl --silent --fail "http://$gateway:$port/identity" >/dev/null
: > "$work/requests"

docker run -d --name "$container" --network "$network" --read-only \
  --cap-drop ALL --security-opt no-new-privileges --pids-limit 128 \
  --memory 256m --cpus 1 \
  --mount "type=bind,src=$work/approvals.json,dst=/run/approvals.json,readonly" \
  -e PURGE_MODE=plex -e PURGE_ADDR=0.0.0.0:8788 \
  -e PURGE_ORIGIN=https://plex.example.invalid \
  -e "PURGE_PLEX_URL=http://$gateway:$port" \
  -e PURGE_PLEX_SERVER_ID=synthetic-machine -e PURGE_PLEX_CLIENT_ID=synthetic-client \
  -e PURGE_PLEX_LIBRARIES=1 -e PURGE_APPROVAL_FILE=/run/approvals.json \
  "$image" >/dev/null
ip=$(docker inspect --format '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' "$container")
test -n "$ip"
base="http://$ip:8788"
ready=0
for attempt in $(seq 1 30); do
  if curl --silent --fail -H 'Host: plex.example.invalid' "$base/api/session" > "$work/session.json"; then ready=1; break; fi
  sleep 1
done
test "$ready" = 1
jq -e '.mode == "plex" and .readOnly == true and .fixture == false and .user == null and .loginUrl == "/auth/start"' "$work/session.json" >/dev/null
code=$(curl --silent -o /dev/null -w '%{http_code}' -H 'Host: plex.example.invalid' "$base/api/catalog")
test "$code" = 401
code=$(curl --silent -o /dev/null -w '%{http_code}' -X POST \
  -H 'Host: plex.example.invalid' -H 'Origin: https://plex.example.invalid' \
  -H 'Content-Type: application/json' -d '{}' "$base/api/delete")
test "$code" = 404
code=$(curl --silent -o /dev/null -w '%{http_code}' -X POST \
  -H 'Host: plex.example.invalid' -H 'Content-Type: application/json' -d '{}' "$base/api/delete")
test "$code" = 403
test ! -s "$work/requests"
echo "Isolated production gate and read-only checks passed"
