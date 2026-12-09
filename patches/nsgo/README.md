# NSGo patches

The updates mirror patch applies to the NSGo commit named in `go.mod` ([`10ad9b7684d5`](https://github.com/nsgo-dev/nsgo/commit/10ad9b7684d5fd182a9bd03806270e07cd3c0fa7)).

`0001` adds `updates.mirrors` so Android and macOS try appcasts and update packages from ordered sources, then fall back to GitHub. Android verifies each downloaded package before handing it to the system installer. On macOS a loopback relay serves the appcast and streams the package to Sparkle, which verifies it and performs the update.

The Android `ScrollTarget` fix landed after the last runtime rebuild in this baseline. Before building Android APKs, rebuild `classes.dex` and `classes.jar` with a JDK 17+ and an Android SDK with platform 36. CI does this through `rebuild-android-runtime`.

```sh
git clone --filter=blob:none https://github.com/nsgo-dev/nsgo.git nsgo
git -C nsgo checkout --detach 10ad9b7684d5
git -C nsgo am "$PWD"/app-nsgo/patches/nsgo/*.patch
ANDROID_HOME=~/Library/Android/sdk sh nsgo/internal/platform/android/runtime/build.sh
```

`go.mod` replaces the module with `../nsgo`, so the checkout goes beside `app-nsgo`. Drop a patch when the commit pinned in `go.mod` includes its fix, and drop the replace once all patches have been removed.

Local development can select a separate patched framework worktree with a Go workspace. Keep that workspace file local.
