package web

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"psshop/internal/shop"
	"psshop/internal/store"
)

const (
	cookieName = "psshop"
	loginFor   = 30 * 24 * time.Hour
	pinRounds  = 120_000
)

// HashPin prepares a PIN for storage.
func HashPin(pin string) string {
	salt := make([]byte, 16)
	rand.Read(salt)
	key, _ := pbkdf2.Key(sha256.New, pin, salt, pinRounds, 32)
	return hex.EncodeToString(salt) + ":" + hex.EncodeToString(key)
}

func checkPin(pin, hash string) bool {
	a, b, _ := strings.Cut(hash, ":")
	salt, _ := hex.DecodeString(a)
	want, _ := hex.DecodeString(b)
	key, err := pbkdf2.Key(sha256.New, pin, salt, pinRounds, 32)
	return err == nil && len(want) == 32 && subtle.ConstantTimeCompare(key, want) == 1
}

func validPin(pin string) error {
	if len(pin) < 4 || len(pin) > 8 || strings.Trim(pin, "0123456789") != "" {
		return shop.UserError("الرمز من 4 إلى 8 أرقام")
	}
	return nil
}

func validName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n == 0 || n > 40 {
		return "", shop.UserError("اكتب اسماً لا يزيد عن 40 حرفاً")
	}
	return name, nil
}

type attempt struct {
	fails int
	until int64
}

type throttle struct {
	mu sync.Mutex
	m  map[int64]*attempt
}

func (t *throttle) blocked(id, now int64) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.m[id] != nil && now < t.m[id].until
}

func (t *throttle) result(id, now int64, ok bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if ok {
		delete(t.m, id)
		return
	}
	if t.m[id] == nil {
		t.m[id] = &attempt{}
	}
	if t.m[id].fails++; t.m[id].fails%5 == 0 {
		t.m[id].until = now + 60_000
	}
}

func hashToken(t string) string { h := sha256.Sum256([]byte(t)); return hex.EncodeToString(h[:]) }

func (a *App) whoami(r *http.Request) (u *user) {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return nil
	}
	a.o.Shop.Read(func(db *store.Store) {
		var x user
		if db.Row(`SELECT u.id, u.name, u.role FROM logins l JOIN users u ON u.id=l.user_id WHERE l.token_hash=? AND l.expires_at>? AND u.active=1`,
			[]any{hashToken(c.Value), a.o.Now()}, &x.ID, &x.Name, &x.Role) {
			u = &x
		}
	})
	return u
}

func (a *App) startLogin(w http.ResponseWriter, userID int64) {
	b := make([]byte, 32)
	rand.Read(b)
	token := hex.EncodeToString(b)
	a.o.Shop.Do(func(db *store.Store) error {
		db.MustExec(`DELETE FROM logins WHERE expires_at<=?`, a.o.Now())
		db.MustExec(`INSERT INTO logins(token_hash,user_id,expires_at) VALUES(?,?,?)`, hashToken(token), userID, a.o.Now()+loginFor.Milliseconds())
		return nil
	})
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: int(loginFor.Seconds())})
}

func isLocal(r *http.Request) bool {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (a *App) boot(r *request) (any, error) {
	out := map[string]any{"user": r.user, "demo": a.o.Demo != nil, "version": a.o.Version, "platform": a.o.Platform, "local": isLocal(r.Request)}
	a.o.Shop.Read(func(db *store.Store) {
		out["setup"] = db.Int(`SELECT count(*) FROM users`) == 0
		out["shopName"] = db.Setting("shop_name")
		names := []user{}
		db.Each(`SELECT id, name, role FROM users WHERE active=1 ORDER BY id`, nil, func(scan func(...any)) {
			var u user
			scan(&u.ID, &u.Name, &u.Role)
			names = append(names, u)
		})
		out["users"] = names
	})
	return out, nil
}

func (a *App) setup(w http.ResponseWriter, r *http.Request) {
	if !isLocal(r) {
		fail(w, httpError{403, "أول إعداد يتم من الجهاز الرئيسي نفسه"})
		return
	}
	var b struct {
		ShopName, Currency, Name, Pin string
		PricePerHour                  int64
	}
	json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&b)
	name, err := validName(b.Name)
	if err == nil {
		err = validPin(b.Pin)
	}
	if err == nil && (b.PricePerHour <= 0 || b.PricePerHour > 1e8) {
		err = shop.UserError("اكتب سعر الساعة")
	}
	if err != nil {
		fail(w, err)
		return
	}
	hash := HashPin(b.Pin)
	var id int64
	err = a.o.Shop.Do(func(db *store.Store) error {
		if db.Int(`SELECT count(*) FROM users`) > 0 {
			return httpError{409, "تم الإعداد من قبل"}
		}
		res := db.MustExec(`INSERT INTO users(name,role,pin_hash,created_at) VALUES(?,'manager',?,?)`, name, hash, a.o.Now())
		id, _ = res.LastInsertId()
		db.SetSetting("shop_name", strings.TrimSpace(b.ShopName))
		if c := strings.TrimSpace(b.Currency); c != "" {
			db.SetSetting("currency", c)
		}
		db.MustExec(`UPDATE rates SET price_per_hour=? WHERE id=1`, b.PricePerHour)
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	a.startLogin(w, id)
	reply(w, 200, nil)
}

func (a *App) login(w http.ResponseWriter, r *http.Request) {
	var b struct {
		UserID int64
		Pin    string
	}
	json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&b)
	if a.guard.blocked(b.UserID, a.o.Now()) {
		fail(w, httpError{429, "محاولات كثيرة. انتظر دقيقة ثم حاول"})
		return
	}
	var hash string
	a.o.Shop.Read(func(db *store.Store) {
		db.Row(`SELECT pin_hash FROM users WHERE id=? AND active=1`, []any{b.UserID}, &hash)
	})
	ok := checkPin(b.Pin, hash)
	a.guard.result(b.UserID, a.o.Now(), ok)
	if !ok {
		fail(w, httpError{401, "الرمز غير صحيح"})
		return
	}
	a.startLogin(w, b.UserID)
	reply(w, 200, nil)
}

func (a *App) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(cookieName); err == nil {
		a.o.Shop.Do(func(db *store.Store) error {
			db.MustExec(`DELETE FROM logins WHERE token_hash=?`, hashToken(c.Value))
			return nil
		})
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	reply(w, 200, nil)
}
