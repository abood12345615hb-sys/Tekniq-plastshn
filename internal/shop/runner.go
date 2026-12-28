package shop

import (
	"context"
	"sync"
	"time"
)

// Found is a console that answered on the network.
type Found struct {
	Obs    `json:"-"`
	IP     string `json:"ip"`
	HostID string `json:"hostId"`
	Name   string `json:"name"`
	Type   string `json:"type"`
}

// Driver speaks one console family's protocol. PS5 support means one more Driver.
type Driver interface {
	Probe(ctx context.Context, ip string) (*Found, error)
	Discover(ctx context.Context) ([]Found, error)
	Wake(ctx context.Context, ip string, secret []byte) error
	Rest(ctx context.Context, ip string, secret []byte) error
	Register(ctx context.Context, ip, account, pin string) (secret []byte, hostID string, err error)
}

// Sealer protects console keys at rest.
type Sealer interface {
	Seal([]byte) []byte
	Open([]byte) ([]byte, error)
}

const (
	pollEvery     = 3 * time.Second
	relocateEvery = time.Minute
	tries         = 3
)

// Runner connects the Shop to real consoles: it polls them and carries out orders.
type Runner struct {
	shop    *Shop
	drivers map[string]Driver
	box     Sealer
	retry   time.Duration
	wg      sync.WaitGroup
}

func NewRunner(s *Shop, drivers map[string]Driver, box Sealer) *Runner {
	r := &Runner{shop: s, drivers: drivers, box: box, retry: 2 * time.Second}
	s.OnRest = func(id int64) {
		r.wg.Add(1)
		go func() { defer r.wg.Done(); r.Command(id, "rest", 0) }()
	}
	return r
}

func (r *Runner) Driver(kind string) Driver { return r.drivers[kind] }

// Wait blocks until running commands finish.
func (r *Runner) Wait() { r.wg.Wait() }

func (r *Runner) Run(ctx context.Context) {
	poll, relocate := time.NewTicker(pollEvery), time.NewTicker(relocateEvery)
	defer poll.Stop()
	defer relocate.Stop()
	r.Poll(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-poll.C:
			r.Poll(ctx)
			r.shop.Tick()
		case <-relocate.C:
			r.Relocate(ctx)
		}
	}
}

func (r *Runner) Poll(ctx context.Context) {
	var wg sync.WaitGroup
	for _, c := range r.shop.Consoles() {
		d := r.drivers[c.Type]
		if d == nil {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			f, err := d.Probe(ctx, c.IP)
			if ctx.Err() != nil {
				return
			}
			if err != nil || (c.HostID != "" && f.HostID != c.HostID) {
				r.shop.Observe(c.ID, nil)
				return
			}
			r.shop.Observe(c.ID, &f.Obs)
		}()
	}
	wg.Wait()
}

// Relocate finds consoles whose address the router changed.
func (r *Runner) Relocate(ctx context.Context) {
	lost := map[string]map[string]int64{}
	for _, c := range r.shop.Consoles() {
		if c.Power == "offline" && c.HostID != "" {
			if lost[c.Type] == nil {
				lost[c.Type] = map[string]int64{}
			}
			lost[c.Type][c.HostID] = c.ID
		}
	}
	for kind, byHost := range lost {
		d := r.drivers[kind]
		if d == nil {
			continue
		}
		list, _ := d.Discover(ctx)
		for _, f := range list {
			if id := byHost[f.HostID]; id != 0 {
				r.shop.mu.Lock()
				r.shop.db.MustExec(`UPDATE consoles SET ip=? WHERE id=?`, f.IP, id)
				r.shop.mu.Unlock()
			}
		}
	}
}

// Command sends an order in the background. The console's card shows progress and failure.
func (r *Runner) Command(id int64, kind string, userID int64) error {
	c := r.shop.Console(id)
	if c == nil {
		return errNoConsole
	}
	d := r.drivers[c.Type]
	if !c.Paired || d == nil {
		return UserError("هذا الجهاز غير مربوط. اربطه من الإعدادات للتحكم به")
	}
	if c.Command != nil && c.Command.State == "running" {
		if c.Command.Kind == kind {
			return nil
		}
		return UserError("انتظر حتى ينتهي الأمر السابق")
	}
	var sealed []byte
	r.shop.mu.Lock()
	r.shop.db.Row(`SELECT credentials FROM consoles WHERE id=?`, []any{id}, &sealed)
	r.shop.Event(kind, id, 0, userID, "")
	r.shop.mu.Unlock()
	secret, err := r.box.Open(sealed)
	if err != nil {
		return UserError("مفتاح ربط هذا الجهاز غير موجود على هذا الجهاز. أعد الربط من الإعدادات")
	}
	r.setCommand(id, &Command{Kind: kind, State: "running"})
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		var err error
		for i := range tries {
			if i > 0 {
				time.Sleep(r.retry)
			}
			if kind == "wake" {
				err = d.Wake(ctx, c.IP, secret)
			} else {
				err = d.Rest(ctx, c.IP, secret)
			}
			if err == nil {
				r.setCommand(id, nil)
				return
			}
		}
		r.shop.mu.Lock()
		r.shop.Event(kind+"-failed", id, 0, userID, err.Error())
		r.shop.mu.Unlock()
		r.setCommand(id, &Command{Kind: kind, State: "failed", Error: err.Error()})
	}()
	return nil
}

// Dismiss clears a failure notice.
func (r *Runner) Dismiss(id int64) {
	if c := r.shop.Console(id); c != nil && c.Command != nil && c.Command.State == "failed" {
		r.setCommand(id, nil)
	}
}

func (r *Runner) setCommand(id int64, c *Command) {
	r.shop.mu.Lock()
	defer r.shop.mu.Unlock()
	r.shop.liveOf(id).command = c
	r.shop.OnChange()
}
