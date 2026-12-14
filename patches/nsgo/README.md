# NSGo patches

The patches apply to the NSGo release named in `go.mod` ([`v0.6.0`](https://github.com/nsgo-dev/nsgo/releases/tag/v0.6.0)).

`0001` adds `updates.mirrors` so Android and macOS try appcasts and update packages from ordered sources, then fall back to GitHub. Android verifies each downloaded package before handing it to the system installer. On macOS a loopback relay serves the appcast and streams the package to Sparkle, which verifies it and performs the update.

`0002` makes iOS read `asset:` resources from `[NSBundle mainBundle] resourcePath` instead of the executable's directory, so the app finds its emoji pictures when LiveContainer loads it into its own process ([nsgo-dev/nsgo#4337](https://github.com/nsgo-dev/nsgo/pull/4337)).

`0003` finishes the previous Android predictive back animation before handling the next gesture or back button press. This prevents a crash when two return animations share the same views ([nsgo-dev/nsgo#4502](https://github.com/nsgo-dev/nsgo/pull/4502)).

`0004` backports the macOS content scale fast path from [ebf9d6be9](https://github.com/nsgo-dev/nsgo/commit/ebf9d6be9a2a1d1e6210280032db16ca294953de). Text and canvas layers use the window scale directly when the surface has no magnified views.

`0005` backports [a69d2bd66](https://github.com/nsgo-dev/nsgo/commit/a69d2bd660c949d7c1f18f16ff48da2d32eb488e). The shared Apple package provides native method implementations. macOS views use them to answer constant AppKit queries such as `isFlipped`, reducing main-thread work during scrolling and layout.

`0006` prevents a macOS crash when the pressed view is removed before mouse-up. NSGo checks that the native view still belongs to the original target before asking for its window ([nsgo-dev/nsgo#4624](https://github.com/nsgo-dev/nsgo/pull/4624)).

```sh
git clone --filter=blob:none --branch v0.6.0 https://github.com/nsgo-dev/nsgo.git nsgo
git -C nsgo am "$PWD"/app-nsgo/patches/nsgo/*.patch
# For Android builds, set ANDROID_HOME to the SDK with platform 36 and a recent d8.
sh nsgo/internal/platform/android/runtime/build.sh
```

`go.mod` replaces the module with `../nsgo`, so the checkout goes beside `app-nsgo`. Drop a patch when the release pinned in `go.mod` includes its fix, and drop the replace once all patches have been removed. A patch that changes NSGo's Android Java needs the runtime rebuilt with `internal/platform/android/runtime/build.sh`; the setup action's `rebuild-android-runtime` input does that in CI.

Local development can select a separate patched framework worktree with a Go workspace. Keep that workspace file local.
