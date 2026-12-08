# NSGo patches

These patches apply in order to the NSGo release named in `go.mod` ([v0.5.1-nightly.20261208](https://github.com/nsgo-dev/nsgo/releases/tag/v0.5.1-nightly.20261208), `6a8ffb5b8`):

1. `0001`: `core.View.ScrollTarget` hands the scrolls that start on a view to a scroll view it names: on macOS the wheel and touchpad over it, on Android a drag along the scroll view's axis, natively and with the platform's glide. A head laid over lists, as on the topic and event pages, scrolls the list shown through it. Windows, Linux and the web hand nothing yet. On iOS a vertical drag on the view moves the target's content natively, stretching past its edges and gliding on at UIKit's normal deceleration, at the screen's full rate.
2. `0002`: `updates.mirrors` gives Android and macOS ordered sources for appcasts and update packages. The original GitHub URL is tried last. Android verifies each downloaded package before handing it to the system installer. On macOS a loopback relay serves the appcast and streams the package to Sparkle, which verifies it and performs the update. The mirror order sits in `updatedownload.Sources`, shared by the appcast reader and the package download.
3. `0003`: on Android, a pan waits while a scroll view under the touch can still scroll the way the drag moves its content, so a horizontal row inside a page swiped by `PanValues` scrolls before the pages do; once the row reaches its edge, the drag swipes the pages. A scroll view with `NoScroll` reports that it cannot scroll. Upstream PR [#3486](https://github.com/nsgo-dev/nsgo/pull/3486).
4. `0004`: `richeditor`'s hidden input keeps document offsets when typing around code blocks. It represents line breaks with U+2029 on Apple platforms and Android, and with spaces in Windows' single-line RichEdit. Inline nodes take one U+2063 each. The editor follows the hidden input's selection, so Android keyboards' cursor swipes move the caret across paragraphs. `Input.OnCaretDrag` reports iOS's space bar trackpad (the floating cursor), and the editor moves its caret by the drag's offset through its own lines. iOS reports a Backspace at the start of a non-empty field. The headless `nsgotest` field types and deletes at its selection, and `App.DragCaret` drives `OnCaretDrag`. Upstream PR [#3487](https://github.com/nsgo-dev/nsgo/pull/3487).
5. `0005`: a desktop press in a rich editor queues keyboard focus in the same interaction, after choosing the new caret. This lets an editor in a confined pane take focus on the first click. Upstream PR [#3543](https://github.com/nsgo-dev/nsgo/pull/3543).
6. `0006`: `nsgo.UseAuthoredFontSizes()` lets the app use its own font sizes as the baseline for Dynamic Type on iPhone. Upstream PR [#3542](https://github.com/nsgo-dev/nsgo/pull/3542).
7. `0007`: vertical caret movement in `richeditor` crosses paragraph gaps and keeps its goal column through short and wrapped lines. Upstream PR [#3544](https://github.com/nsgo-dev/nsgo/pull/3544).
8. `0008`: Android updates a focused input's editable text in place, so an editor's value updates do not interrupt Gboard's held backspace. Upstream PR [#3545](https://github.com/nsgo-dev/nsgo/pull/3545).
9. `0009`: `richeditor.Plugin.ClipboardTextSerializer` lets the Markdown source editor preserve line breaks when copying or cutting a selection. Upstream PR [#3547](https://github.com/nsgo-dev/nsgo/pull/3547).

`0001`, `0003` and `0008` change the Android runtime's Java. After applying the patches, rebuild `classes.dex` and `classes.jar` with a JDK 17+ and an Android SDK with platform 36. CI does this through `rebuild-android-runtime`.

```sh
git clone --filter=blob:none https://github.com/nsgo-dev/nsgo.git nsgo
git -C nsgo checkout v0.5.1-nightly.20261208
git -C nsgo am "$PWD"/app-nsgo/patches/nsgo/*.patch
ANDROID_HOME=~/Library/Android/sdk sh nsgo/internal/platform/android/runtime/build.sh
```

`go.mod` replaces the module with `../nsgo`, so the checkout goes beside `app-nsgo`. Drop a patch when the version pinned in `go.mod` includes its fix, and drop the replace once all patches have been removed.

Local development can select a separate patched framework worktree with a Go workspace. Keep that workspace file local.
