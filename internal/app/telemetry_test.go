package app

import (
	"context"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

type lifecycleRecorder struct {
	active, closed, waited bool
}

func (c *lifecycleRecorder) Activity(active, online bool) { c.active = active && online }
func (c *lifecycleRecorder) Close()                       { c.closed = true }
func (c *lifecycleRecorder) Wait(context.Context)         { c.waited = true }

func TestIOSTelemetryResumesAfterHiding(t *testing.T) {
	var client lifecycleRecorder
	t.Cleanup(func() {
		if !client.closed {
			t.Error("disposing the root left the telemetry worker running")
		}
	})
	var scope *core.Scope
	env := core.Environment{OS: core.OSIOS, Lifecycle: core.LifecycleActive, Network: &core.Network{Online: true}}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		bindTelemetryLifecycle(scope, &client)
		return core.Group{}
	}, nsgotest.Environment(env))
	for range 2 {
		env.Lifecycle = core.LifecycleBackground
		app.SetEnvironment(env)
		app.Post(func() { scope.Hiding() })
		app.Settle()
		if client.active || client.closed || client.waited {
			t.Fatalf("iOS background: %+v", client)
		}
		env.Lifecycle = core.LifecycleActive
		app.SetEnvironment(env)
		app.Settle()
		if !client.active || client.closed {
			t.Fatalf("iOS foreground: %+v", client)
		}
	}
}

func TestDesktopTelemetryClosesOnQuit(t *testing.T) {
	var client lifecycleRecorder
	var root *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		root = cx
		bindTelemetryLifecycle(cx, &client)
		return core.Group{}
	}, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	app.Post(func() { root.Quitting() })
	app.Settle()
	if !client.closed || !client.waited {
		t.Fatal("desktop quit did not close and wait for the telemetry worker")
	}
}
