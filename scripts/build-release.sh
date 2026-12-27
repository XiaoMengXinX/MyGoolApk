#!/bin/sh
set -eu

cd "$(dirname "$0")/.."
target=$1
shift
set -- -ldflags "-X app/internal/app.buildVariant=Release" "$@"

# Only tagged GitHub releases opt in. Android also needs its release key.
if [ "${GITHUB_ACTIONS:-}" = true ] && [ "${GITHUB_EVENT_NAME:-}" = push ] &&
   [ "${GITHUB_REF_TYPE:-}" = tag ] &&
   { [ "$target" != android ] || [ -n "${ANDROID_KEYSTORE_BASE64:-}" ]; }; then
    token=${POSTHOG_EU_PROJECT_TOKEN:-}
    case "$token" in
        "") ;;
        *[!a-zA-Z0-9_-]*|phc_)
            echo "Invalid POSTHOG_EU_PROJECT_TOKEN" >&2
            exit 1
            ;;
        phc_*) set -- -ldflags "-X app/internal/app.posthogReleaseToken=$token" "$@" ;;
        *)
            echo "POSTHOG_EU_PROJECT_TOKEN must be a PostHog project token (phc_…)" >&2
            exit 1
            ;;
    esac
    if [ -n "$token" ] && [ -n "${POSTHOG_INGEST_PROXY:-}" ]; then
        case "$POSTHOG_INGEST_PROXY" in
            *[!a-zA-Z0-9./:-]*) echo "Invalid POSTHOG_INGEST_PROXY" >&2; exit 1 ;;
            https://*) set -- -ldflags "-X app/internal/app.posthogIngestProxy=$POSTHOG_INGEST_PROXY" "$@" ;;
            *) echo "POSTHOG_INGEST_PROXY must be an HTTPS origin" >&2; exit 1 ;;
        esac
    fi
fi

case "$target" in
    android) exec sh scripts/build-android.sh "$@" ;;
    macos_universal) exec sh scripts/build.sh -target "$target" -sign - "$@" . ;;
    ios|windows) exec sh scripts/build.sh -target "$target" "$@" . ;;
    *) echo "Unknown release target: $target" >&2; exit 1 ;;
esac
