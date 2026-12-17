# NSGo patches

`0001` builds Android's circular and elliptical rounded corners with `Path.addRoundRect`, so the GPU renderer clips and fills views such as rounded avatars and buttons analytically rather than through a coverage mask in every frame ([PR #4837](https://github.com/nsgo-dev/nsgo/pull/4837)).

`0002` is upstream [PR #4809](https://github.com/nsgo-dev/nsgo/pull/4809), merged after the pinned nightly: Android's frosted-glass containers clip their children to `Overflow`. Without it, the page under a pushed page in a medium window draws over the navigation rail.

`0003` plays Android's animated images only while some of their view is on the screen. HWUI asks for a frame on every vsync for a running animated image it has never drawn, such as one in a list beside the shown tab, and a frosted bar whose blur source holds it redraws the whole screen for each. Upstream [PR #4828](https://github.com/nsgo-dev/nsgo/pull/4828) does the same through `FrameVisibility`, merged after the pinned nightly.

`0004` paints animated values only on views that are shown ([PR #4878](https://github.com/nsgo-dev/nsgo/pull/4878)). Without it, a loading spinner in a list row pooled and hidden after the data arrived invalidates the window on every vsync.

When a fix cannot wait for upstream, export it here as `NNNN-<subject>.patch` with `git format-patch` from the NSGo version pinned in [`go.mod`](../../go.mod), and open the same change as an upstream PR. CI's [workspace setup](../../.github/actions/setup-workspace/action.yml) applies every `*.patch` in this folder in order with `git am`; for local work, apply them to the checkout that `go.work` selects. Drop a patch once the version `go.mod` pins contains it.

A patch that changes the Android Java sources needs the Android runtime rebuilt, as described under [准备依赖目录](../../README.md#准备依赖目录). CI and Release already rebuild it.
