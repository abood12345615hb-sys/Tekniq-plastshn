// Package web serves the panel and its API to browsers on the local network.
package web

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"psshop/internal/shop"
	"psshop/internal/sim"
	"psshop/internal/store"
)

type Options struct {
	Shop     *shop.Shop
	Runner   *shop.Runner
	Box      shop.Sealer
	DataDir  string
	Now      func() int64
	Port     int
	UI       fs.FS
	Version  string
	Platform string // windows | android | linux
	Demo     *sim.Driver
	Quit     func()
	// AutostartGet and AutostartSet are nil where the platform has no such thing.
	AutostartGet func() bool
	AutostartSet func(bool) error
}

type App struct {
	o     Options
	guard throttle
	hub   hub
	host  string
}

func New(o Options) *App {
	a := &App{o: o, guard: throttle{m: map[int64]*attempt{}}, hub: hub{subs: map[chan struct{}]bool{}}}
	a.host, _ = os.Hostname()
	o.Shop.OnChange = a.hub.notify
	return a
}

type user struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
}

func (u *user) manager() bool { return u.Role == "manager" }

type request struct {
	*http.Request
	user *user
}

func (r *request) id() int64 { n, _ := strconv.ParseInt(r.PathValue("id"), 10, 64); return n }

func (r *request) body(v any) error {
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(v); err != nil && !errors.Is(err, io.EOF) {
		return shop.UserError("بيانات غير مفهومة")
	}
	return nil
}

type httpError struct {
	code int
	msg  string
}

func (e httpError) Error() string { return e.msg }

var (
	errLogin   = httpError{401, "سجّل الدخول أولاً"}
	errManager = httpError{403, "هذه العملية للمدير فقط"}
)

type handler func(r *request) (any, error)

const (
	anyone = iota
	signedIn
	managers
)

func (a *App) Handler() http.Handler {
	mux := http.NewServeMux()
	on := func(level int, pattern string, h handler) { mux.HandleFunc(pattern, a.wrap(level, h)) }

	on(anyone, "GET /api/boot", a.boot)
	mux.HandleFunc("POST /api/setup", a.setup)
	mux.HandleFunc("POST /api/login", a.login)
	mux.HandleFunc("POST /api/logout", a.logout)

	on(signedIn, "GET /api/state", func(r *request) (any, error) { return a.snapshot(r.user), nil })
	mux.HandleFunc("GET /api/stream", a.stream)
	on(signedIn, "POST /api/consoles/{id}/command", a.command)
	on(signedIn, "POST /api/consoles/{id}/dismiss", func(r *request) (any, error) { a.o.Runner.Dismiss(r.id()); return nil, nil })
	on(signedIn, "GET /api/sessions", a.listSessions)
	on(signedIn, "POST /api/sessions", a.openSession)
	on(signedIn, "POST /api/sessions/{id}/{action}", a.sessionAction)

	on(managers, "POST /api/manage/discover", a.discover)
	on(managers, "POST /api/manage/consoles", a.saveConsole)
	on(managers, "PUT /api/manage/consoles/{id}", a.saveConsole)
	on(managers, "DELETE /api/manage/consoles/{id}", a.deleteConsole)
	on(managers, "POST /api/manage/consoles/{id}/pair", a.pair)
	on(managers, "GET /api/manage/psn", a.psnList)
	on(managers, "POST /api/manage/psn", a.psnAdd)
	on(managers, "DELETE /api/manage/psn/{id}", a.psnDelete)
	on(managers, "GET /api/manage/rates", a.rates)
	on(managers, "POST /api/manage/rates", a.saveRate)
	on(managers, "PUT /api/manage/rates/{id}", a.saveRate)
	on(managers, "DELETE /api/manage/rates/{id}", a.deleteRate)
	on(managers, "GET /api/manage/users", a.users)
	on(managers, "POST /api/manage/users", a.addUser)
	on(managers, "PUT /api/manage/users/{id}", a.saveUser)
	on(managers, "GET /api/manage/titles", a.titles)
	on(managers, "PUT /api/manage/titles/{id}", a.saveTitle)
	on(managers, "GET /api/manage/settings", a.settings)
	on(managers, "PUT /api/manage/settings", a.saveSettings)
	on(managers, "GET /api/manage/report", a.report)
	on(managers, "GET /api/manage/events", a.events)
	on(managers, "GET /api/manage/backup", a.backupInfo)
	on(managers, "POST /api/manage/backup", a.backupNow)
	mux.HandleFunc("GET /api/manage/backup/download", a.backupDownload)
	mux.HandleFunc("POST /api/manage/backup/restore", a.backupRestore)
	on(managers, "POST /api/manage/quit", a.quit)
	on(signedIn, "POST /api/demo/{id}", a.demo)

	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { fail(w, httpError{404, "غير موجود"}) })
	mux.HandleFunc("/", a.static)
	return a.protect(mux)
}

