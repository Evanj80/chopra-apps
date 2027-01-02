#!/bin/bash
set -euo pipefail
umask 077
here="$(cd "$(dirname "$0")" && pwd -P)"
private_dir="$(cd "$here/../../../.." && pwd -P)"
remote_script="$here/tower.remote.sh"
live=false
case "${1:-}" in
  "") ;;
  --enable-live-removals) live=true ;;
  --release)
    [[ $# == 1 ]] || exit 2
    bash "$here/deploy-tower.sh"
    exec bash "$here/deploy-tower.sh" --enable-live-removals
    ;;
  --check) python3 "$here/package-tower.py" /dev/null; bash -n "$remote_script"; exit ;;
  *) echo "Usage: bash scripts/deploy-tower.sh [--check|--release|--enable-live-removals]"; exit 2 ;;
esac
[[ $# -le 1 ]] || exit 2
settings="$private_dir/CheckPlexPath.command"
socket_relative="$(sed -n 's/^socket="\$private_dir\///p' "$settings" | sed 's/"$//')"
destination="$(sed -n 's/^destination="\([^"]*\)"$/\1/p' "$settings")"
case "$socket_relative" in maintenance.*/direct-s) ;; *) echo "Invalid maintenance socket." >&2; exit 1 ;; esac
case "$destination" in root@*) ;; *) echo "Invalid maintenance destination." >&2; exit 1 ;; esac
socket="$private_dir/$socket_relative"
ssh_options=(-T -S "$socket" -o BatchMode=yes -o ProxyCommand=false -o ConnectTimeout=8 -o ServerAliveInterval=5 -o ServerAliveCountMax=2 -o ForwardAgent=no -o ForwardX11=no -o ClearAllForwardings=yes)
bounded_ssh() {
  local seconds="$1"
  shift
  perl -e 'alarm shift; exec "ssh", @ARGV or die "Cannot run ssh"' "$seconds" "$@"
}
replace=1
logtmp="$(mktemp "$private_dir/.purge-deploy.XXXXXX")"
log() { printf '%s\n' "$*" | tee -a "$logtmp"; }
save_log() { chmod 600 "$logtmp"; mv -f "$logtmp" "$private_dir/purge-deploy.log"; }
trap save_log EXIT
if ! bounded_ssh 12 -S "$socket" -o BatchMode=yes -o ProxyCommand=false -O check "$destination" >/dev/null 2>&1; then
  log "Existing maintenance connection unavailable. No connection was opened."
  exit 1
fi
# Accept only private reports produced by the existing diagnostics.
evidence="$(python3 - "$private_dir" <<'PY'
import os, re, stat, sys, ipaddress
from pathlib import Path
root = Path(sys.argv[1])
def read(name):
    fd = os.open(root / name, os.O_RDONLY | os.O_NOFOLLOW)
    with os.fdopen(fd, "rb") as f:
        s = os.fstat(f.fileno())
        if not stat.S_ISREG(s.st_mode) or s.st_mode & 0o077 or s.st_size > 65536:
            raise ValueError("Unsafe evidence")
        return f.read(65537).decode().splitlines()
try:
    path = read("purge-plex-path.txt")
    tls = read("purge-plex-tls.txt")
    def one(prefix):
        values = [x[len(prefix):] for x in path if x.startswith(prefix)]
        if len(values) != 1: raise ValueError("Ambiguous evidence")
        return values[0]
    machine = one("Tower machine identifier: ")
    gateway = one("Proxynet gateway (Docker): ")
    if not re.fullmatch(r"[A-Za-z0-9_-]{8,128}", machine): raise ValueError()
    ip = ipaddress.IPv4Address(gateway)
    if not ip.is_private or ip.is_loopback or ip.is_link_local or ip.is_unspecified: raise ValueError()
    urls = []
    for i, line in enumerate(tls):
        if i and tls[i-1] == "swag proxynet dns identity=200 curl=0 match=yes sections=401 curl=0 usable=yes" and line.startswith("verified_url="):
            url = line.partition("=")[2]
            pattern = r"https://" + re.escape(gateway.replace(".", "-")) + r"\.[0-9a-fA-F]{32,64}\.plex\.direct:32400"
            if re.fullmatch(pattern, url): urls.append(url)
    if len(urls) != 1: raise ValueError("Missing verified proxynet TLS route")
    print(machine, urls[0], gateway)
except (OSError, ValueError, UnicodeError):
    sys.exit("Private Plex evidence is missing or invalid.")
