#!/bin/bash
set -euo pipefail
if [[ $# -ne 2 ]]; then
    echo 'Usage: bash scripts/build-macos.sh <AE SDK Examples> <new build directory>' >&2
    exit 2
fi
sdk=$(cd "$1" && pwd)
mkdir -p "$2"
work=$(cd "$2" && pwd)
cd "$(dirname "$0")/.."
out="$work/ae-mcp-macos-universal"
[[ ! -e "$out" && ! -e "$out.zip" ]] || { echo "Package already exists at $out" >&2; exit 1; }
xcrun --find Rez
cmake -S native -B "$work/native" -DAE_SDK="$sdk" -DCMAKE_BUILD_TYPE=Release \
    -DCMAKE_OSX_ARCHITECTURES='arm64;x86_64' -DCMAKE_OSX_DEPLOYMENT_TARGET=11.0
cmake --build "$work/native" --config Release --parallel
cmake --install "$work/native" --config Release --prefix "$out"
plugin="$out/YueliAEMCP.plugin"
plutil -lint "$plugin/Contents/Info.plist"
test -s "$plugin/Contents/Resources/YueliAEMCP.rsrc"
xcrun lipo "$plugin/Contents/MacOS/YueliAEMCP" -verify_arch arm64 x86_64
for cpu in arm64 amd64; do
    CGO_ENABLED=0 GOOS=darwin GOARCH="$cpu" go build -trimpath -ldflags="-s -w" \
        -o "$work/ae-mcp-$cpu" ./cmd/ae-mcp
done
xcrun lipo -create "$work/ae-mcp-arm64" "$work/ae-mcp-amd64" -output "$out/ae-mcp"
chmod 755 "$out/ae-mcp"
xcrun lipo "$out/ae-mcp" -verify_arch arm64 x86_64
# Local development signature. Public distribution requires a separate signed build.
for file in "$plugin" "$out/ae-mcp"; do
    codesign --force --sign - "$file"
    codesign --verify --strict "$file"
done
"$out/ae-mcp" --version
cp scripts/manage-macos.sh README.md LICENSE THIRD_PARTY_NOTICES.txt "$out/"
ditto -c -k --keepParent "$out" "$out.zip"
shasum -a 256 "$out.zip"
