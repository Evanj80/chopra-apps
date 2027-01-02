#!/bin/bash
set +x
set -euo pipefail
umask 077
live="$7"
[[ "$live" == true || "$live" == false ]] || exit 2
commit="$1"; nonce="$2"; machine="$3"; plex_url="$4"; gateway="$5"; replace="$6"
[[ "$commit" =~ ^[0-9a-f]{40}$ && "$nonce" =~ ^[0-9a-f]{24}$ &&
   "$machine" =~ ^[A-Za-z0-9_-]{8,128}$ &&
   "$plex_url" =~ ^https://[0-9-]+\.[0-9a-fA-F]{32,64}\.plex\.direct:32400$ &&
   "$gateway" =~ ^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$ && "$replace" =~ ^[01]$ ]] || exit 1
stage="/tmp/plex-cleanup-build-$nonce"
base="/mnt/user/appdata/plex-cleanup-private"
release="$base/releases/$commit-$nonce"
name=plex-cleanup
backup="plex-cleanup-backup-$nonce"
tag="plex-cleanup-local:$commit-$nonce"
marker="io.chopra.plex-purge.managed"
locked=0; created=0; built=0; old_stopped=0; old_renamed=0; started=0; success=0
old_id=""; new_id=""
fail() { echo "Stopped: $*"; exit 1; }
cleanup() {
  rc=$?
  set +e
  unset token
  if [[ "$success" != 1 ]]; then
    remove_release=1
    if [[ "$started" == 1 ]]; then
      docker rm -f "$new_id" >/dev/null 2>&1 || { remove_release=0; echo "Stopped: New container cleanup needs manual inspection."; }
    fi
    if [[ "$old_renamed" == 1 ]]; then
      docker rename "$old_id" "$name" >/dev/null 2>&1 || echo "Stopped: Previous container rename needs manual inspection."
    fi
    if [[ "$old_stopped" == 1 ]]; then
      docker start "$old_id" >/dev/null 2>&1 || echo "Stopped: Previous service needs manual restart."
    fi
    if [[ "$created" == 1 && "$remove_release" == 1 ]]; then rm -rf -- "$release"; fi
    if [[ "$built" == 1 ]]; then docker image rm "$tag" >/dev/null 2>&1; fi
  fi
  if [[ "$locked" == 1 ]]; then rmdir "$base/lock" 2>/dev/null; fi
  exit "$rc"
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
for cmd in docker curl awk openssl; do command -v "$cmd" >/dev/null || fail "Required Tower command unavailable: $cmd"; done
command -v jq >/dev/null || fail "Tower requires jq."
json_query(){
 local arg="${2:-}"
 case "$1" in
      owner) jq -er '.id | select(type == "number" and . > 0) | tostring' ;;
      resource) jq -e --arg id "$arg" 'type == "array" and any(.[]; .clientIdentifier == $id and (.owned == true or .owned == 1) and ((.provides // "" | split(",") | index("server")) != null))' >/dev/null ;;
      sections) jq -er '[.MediaContainer.Directory[] | select(.type == "movie" or .type == "show") | .key | select(type == "string" and test("^[1-9][0-9]{0,18}$"))] | unique | select(length > 0) | join(",")' ;;
      approval) jq -e --arg owner "$arg" '.ownerId == $owner and .approvedIds == [$owner]' >/dev/null ;;
      release) jq -er '.[0].Config |
        .Labels["io.chopra.plex-purge.revision"] as $rev |
        [.Env[] | select(startswith("PURGE_LIVE_REMOVALS="))] as $flags |
        select(($rev | test("^[a-f0-9]{40}$")) and
          ($flags == ["PURGE_LIVE_REMOVALS=false"] or $flags == ["PURGE_LIVE_REMOVALS=true"])) |
        [$rev, ($flags[0] | split("=")[1])] | @tsv' ;;
      session) jq -e --argjson live "$live" '.mode=="plex" and .executionEnabled==$live and .readOnly==($live|not) and .dryRun==($live|not) and .removalEnabled==true and .fixture==false and .memberManagement==true and .user==null' >/dev/null ;;
      isolation) jq -e '.[0] | .HostConfig.ReadonlyRootfs and (.HostConfig.Privileged==false) and .Config.User=="65532:65532" and (.HostConfig.PortBindings|length==0) and (.NetworkSettings.Networks|keys==["proxynet"]) and (.Mounts|length==3) and any(.Mounts[];.Destination=="/library" and .RW==false) and any(.Mounts[];.Destination=="/data" and .RW) and any(.Mounts[];.Destination=="/run/secrets/plex-approvals" and .RW==false)' >/dev/null ;;
      *) return 1 ;;
 esac
}
[[ -d "$stage/apps/plex-cleanup" && -f "$stage/apps/plex-cleanup/Dockerfile" ]] || fail "Packaged source missing."
[[ -d /mnt/user/appdata ]] || fail "Appdata is unavailable."
if [[ ! -e "$base" ]]; then
  mkdir -m 700 "$base" || fail "Cannot create private appdata directory."
  printf '%s\n' 'chopra-plex-purge-v1' > "$base/.managed"
