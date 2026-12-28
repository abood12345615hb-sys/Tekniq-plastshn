package ps4

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"psshop/internal/lan"
)

const ddpVersion = "00020020"

var (
	ErrNoReply   = errors.New("الجهاز لا يرد على الشبكة. تأكد أنه شغال أو في وضع السكون وعلى نفس الشبكة")
	ErrBadPin    = errors.New("رقم الربط غير صحيح أو انتهت مدته. افتح صفحة إضافة جهاز على PS4 واكتب الرقم الجديد")
	ErrNotPaired = errors.New("الجهاز رفض الأمر. أعد ربطه من الإعدادات")
	ErrBusy      = errors.New("الجهاز متصل ببرنامج Remote Play آخر. أغلقه ثم حاول مرة ثانية")
	ErrNoWake    = errors.New("الجهاز لم يستيقظ. تأكد من تفعيل Enable Turning on PS4 from Network")
	ErrNoRest    = errors.New("الجهاز لم يدخل وضع السكون")
	ErrRemoteOff = errors.New("ميزة Remote Play غير مفعلة على الجهاز")
)

// Status is one reply to a status request.
type Status struct {
	IP        string
	Awake     bool
	HostID    string
	Name      string
	System    string
	TitleID   string
	TitleName string
}

// Credentials are created by pairing and let this program wake and rest one console.
type Credentials struct {
	HostID    string `json:"hostId"`
	RegistKey string `json:"registKey"`
	RPKey     string `json:"rpKey"`
}

type Client struct {
	ddpPort, rpPort int
	ProbeTimeout    time.Duration
}

func NewClient() *Client {
	return &Client{ddpPort: 987, rpPort: 9295, ProbeTimeout: 1200 * time.Millisecond}
}

type reply struct {
	awake                                          bool
	hostID, kind, name, system, titleID, titleName string
}

func parseReply(b []byte) *reply {
	lines := strings.Split(string(b), "\n")
	parts := strings.Fields(lines[0])
	if len(parts) < 2 || !strings.HasPrefix(parts[0], "HTTP/") {
		return nil
	}
	r := &reply{awake: parts[1] == "200"}
	for _, line := range lines[1:] {
		k, v, _ := strings.Cut(strings.TrimRight(line, "\r"), ":")
		v = strings.TrimSpace(v)
		switch strings.ToLower(k) {
		case "host-id":
			r.hostID = v
		case "host-type":
			r.kind = v
		case "host-name":
			r.name = v
		case "system-version":
			r.system = v
		case "running-app-name":
			r.titleName = v
		case "running-app-titleid":
			r.titleID = v
		}
	}
	return r
}

func (r *reply) status(ip string) *Status {
	return &Status{IP: ip, Awake: r.awake, HostID: r.hostID, Name: r.name, System: r.system, TitleID: r.titleID, TitleName: r.titleName}
}

func searchMessage() []byte {
	return []byte("SRCH * HTTP/1.1\ndevice-discovery-protocol-version:" + ddpVersion + "\n")
}

func wakeMessage(credential string) []byte {
	return []byte("WAKEUP * HTTP/1.1\napp-type:r\nauth-type:R\nclient-type:vr\nmodel:w\nuser-credential:" + credential +
		"\ndevice-discovery-protocol-version:" + ddpVersion + "\n")
}

// Probe asks one console for its state. It resends once, since UDP may lose a packet.
func (c *Client) Probe(ctx context.Context, ip string) (*Status, error) {
	to := net.ParseIP(ip)
	if to == nil {
		return nil, ErrNoReply
	}
	conn, err := net.ListenUDP("udp4", nil)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	buf := make([]byte, 2048)
	for range 2 {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if _, err := conn.WriteToUDP(searchMessage(), &net.UDPAddr{IP: to, Port: c.ddpPort}); err != nil {
			return nil, ErrNoReply
		}
		conn.SetReadDeadline(time.Now().Add(c.ProbeTimeout / 2))
		for {
			n, from, err := conn.ReadFromUDP(buf)
			if err != nil {
				break
			}
			if r := parseReply(buf[:n]); from.IP.Equal(to) && r != nil && r.kind != "PS5" {
				return r.status(ip), nil
			}
		}
	}
	return nil, ErrNoReply
}

// Discover broadcasts on every network interface and collects the consoles that answer.
func (c *Client) Discover(ctx context.Context, wait time.Duration) ([]Status, error) {
	conn, err := net.ListenUDP("udp4", nil)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	enableBroadcast(conn)
	go func() {
		for range 3 {
			for _, ip := range lan.Broadcasts() {
				conn.WriteToUDP(searchMessage(), &net.UDPAddr{IP: ip, Port: c.ddpPort})
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait / 4):
			}
		}
	}()
	conn.SetReadDeadline(time.Now().Add(wait))
	seen, list, buf := map[string]bool{}, []Status{}, make([]byte, 2048)
	for {
		n, from, err := conn.ReadFromUDP(buf)
		if err != nil {
			return list, nil
		}
		if r := parseReply(buf[:n]); r != nil && r.kind == "PS4" && !seen[r.hostID] {
			seen[r.hostID] = true
			list = append(list, *r.status(from.IP.String()))
		}
	}
}

