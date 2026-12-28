package ps4

import (
	"bufio"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Fake is a stand-in console on a real socket, for tests. It verifies what it receives.
type Fake struct {
	mu            sync.Mutex
	st            FakeState
	udp           *net.UDPConn
	reg           *net.UDPConn
	tcp           net.Listener
	regist, rpKey string
}

type FakeState struct {
	Awake, Silent                           bool
	HostID, System, PIN, TitleID, TitleName string
	Log                                     []string
}

func NewFake(ip string, ddp, rp int) (*Fake, error) {
	f := &Fake{st: FakeState{Awake: true, HostID: "F8461C714A3C", System: "12020001", PIN: "12345678"},
		regist: "3131323233333434", rpKey: "0f1e2d3c4b5a69788796a5b4c3d2e1f0"}
	addr := net.ParseIP(ip)
	var err error
	if f.udp, err = net.ListenUDP("udp4", &net.UDPAddr{IP: addr, Port: ddp}); err != nil {
		return nil, err
	}
	if f.tcp, err = net.Listen("tcp4", fmt.Sprintf("%s:%d", ip, rp)); err != nil {
		return nil, err
	}
	if f.reg, err = net.ListenUDP("udp4", &net.UDPAddr{IP: addr, Port: f.RPPort()}); err != nil {
		return nil, err
	}
	go f.serveUDP()
	go f.serveKnock()
	go func() {
		for {
			c, err := f.tcp.Accept()
			if err != nil {
				return
			}
			go f.serveTCP(c)
		}
	}()
	return f, nil
}

func (f *Fake) IP() string   { return f.udp.LocalAddr().(*net.UDPAddr).IP.String() }
func (f *Fake) DDPPort() int { return f.udp.LocalAddr().(*net.UDPAddr).Port }
func (f *Fake) RPPort() int  { return f.tcp.Addr().(*net.TCPAddr).Port }
func (f *Fake) Close()       { f.udp.Close(); f.reg.Close(); f.tcp.Close() }
func (f *Fake) State() FakeState {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.st
}
func (f *Fake) Set(g func(*FakeState)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	g(&f.st)
}

func (f *Fake) serveUDP() {
	buf := make([]byte, 2048)
	for {
		n, from, err := f.udp.ReadFromUDP(buf)
		if err != nil {
			return
		}
		msg, st := string(buf[:n]), f.State()
		switch {
		case st.Silent:
		case strings.HasPrefix(msg, "SRCH"):
			line, app := "620 Server Standby", ""
			if st.Awake {
				line = "200 Ok"
				if st.TitleID != "" {
					app = "running-app-name:" + st.TitleName + "\nrunning-app-titleid:" + st.TitleID + "\n"
				}
			}
			f.udp.WriteToUDP([]byte("HTTP/1.1 "+line+"\nhost-id:"+st.HostID+"\nhost-type:PS4\nhost-name:PS4-654\nhost-request-port:997\ndevice-discovery-protocol-version:"+ddpVersion+"\nsystem-version:"+st.System+"\n"+app), from)
		case strings.HasPrefix(msg, "WAKEUP"):
			want, _ := wakeCredential(f.regist)
			if strings.Contains(msg, "user-credential:"+want+"\n") {
				f.Set(func(s *FakeState) { s.Awake = true })
			}
		}
	}
}

func (f *Fake) serveKnock() {
	buf := make([]byte, 64)
	for {
		n, from, err := f.reg.ReadFromUDP(buf)
		if err != nil {
			return
		}
		if string(buf[:n]) == "SRC2" {
			f.reg.WriteToUDP([]byte("RES2"), from)
		}
	}
}

func (f *Fake) serveTCP(c net.Conn) {
	defer c.Close()
	r := bufio.NewReader(c)
	req, err := http.ReadRequest(r)
	if err != nil {
		return
	}
	refuse := func(reason string) {
		f.Set(func(s *FakeState) { s.Log = append(s.Log, "refused "+req.URL.Path+" "+reason) })
		fmt.Fprintf(c, "HTTP/1.1 403 Forbidden\r\nRP-Application-Reason: %s\r\nContent-Length: 0\r\n\r\n", reason)
	}
	st := f.State()
	p := protocolFor(st.System)
	if req.Header.Get("RP-Version") != p.version {
		refuse("80108b11")
		return
	}
	switch req.URL.Path {
	case p.path("/sce/rp/regist", "/sie/ps4/rp/sess/rgst"):
		body, _ := io.ReadAll(req.Body)
		var pin uint32
		fmt.Sscanf(st.PIN, "%d", &pin)
		if len(body) < 480 {
			refuse("80108bff")
			return
		}
		// Recover the nonce from the preface, as the console does.
		nonce := make([]byte, 16)
		if p.modern {
			aero := append(append([]byte{}, body[0x191:0x199]...), body[0xc7:0xcf]...)
			for i := range nonce {
				nonce[i] = (aero[i] - 0x29 - byte(i)) ^ aeroKeys[i*0x20+8]
			}
		} else {
			for i := range nonce {
				nonce[i] = (body[0x11c+i] ^ echoB[i]) + 0x29 + byte(i)
			}
		}
		key, _ := p.pinCipher(pin, nonce)
		iv := p.iv(nonce, 0)
		if fields := string(cfb(key, iv, body[480:], true)); !strings.Contains(fields, "Np-AccountId: AAECAwQFBgc=\r\n") {
			refuse("80108b09")
			return
		}
		out := cfb(key, iv, []byte("AP-Ssid: x\r\nPS4-Mac: 0\r\nPS4-RegistKey: "+f.regist+"\r\nPS4-Nickname: PS4\r\nRP-KeyType: 2\r\nRP-Key: "+f.rpKey+"\r\n"), false)
		fmt.Fprintf(c, "HTTP/1.1 200 OK\r\nContent-Length: %d\r\n\r\n%s", len(out), out)
	case p.path("/sce/rp/session", "/sie/ps4/rp/sess/init"):
		if req.Header.Get("RP-Registkey") != f.regist {
			refuse("80108bff")
			return
		}
		fmt.Fprintf(c, "HTTP/1.1 200 OK\r\nRP-Nonce: %s\r\nContent-Length: 0\r\n\r\n", base64.StdEncoding.EncodeToString(fakeNonce))
	case p.path("/sce/rp/session/ctrl", "/sie/ps4/rp/sess/ctrl"):
		key, _ := hex.DecodeString(f.rpKey)
		sc := newSessionCipher(p, key, fakeNonce)
		open := func(h string) string {
			b, _ := base64.StdEncoding.DecodeString(req.Header.Get(h))
			return string(sc.decrypt(b))
		}
		regist, _ := hex.DecodeString(f.regist)
		auth, _, osType := open("RP-Auth"), open("RP-Did"), open("RP-OSType")
		if strings.TrimRight(auth, "\x00") != string(regist) || osType != "Win10.0.0" {
			refuse("80108bff")
			return
		}
		fmt.Fprintf(c, "HTTP/1.1 200 OK\r\nRP-Server-Type: %s\r\nContent-Length: 0\r\n\r\n", sc.header(make([]byte, 16)))
		time.Sleep(150 * time.Millisecond)
		c.Write(packet(msgHeartbeat))
		for head := make([]byte, 8); ; {
			c.SetReadDeadline(time.Now().Add(5 * time.Second))
			if _, err := io.ReadFull(r, head); err != nil {
				return
			}
			if binary.BigEndian.Uint16(head[4:]) == cmdRest {
				f.Set(func(s *FakeState) { s.Awake = false })
				return
			}
		}
	default:
		refuse("80108bff")
	}
}

var fakeNonce = []byte{9, 200, 31, 4, 77, 6, 7, 250, 1, 2, 3, 4, 5, 6, 7, 8}
