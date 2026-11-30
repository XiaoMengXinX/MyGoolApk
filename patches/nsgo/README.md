# NSGo patches

These patches apply, in order, to the NSGo commit named in `go.mod` (the pseudo-version `github.com/nsgo-dev/nsgo v0.4.1-0.20261130123751-f24443e09530`, upstream `main` at `f24443e09530`):

1. `0001`: `core.View.ScrollTarget` hands the scrolls that start on a view to a scroll view it names: on macOS the wheel and touchpad over it, on Android a drag along the scroll view's axis, natively and with the platform's glide. A head laid over lists, as on the topic and event pages, scrolls the list shown through it. Windows, Linux and the web hand nothing yet.
2. `0002`: iOS's `ScrollTarget`. A vertical drag on the view moves the target's content natively, stretching past its edges and gliding on at UIKit's normal deceleration, at the screen's full rate.
3. `0003`: `updates.mirrors` gives Android and macOS ordered sources for appcasts and update packages. The original GitHub URL is tried last. Android verifies each downloaded package before handing it to the system installer. On macOS a loopback relay serves the appcast and streams the package to Sparkle, which verifies it and performs the update.

`0001` changes the Android runtime's Java, so after applying the patches rebuild `classes.dex` and `classes.jar` with a JDK 17+ and an Android SDK with platform 36 (CI does this through `rebuild-android-runtime`):

```sh
git clone --filter=blob:none https://github.com/nsgo-dev/nsgo.git nsgo
git -C nsgo checkout f24443e09530
git -C nsgo am "$PWD"/app-nsgo/patches/nsgo/*.patch
ANDROID_HOME=~/Library/Android/sdk sh nsgo/internal/platform/android/runtime/build.sh
```

`go.mod` replaces the module with `../nsgo`, so the checkout goes beside `app-nsgo`. Drop a patch once upstream merges it, and the replace once none is left.

Local development can select a separate patched framework worktree with a Go workspace. Keep that workspace file local.