// waitFor polls until the console reaches the wanted state.
func (c *Client) waitFor(ctx context.Context, ip string, awake bool, limit time.Duration) bool {
	for end := time.Now().Add(limit); time.Now().Before(end) && ctx.Err() == nil; {
		if s, err := c.Probe(ctx, ip); err == nil && s.Awake == awake {
			return true
		}
		select {
		case <-ctx.Done():
		case <-time.After(500 * time.Millisecond):
		}
	}
	return false
}

func (c *Client) Wake(ctx context.Context, ip string, cr Credentials) error {
	s, err := c.Probe(ctx, ip)
	if err != nil {
		return err
	}
	if s.Awake {
		return nil
	}
	credential, err := wakeCredential(cr.RegistKey)
	if err != nil {
		return ErrNotPaired
	}
	conn, err := net.ListenUDP("udp4", nil)
	if err != nil {
		return err
	}
	defer conn.Close()
	for range 5 {
		if _, err := conn.WriteToUDP(wakeMessage(credential), &net.UDPAddr{IP: net.ParseIP(ip), Port: c.ddpPort}); err != nil {
			return ErrNoReply
		}
		if c.waitFor(ctx, ip, true, 5*time.Second) {
			return nil
		}
	}
	return ErrNoWake
}

// call writes one HTTP request by hand, so the header block stays as the console expects.
func (c *Client) call(conn net.Conn, method, path string, headers [][2]string, body []byte) (*http.Response, *bufio.Reader, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s HTTP/1.1\r\nHost: %s\r\nUser-Agent: remoteplay Windows\r\nConnection: keep-alive\r\nContent-Length: %d\r\n",
		method, path, conn.RemoteAddr(), len(body))
	for _, h := range headers {
		fmt.Fprintf(&b, "%s: %s\r\n", h[0], h[1])
	}
	b.WriteString("\r\n")
	if _, err := conn.Write(append([]byte(b.String()), body...)); err != nil {
		return nil, nil, err
	}
	r := bufio.NewReader(conn)
	resp, err := http.ReadResponse(r, &http.Request{Method: method})
	if err != nil {
		return nil, nil, err
	}
	if resp.StatusCode != http.StatusOK {
		switch strings.ToLower(resp.Header.Get("RP-Application-Reason")) {
		case "80108b09":
			return nil, nil, ErrBadPin
		case "80108b02":
			return nil, nil, errors.New("حساب PSN المختار ليس هو المستخدم على هذا الجهاز")
		case "80108b10":
			return nil, nil, ErrBusy
		case "80108b11":
			return nil, nil, fmt.Errorf("إصدار نظام الجهاز غير مدعوم (%s)", resp.Header.Get("RP-Version"))
		}
		if resp.StatusCode == http.StatusForbidden {
			return nil, nil, ErrNotPaired
		}
		return nil, nil, fmt.Errorf("الجهاز رد برمز %d", resp.StatusCode)
	}
	return resp, r, nil
}

func (c *Client) dial(ctx context.Context, ip string) (net.Conn, error) {
	d := net.Dialer{Timeout: 5 * time.Second}
	conn, err := d.DialContext(ctx, "tcp4", net.JoinHostPort(ip, strconv.Itoa(c.rpPort)))
	if err != nil {
		return nil, ErrRemoteOff
	}
	conn.SetDeadline(time.Now().Add(20 * time.Second))
	return conn, nil
}

