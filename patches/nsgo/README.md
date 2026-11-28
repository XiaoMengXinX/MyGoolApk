# NSGo patches

These patches apply, in order, to the NSGo release named in `go.mod` (`github.com/nsgo-dev/nsgo v0.4.0`):

1. `0001`: Android's predictive back. A back handler can name the app's own layers a back gesture moves (`core.BackOptions.Preview`, `Previewed`): the page shrinks, rounds its corners and leans away from the gesture's edge as Android's own pages do, over the layer it uncovers, whose scrim fades out. `BackOptions.Takes` says when a handler would leave back alone; when nothing would take back, the view hands it to the system, which previews leaving the app.
2. `0002`: `core.View.ScrollTarget` hands the scrolls that start on a view to a scroll view it names: on macOS the wheel and touchpad over it, on Android a drag along the scroll view's axis, natively and with the platform's glide. A head laid over lists, as on the topic and event pages, scrolls the list shown through it. Windows, Linux and the web hand nothing yet.
3. `0003`: iOS's `ScrollTarget`. A vertical drag on the view moves the target's content natively, stretching past its edges and gliding on at UIKit's normal deceleration, at the screen's full rate.
4. `0004`: centered zoomable scroll content follows its children's bounds, so centering a smaller image leaves the margins outside its scrollable area. iOS centers the content again after viewport changes. Android releases a cancelled drag without starting a fling.
5. `0005`: `mobile.SavePhoto` adds an encoded image to Photos on iOS with add-only authorization, or to Android's MediaStore. Android 28 requests storage permission; newer Android versions need none. The callback reports the library write's completion.
6. `0006`: `updates.mirrors` gives Android and macOS ordered sources for appcasts and update packages. The original GitHub URL is tried last. Android verifies each downloaded package before handing it to the system installer. On macOS a loopback relay serves the appcast and streams the package to Sparkle, which verifies it and performs the update.
7. `0007`: passes macOS Sparkle's initial updater state when starting a standalone app so `updater.CapabilityOf` and `updater.Status` reflect it immediately on launch.

`0001`, `0002`, `0004` and `0005` change the Android runtime's Java, so after applying the patches rebuild `classes.dex` and `classes.jar` with a JDK 17+ and an Android SDK with platform 36 and build-tools 36+ (CI does this through `rebuild-android-runtime`):

```sh
git clone --depth 1 --branch v0.4.0 https://github.com/nsgo-dev/nsgo.git nsgo
git -C nsgo am "$PWD"/app-nsgo/patches/nsgo/*.patch
ANDROID_HOME=~/Library/Android/sdk sh nsgo/internal/platform/android/runtime/build.sh
```

`go.mod` replaces the module with `../nsgo`, so the checkout goes beside `app-nsgo`. Drop a patch once upstream merges it, and the replace once none is left.

Local development can select a separate patched framework worktree with a Go workspace. Keep that workspace file local.
