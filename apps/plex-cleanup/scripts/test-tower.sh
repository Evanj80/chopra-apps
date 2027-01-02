#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
bash -n deploy-tower.sh
bash -n tower.remote.sh
bash deploy-tower.sh --check
# Test response validation with local fixtures only.
fixture_file="$(mktemp)"
trap 'rm -f "$fixture_file"' EXIT
sed -n '/^json_query()/,/^}/p' tower.remote.sh > "$fixture_file"
source "$fixture_file"
json_query resource abc <<< '[{"clientIdentifier":"abc","owned":true,"provides":"server"}]'
json_query approval 1 <<< '{"ownerId":"1","approvedIds":["1"]}'
if json_query approval 2 <<< '{"ownerId":"1","approvedIds":["1"]}'; then exit 1; fi
for live in true false; do
  fixture="$(jq -n --argjson flag "$live" '{mode:"plex",executionEnabled:$flag,readOnly:($flag|not),dryRun:($flag|not),removalEnabled:true,fixture:false,memberManagement:true,user:null}')"
  json_query session <<< "$fixture"
  if jq 'del(.dryRun)' <<< "$fixture" | json_query session; then exit 1; fi
done
echo "Tower packaging and health checks passed."
sed -n '/^published_port()/,/^}/p' tower.remote.sh > "$fixture_file"
source "$fixture_file"
bindings='{"ports":{"7878/tcp":[{"HostIp":"0.0.0.0","HostPort":"12345"},{"HostIp":"::","HostPort":"12345"}],"8989/tcp":[{"HostIp":"172.20.0.1","HostPort":"8989"}]}}'
[[ "$(published_port 7878 172.20.0.1 <<< "$bindings")" == 12345 ]]
[[ "$(published_port 8989 172.20.0.1 <<< "$bindings")" == 8989 ]]
if published_port 5055 172.20.0.1 <<< "$bindings"; then exit 1; fi
if published_port 8989 172.20.0.2 <<< "$bindings"; then exit 1; fi
echo "Manager route fixtures passed."
