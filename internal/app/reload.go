package app

import (
	"errors"
	"net"

	"github.com/nsgo-dev/nsgo/core"
)

// reloader loads something again once the app is back in front with a
// network, when loading it found no connection. An iPhone sold in mainland
// China fails its first requests until the user lets the app use the network.
type reloader struct {
	load func()
	// waiting says the last load found no connection. returned says the app
	// came back while the load was still on its way.
	waiting, returned bool
}

func newReloader(cx *core.Scope, load func()) *reloader {
	r := &reloader{load: load}
	env := cx.Env()
	was := true
	// The effect lasts as long as cx, even when made inside a Dynamic.
	cx.Run(func() {
		cx.Effect(func() {
			ready := env.Lifecycle() == core.LifecycleActive && env.Network().Online
			back := ready && !was
			was = ready
			if !back {
				return
			}
			r.returned = true
			if r.waiting {
				cx.Untrack(r.load)
			}
		})
	})
	return r
}

// begin notes the start of a load.
func (r *reloader) begin() { r.waiting, r.returned = false, false }

// failed notes how a load failed. What the server refused stays for the user
// to retry.
func (r *reloader) failed(err error) {
	var network net.Error
	if !errors.As(err, &network) {
		return
	}
	if r.returned {
		r.load()
		return
	}
	r.waiting = true
}