// protect refuses requests that other web pages could trigger in a visitor's browser.
func (a *App) protect(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if e := recover(); e != nil {
				if e == http.ErrAbortHandler {
					panic(e)
				}
				log.Printf("%s %s: %v", r.Method, r.URL.Path, e)
				fail(w, httpError{500, "حدث خطأ داخلي. حاول مرة ثانية"})
			}
		}()
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'")
		if !a.knownHost(r.Host) {
			fail(w, httpError{403, "افتح النظام من عنوانه على الشبكة المحلية"})
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if o := r.Header.Get("Origin"); o != "" && o != "http://"+r.Host {
				fail(w, httpError{403, "طلب من صفحة أخرى"})
				return
			}
			ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if ct != "application/json" && ct != "application/octet-stream" {
				fail(w, httpError{415, "نوع بيانات غير مدعوم"})
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// knownHost accepts addresses and this machine's own name, so a hostile domain pointed at
// a local address (DNS rebinding) is refused.
func (a *App) knownHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	return net.ParseIP(host) != nil || strings.EqualFold(host, "localhost") || (a.host != "" && strings.EqualFold(strings.TrimSuffix(host, ".local"), a.host))
}

func (a *App) allow(r *http.Request, level int) (*user, error) {
	u := a.whoami(r)
	if level >= signedIn && u == nil {
		return nil, errLogin
	}
	if level >= managers && !u.manager() {
		return nil, errManager
	}
	return u, nil
}

func (a *App) wrap(level int, h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, err := a.allow(r, level)
		var out any
		if err == nil {
			out, err = h(&request{r, u})
		}
		if err != nil {
			fail(w, err)
			return
		}
		reply(w, 200, out)
	}
}

