package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"psshop/internal/secret"
	"psshop/internal/shop"
	"psshop/internal/sim"
	"psshop/internal/store"
)

type rig struct {
	t   *testing.T
	srv *httptest.Server
	app *App
	now int64
	sim *sim.Driver
	run *shop.Runner
}

func newRig(t *testing.T) *rig {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "shop.db"))
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{t: t, now: time.Date(2026, 12, 29, 20, 0, 0, 0, time.Local).UnixMilli(), sim: sim.New()}
	r.sim.Delay = 0
	r.sim.Add("10.0.0.1", "HOST0001", true, "", "")
	box, _ := secret.Load(filepath.Join(dir, "secret.key"))
	s := shop.New(db, func() int64 { return r.now })
	r.run = shop.NewRunner(s, map[string]shop.Driver{"PS4": r.sim}, box)
	r.app = New(Options{Shop: s, Runner: r.run, Box: box, DataDir: dir, Now: func() int64 { return r.now }, Port: 8787,
		UI: fstest.MapFS{"index.html": {Data: []byte("<html>")}}})
	r.srv = httptest.NewServer(r.app.Handler())
	t.Cleanup(func() {
		r.srv.Close()
		r.run.Wait()
		s.Swap(func(old *store.Store) (*store.Store, error) { return nil, old.Close() })
	})
	return r
}

type client struct {
	r *rig
	c *http.Client
}

func (r *rig) client() *client {
	jar, _ := cookiejar.New(nil)
	return &client{r, &http.Client{Jar: jar}}
}

