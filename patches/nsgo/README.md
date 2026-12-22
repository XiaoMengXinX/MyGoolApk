# NSGo patches

The pinned NSGo version needs no patches.

When a fix cannot wait for upstream, export it here as `NNNN-<subject>.patch` with `git format-patch` from the NSGo version pinned in [`go.mod`](../../go.mod), and open the same change as an upstream PR. CI's [workspace setup](../../.github/actions/setup-workspace/action.yml) applies every `*.patch` in this folder in order with `git am`; for local work, apply them to the checkout that `go.work` selects. Drop a patch once the version `go.mod` pins contains it.

A patch that changes the Android Java sources needs the Android runtime rebuilt, as described under [准备依赖目录](../../README.md#准备依赖目录). CI and Release already rebuild it.
