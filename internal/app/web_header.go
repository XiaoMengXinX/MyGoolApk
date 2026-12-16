package app

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
)

// Android scrolls only the document. The WebView begins beneath the pinned
// tabs and any bar floating above them; a spacer in the document leaves
// room for the collapsible native head.
func (h *headed) androidWebPage(web core.Node) core.Node {
	return core.View{Style: fill, StyleFunc: func() core.Style {
		return core.Style{Padding: core.Edges{Top: max(0, h.totalHeight()-h.head.Get())}}
	}, Children: []core.Node{web}}
}

func (h *headed) androidWebHooks(cx *core.Scope, i int, width func() core.Points) webTabHooks {
	// Each loaded document needs a spacer, even when it reused the WebView.
	web := core.NewSignalFunc(cx, (*core.Ref)(nil), nil)
	cx.Effect(func() {
		ref, head, w := web.Get(), h.head.Get(), width()
		if ref != nil && w > 0 {
			ref.InjectJavaScript(fmt.Sprintf("window.__mygoolapkHeader(%g,%g)", head, w))
		}
	})
	return webTabHooks{
		loaded: web.Set,
		message: func(message string) {
			raw, ok := strings.CutPrefix(message, "header:offset:")
			if !ok {
				return
			}
			n, err := strconv.Atoi(raw)
			if err != nil {
				return
			}
			head := h.head.GetUntracked()
			y := min(head, max(0, core.Points(n)))
			h.offsets[i] = y
			h.ys[i].Set(float64(y))
			if i == h.shown.GetUntracked() {
				h.shift = y
				if y == 0 || y == head {
					h.follow(i - 1)
					h.follow(i + 1)
				}
			}
		},
	}
}

const androidWebHeader = `
(() => {
  const spacer = document.createElement("div");
  spacer.setAttribute("aria-hidden", "true");
  spacer.style.cssText = "pointer-events:none;flex:none;overflow-anchor:none";
  let scale = 1, head = 0, last;
  const report = () => {
    const offset = Math.max(0, Math.min(head, Math.round(window.scrollY / scale)));
    if (offset === last) return;
    last = offset;
    window.nsgo.postMessage("header:offset:" + offset);
  };
  window.__mygoolapkHeader = (height, width) => {
    scale = window.innerWidth / width;
    head = Math.ceil(height);
    spacer.style.height = (height * scale) + "px";
    if (!spacer.isConnected) document.body.prepend(spacer);
    report();
  };
  window.addEventListener("scroll", report, {passive:true});
})();
`
