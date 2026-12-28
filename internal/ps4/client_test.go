package ps4

import (
	"context"
	"testing"
	"time"
)

func parse(s string) *reply { return parseReply([]byte(s)) }

func TestParseReply(t *testing.T) {
	r := parse("HTTP/1.1 200 Ok\nhost-id:F8461C714A3C\nhost-type:PS4\nhost-name:PS4-654\nhost-request-port:997\ndevice-discovery-protocol-version:00020020\nsystem-version:09600011\nrunning-app-name:God of War: Ragnarök\nrunning-app-titleid:CUSA03952\n")
	if r == nil || !r.awake || r.hostID != "F8461C714A3C" || r.titleID != "CUSA03952" || r.titleName != "God of War: Ragnarök" || r.system != "09600011" {
		t.Fatalf("%+v", r)
	}
	if r := parse("HTTP/1.1 200 Ok\r\nhost-type:PS4\r\nrunning-app-name:لعبة: الجزء 2\r\nrunning-app-titleid:CUSA1\r\n"); r.titleName != "لعبة: الجزء 2" || r.titleID != "CUSA1" {
		t.Fatalf("%+v", r)
	}
	if r := parse("HTTP/1.1 620 Server Standby\nhost-type:PS4\n"); r == nil || r.awake {
		t.Fatalf("%+v", r)
	}
	for _, junk := range []string{"", "SRCH * HTTP/1.1\n", "\x00\xff", "HTTP/1.1"} {
		if parse(junk) != nil {
			t.Errorf("accepted %q", junk)
		}
	}
}

func rig(t *testing.T) (*Client, *Fake, context.Context) {
	f, err := NewFake("127.0.0.1", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	c := NewClient()
	c.ddpPort, c.rpPort = f.DDPPort(), f.RPPort()
	c.ProbeTimeout = 400 * time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	t.Cleanup(cancel)
	return c, f, ctx
}

func TestPairRestAndWake(t *testing.T) {
	for _, system := range []string{"12020001", "07510001", "06720001"} {
		c, f, ctx := rig(t)
		f.Set(func(s *FakeState) { s.System, s.PIN, s.TitleID, s.TitleName = system, "01234567", "CUSA1", "FC" })
		creds, err := c.Register(ctx, f.IP(), "AAECAwQFBgc=", "0123 4567")
		if err != nil {
			t.Fatalf("%s register: %v", system, err)
		}
		if creds.HostID != f.State().HostID || creds.RPKey == "" {
			t.Fatalf("creds %+v", creds)
		}
		if o, err := c.Probe(ctx, f.IP()); err != nil || !o.Awake || o.TitleName != "FC" {
			t.Fatalf("probe %+v %v", o, err)
		}
		if err := c.Rest(ctx, f.IP(), *creds); err != nil {
			t.Fatalf("%s rest: %v", system, err)
		}
		if f.State().Awake {
			t.Fatal("still awake")
		}
		if err := c.Rest(ctx, f.IP(), *creds); err != nil {
			t.Fatalf("resting twice should be fine: %v", err)
		}
		if err := c.Wake(ctx, f.IP(), *creds); err != nil {
			t.Fatalf("wake: %v", err)
		}
		if !f.State().Awake {
			t.Fatal("still resting")
		}
	}
}

func TestWrongPinIsExplained(t *testing.T) {
	c, f, ctx := rig(t)
	f.Set(func(s *FakeState) { s.PIN = "11112222" })
	if _, err := c.Register(ctx, f.IP(), "AAECAwQFBgc=", "33334444"); err != ErrBadPin {
		t.Fatalf("got %v", err)
	}
	if _, err := c.Register(ctx, f.IP(), "AAECAwQFBgc=", "123"); err != ErrBadPin {
		t.Fatalf("short pin: %v", err)
	}
}

func TestSomeoneElsesKeyIsRefused(t *testing.T) {
	c, f, ctx := rig(t)
	err := c.Rest(ctx, f.IP(), Credentials{RegistKey: "3131323233333434", RPKey: "00112233445566778899aabbccddeeff"})
	if err != ErrNotPaired {
		t.Fatalf("got %v", err)
	}
	if !f.State().Awake {
		t.Fatal("console obeyed a stranger")
	}
}

func TestSilentConsole(t *testing.T) {
	c, f, ctx := rig(t)
	f.Set(func(s *FakeState) { s.Silent = true })
	if o, err := c.Probe(ctx, f.IP()); err == nil {
		t.Fatalf("got %+v", o)
	}
	if err := c.Rest(ctx, f.IP(), Credentials{}); err != ErrNoReply {
		t.Fatalf("got %v", err)
	}
}
