#!/bin/sh
set -eu

cd "$(dirname "$0")/.."
app_dir=$PWD
mkdir -p .work
mkdir -p -m 700 .nsgo
stage=$(mktemp -d "$app_dir/.work/android-build.XXXXXX")
trap 'rm -rf "$stage"' EXIT

# Coolapk's own hosts are offered as Android links only: NSGo's app_links also
# claims iOS Associated Domains, which these hosts do not grant. Stage the
# Android config inside the same Go module and keep the existing debug key.
cp ./*.go "$stage/"
mkdir "$stage/android"
cp android/*.java android/*.gradle android/build.sh "$stage/android/"
cp -R assets resources "$stage/"
sh "$stage/android/build.sh"
ln -s "$app_dir/.nsgo" "$stage/.nsgo"
sed 's/^app_links: \[\(.*\)\]$/app_links: [\1, coolapk.com, www.coolapk.com, m.coolapk.com]/' nsgo.yaml > "$stage/nsgo.yaml"

sh scripts/build.sh -target android_arm64,android_x64 -output "$app_dir/dist" "$@" "$stage"
