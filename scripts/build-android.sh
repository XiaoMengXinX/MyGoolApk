#!/bin/sh
set -eu

cd "$(dirname "$0")/.."
app_dir=$PWD
mkdir -p .work
mkdir -p -m 700 .nsgo
stage=$(mktemp -d "$app_dir/.work/android-build.XXXXXX")
trap 'rm -rf "$stage"' EXIT

# NSGo's app_links also claims iOS signing entitlements. Stage the Android
# manifest config inside the same Go module and keep the existing debug key.
cp ./*.go "$stage/"
cp -R android assets resources "$stage/"
ln -s "$app_dir/.nsgo" "$stage/.nsgo"
cat nsgo.yaml > "$stage/nsgo.yaml"
printf '\napp_links: [coolapk.com, www.coolapk.com, m.coolapk.com]\n' >> "$stage/nsgo.yaml"

sh scripts/build.sh -target android_arm64,android_x64 -output "$app_dir/dist" "$@" "$stage"
