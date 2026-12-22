package app

import (
	"context"
	"errors"
	"net/url"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestFirstPageLoadsAgainOnReturn(t *testing.T) {
	offline := &url.Error{Op: "Get", URL: "https://api.coolapk.com", Err: errors.New("network is unreachable")}
	refused := errors.New("coolapk: 无法访问该数据")
	env := core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone, Lifecycle: core.LifecycleActive}
	online := func(app *nsgotest.App, on bool) {
		env.Network = &core.Network{Online: on}
		app.SetEnvironment(env)
		settle(app)
	}
	for name, tc := range map[string]struct {
		err error
		// early has the network return while the first load is on its way.
		early bool
		want  int
	}{
		"no network":                     {err: offline, want: 2},
		"network back before the answer": {err: offline, early: true, want: 2},
		"refused":                        {err: refused, want: 1},
	} {
		t.Run(name, func(t *testing.T) {
			env.Network = &core.Network{}
			loads := 0
			answer := make(chan struct{})
			var p *pager[string]
			var again *core.Signal[int]
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				again = core.NewSignal(cx, 0)
				// As the topic page does, a Dynamic makes the list and then
				// runs again, keeping it.
				return core.Dynamic(func(*core.Scope) core.Node {
					again.Get()
					if p == nil {
						p = newPager(cx, func(context.Context, int) ([]string, bool, error) {
							if loads++; loads == 1 {
								<-answer
								return nil, false, tc.err
							}
							return []string{"帖子"}, false, nil
						}, func(s string) string { return s })
						p.ensure()
					}
					return core.View{}
				})
			}, nsgotest.Environment(env))
			again.Set(1)
			settle(app)
			if tc.early {
				online(app, true)
			}
			close(answer)
			settle(app)
			if !tc.early {
				online(app, true)
			}
			if loads != tc.want {
				t.Fatalf("loaded %d times, want %d", loads, tc.want)
			}
			if loaded := p.loaded.GetUntracked(); loaded != (tc.want == 2) {
				t.Fatalf("loaded = %t, err = %q", loaded, p.err.GetUntracked())
			}
		})
	}
}
