# NSGo patches

The pinned NSGo version needs these patches, all for Android and open upstream as pull requests.

- `0001` ([#5472](https://github.com/nsgo-dev/nsgo/pull/5472)): a scroll view follows one touch at a time and always sees it start, so lifting one of several fingers no longer ends the app. A touch is cancelled when `PointerEventsNone` comes while it is down.
- `0002` ([#5457](https://github.com/nsgo-dev/nsgo/pull/5457)): picked images go to the app as cache files rather than through the Java heap, where a very large image, or several at once, ran out of memory.
- `0003` ([#5458](https://github.com/nsgo-dev/nsgo/pull/5458)): before Android 11, an animated GIF or WebP given as bytes plays from a temporary file. The system aborts the process when it reads Java bytes on its animation thread.
- `0004` ([#5482](https://github.com/nsgo-dev/nsgo/pull/5482)): text that one commit has no time to lay out fills in over the next ones, and no longer blanks every other text in the app. The characters of long Chinese texts are measured together, which made such texts slow to open.

When a fix cannot wait for upstream, export it here as `NNNN-<subject>.patch` with `git format-patch` from the NSGo version pinned in [`go.mod`](../../go.mod), and open the same change as an upstream PR. CI's [workspace setup](../../.github/actions/setup-workspace/action.yml) applies every `*.patch` in this folder in order with `git am`; for local work, apply them to the checkout that `go.work` selects. Drop a patch once the version `go.mod` pins contains it.

A patch that changes the Android Java sources needs the Android runtime rebuilt, as described under [准备依赖目录](../../docs/BUILDING.md#准备依赖目录). CI and Release already rebuild it.
