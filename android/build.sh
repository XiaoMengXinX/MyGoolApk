#!/bin/sh
set -eu
sdk=${ANDROID_HOME:-${ANDROID_SDK_ROOT:?Set ANDROID_HOME to the Android SDK directory}}
cd "$(dirname "$0")"
android_jar="$sdk/platforms/android-35/android.jar"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
delay=15
while :; do
    if "${GRADLE:-gradle}" --no-daemon playerJars >"$tmp/gradle.log" 2>&1; then
        cat "$tmp/gradle.log"
        break
    else
        status=$?
    fi
    cat "$tmp/gradle.log" >&2
    if [ "$delay" -gt 30 ] || ! grep -Fq 'Received status code 429 from server:' "$tmp/gradle.log"; then
        exit "$status"
    fi
    printf 'Gradle dependency download was rate-limited (HTTP 429). Retrying in %s seconds.\n' "$delay" >&2
    sleep "$delay"
    delay=$((delay * 2))
done
javac --release 8 -classpath "$android_jar:build/player-jars/*" -d "$tmp" MonetView.java HDRPhotoView.java SplitVideoView.java SilentVideoView.java BrowserView.java DraftCameraView.java FrameMetricsView.java WordBreakView.java ExitInfoView.java
"$sdk/build-tools/35.0.0/d8" --min-api 28 --lib "$android_jar" --output "$tmp/native-views.jar" \
    "$tmp"/com/lemonfish/mygoolapk/*.class build/player-jars/*.jar
mv "$tmp/native-views.jar" native-views.jar
