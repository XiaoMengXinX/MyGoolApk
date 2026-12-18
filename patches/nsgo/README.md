# NSGo patches

`0001` paints animated values only on views that are shown ([PR #4878](https://github.com/nsgo-dev/nsgo/pull/4878)). Removing the last pending view also unregisters its pre-draw listener ([PR #4957](https://github.com/nsgo-dev/nsgo/pull/4957)). Without it, a loading spinner in a list row pooled and hidden after the data arrived invalidates the window on every vsync.

`0002` stops endless animations, such as a spinner, in list cells that are spare and starts them again when the cell shows a row ([PR #4881](https://github.com/nsgo-dev/nsgo/pull/4881)). A loop resumes only when all enclosing cells are in use. Setting, stopping or animating its value interrupts the run even if the cell goes spare before the platform reports the interruption ([PR #4974](https://github.com/nsgo-dev/nsgo/pull/4974)). A regular loop starts over, `LoopOn` continues from its stopped value, and `Reset` restores the original starting values.

`0003` posts no Android frame callback while the window is out of sight and resumes when it shows ([PR #4885](https://github.com/nsgo-dev/nsgo/pull/4885)). An app sent to the background with an animation on screen otherwise keeps its UI thread busy until the system freezes it.

`0004` redoes the culling of views out of sight only in the scroll view that moved when nothing else changed ([PR #4888](https://github.com/nsgo-dev/nsgo/pull/4888)), rather than in every scroll view of every page and tab.

`0005` has Android's frosted blurs draw again only what lies near them ([PR #4910](https://github.com/nsgo-dev/nsgo/pull/4910)). The blur includes shadows, filters and unclipped children that extend past their boxes ([PR #4956](https://github.com/nsgo-dev/nsgo/pull/4956)). Nested blurs refresh with the bar behind them when it redraws locally ([PR #4975](https://github.com/nsgo-dev/nsgo/pull/4975)). A blur used to replay and prepare every view drawn before it, such as every row of a long list under a frosted bar, on each frame the list scrolled.

`0006` skips, in the culling walk, views that hold nothing to make or release ([PR #4917](https://github.com/nsgo-dev/nsgo/pull/4917)): hidden ones, those holding no scroll view outside the views a scroll view culls, those wholly between the overscan window and the reclaim margin, and after a scroll alone those already walked wholly in the window.

`0007` keeps the box shadows a view draws around itself while it fades ([PR #4946](https://github.com/nsgo-dev/nsgo/pull/4946)). Android otherwise fades it through a layer of its own bounds, which cuts the shadows off for the whole fade, as on a menu popup opening and closing.

`0008` ends the style transitions still moving the pages a back gesture takes ([PR #4947](https://github.com/nsgo-dev/nsgo/pull/4947)). Only started animators may write their final values. Going back soon after opening a page otherwise drew the page below at its covered offset for one frame as the gesture ended.

`0009` keeps lists mounted while an outer list binds a row ([PR #4958](https://github.com/nsgo-dev/nsgo/pull/4958)). Multi-column feeds and horizontal recommendation strips mount their inner lists directly. The next layout pass fills their viewports.

`0010` batches only changed sizes for list rows, headers, footers and empty views ([PR #4960](https://github.com/nsgo-dev/nsgo/pull/4960)). A scroll that leaves the layout and bound rows in place can skip binding and placement while still checking row types, viewability and pagination thresholds.

`0011` skips queued Android image decodes after a request changes or its view is deleted ([PR #4961](https://github.com/nsgo-dev/nsgo/pull/4961)). Static WebP goes directly to BitmapFactory. GIF and WebP with the animation flag keep the ImageDecoder path.

`0012` reuses the Android backdrop filter while its specification and sampled blur radii match ([PR #4962](https://github.com/nsgo-dev/nsgo/pull/4962)). Views already in ascending Z order draw directly in child order. Each recording still owns its RenderNodes.

When a fix cannot wait for upstream, export it here as `NNNN-<subject>.patch` with `git format-patch` from the NSGo version pinned in [`go.mod`](../../go.mod), and open the same change as an upstream PR. CI's [workspace setup](../../.github/actions/setup-workspace/action.yml) applies every `*.patch` in this folder in order with `git am`; for local work, apply them to the checkout that `go.work` selects. Drop a patch once the version `go.mod` pins contains it.

A patch that changes the Android Java sources needs the Android runtime rebuilt, as described under [准备依赖目录](../../README.md#准备依赖目录). CI and Release already rebuild it.
