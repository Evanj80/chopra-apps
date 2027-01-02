#!/bin/sh
# Read-only host inspection. Does not print environment, mount sources or logs.
set -eu
name=${1:-plex-cleanup}
case "$name" in
  ""|*[!a-zA-Z0-9_.-]*|-*) echo "Invalid container name" >&2; exit 2 ;;
esac
docker inspect --format 'State: {{.State.Status}}' "$name"
docker inspect --format 'Health: {{if .State.Health}}{{.State.Health.Status}}{{else}}not configured{{end}}' "$name"
docker inspect --format 'Networks: {{range $name, $network := .NetworkSettings.Networks}}{{$name}} {{end}}' "$name"
docker inspect --format 'Mounts: {{range .Mounts}}{{.Type}} {{.Destination}} writable={{.RW}}; {{end}}' "$name"
