#!/bin/sh
set -eu
: "${ANDROID_HOME:?Set ANDROID_HOME to the Android SDK directory}"
cd "$(dirname "$0")"
android_jar="$ANDROID_HOME/platforms/android-35/android.jar"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
javac --release 8 -classpath "$android_jar" -d "$tmp" MonetView.java HDRPhotoView.java
"$ANDROID_HOME/build-tools/35.0.0/d8" --min-api 28 --lib "$android_jar" --output "$tmp/native-views.jar" "$tmp"/com/lemonfish/mygoolapk/*.class
mv "$tmp/native-views.jar" native-views.jar
