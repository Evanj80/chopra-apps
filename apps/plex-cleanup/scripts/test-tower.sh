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
rev=0123456789012345678901234567890123456789
for mode in false true; do
  fixture="$(jq -n --arg rev "$rev" --arg mode "$mode" '[{Config:{Labels:{"io.chopra.plex-purge.revision":$rev},Env:["OTHER=ignored","PURGE_LIVE_REMOVALS="+$mode]}}]')"
  [[ "$(json_query release <<< "$fixture")" == "$rev"$'\t'"$mode" ]]
  if jq '.[0].Config.Env=[]' <<< "$fixture" | json_query release; then exit 1; fi
  if jq '.[0].Config.Env+=["PURGE_LIVE_REMOVALS=false"]' <<< "$fixture" | json_query release; then exit 1; fi
  if jq '.[0].Config.Labels={}' <<< "$fixture" | json_query release 2>/dev/null; then exit 1; fi
done
echo "Running revision and removal mode checks passed."
