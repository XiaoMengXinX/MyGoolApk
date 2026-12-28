# NSGo patches

- `0001` ([#6854](https://github.com/nsgo-dev/nsgo/pull/6854)) lets an animated page turn finish when a desktop user repeats a key at the first or last page.
- `0002` ([#7000](https://github.com/nsgo-dev/nsgo/pull/7000)) keeps Android lists under the finger when a drag crosses the top, changes fingers or reverses a pull to refresh.
- `0003` ([#7001](https://github.com/nsgo-dev/nsgo/pull/7001)) lets text handle presses alongside links and resolves span actions against the original text ranges.

When a fix cannot wait for upstream, export it here as `NNNN-<subject>.patch` with `git format-patch` from the NSGo version pinned in [`go.mod`](../../go.mod), and open the same change as an upstream PR. CI's [workspace setup](../../.github/actions/setup-workspace/action.yml) applies every `*.patch` in this folder in order with `git am`; for local work, apply them to the checkout that `go.work` selects. Drop a patch once the version `go.mod` pins contains it.

A patch that changes the Android Java sources needs the Android runtime rebuilt, as described under [准备依赖目录](../../docs/BUILDING.md#准备依赖目录). CI and Release already rebuild it.