PY
)"
read -r machine plex_url gateway <<< "$evidence"
nonce="$(openssl rand -hex 12)"
[[ "$nonce" =~ ^[0-9a-f]{24}$ ]] || exit 1
stage="/tmp/plex-cleanup-build-$nonce"
stage_created=0
transfer_dir="$(mktemp -d "$private_dir/.purge-transfer.XXXXXX")"
archive="$transfer_dir/source.tar.gz"
transport_error="$transfer_dir/ssh.err"
cleanup() {
  if [[ "$stage_created" == 1 ]]; then
    local cleanup_command
    printf -v cleanup_command 'if [ -f "%s/.transfer-owner" ] && [ "$(cat "%s/.transfer-owner")" = "%s" ]; then rm -rf -- "%s"; fi' "$stage" "$stage" "$nonce" "$stage"
    bounded_ssh 15 "${ssh_options[@]}" "$destination" "$cleanup_command" >/dev/null 2>&1 || true
  fi
  rm -rf -- "$transfer_dir"
  save_log
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
transport_diagnostic() {
  local phase="$1" detail="SSH transport or remote command failed"
  if grep -Eiq 'permission denied|authentication failed' "$transport_error"; then detail="SSH permission denied"
  elif grep -Eiq 'timed out|timeout|alarm clock' "$transport_error"; then detail="SSH timed out"
  elif grep -Eiq 'connection reset|broken pipe|connection closed|connection refused' "$transport_error"; then detail="SSH connection closed or reset"
  elif grep -Eiq 'mux_|control socket|master is not running|no such file or directory' "$transport_error"; then detail="Existing SSH master or remote path unavailable"
  elif grep -Eiq 'no space left|disk quota' "$transport_error"; then detail="Remote storage is full"
  elif grep -Eiq 'file exists' "$transport_error"; then detail="Private staging directory already exists"
  elif grep -Eiq 'checksum|sha256sum' "$transport_error"; then detail="Remote checksum verification failed"
  elif grep -Eiq 'tar:|gzip:' "$transport_error"; then detail="Remote archive extraction failed"
  fi
  log "$phase failed: $detail."
}
log "Packaging current Plex Purge build inputs. Live removals: $live"
commit="$(python3 "$here/package-tower.py" "$archive")"
[[ "$commit" =~ ^[0-9a-f]{40}$ ]] || exit 1
log "Source fingerprint: $commit"
if ! gzip -t "$archive" || ! tar -tzf "$archive" > "$transfer_dir/entries"; then
  log "Local archive verification failed."
  exit 1
fi
if ! awk '/^apps\/$/ || /^apps\/plex-cleanup\// { if ($0 ~ /(^|\/)\.\.(\/|$)/) bad=1; next } {bad=1} END {exit bad}' "$transfer_dir/entries" ||
   ! grep -qx 'apps/plex-cleanup/Dockerfile' "$transfer_dir/entries"; then
  log "Local archive contains unexpected paths or lacks the application Dockerfile."
  exit 1
fi
checksum="$(shasum -a 256 "$archive" | awk '{print $1}')"
[[ "$checksum" =~ ^[0-9a-f]{64}$ ]] || { log "Local archive checksum unavailable."; exit 1; }
log "Checking the existing SSH master with a bounded connection test."
if ! bounded_ssh 15 "${ssh_options[@]}" "$destination" 'printf ready' > "$transfer_dir/probe" 2> "$transport_error"; then
  transport_diagnostic "SSH preflight"
  exit 1
fi
if [[ "$(cat "$transfer_dir/probe")" != ready ]]; then
  log "SSH preflight returned an unexpected response."
  exit 1
fi
log "Transferring the verified archive to a new private Tower directory."
# The nonce marker permits cleanup only of this invocation's staging directory.
stage_created=1
if ! bounded_ssh 180 "${ssh_options[@]}" "$destination"   "umask 077; mkdir '$stage' && { printf '%s' '$nonce' > '$stage/.transfer-owner'; cat > '$stage/source.tar.gz'; }"   < "$archive" > /dev/null 2> "$transport_error"; then
  transport_diagnostic "Archive transfer"
  exit 1
fi
log "Verifying the Tower checksum and extracting the application."
printf -v verify_command 'set -e; test "$(cat "%s/.transfer-owner")" = "%s"; actual=$(sha256sum "%s/source.tar.gz"); actual=${actual%%%% *}; if [ "$actual" != "%s" ]; then echo checksum-mismatch >&2; exit 1; fi; tar -xzf "%s/source.tar.gz" -C "%s"; test -f "%s/apps/plex-cleanup/Dockerfile"; rm -f "%s/source.tar.gz"' "$stage" "$nonce" "$stage" "$checksum" "$stage" "$stage" "$stage" "$stage"
if ! bounded_ssh 90 "${ssh_options[@]}" "$destination" "$verify_command" > /dev/null 2> "$transport_error"; then
  transport_diagnostic "Tower verification or extraction"
  exit 1
fi
log "Building and verifying the isolated service on Tower."
if ! ssh "${ssh_options[@]}" "$destination" /bin/bash -s -- "$commit" "$nonce" "$machine" "$plex_url" "$gateway" "$replace" "$live" < "$remote_script" 2>/dev/null |
  while IFS= read -r line; do
    case "$line" in
      "Resend configuration loaded. Delivery has not been tested."|"No resend.json found. Email notifications are disabled."|"Removed stopped Purge backup "*|"Cleanup skipped a backup."|"Stopped: "*|"Plex identity, owner, HTTPS route and movie/show sections verified."|"Building packaged source in an isolated image."|"Purge deployed and verified. Signed-out catalog denied. Access settings preserved."|"Container: plex-cleanup. Network: proxynet. Published ports: none. SWAG unchanged.")
        log "$line" ;;
      "Previous managed container retained stopped as "*) log "Previous managed container retained stopped for rollback." ;;
    esac
  done; then
  log "Deployment failed. Review the preceding verification and any manual cleanup notices."
  exit 1
fi
log "Verified deployment. Live removals: $live. Open https://plexpurge.evanchopra.com/"
