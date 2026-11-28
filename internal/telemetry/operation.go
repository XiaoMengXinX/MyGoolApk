package telemetry

import "time"

type Operation string

const (
	HomeInitialLoad Operation = "home_initial_load"
	UpdateCheck     Operation = "update_check"
	UpdateDownload  Operation = "update_download"
	UpdateInstall   Operation = "update_install_handoff"
	Login           Operation = "login"
	Search          Operation = "search"
)

type Result string

const (
	Success   Result = "success"
	Empty     Result = "empty"
	Failed    Result = "failed"
	Timeout   Result = "timeout"
	Canceled  Result = "canceled"
	Requested Result = "requested"
	Available Result = "available"
)

type completedOperation struct {
	name       Operation
	result     Result
	at         time.Time
	durationMS *int64
}

func (o completedOperation) event(metadata Metadata) event {
	return event{Name: operation, ID: uuid(o.at), Timestamp: stamp(o.at), Properties: properties{
		Metadata: metadata, DisableGeoIP: true,
		Operation: o.name, Result: o.result, DurationMS: o.durationMS,
	}}
}

type Attempt struct {
	client   *Client
	name     Operation
	start    time.Time
	epoch    uint64
	finished bool // guarded by client.mu
}

func (c *Client) Begin(name Operation) *Attempt {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.state.enabled(Experience) {
		return nil
	}
	return &Attempt{client: c, name: name, start: time.Now(), epoch: c.experienceEpoch}
}

// Finish records at most once, and an opt-out invalidates attempts that
// began before it. A nil attempt is safe to finish.
func (a *Attempt) Finish(result Result) {
	if a == nil {
		return
	}
	c := a.client
	c.mu.Lock()
	defer c.mu.Unlock()
	if a.finished || a.epoch != c.experienceEpoch {
		return
	}
	a.finished = true
	now := time.Now()
	ms := now.Sub(a.start).Milliseconds()
	c.record(completedOperation{name: a.name, result: result, at: now, durationMS: &ms})
}

func (c *Client) Record(name Operation, result Result) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state.enabled(Experience) {
		c.record(completedOperation{name: name, result: result, at: time.Now()})
	}
}

func (c *Client) record(o completedOperation) {
	if len(c.operations) == maxQueued {
		copy(c.operations, c.operations[1:])
		c.operations = c.operations[:maxQueued-1]
	}
	c.operations = append(c.operations, o)
	c.notify()
}
