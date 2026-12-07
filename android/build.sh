#!/bin/sh
set -eu
sdk=${ANDROID_HOME:-${ANDROID_SDK_ROOT:?Set ANDROID_HOME to the Android SDK directory}}
cd "$(dirname "$0")"
android_jar="$sdk/platforms/android-35/android.jar"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
"${GRADLE:-gradle}" --no-daemon playerJars
javac --release 8 -classpath "$android_jar:build/player-jars/*" -d "$tmp" MonetView.java HDRPhotoView.java SplitVideoView.java BrowserView.java DraftCameraView.java FrameMetricsView.java WordBreakView.java
"$sdk/build-tools/35.0.0/d8" --min-api 28 --lib "$android_jar" --output "$tmp/native-views.jar" \
    "$tmp"/com/lemonfish/mygoolapk/*.class build/player-jars/*.jar
mv "$tmp/native-views.jar" native-views.jar
