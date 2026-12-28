package shop

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type stub struct {
	mu    sync.Mutex
	found map[string]*Found
	fail  error
	calls []string
}

func (d *stub) Probe(_ context.Context, ip string) (*Found, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if f := d.found[ip]; f != nil {
		c := *f
		return &c, nil
	}
	return nil, errors.New("silent")
}
func (d *stub) Discover(context.Context) (l []Found, _ error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, f := range d.found {
		l = append(l, *f)
	}
	return l, nil
}
func (d *stub) do(kind, ip string, secret []byte) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls = append(d.calls, kind+" "+ip+" "+string(secret))
	return d.fail
}
func (d *stub) Wake(_ context.Context, ip string, s []byte) error { return d.do("wake", ip, s) }
func (d *stub) Rest(_ context.Context, ip string, s []byte) error { return d.do("rest", ip, s) }
func (d *stub) Register(context.Context, string, string, string) ([]byte, string, error) {
	return []byte("k"), "H1", nil
}

type plain struct{}

func (plain) Seal(b []byte) []byte          { return b }
func (plain) Open(b []byte) ([]byte, error) { return b, nil }

func runnerRig(t *testing.T) (*rig, *stub, *Runner) {
	r := newRig(t)
	r.db.MustExec(`UPDATE consoles SET host_id='H1', credentials='k' WHERE id=1`)
	d := &stub{found: map[string]*Found{"10.0.0.1": {IP: "10.0.0.1", HostID: "H1", Type: "PS4", Obs: *fc}}}
	run := NewRunner(r.s, map[string]Driver{"PS4": d}, plain{})
	run.retry = time.Millisecond
	return r, d, run
}

func TestRunnerFeedsTheMeter(t *testing.T) {
	r, _, run := runnerRig(t)
	run.Poll(context.Background())
	r.eq("playing", r.s.Console(1).Session.State, "playing")
}

func TestAnotherConsoleOnTheSameAddressIsNotBilled(t *testing.T) {
	r, d, run := runnerRig(t)
	d.found["10.0.0.1"].HostID = "OTHER"
	for range 4 {
		run.Poll(context.Background())
	}
	r.eq("power", r.s.Console(1).Power, "offline")
	r.eq("sessions", len(r.all()), 0)
}

func TestConsoleIsFoundAgainAfterItsAddressChanged(t *testing.T) {
	r, d, run := runnerRig(t)
	d.found["10.0.0.9"] = d.found["10.0.0.1"]
	d.found["10.0.0.9"].IP = "10.0.0.9"
	delete(d.found, "10.0.0.1")
	for range 4 {
		run.Poll(context.Background())
	}
	run.Relocate(context.Background())
	r.eq("ip", r.s.Console(1).IP, "10.0.0.9")
}

func TestCommandReachesTheConsoleAndClears(t *testing.T) {
	r, d, run := runnerRig(t)
	r.ok(run.Command(1, "rest", 0))
	run.Wait()
	r.eq("call", d.calls[0], "rest 10.0.0.1 k")
	r.eq("cleared", r.s.Console(1).Command == nil, true)
}

func TestFailedRestIsRetriedThenReported(t *testing.T) {
	r, d, run := runnerRig(t)
	d.fail = errors.New("no")
	r.ok(run.Command(1, "rest", 0))
	run.Wait()
	r.eq("tries", len(d.calls), 3)
	c := r.s.Console(1).Command
	r.eq("state", c.State, "failed")
	r.eq("error", c.Error, "no")
}

func TestUnpairedConsoleCannotBeCommanded(t *testing.T) {
	r, _, run := runnerRig(t)
	r.db.MustExec(`UPDATE consoles SET credentials=NULL`)
	if run.Command(1, "wake", 0) == nil {
		t.Fatal("accepted")
	}
}

func TestTimeUpRestsThroughTheDriver(t *testing.T) {
	r, d, run := runnerRig(t)
	r.s.Open(OpenOpts{ConsoleID: 1, Mode: "manual", LimitMinutes: 10, Controllers: 2})
	r.now += 11 * minute
	r.s.Tick()
	run.Wait()
	r.eq("calls", len(d.calls), 1)
}