// do sends JSON and decodes the reply into a map; the status must match.
func (c *client) do(want int, method, path string, body any) map[string]any {
	c.r.t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(method, c.r.srv.URL+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.c.Do(req)
	if err != nil {
		c.r.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want {
		c.r.t.Fatalf("%s %s: %d want %d: %s", method, path, resp.StatusCode, want, raw)
	}
	out := map[string]any{}
	json.Unmarshal(raw, &out)
	return out
}

func (r *rig) manager() *client {
	c := r.client()
	c.do(200, "POST", "/api/setup", map[string]any{"shopName": "محل", "currency": "ريال", "pricePerHour": 600, "name": "المدير", "pin": "4321"})
	return c
}

func (r *rig) staff(m *client) *client {
	id := m.do(200, "POST", "/api/manage/users", map[string]any{"name": "علي", "role": "staff", "pin": "1111"})["id"]
	c := r.client()
	c.do(200, "POST", "/api/login", map[string]any{"userId": id, "pin": "1111"})
	return c
}

func (r *rig) console(m *client) string {
	id := m.do(200, "POST", "/api/manage/consoles", map[string]any{"name": "طاولة 1", "ip": "10.0.0.1", "hostId": "HOST0001", "rateId": 1})["id"]
	return fmt.Sprint(id)
}

func TestSetupHappensOnceAndOnlyLocally(t *testing.T) {
	r := newRig(t)
	if !r.client().do(200, "GET", "/api/boot", nil)["setup"].(bool) {
		t.Fatal("setup expected")
	}
	req := httptest.NewRequest("POST", "http://192.168.1.5:8787/api/setup", strings.NewReader(`{"name":"x","pin":"1234"}`))
	req.RemoteAddr = "192.168.1.77:5555"
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.app.Handler().ServeHTTP(w, req)
	if w.Code != 403 {
		t.Fatalf("remote setup: %d", w.Code)
	}
	r.manager()
	r.client().do(409, "POST", "/api/setup", map[string]any{"name": "y", "pin": "9999", "currency": "x", "pricePerHour": 1})
}

func TestStrangersAndStaffAreKeptOut(t *testing.T) {
	r := newRig(t)
	m := r.manager()
	s := r.staff(m)
	r.client().do(401, "GET", "/api/state", nil)
	r.client().do(401, "POST", "/api/sessions", map[string]any{})
	for _, p := range []string{"/api/manage/users", "/api/manage/report", "/api/manage/backup/download", "/api/manage/settings"} {
		s.do(403, "GET", p, nil)
	}
	s.do(200, "GET", "/api/state", nil)
	if _, shown := s.do(200, "GET", "/api/state", nil)["today"]; shown {
		t.Fatal("staff see the income")
	}
}

func TestForeignPagesCannotAct(t *testing.T) {
	r := newRig(t)
	m := r.manager()
	send := func(origin, host, ctype string) int {
		req, _ := http.NewRequest("POST", r.srv.URL+"/api/logout", strings.NewReader("{}"))
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if host != "" {
			req.Host = host
		}
		req.Header.Set("Content-Type", ctype)
		resp, err := m.c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if c := send("http://evil.example", "", "application/json"); c != 403 {
		t.Errorf("foreign origin: %d", c)
	}
	if c := send("", "evil.example", "application/json"); c != 403 {
		t.Errorf("rebound host: %d", c)
	}
	if c := send("", "", "text/plain"); c != 415 {
		t.Errorf("form post: %d", c)
	}
	if c := send(r.srv.URL, "", "application/json"); c != 200 {
		t.Errorf("own page: %d", c)
	}
}

func TestPinGuessingIsSlowed(t *testing.T) {
	r := newRig(t)
	r.manager()
	c := r.client()
	for range 5 {
		c.do(401, "POST", "/api/login", map[string]any{"userId": 1, "pin": "0000"})
	}
	c.do(429, "POST", "/api/login", map[string]any{"userId": 1, "pin": "4321"})
	r.now += 61_000
	c.do(200, "POST", "/api/login", map[string]any{"userId": 1, "pin": "4321"})
}

func TestDisabledUserIsLoggedOut(t *testing.T) {
	r := newRig(t)
	m := r.manager()
	s := r.staff(m)
	m.do(200, "PUT", "/api/manage/users/2", map[string]any{"name": "علي", "role": "staff", "active": false})
	s.do(401, "GET", "/api/state", nil)
	m.do(400, "PUT", "/api/manage/users/1", map[string]any{"name": "المدير", "role": "staff", "active": true})
}

func TestFullShift(t *testing.T) {
	r := newRig(t)
	m := r.manager()
	id := r.console(m)
	s := r.staff(m)
	acc := r.fakeAccount()
	m.do(200, "POST", "/api/manage/consoles/"+id+"/pair", map[string]any{"accountId": acc, "pin": "12345678"})

	r.sim.Control("10.0.0.1", sim.Control{Action: "game", Title: "FC"})
	r.run.Poll(t.Context())
	r.now += 3000
	st := s.do(200, "GET", "/api/state", nil)
	con := st["consoles"].([]any)[0].(map[string]any)
	ses := con["session"].(map[string]any)
	if con["paired"] != true || ses["state"] != "playing" {
		t.Fatalf("%v", con)
	}
	for range 200 {
		r.now += 3000
		r.run.Poll(t.Context())
	}
	sid := fmt.Sprint(ses["id"])
	end := s.do(200, "POST", "/api/sessions/"+sid+"/end", map[string]any{"rest": true})
	r.run.Wait()
	if f, _ := r.sim.Probe(t.Context(), "10.0.0.1"); f.Awake {
		t.Fatal("console still awake")
	}
	if total := end["session"].(map[string]any)["total"].(float64); total != 110 {
		t.Fatalf("total %v", total)
	}
	s.do(403, "POST", "/api/sessions/"+sid+"/pay", map[string]any{"discount": 10})
	s.do(200, "POST", "/api/sessions/"+sid+"/pay", map[string]any{"discount": 0})
	s.do(400, "POST", "/api/sessions/"+sid+"/pay", map[string]any{"discount": 0})
	s.do(403, "POST", "/api/sessions/"+sid+"/refund", nil)
	if inc := m.do(200, "GET", "/api/state", nil)["today"].(map[string]any)["income"].(float64); inc != 110 {
		t.Fatalf("income %v", inc)
	}
	rep := m.do(200, "GET", "/api/manage/report?days=7", nil)
	if rep["income"].(float64) != 110 || len(rep["days"].([]any)) != 7 {
		t.Fatalf("%v", rep)
	}
}

func (r *rig) fakeAccount() (id int64) {
	r.app.o.Shop.Do(func(db *store.Store) error {
		res := db.MustExec(`INSERT INTO psn_accounts(label,secret,created_at) VALUES('x',?,0)`, r.app.o.Box.Seal([]byte("acc")))
		id, _ = res.LastInsertId()
		return nil
	})
	return id
}

func TestBadInputIsRefused(t *testing.T) {
	r := newRig(t)
	m := r.manager()
	id := r.console(m)
	m.do(400, "POST", "/api/manage/consoles", map[string]any{"name": "", "ip": "10.0.0.2", "rateId": 1})
	m.do(400, "POST", "/api/manage/consoles", map[string]any{"name": "x", "ip": "8.8.8.8", "rateId": 1})
	m.do(400, "POST", "/api/manage/consoles", map[string]any{"name": "x", "ip": "nope", "rateId": 1})
	m.do(400, "POST", "/api/manage/rates", map[string]any{"name": "x", "pricePerHour": -1})
	m.do(400, "PUT", "/api/manage/settings", map[string]any{"day_start_hour": "25"})
	m.do(400, "PUT", "/api/manage/settings", map[string]any{"unknown": "1"})
	m.do(400, "POST", "/api/manage/users", map[string]any{"name": "z", "role": "staff", "pin": "12"})
	m.do(400, "POST", "/api/sessions", map[string]any{"consoleId": 99, "mode": "manual", "controllers": 2})
	m.do(200, "POST", "/api/sessions", map[string]any{"consoleId": 1, "mode": "manual", "controllers": 2})
	m.do(400, "DELETE", "/api/manage/consoles/"+id, nil) // it has an open session
}

func TestBackupAndRestore(t *testing.T) {
	r := newRig(t)
	m := r.manager()
	r.console(m)
	resp, err := m.c.Get(r.srv.URL + "/api/manage/backup/download")
	if err != nil {
		t.Fatal(err)
	}
	file, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	m.do(200, "PUT", "/api/manage/consoles/1", map[string]any{"name": "تغير", "ip": "10.0.0.1", "rateId": 1, "position": 1})

	restore := func(data []byte) int {
		req, _ := http.NewRequest("POST", r.srv.URL+"/api/manage/backup/restore", bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/octet-stream")
		resp, err := m.c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if c := restore([]byte("not a database")); c != 400 {
		t.Fatalf("junk accepted: %d", c)
	}
	if n := r.app.o.Shop.Console(1).Name; n != "تغير" {
		t.Fatal("a refused file changed data")
	}
	if c := restore(file); c != 200 {
		t.Fatalf("restore: %d", c)
	}
	if n := r.app.o.Shop.Console(1).Name; n != "طاولة 1" {
		t.Fatalf("name %q", n)
	}
}

func TestStreamSendsAndUpdates(t *testing.T) {
	r := newRig(t)
	m := r.manager()
	resp, err := m.c.Get(r.srv.URL + "/api/stream")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	got := make(chan string, 10)
	go func() {
		buf := make([]byte, 64<<10)
		for {
			n, err := resp.Body.Read(buf)
			if err != nil {
				return
			}
			got <- string(buf[:n])
		}
	}()
	first := <-got
	if !strings.Contains(first, `"consoles":[]`) {
		t.Fatal(first)
	}
	r.console(m)
	for {
		select {
		case s := <-got:
			if strings.Contains(s, "طاولة 1") {
				return
			}
		case <-time.After(3 * time.Second):
			t.Fatal("no update")
		}
	}
}

func TestBusinessDayRunsPastMidnight(t *testing.T) {
	at := time.Date(2026, 12, 30, 2, 0, 0, 0, time.Local)
	if got := dayStart(at, 6); got.Day() != 29 || got.Hour() != 6 {
		t.Fatal(got)
	}
	if got := dayStart(at.Add(5*time.Hour), 6); got.Day() != 30 {
		t.Fatal(got)
	}
}

func TestUIFallsBackToIndex(t *testing.T) {
	r := newRig(t)
	resp, _ := http.Get(r.srv.URL + "/reports")
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || string(b) != "<html>" {
		t.Fatalf("%d %s", resp.StatusCode, b)
	}
	if resp, _ := http.Get(r.srv.URL + "/api/nothing"); resp.StatusCode != 404 {
		t.Fatal(resp.StatusCode)
	}
}
