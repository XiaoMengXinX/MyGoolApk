#!/bin/sh
set -eu

release_dir=$(cd "$(dirname "$1")" && pwd)
name=$(basename "$1")
ipa="$release_dir/$name"
scratch=$(mktemp -d "$release_dir/.ipa.XXXXXX")
trap 'rm -rf "$scratch"' EXIT

ditto -x -k "$ipa" "$scratch/bundle"
(
    cd "$scratch/bundle"
    zip -q -X -9 -r -y "$scratch/$name" Payload
)

before=$(wc -c < "$ipa")
after=$(wc -c < "$scratch/$name")
if [ "$after" -lt "$before" ]; then
    (
        cd "$scratch"
        shasum -a 256 "$name" > "$name.sha256"
    )
    mv "$scratch/$name" "$scratch/$name.sha256" "$release_dir/"
    printf 'IPA compressed from %d to %d bytes\n' "$before" "$after"
fi
