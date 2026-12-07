# NSGo patches

These patches apply in order to the NSGo release named in `go.mod` ([v0.5.0](https://github.com/nsgo-dev/nsgo/releases/tag/v0.5.0), `ff80eac04`):

1. `0001`: `core.View.ScrollTarget` hands the scrolls that start on a view to a scroll view it names: on macOS the wheel and touchpad over it, on Android a drag along the scroll view's axis, natively and with the platform's glide. A head laid over lists, as on the topic and event pages, scrolls the list shown through it. Windows, Linux and the web hand nothing yet.
2. `0002`: iOS's `ScrollTarget`. A vertical drag on the view moves the target's content natively, stretching past its edges and gliding on at UIKit's normal deceleration, at the screen's full rate.
3. `0003`: `updates.mirrors` gives Android and macOS ordered sources for appcasts and update packages. The original GitHub URL is tried last. Android verifies each downloaded package before handing it to the system installer. On macOS a loopback relay serves the appcast and streams the package to Sparkle, which verifies it and performs the update.
4. `0004`: Android `InputField.configure` avoids repeating `setSingleLine`, `setInputType`, `setSelection`, `setImeOptions`, and `setFilters` when unchanged, and preserves system-installed filters (such as Android 17's single-line `LengthFilter`) when updating `maxLength`. Without this, a relayout during IME composition (e.g. a clear button appearing) triggers `TextView.applySingleLine()` → `setText(getText())` on API 37 and prematurely commits the first composing letter. Upstream PR [#3303](https://github.com/nsgo-dev/nsgo/pull/3303).
5. `0005`: iOS `NsgoPanGate` drives pan event reporting from UIKit's target-action (`nsgoPan:`) instead of directly inside `touchesMoved:` / `touchesEnded:` / `touchesCancelled:`, and emits `GestureCancelled` from `reset` if an active pan is reset without a terminal callback. This prevents competing `UIScrollView` or system recognizers from stranding `PanValues`-bound views mid-drag. Upstream PR [#3334](https://github.com/nsgo-dev/nsgo/pull/3334).
6. `0006`: Android lets a long press start a selection in text with clickable links. A tap still activates the link. Upstream PR [#3350](https://github.com/nsgo-dev/nsgo/pull/3350).

NSGo v0.5.0 includes the translated overlay anchor fix ([#3002](https://github.com/nsgo-dev/nsgo/pull/3002), `de428c992`) and Windows wheel smoothing ([#3003](https://github.com/nsgo-dev/nsgo/pull/3003), `95267409e` and `d54b0c35c`). These were patches `0004` and `0005` in the previous stack.

`0001`, `0004` and `0006` change the Android runtime's Java. After applying the patches, rebuild `classes.dex` and `classes.jar` with a JDK 17+ and an Android SDK with platform 36. CI does this through `rebuild-android-runtime`.

```sh
git clone --filter=blob:none https://github.com/nsgo-dev/nsgo.git nsgo
git -C nsgo checkout v0.5.0
git -C nsgo am "$PWD"/app-nsgo/patches/nsgo/*.patch
ANDROID_HOME=~/Library/Android/sdk sh nsgo/internal/platform/android/runtime/build.sh
```

`go.mod` replaces the module with `../nsgo`, so the checkout goes beside `app-nsgo`. Drop a patch once upstream merges it, and the replace once none is left.

Local development can select a separate patched framework worktree with a Go workspace. Keep that workspace file local.