// Rest puts the console into rest mode through a short Remote Play session.
func (c *Client) Rest(ctx context.Context, ip string, cr Credentials) error {
	s, err := c.Probe(ctx, ip)
	if err != nil {
		return ErrNoReply
	}
	if !s.Awake {
		return nil
	}
	key, err1 := hex.DecodeString(cr.RPKey)
	regist, err2 := hex.DecodeString(cr.RegistKey)
	if err1 != nil || err2 != nil || len(key) != 16 || len(regist) == 0 || len(regist) > 16 {
		return ErrNotPaired
	}
	p := protocolFor(s.System)

	conn, err := c.dial(ctx, ip)
	if err != nil {
		return err
	}
	resp, _, err := c.call(conn, "GET", p.path("/sce/rp/session", "/sie/ps4/rp/sess/init"),
		[][2]string{{"RP-Registkey", cr.RegistKey}, {"RP-Version", p.version}}, nil)
	conn.Close()
	if err != nil {
		return err
	}
	nonce, err := base64.StdEncoding.DecodeString(resp.Header.Get("RP-Nonce"))
	if err != nil || len(nonce) != 16 {
		return errors.New("رد غير متوقع من الجهاز")
	}

	sc := newSessionCipher(p, key, nonce)
	did := append([]byte{0, 0x18, 0, 0, 0, 7, 0, 0x40, 0, 0x80}, make([]byte, 22)...)
	auth := make([]byte, 16)
	copy(auth, regist)
	// Order matters: every encrypted header advances the message counter.
	headers := [][2]string{
		{"RP-Auth", sc.header(auth)},
		{"RP-Version", p.version},
		{"RP-Did", sc.header(did)},
		{"RP-ControllerType", "3"},
		{"RP-ClientType", "11"},
		{"RP-OSType", sc.header([]byte("Win10.0.0"))},
		{"RP-ConPath", "1"},
	}
	if p.modern {
		headers = append(headers,
			[2]string{"RP-StartBitrate", sc.header(make([]byte, 4))},
			[2]string{"RP-StreamingType", sc.header([]byte{1, 0, 0, 0})})
	}
	if conn, err = c.dial(ctx, ip); err != nil {
		return err
	}
	defer conn.Close()
	_, r, err := c.call(conn, "GET", p.path("/sce/rp/session/ctrl", "/sie/ps4/rp/sess/ctrl"), headers, nil)
	if err != nil {
		return err
	}
	if _, err := conn.Write(packet(cmdRest)); err != nil {
		return err
	}
	// The console hangs up once it goes to sleep. Until then it may ask if we are alive.
	conn.SetDeadline(time.Now().Add(10 * time.Second))
	for head := make([]byte, 8); ; {
		if _, err := io.ReadFull(r, head); err != nil {
			break
		}
		if _, err := io.CopyN(io.Discard, r, int64(binary.BigEndian.Uint32(head))); err != nil {
			break
		}
		if binary.BigEndian.Uint16(head[4:]) == msgHeartbeat {
			conn.Write(packet(cmdHeartbeat))
		}
	}
	if !c.waitFor(ctx, ip, false, 30*time.Second) {
		return ErrNoRest
	}
	return nil
}

const (
	cmdRest      = 0x50
	cmdHeartbeat = 0x1fe
	msgHeartbeat = 0xfe
)

func packet(kind uint16) []byte {
	b := make([]byte, 8)
	binary.BigEndian.PutUint16(b[4:], kind)
	return b
}

const clientType = "dabfa2ec873de5839bee8d3f4c0239c4282c07c25c6077a2931afcf0adc0d34f"

// Register pairs with a console that is showing its "Add Device" number.
func (c *Client) Register(ctx context.Context, ip, account, pin string) (*Credentials, error) {
	pin = strings.NewReplacer(" ", "", "-", "").Replace(pin)
	n, err := strconv.ParseUint(pin, 10, 32)
	if err != nil || len(pin) != 8 {
		return nil, ErrBadPin
	}
	s, err := c.Probe(ctx, ip)
	if err != nil {
		return nil, ErrNoReply
	}
	if !s.Awake {
		return nil, errors.New("شغّل الجهاز أولاً ثم افتح صفحة إضافة جهاز")
	}
	if err := c.knock(ctx, ip); err != nil {
		return nil, err
	}
	p := protocolFor(s.System)
	kind := "Windows"
	if p.modern {
		kind = clientType
	}
	nonce := make([]byte, 16)
	rand.Read(nonce)
	body, decode := p.registerBody(uint32(n), nonce, "Client-Type: "+kind+"\r\nNp-AccountId: "+account+"\r\n")
	conn, err := c.dial(ctx, ip)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	resp, _, err := c.call(conn, "POST", p.path("/sce/rp/regist", "/sie/ps4/rp/sess/rgst"), [][2]string{{"RP-Version", p.version}}, body)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return nil, err
	}
	cr := &Credentials{HostID: s.HostID}
	for _, line := range strings.Split(string(decode(raw)), "\r\n") {
		k, v, _ := strings.Cut(line, ":")
		switch k {
		case "PS4-RegistKey":
			cr.RegistKey = strings.TrimSpace(v)
		case "RP-Key":
			cr.RPKey = strings.TrimSpace(v)
		}
	}
	if _, err := wakeCredential(cr.RegistKey); err != nil || len(cr.RPKey) != 32 {
		return nil, errors.New("رد الجهاز على الربط غير مفهوم. حاول مرة ثانية")
	}
	return cr, nil
}

// knock tells the console that a registration is about to follow; without it the request is refused.
func (c *Client) knock(ctx context.Context, ip string) error {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{Port: c.rpPort})
	if err != nil {
		if conn, err = net.ListenUDP("udp4", nil); err != nil {
			return err
		}
	}
	defer conn.Close()
	buf := make([]byte, 256)
	for range 5 {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		conn.WriteToUDP([]byte("SRC2"), &net.UDPAddr{IP: net.ParseIP(ip), Port: c.rpPort})
		conn.SetReadDeadline(time.Now().Add(time.Second))
		if n, _, err := conn.ReadFromUDP(buf); err == nil && strings.HasPrefix(string(buf[:n]), "RES2") {
			time.Sleep(100 * time.Millisecond)
			return nil
		}
	}
	return errors.New("الجهاز ليس في صفحة إضافة جهاز. افتح Remote Play Connection Settings ثم Add Device")
}
