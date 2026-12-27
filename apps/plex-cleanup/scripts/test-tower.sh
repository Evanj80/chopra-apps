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
