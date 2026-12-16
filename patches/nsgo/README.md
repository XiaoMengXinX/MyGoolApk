# NSGo patches

`0001` redraws the backdrop containers above one that is restyled, scrolled or moved, so a frosted bar keeps blurring the content behind it after its tint changes ([PR #4802](https://github.com/nsgo-dev/nsgo/pull/4802)). `0002`, from the same PR, also redraws the backdrop containers inside one that moves or brings back children it had left out off screen, so the frosted bar of a page that slides in blurs the content under it. Drop both once the commit `go.mod` pins contains that change.

When a fix cannot wait for upstream, export it here as `NNNN-<subject>.patch` with `git format-patch` from the commit pinned in [`go.mod`](../../go.mod), and open the same change as an upstream PR. CI's [workspace setup](../../.github/actions/setup-workspace/action.yml) applies every `*.patch` in this folder in order with `git am`; for local work, apply them to the checkout that `go.work` selects. Drop a patch once the commit `go.mod` pins contains it.

A patch that changes the Android Java sources needs the Android runtime rebuilt, as described under [准备依赖目录](../../README.md#准备依赖目录). CI and Release already rebuild it.
