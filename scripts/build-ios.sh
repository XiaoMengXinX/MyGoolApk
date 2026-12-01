#!/bin/sh
set -eu

cd "$(dirname "$0")/.."
app_dir=$PWD
mkdir -p .work
mkdir -p -m 700 .nsgo
stage=$(mktemp -d "$app_dir/.work/ios-build.XXXXXX")
trap 'rm -rf "$stage"' EXIT

# Development builds are signed by a Personal Team, which cannot grant the
# Associated Domains entitlement that app_links adds. Stage the config without
# them inside the same Go module and keep the existing build cache.
cp ./*.go "$stage/"
cp -R android assets resources "$stage/"
ln -s "$app_dir/.nsgo" "$stage/.nsgo"
grep -v '^app_links:' nsgo.yaml > "$stage/nsgo.yaml"

sh scripts/build.sh -target ios -output "$app_dir/dist" "$@" "$stage"
