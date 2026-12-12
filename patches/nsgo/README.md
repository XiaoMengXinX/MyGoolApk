# NSGo patches

The patches apply to the NSGo release named in `go.mod` ([`v0.6.0`](https://github.com/nsgo-dev/nsgo/releases/tag/v0.6.0)).

`0001` adds `updates.mirrors` so Android and macOS try appcasts and update packages from ordered sources, then fall back to GitHub. Android verifies each downloaded package before handing it to the system installer. On macOS a loopback relay serves the appcast and streams the package to Sparkle, which verifies it and performs the update.

`0002` makes iOS read `asset:` resources from `[NSBundle mainBundle] resourcePath` instead of the executable's directory, so the app finds its emoji pictures when LiveContainer loads it into its own process ([nsgo-dev/nsgo#4337](https://github.com/nsgo-dev/nsgo/pull/4337)).

```sh
git clone --filter=blob:none --branch v0.6.0 https://github.com/nsgo-dev/nsgo.git nsgo
git -C nsgo am "$PWD"/app-nsgo/patches/nsgo/*.patch
```

`go.mod` replaces the module with `../nsgo`, so the checkout goes beside `app-nsgo`. Drop a patch when the release pinned in `go.mod` includes its fix, and drop the replace once all patches have been removed. A patch that changes NSGo's Android Java needs the runtime rebuilt with `internal/platform/android/runtime/build.sh`; the setup action's `rebuild-android-runtime` input does that in CI.

Local development can select a separate patched framework worktree with a Go workspace. Keep that workspace file local.
