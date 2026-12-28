// Package sim provides make-believe consoles for the demo mode.
package sim

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"psshop/internal/shop"
)

type box struct {
	shop.Found
	silent bool
}

type Driver struct {
	mu    sync.Mutex
	boxes map[string]*box
	Delay time.Duration
}

func New() *Driver { return &Driver{boxes: map[string]*box{}, Delay: 1500 * time.Millisecond} }

// Add puts a console on the pretend network.
func (d *Driver) Add(ip, hostID string, awake bool, titleID, title string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.boxes[ip] = &box{Found: shop.Found{IP: ip, HostID: hostID, Name: "PS4-" + hostID[len(hostID)-3:], Type: "PS4",
		Obs: shop.Obs{Awake: awake, TitleID: titleID, TitleName: title}}}
}

var errNoReply = errors.New("الجهاز لا يرد على الشبكة")

func (d *Driver) Probe(_ context.Context, ip string) (*shop.Found, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	b := d.boxes[ip]
	if b == nil || b.silent {
		return nil, errNoReply
	}
	f := b.Found
	return &f, nil
}

func (d *Driver) Discover(context.Context) ([]shop.Found, error) {
	time.Sleep(d.Delay)
	d.mu.Lock()
	defer d.mu.Unlock()
	list := []shop.Found{}
	for _, b := range d.boxes {
		if !b.silent {
			list = append(list, b.Found)
		}
	}
	return list, nil
}

func (d *Driver) power(ip string, awake bool) error {
	time.Sleep(d.Delay)
	d.mu.Lock()
	defer d.mu.Unlock()
	b := d.boxes[ip]
	if b == nil || b.silent {
		return errNoReply
	}
	b.Obs = shop.Obs{Awake: awake}
	return nil
}

func (d *Driver) Wake(_ context.Context, ip string, _ []byte) error { return d.power(ip, true) }
func (d *Driver) Rest(_ context.Context, ip string, _ []byte) error { return d.power(ip, false) }

func (d *Driver) Register(_ context.Context, ip, _, pin string) ([]byte, string, error) {
	time.Sleep(d.Delay)
	d.mu.Lock()
	defer d.mu.Unlock()
	b := d.boxes[ip]
	if b == nil {
		return nil, "", errNoReply
	}
	if len(pin) != 8 {
		return nil, "", errors.New("رقم الربط من 8 أرقام")
	}
	secret, _ := json.Marshal("demo")
	return secret, b.HostID, nil
}

// Control is what the demo strip in the UI drives.
type Control struct {
	Action string `json:"action"` // game | home | rest | wake | cable
	Title  string `json:"title"`
}

func (d *Driver) Control(ip string, c Control) {
	d.mu.Lock()
	defer d.mu.Unlock()
	b := d.boxes[ip]
	if b == nil {
		return
	}
	switch c.Action {
	case "game":
		id := "DEMO0000"
		for i := range c.Title {
			id += string(rune('A' + c.Title[i]%26))
		}
		b.Obs = shop.Obs{Awake: true, TitleID: id, TitleName: c.Title}
	case "home", "wake":
		b.Obs = shop.Obs{Awake: true}
	case "rest":
		b.Obs = shop.Obs{}
	case "cable":
		b.silent = !b.silent
	}
}