fi
[[ -d "$base" && ! -L "$base" && -f "$base/.managed" && ! -L "$base/.managed" &&
   "$(cat "$base/.managed")" == chopra-plex-purge-v1 ]] || fail "Appdata directory is not managed by this installer."
[[ "$(stat -c '%u:%a' "$base")" == 0:700 ]] || fail "Private appdata permissions are unsafe."
mkdir -m 700 "$base/lock" 2>/dev/null || fail "Another deployment is active or a lock needs inspection."
locked=1
if docker container inspect "$name" >/dev/null 2>&1; then
  [[ "$replace" == 1 ]] || fail "Service already exists. Use --replace for a managed installation."
  [[ "$(docker inspect --format "{{index .Config.Labels \"$marker\"}}" "$name")" == true ]] || fail "Existing container is unmanaged."
  [[ "$(docker inspect --format '{{.State.Running}}' "$name")" == true ]] || fail "Existing managed service is stopped. Inspect it before replacing."
  old_id="$(docker inspect --format '{{.Id}}' "$name")"
  [[ "$old_id" =~ ^[0-9a-f]{64}$ ]] || fail "Existing container ID invalid."
  oldstate="$(docker inspect --format '{{range .Mounts}}{{if eq .Destination "/data"}}{{.Source}}{{end}}{{end}}' "$name")"
  [[ "$oldstate" =~ ^/mnt/user/appdata/plex-cleanup-private/releases/[0-9a-f]{40}-[0-9a-f]{24}/state$ &&
     -d "$oldstate" && ! -L "$oldstate" ]] || fail "Existing state location is unrecognized."
fi
# Reuse the installation identifier on replacement, including for Plex API calls.
if [[ -n "${oldstate:-}" ]]; then
  client_file="${oldstate%/state}/client-id"
  [[ -f "$client_file" && ! -L "$client_file" ]] || fail "Existing client ID unavailable."
  client_id="$(cat "$client_file")"
else
  client_id="$(openssl rand -hex 32)"
fi
[[ "$client_id" =~ ^[0-9a-f]{64}$ ]] || fail "Invalid Plex client ID."
machine_id() {
  awk 'BEGIN {RS="<"} /^MediaContainer[ >]/ {
    if (match($0,/ machineIdentifier="[^"]*"/)) {
      x=substr($0,RSTART,RLENGTH); sub(/^.*="/,"",x); sub(/"$/,"",x); print x; exit
    }
  }'
}
[[ "$(docker inspect --format '{{.State.Running}}' Plex-Media-Server)" == true ]] || fail "Plex is not running."
[[ "$(docker inspect --format '{{.State.Running}}' swag)" == true ]] || fail "SWAG is not running."
gateway_now="$(docker network inspect --format '{{range .IPAM.Config}}{{println .Gateway}}{{end}}' proxynet | awk '/^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$/ {print; exit}')"
[[ "$gateway_now" == "$gateway" ]] || fail "Proxynet gateway changed. Refresh the private diagnostics."
[[ "${plex_url#https://}" == "${gateway//./-}."* ]] || fail "Plex URL does not match the gateway."
host="${plex_url#https://}"; host="${host%:32400}"
addresses="$(docker exec swag getent hosts "$host" 2>/dev/null)" || fail "Plex hostname did not resolve from SWAG."
printf '%s\n' "$addresses" | awk -v ip="$gateway" 'NF {n++; if ($1!=ip) bad=1} END {exit !(n && !bad)}' || fail "Plex DNS address changed."
local_id="$(curl --disable --noproxy '*' --max-time 8 --fail --silent http://127.0.0.1:32400/identity 2>/dev/null | machine_id)" || fail "Local Plex identity unavailable."
[[ "$local_id" == "$machine" ]] || fail "Local Plex identity changed."
route_id="$(docker exec swag curl --disable --noproxy '*' --max-time 8 --fail --silent "$plex_url/identity" 2>/dev/null | machine_id)" || fail "Verified Plex HTTPS route unavailable."
[[ "$route_id" == "$machine" ]] || fail "HTTPS route identifies a different Plex server."
code="$(docker exec swag curl --disable --noproxy '*' --max-time 8 --silent -o /dev/null -w '%{http_code}' "$plex_url/library/sections" 2>/dev/null)" || fail "Plex HTTPS access check failed."
[[ "$code" == 401 ]] || fail "Unexpected unauthenticated Plex response."
config="$(docker inspect --format '{{range .Mounts}}{{if eq .Destination "/config"}}{{.Source}}{{end}}{{end}}' Plex-Media-Server)"
[[ "$config" == /* && -d "$config" ]] || fail "Plex configuration mount unavailable."
prefs="$config/Library/Application Support/Plex Media Server/Preferences.xml"
[[ -f "$prefs" && ! -L "$prefs" ]] || fail "Plex preferences unavailable."
# Extract the token into an unexported shell variable. Never place it in arguments or logs.
token="$(awk -F '"' '{for(i=1;i<NF;i++) if ($i ~ /PlexOnlineToken=$/) {n++; v=$(i+1)}} END {if(n==1) print v; else exit 1}' "$prefs")" || fail "Plex owner credential unavailable."
[[ "$token" =~ ^[A-Za-z0-9_-]{8,256}$ ]] || fail "Plex owner credential invalid."
authenticated() {
  local url="$1" protocol="$2"
  printf 'url = "%s"\nheader = "X-Plex-Token: %s"\nheader = "Accept: application/json"\nheader = "X-Plex-Client-Identifier: %s"\nheader = "X-Plex-Product: Chopra Plex Purge"\n' "$url" "$token" "$client_id" |
    curl --disable --config - --proto "=$protocol" --noproxy '*' --max-time 20 --max-filesize 8388608 --fail --silent 2>/dev/null
}
owner="$(authenticated 'https://plex.tv/api/v2/user' https | json_query owner)" || fail "Plex owner ID could not be verified."
[[ "$owner" =~ ^[1-9][0-9]{0,18}$ ]] || fail "Invalid Plex owner ID."
authenticated 'https://plex.tv/api/v2/resources?includeHttps=1' https | json_query resource "$machine" ||
  fail "Credential does not establish ownership of this Plex server."
sections_json="$(authenticated 'http://127.0.0.1:32400/library/sections' http)" || fail "Section inventory unavailable."
sections="$(printf '%s' "$sections_json" | json_query sections)" || fail "Movie and show section IDs unavailable."
[[ -n "${oldstate:-}" ]] || fail "This upgrade requires an existing managed installation."
if [[ "$live" == true ]]; then
  current="$(docker inspect "$old_id" | json_query release)" || fail "Could not verify the running revision and removal mode."
  read -r revision mode <<< "$current"
  [[ "$revision" == "$commit" ]] || fail "Running revision $revision differs from $commit. Run --release to verify a fresh preview."
  [[ "$mode" == false ]] || fail "This revision already has live removals enabled. No changes made."
fi
if [[ "$replace" == 1 ]] && [[ -n "${oldstate:-}" ]]; then
  oldapproval="${oldstate%/state}/approvals/approvals.json"
  [[ -f "$oldapproval" && ! -L "$oldapproval" ]] || fail "Existing approvals unavailable."
  json_query approval "$owner" < "$oldapproval" ||
    fail "Existing approvals differ from owner-only. Review them before replacement."
fi
echo "Plex identity, owner, HTTPS route and movie/show sections verified."
mkdir -p -m 700 "$base/releases"
mkdir -m 700 "$release"
created=1
mkdir -m 700 "$release/state" "$release/approvals"
printf '{"ownerId":"%s","approvedIds":["%s"]}\n' "$owner" "$owner" > "$release/approvals/approvals.json"
chmod 600 "$release/approvals/approvals.json"
printf '%s\n' "$token" > "$release/approvals/plex-token"
unset token
media="$(docker inspect Plex-Media-Server | jq -er '.[0].Mounts | map(select(.Destination=="/data")) | select(length==1) | .[0].Source')"
[[ "$media" == /mnt/*/* && "$media" != *,* && -d "$media" ]] || fail "Unsupported Plex media mount."
# Match an existing listener to a process inside the named container.
owns_listener(){
  local target="$1" number="$2" pid fd link hex inodes
  hex="$(printf '%04X' "$number")"
  inodes="$(awk -v port="$hex" '$4=="0A" && $2 ~ (":" port "$") {print $10}' /proc/net/tcp /proc/net/tcp6)" || return 1
  [[ "$inodes" =~ ^[0-9]+$ ]] || return 1
  while read -r pid; do
    [[ "$pid" =~ ^[0-9]+$ ]] || continue
    for fd in /proc/"$pid"/fd/*; do
      link="$(readlink "$fd" 2>/dev/null)" || continue
      if [[ "$link" =~ ^socket:\[([0-9]+)\]$ ]] && [[ "${BASH_REMATCH[1]}" == "$inodes" ]]; then
        return 0
      fi
    done
  done < <(docker top "$target" -eo pid)
  return 1
}
published_port(){
  jq -er --arg p "$1/tcp" --arg gateway "$2" '
    [.ports[$p][]? | select(.HostIp=="0.0.0.0" or .HostIp==$gateway or .HostIp=="") |
      .HostPort | select(test("^[1-9][0-9]{0,4}$")) | select(tonumber<=65535)]
    | unique | select(length==1) | .[0]'
}
for service in radarr sonarr overseerr; do
  case "$service" in
    radarr) container=binhex-radarr; port=7878 ;;
    sonarr) container=binhex-sonarr; port=8989 ;;
    overseerr) container=overseerr; port=5055 ;;
  esac
  info="$(docker inspect "$container" | jq -ce '.[0] | select(.State.Running) | {mode:.HostConfig.NetworkMode,ip:.NetworkSettings.Networks.proxynet.IPAddress,ports:.NetworkSettings.Ports,mounts:.Mounts}')" || fail "Manager unavailable."
  if [[ "$service" != overseerr ]]; then
    jq -e --arg media "$media" 'any(.mounts[];.Destination=="/media/Media" and .Source==$media)' <<< "$info" >/dev/null || fail "Manager media mount mismatch."
    configured="$(docker exec "$container" cat /config/config.xml | sed -n 's:.*<Port>\([0-9]*\)</Port>.*:\1:p')" || fail "Cannot read $service port."
    if [[ -n "$configured" ]]; then port="$configured"; fi
    key="$(docker exec "$container" cat /config/config.xml | sed -n 's:.*<ApiKey>\([^<]*\)</ApiKey>.*:\1:p')" || fail "Cannot read manager configuration."
  else
    key="$(docker exec overseerr cat /config/settings.json | jq -er '.main.apiKey // .apiKey')" || fail "Cannot read Overseerr configuration."
  fi
  [[ "$key" =~ ^[A-Za-z0-9_.=-]{8,1024}$ ]] || fail "Invalid manager key."
  [[ "$port" =~ ^[1-9][0-9]{0,4}$ && "$port" -le 65535 ]] || fail "Invalid port for $service."
  mode="$(jq -r .mode <<< "$info")"
  target="$container"
  if [[ "$mode" =~ ^container:([a-f0-9]{64})$ ]]; then
    target="${BASH_REMATCH[1]}"
    info="$(docker inspect "$target" | jq -ce '.[0] | select(.State.Running) | {mode:.HostConfig.NetworkMode,ip:.NetworkSettings.Networks.proxynet.IPAddress,ports:.NetworkSettings.Ports}')" || fail "Shared network unavailable for $service."
    mode="$(jq -r .mode <<< "$info")"
  fi
  if jq -e '.ip | type=="string" and length>0' <<< "$info" >/dev/null; then
    dns="$(docker inspect --format '{{.Name}}' "$target")"
    dns="${dns#/}"
    [[ "$dns" =~ ^[A-Za-z0-9_.-]+$ ]] || fail "Invalid DNS name for $service."
    url="http://$dns:$port"
    expected="$(jq -r .ip <<< "$info")"
    docker exec swag getent hosts "$dns" | awk -v ip="$expected" 'NF{n++;if($1!=ip)bad=1} END{exit !(n&&!bad)}' || fail "Manager DNS mismatch for $service."
  elif [[ "$mode" == host ]]; then
    owns_listener "$container" "$port" || fail "Cannot verify $service owns host port $port."
    url="http://$gateway:$port"
  elif published="$(published_port "$port" "$gateway" <<< "$info")"; then
    url="http://$gateway:$published"
  else
    available="$(jq -r '(.ports // {}) | keys | join(",")' <<< "$info")"
    fail "No verified route for $service (network $mode, expected $port/tcp, Docker ports ${available:-none})."
  fi
  endpoint=/api/v3/system/status
  if [[ "$service" == overseerr ]]; then endpoint='/api/v1/request?take=1'; fi
  printf 'header = "X-Api-Key: %s"\n' "$key" | docker exec -i swag curl --disable --config - --noproxy '*' --max-time 10 --fail --silent "$url$endpoint" |
    jq -e --arg svc "$service" 'if $svc=="overseerr" then (.results|type=="array") else (.appName|ascii_downcase)==$svc end' >/dev/null || fail "Manager API check failed for $service."
  printf '%s' "$key" | jq -Rs --arg url "$url" --arg svc "$service" '{($svc):{url:$url,apiKey:.}}' >> "$release/services"
  unset key
done
jq -s 'add' "$release/services" > "$release/merged"
printf '%s' "$sections_json" | jq -e --slurpfile svc "$release/merged" '
 [.MediaContainer.Directory[] | select(.type=="movie" or .type=="show") |
 if (.Location|length)>0 and all(.Location[]; .path=="/data" or (.path|startswith("/data/"))) then
 {library:.key,service:(if .type=="movie" then "radarr" else "sonarr" end),plexRoot:"/data",managerRoot:"/media/Media",localRoot:"/library"}
 else error("Unknown media root") end] | select(length>0) | {version:1,services:$svc[0],libraries:.}' > "$release/approvals/managers.json" || fail "Cannot verify Plex section paths."
rm "$release/services" "$release/merged"
if [[ -e "$base/resend.json" || -L "$base/resend.json" ]]; then
  [[ -f "$base/resend.json" && ! -L "$base/resend.json" && "$(stat -c %a "$base/resend.json")" == 600 ]] || fail "Check email configuration permissions."
  jq -e '(.key | type=="string" and startswith("re_") and length>8) and (.from | type=="string" and contains("@"))' "$base/resend.json" >/dev/null 2>&1 || fail "Check Resend key and sender format."
  cp "$base/resend.json" "$release/approvals/resend.json"
fi
chmod 600 "$release/approvals/"*
chown -R 65532:65532 "$release/state" "$release/approvals"
printf '%s\n' "$client_id" > "$release/client-id"
echo "Building packaged source in an isolated image."
docker build --quiet --tag "$tag" "$stage/apps/plex-cleanup" >/dev/null 2>&1 || fail "Docker build failed; no service was changed."
built=1
image="$(docker image inspect --format '{{.Id}}' "$tag")"
[[ "$image" =~ ^sha256:[0-9a-f]{64}$ ]] || fail "Built image ID invalid."
if [[ -n "${oldstate:-}" ]]; then
  docker stop "$old_id" >/dev/null || fail "Cannot stop previous managed service."
  old_stopped=1
  cp -a "$oldstate/." "$release/state/" || fail "State copy failed."
  for queue in "$release/state"/removals-*.json; do
    [[ -e "$queue" ]] || continue
    jq -e '(.jobs|type=="object") and all(.jobs[]; .status!="pending" and .status!="executing")' "$queue" >/dev/null || fail "Resolve active removal jobs before upgrading."
  done
  docker rename "$old_id" "$backup" || fail "Cannot preserve previous managed container."
  old_renamed=1
fi
# Reserve the name with create first, then start. Only remove our own created container on failure.
new_id="$(docker create --name "$name" --label "$marker=true" --label "io.chopra.plex-purge.revision=$commit" \
  --network proxynet --read-only --cap-drop ALL --security-opt no-new-privileges:true \
  --pids-limit 128 --memory 256m --cpus 1 --user 65532:65532 --restart unless-stopped \
  --mount "type=bind,src=$release/state,dst=/data" \
  --mount "type=bind,src=$release/approvals,dst=/run/secrets/plex-approvals,readonly" \
  --mount "type=bind,src=$media,dst=/library,readonly" \
  -e PURGE_PLEX_TOKEN_FILE=/run/secrets/plex-approvals/plex-token -e PURGE_MANAGER_CONFIG_FILE=/run/secrets/plex-approvals/managers.json \
  -e "PURGE_LIVE_REMOVALS=$live" \
  -e PURGE_MODE=plex -e PURGE_ADDR=0.0.0.0:8788 -e PURGE_STATE_DIR=/data \
  -e PURGE_ORIGIN=https://plexpurge.evanchopra.com -e "PURGE_PLEX_URL=$plex_url" \
  -e "PURGE_PLEX_SERVER_ID=$machine" -e "PURGE_PLEX_CLIENT_ID=$client_id" \
  -e "PURGE_PLEX_LIBRARIES=$sections" -e PURGE_APPROVAL_FILE=/run/secrets/plex-approvals/approvals.json \
  "$image" 2>/dev/null)" || fail "Container creation failed."
started=1
[[ "$new_id" =~ ^[0-9a-f]{64}$ ]] || fail "New container ID invalid."
docker start "$new_id" >/dev/null 2>&1 || fail "Container start failed."
healthy=0
for attempt in {1..20}; do
  session="$(docker exec swag curl --disable --noproxy '*' --max-time 3 --fail --silent -H 'Host: plexpurge.evanchopra.com' http://plex-cleanup:8788/api/session 2>/dev/null)" || session=""
  if printf '%s' "$session" | json_query session; then healthy=1; break; fi
  sleep 2
done
[[ "$healthy" == 1 ]] || fail "Session health check failed."
if [[ -f "$release/approvals/resend.json" ]]; then
  jq -e '.emailConfigured == true and .notificationsEnabled == true' <<<"$session" >/dev/null || fail "Application could not load email configuration."
  echo "Resend configuration loaded. Delivery has not been tested."
else
  echo "No resend.json found. Email notifications are disabled."
fi
code="$(docker exec swag curl --disable --noproxy '*' --max-time 5 --silent -o /dev/null -w '%{http_code}' -H 'Host: plexpurge.evanchopra.com' http://plex-cleanup:8788/api/catalog 2>/dev/null)" || fail "Catalog denial check failed."
[[ "$code" == 401 ]] || fail "Signed-out catalog access was not denied."
docker inspect "$new_id" | json_query isolation ||
  fail "Container isolation verification failed."
success=1
# Keep the immediate predecessor. Remove only older, stopped, managed
# containers with immutable root filesystems. Never remove images or volumes.
if [[ "$live" == true && "$old_renamed" == 1 ]]; then
  while read -r candidate; do
    [[ "$candidate" =~ ^[a-f0-9]{64}$ && "$candidate" != "$old_id" ]] || continue
    if docker inspect "$candidate" | jq -e --arg marker "$marker" '.[0] |
      .State.Status=="exited" and .Config.Labels[$marker]=="true" and
      (.Name|test("^/plex-cleanup-backup-[a-f0-9]{24}$")) and
      .HostConfig.ReadonlyRootfs and
      any(.Mounts[]; .Destination=="/data" and .Type=="bind" and
        (.Source|test("^/mnt/user/appdata/plex-cleanup-private/releases/[a-f0-9]{40}-[a-f0-9]{24}/state$")))' >/dev/null; then
      if docker rm "$candidate" >/dev/null; then
        echo "Removed stopped Purge backup ${candidate:0:12}"
      else
        echo "Cleanup skipped a backup."
      fi
    fi
  done < <(docker ps -aq --no-trunc --filter "label=$marker=true" --filter status=exited)
fi
echo "Purge deployed and verified. Signed-out catalog denied. Access settings preserved."
echo "Container: plex-cleanup. Network: proxynet. Published ports: none. SWAG unchanged."
if [[ "$old_renamed" == 1 ]]; then echo "Previous managed container retained stopped as $backup."; fi
