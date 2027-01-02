#!/bin/sh
# Manually run on an authorized Docker host with explicit container names.
# Read-only. Never prints environment, host mount sources, IPs or logs.
set -eu
if [ "$#" -eq 0 ]; then
  echo "Usage: inspect-topology.sh CONTAINER [CONTAINER ...]" >&2
  exit 2
fi
for name do
  case "$name" in
    ""|*[!a-zA-Z0-9_.-]*|-*) echo "Invalid container name" >&2; exit 2 ;;
  esac
  printf '\nContainer: %s\n' "$name"
  docker inspect --format 'State: {{.State.Status}}; health: {{if .State.Health}}{{.State.Health.Status}}{{else}}not configured{{end}}' "$name"
  docker inspect --format 'Network mode: {{.HostConfig.NetworkMode}}; networks: {{range $name, $network := .NetworkSettings.Networks}}{{$name}} {{end}}' "$name"
  docker inspect --format 'Ports: {{range $port, $bindings := .NetworkSettings.Ports}}{{$port}} published-bindings={{len $bindings}}; {{end}}' "$name"
  docker inspect --format 'Scoped mounts: {{range .Mounts}}{{if or (eq .Destination "/config") (eq .Destination "/data") (eq .Destination "/media") (eq .Destination "/movies") (eq .Destination "/tv") (eq .Destination "/run/secrets/plex-approvals")}}{{.Destination}} writable={{.RW}}; {{end}}{{end}}' "$name"
done
