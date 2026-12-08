# NSGo patches

These patches apply in order to the NSGo release named in `go.mod` ([v0.5.1-nightly.20261208](https://github.com/nsgo-dev/nsgo/releases/tag/v0.5.1-nightly.20261208), `6a8ffb5b8`):

1. `0001`: `core.View.ScrollTarget` hands the scrolls that start on a view to a scroll view it names: on macOS the wheel and touchpad over it, on Android a drag along the scroll view's axis, natively and with the platform's glide. A head laid over lists, as on the topic and event pages, scrolls the list shown through it. Windows, Linux and the web hand nothing yet. On iOS a vertical drag on the view moves the target's content natively, stretching past its edges and gliding on at UIKit's normal deceleration, at the screen's full rate.
2. `0002`: `updates.mirrors` gives Android and macOS ordered sources for appcasts and update packages. The original GitHub URL is tried last. Android verifies each downloaded package before handing it to the system installer. On macOS a loopback relay serves the appcast and streams the package to Sparkle, which verifies it and performs the update. The mirror order sits in `updatedownload.Sources`, shared by the appcast reader and the package download.
3. `0003`: on Android, a pan waits while a scroll view under the touch can still scroll the way the drag moves its content, so a horizontal row inside a page swiped by `PanValues` scrolls before the pages do; once the row reaches its edge, the drag swipes the pages. A scroll view with `NoScroll` reports that it cannot scroll. Upstream PR [#3486](https://github.com/nsgo-dev/nsgo/pull/3486).
4. `0004`: `richeditor`'s hidden input holds the text of the document's textblocks, each ended by U+2029 and with U+2063 for an inline node, which a single-line `UITextField` keeps, selects the caret there and follows the input's selection, so Android keyboards' cursor swipes move the editor's caret from one paragraph to the next. New `Input.OnCaretDrag` reports iOS's space bar trackpad (the floating cursor) instead of moving the field's selection, and the editor moves its caret by the drag's offset through its own lines, up and down too. iOS reports a Backspace at the start of a non-empty field. The headless `nsgotest` field types and deletes at its selection, and `App.DragCaret` drives `OnCaretDrag`. Upstream PR [#3487](https://github.com/nsgo-dev/nsgo/pull/3487).

`0001` and `0003` change the Android runtime's Java. After applying the patches, rebuild `classes.dex` and `classes.jar` with a JDK 17+ and an Android SDK with platform 36. CI does this through `rebuild-android-runtime`.

```sh
git clone --filter=blob:none https://github.com/nsgo-dev/nsgo.git nsgo
git -C nsgo checkout v0.5.1-nightly.20261208
git -C nsgo am "$PWD"/app-nsgo/patches/nsgo/*.patch
ANDROID_HOME=~/Library/Android/sdk sh nsgo/internal/platform/android/runtime/build.sh
```

`go.mod` replaces the module with `../nsgo`, so the checkout goes beside `app-nsgo`. Drop a patch once upstream merges it, and the replace once none is left.

Local development can select a separate patched framework worktree with a Go workspace. Keep that workspace file local.
