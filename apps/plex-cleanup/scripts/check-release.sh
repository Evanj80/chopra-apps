#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
npm run build
node --experimental-strip-types scripts/library.test.mjs
# Resolve the active Xcode toolchain for this process only. An interactive
# shell may still point at an SDK removed during a macOS upgrade.
if [[ "$(uname -s)" == Darwin ]]; then
  unset SDKROOT DEVELOPER_DIR
  SDKROOT="$(xcrun --sdk macosx --show-sdk-path)"
  CC="$(xcrun --sdk macosx --find clang)"
  CXX="$(xcrun --sdk macosx --find clang++)"
  [[ -d "$SDKROOT" && -x "$CC" && -x "$CXX" ]] || {
    echo "Cannot locate the active macOS SDK and compiler." >&2
    exit 1
  }
  export SDKROOT CC CXX
  export CGO_CPPFLAGS="-isysroot $SDKROOT"
  export CGO_LDFLAGS="-O2 -g -isysroot $SDKROOT"
  echo "Checking Go with $SDKROOT"
fi
go vet ./...
go test -count=1 ./...
python3 -m unittest discover -s scripts
if [[ -x "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" ]]; then
 export CHROME_EXECUTABLE="/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
fi
npm run test:live-smoke
echo "Local checks passed. No service was deployed and no live media was accessed."
