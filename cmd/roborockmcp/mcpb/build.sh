#!/usr/bin/env bash
# Builds dist/roborockmcp.mcpb (an MCP bundle for every OS and CPU) and the
# dist/server.json that lists it in the MCP registry, from the binaries
# GoReleaser left in dist/.
#
# Usage: cmd/roborockmcp/mcpb/build.sh v1.2.3
set -euo pipefail

version=${1:?usage: build.sh vX.Y.Z}
cd "$(dirname "$0")/../../.."
src=cmd/roborockmcp/mcpb
bundle=$PWD/dist/roborockmcp.mcpb
stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT

# binary OS ARCH prints the path of the binary GoReleaser built.
binary() {
  jq -er --arg os "$1" --arg arch "$2" \
    '[.[] | select(.type == "Binary" and .extra.ID == "roborockmcp" and .goos == $os and .goarch == $arch)][0].path' \
    dist/artifacts.json
}

mkdir "$stage/server"
install -m 755 "$src/launch.sh" "$stage/server/roborockmcp"
for os in darwin linux; do
  for arch in amd64 arm64; do
    install -m 755 "$(binary $os $arch)" "$stage/server/roborockmcp-$os-$arch"
  done
done
# Windows on ARM runs amd64 programs too, so one binary covers both.
install -m 755 "$(binary windows amd64)" "$stage/server/roborockmcp.exe"
jq --arg v "${version#v}" '.version = $v' "$src/manifest.json" >"$stage/manifest.json"
cp LICENSE cmd/roborockmcp/README.md "$stage/"

rm -f "$bundle"
(cd "$stage" && zip -q -X -r "$bundle" .)

sha=$(sha256sum "$bundle" | cut -d' ' -f1)
jq --arg v "${version#v}" --arg sha "$sha" \
  --arg url "https://github.com/KarolosLykos/roborocksdk/releases/download/$version/roborockmcp.mcpb" \
  '.version = $v | .packages[0].identifier = $url | .packages[0].fileSha256 = $sha' \
  "$src/server.json" >dist/server.json
echo "Built $bundle ($sha)"
