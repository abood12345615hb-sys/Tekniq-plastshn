package ps4

import (
	"context"
	"encoding/json"
	"time"

	"psshop/internal/shop"
)

// Driver adapts Client to what the shop needs.
type Driver struct{ *Client }

func (s *Status) found() shop.Found {
	return shop.Found{IP: s.IP, HostID: s.HostID, Name: s.Name, Type: "PS4",
		Obs: shop.Obs{Awake: s.Awake, TitleID: s.TitleID, TitleName: s.TitleName}}
}

func (d Driver) Probe(ctx context.Context, ip string) (*shop.Found, error) {
	s, err := d.Client.Probe(ctx, ip)
	if err != nil {
		return nil, err
	}
	f := s.found()
	return &f, nil
}

func (d Driver) Discover(ctx context.Context) ([]shop.Found, error) {
	list, err := d.Client.Discover(ctx, 4*time.Second)
	out := make([]shop.Found, len(list))
	for i := range list {
		out[i] = list[i].found()
	}
	return out, err
}

func (d Driver) Wake(ctx context.Context, ip string, secret []byte) error {
	var c Credentials
	if json.Unmarshal(secret, &c) != nil {
		return ErrNotPaired
	}
	return d.Client.Wake(ctx, ip, c)
}

func (d Driver) Rest(ctx context.Context, ip string, secret []byte) error {
	var c Credentials
	if json.Unmarshal(secret, &c) != nil {
		return ErrNotPaired
	}
	return d.Client.Rest(ctx, ip, c)
}

func (d Driver) Register(ctx context.Context, ip, account, pin string) ([]byte, string, error) {
	c, err := d.Client.Register(ctx, ip, account, pin)
	if err != nil {
		return nil, "", err
	}
	secret, err := json.Marshal(c)
	return secret, c.HostID, err
}
