#!/bin/sh
set -eu
cd "$(dirname "$0")"
export GOCACHE="$PWD/.build/go-cache"
mkdir -p .build
go build -trimpath -o .build/local ./cmd/local
GOOS=js GOARCH=wasm go build -trimpath -ldflags="-s -w" -o .build/proof.wasm ./cmd/wasm
cp -f "$(go env GOROOT)/lib/wasm/wasm_exec.js" .build/
exec .build/local preview