func reply(w http.ResponseWriter, code int, v any) {
	if v == nil {
		v = struct{}{}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, err error) {
	code := 400
	var he httpError
	if errors.As(err, &he) {
		code = he.code
	}
	reply(w, code, map[string]string{"error": err.Error()})
}

func (a *App) static(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if f, err := a.o.UI.Open(name); name != "" && err == nil {
		st, _ := f.Stat()
		f.Close()
		if !st.IsDir() {
			if strings.HasPrefix(name, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			if strings.HasSuffix(name, ".webmanifest") {
				w.Header().Set("Content-Type", "application/manifest+json")
			}
			http.ServeFileFS(w, r, a.o.UI, name)
			return
		}
	}
	page, err := fs.ReadFile(a.o.UI, "index.html")
	if err != nil {
		http.Error(w, "UI missing", 500)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(page)
}

// ---- live updates

type hub struct {
	mu   sync.Mutex
	subs map[chan struct{}]bool
}

func (h *hub) notify() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.subs {
		select {
		case c <- struct{}{}:
		default:
		}
	}
}

func (h *hub) join() (chan struct{}, func()) {
	c := make(chan struct{}, 1)
	h.mu.Lock()
	h.subs[c] = true
	h.mu.Unlock()
	return c, func() { h.mu.Lock(); delete(h.subs, c); h.mu.Unlock() }
}

func (a *App) stream(w http.ResponseWriter, r *http.Request) {
	u, err := a.allow(r, signedIn)
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	rc := http.NewResponseController(w)
	changed, leave := a.hub.join()
	defer leave()
	beat := time.NewTicker(10 * time.Second)
	defer beat.Stop()
	for {
		b, _ := json.Marshal(a.snapshot(u))
		if _, err := w.Write([]byte("data: " + string(b) + "\n\n")); err != nil {
			return
		}
		if rc.Flush() != nil {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-beat.C:
		case <-changed:
			// Several changes often land together; send them as one.
			select {
			case <-r.Context().Done():
				return
			case <-time.After(120 * time.Millisecond):
			}
		}
		if u = a.whoami(r); u == nil {
			return
		}
	}
}

type snapshot struct {
	Now      int64             `json:"now"`
	Consoles []shop.Console    `json:"consoles"`
	Unpaid   []shop.Session    `json:"unpaid"`
	Today    *today            `json:"today,omitempty"`
	Settings map[string]string `json:"settings"`
	User     *user             `json:"user"`
}

type today struct {
	Income   int64 `json:"income"`
	Sessions int64 `json:"sessions"`
}

func (a *App) snapshot(u *user) snapshot {
	s := snapshot{Consoles: a.o.Shop.Consoles(), Unpaid: a.o.Shop.Unpaid(), Now: a.o.Now(), User: u, Settings: map[string]string{}}
	a.o.Shop.Read(func(db *store.Store) {
		for _, k := range []string{"shop_name", "currency", "grace_minutes", "limit_action"} {
			s.Settings[k] = db.Setting(k)
		}
		if u.manager() {
			from := dayStart(time.UnixMilli(s.Now), int(db.SettingInt("day_start_hour"))).UnixMilli()
			s.Today = &today{
				Income:   db.Int(`SELECT coalesce(sum(amount),0) FROM payments WHERE paid_at>=?`, from),
				Sessions: db.Int(`SELECT count(*) FROM sessions WHERE opened_at>=? AND status IN ('open','ended','paid')`, from),
			}
		}
	})
	return s
}

// ---- counter work

func (a *App) command(r *request) (any, error) {
	var b struct{ Kind string }
	if err := r.body(&b); err != nil {
		return nil, err
	}
	if b.Kind != "wake" && b.Kind != "rest" {
		return nil, shop.UserError("أمر غير معروف")
	}
	return nil, a.o.Runner.Command(r.id(), b.Kind, r.user.ID)
}

func (a *App) openSession(r *request) (any, error) {
	var b struct {
		shop.OpenOpts
		Wake bool `json:"wake"`
	}
	if err := r.body(&b); err != nil {
		return nil, err
	}
	b.UserID = r.user.ID
	s, err := a.o.Shop.Open(b.OpenOpts)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"session": s}
	if b.Wake {
		if err := a.o.Runner.Command(b.ConsoleID, "wake", r.user.ID); err != nil {
			out["warning"] = err.Error()
		}
	}
	return out, nil
}

func (a *App) sessionAction(r *request) (any, error) {
	var b struct {
		Rest     bool  `json:"rest"`
		Discount int64 `json:"discount"`
		Value    int64 `json:"value"`
	}
	if err := r.body(&b); err != nil {
		return nil, err
	}
	id, me, s := r.id(), r.user.ID, a.o.Shop
	switch r.PathValue("action") {
	case "end":
		consoleID := int64(0)
		s.Read(func(db *store.Store) { consoleID = db.Int(`SELECT console_id FROM sessions WHERE id=?`, id) })
		x, err := s.End(id, me)
		if err != nil {
			return nil, err
		}
		out := map[string]any{"session": x}
		if c := s.Console(consoleID); b.Rest && c != nil && c.Power == "awake" {
			if err := a.o.Runner.Command(consoleID, "rest", me); err != nil {
				out["warning"] = err.Error()
			}
		}
		return out, nil
	case "pause":
		return nil, s.Pause(id, me)
	case "resume":
		return nil, s.Resume(id, me)
	case "controllers":
		return nil, s.SetControllers(id, b.Value, me)
	case "limit":
		return nil, s.SetLimit(id, b.Value, me)
	case "pay":
		if b.Discount != 0 && !r.user.manager() {
			return nil, httpError{403, "الخصم للمدير فقط"}
		}
		return nil, s.Pay(id, b.Discount, me)
	case "cancel", "refund":
		if !r.user.manager() {
			return nil, errManager
		}
		if r.PathValue("action") == "refund" {
			return nil, s.Refund(id, me)
		}
		return nil, s.Cancel(id, me)
	}
	return nil, httpError{404, "غير موجود"}
}

func (a *App) listSessions(r *request) (any, error) {
	q := r.URL.Query()
	num := func(k string) int64 { n, _ := strconv.ParseInt(q.Get(k), 10, 64); return n }
	list, more := a.o.Shop.List(shop.Filter{From: num("from"), To: num("to"), ConsoleID: num("consoleId"), Status: q.Get("status"), Limit: 50, Offset: int(max(0, num("offset")))})
	return map[string]any{"sessions": list, "more": more}, nil
}

func (a *App) demo(r *request) (any, error) {
	if a.o.Demo == nil {
		return nil, httpError{404, "غير موجود"}
	}
	var b sim.Control
	if err := r.body(&b); err != nil {
		return nil, err
	}
	if c := a.o.Shop.Console(r.id()); c != nil {
		a.o.Demo.Control(c.IP, b)
		a.o.Runner.Poll(context.Background())
	}
	return nil, nil
}
