# NSGo patches

These patches apply, in order, to the NSGo release named in `go.mod` (`github.com/nsgo-dev/nsgo v0.4.1-nightly.20261202`, upstream `main` at `2ebc259a3`):

1. `0001`: `core.View.ScrollTarget` hands the scrolls that start on a view to a scroll view it names: on macOS the wheel and touchpad over it, on Android a drag along the scroll view's axis, natively and with the platform's glide. A head laid over lists, as on the topic and event pages, scrolls the list shown through it. Windows, Linux and the web hand nothing yet.
2. `0002`: iOS's `ScrollTarget`. A vertical drag on the view moves the target's content natively, stretching past its edges and gliding on at UIKit's normal deceleration, at the screen's full rate.
3. `0003`: `updates.mirrors` gives Android and macOS ordered sources for appcasts and update packages. The original GitHub URL is tried last. Android verifies each downloaded package before handing it to the system installer. On macOS a loopback relay serves the appcast and streams the package to Sparkle, which verifies it and performs the update.
4. `0004` reads animated anchor translations from the platform when opening an overlay (including hidden-to-shown transitions) and refreshes them on later relayouts. Placement and outside-press detection use the same translation, so a second press on a translated menu trigger closes it. Both animators resolve derived values such as `Resist` and `Interpolate` on read, and the TUI backend answers `AnimRead` with `0`. Upstream PR #3002 (merged on `main` as `de428c992` after `v0.4.1-nightly.20261202`; drop on the next nightly).
5. `0005` eases whole-notch Windows mouse-wheel input on the native frame clock, settling cleanly on direction reversal or precise input. Repeated turns accumulate at the pending destination, sub-notch input keeps its direct response, and Windows animation settings still apply. Upstream PR #3003 (merged on `main` after `v0.4.1-nightly.20261202`; drop on the next nightly).

`0001` and `0004` change the Android runtime's Java. After applying the patches, rebuild `classes.dex` and `classes.jar` with a JDK 17+ and an Android SDK with platform 36. CI does this through `rebuild-android-runtime`.

```sh
git clone --filter=blob:none https://github.com/nsgo-dev/nsgo.git nsgo
git -C nsgo checkout v0.4.1-nightly.20261202
git -C nsgo am "$PWD"/app-nsgo/patches/nsgo/*.patch
ANDROID_HOME=~/Library/Android/sdk sh nsgo/internal/platform/android/runtime/build.sh
```

`go.mod` replaces the module with `../nsgo`, so the checkout goes beside `app-nsgo`. Drop a patch once upstream merges it, and the replace once none is left.

Local development can select a separate patched framework worktree with a Go workspace. Keep that workspace file local.
