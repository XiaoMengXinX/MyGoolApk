# NSGo patches

`0013` adds `List.RetainNearbyRows` ([PR #5034](https://github.com/nsgo-dev/nsgo/pull/5034)). The single-column Android post view keeps previously bound comments for three viewports beyond the overscan on either side. The initial render and prefetch window stay the same. Scrolling back can reuse a comment in place, at the cost of more active views. Other lists keep the default one-viewport margin.

`0014` reduces the decoded size of smooth Android `Cover` images from local files and APK assets ([PR #5035](https://github.com/nsgo-dev/nsgo/pull/5035)). The decoder preserves the aspect ratio and reports the original dimensions. When the view outgrows the bitmap or leaves `Cover`, it restores ordinary sampling once in the background. Byte sources, animated drawables, nearest sampling and the viewer's `Contain` images keep their usual decoding paths.

When a fix cannot wait for upstream, export it here as `NNNN-<subject>.patch` with `git format-patch` from the NSGo version pinned in [`go.mod`](../../go.mod), and open the same change as an upstream PR. CI's [workspace setup](../../.github/actions/setup-workspace/action.yml) applies every `*.patch` in this folder in order with `git am`; for local work, apply them to the checkout that `go.work` selects. Drop a patch once the version `go.mod` pins contains it.

A patch that changes the Android Java sources needs the Android runtime rebuilt, as described under [准备依赖目录](../../README.md#准备依赖目录). CI and Release already rebuild it.
