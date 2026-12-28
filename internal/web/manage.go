package web

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"psshop/internal/lan"
	"psshop/internal/psn"
	"psshop/internal/shop"
	"psshop/internal/store"
)

func (a *App) discover(r *request) (any, error) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	list, err := a.o.Runner.Driver("PS4").Discover(ctx)
	if err != nil {
		return nil, shop.UserError("تعذر البحث على الشبكة")
	}
	known := map[string]string{}
	for _, c := range a.o.Shop.Consoles() {
		known[c.HostID] = c.Name
	}
	type item struct {
		shop.Found
		KnownAs string `json:"knownAs"`
	}
	out := []item{}
	for _, f := range list {
		out = append(out, item{f, known[f.HostID]})
	}
	return map[string]any{"found": out}, nil
}

func (a *App) saveConsole(r *request) (any, error) {
	var b struct {
		Name, IP, HostID string
		RateID, Position int64
	}
	if err := r.body(&b); err != nil {
		return nil, err
	}
	name, err := validName(b.Name)
	if err != nil {
		return nil, err
	}
	ip := net.ParseIP(strings.TrimSpace(b.IP)).To4()
	if ip == nil || !(ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()) {
		return nil, shop.UserError("عنوان IP غير صحيح. مثال: 192.168.1.20")
	}
	id := r.id()
	if id == 0 && b.HostID == "" {
		// Added by address: learn which console it is, so a later address change is followed.
		if f, err := a.o.Runner.Driver("PS4").Probe(r.Context(), ip.String()); err == nil {
			b.HostID = f.HostID
		}
	}
	err = a.o.Shop.Do(func(db *store.Store) error {
		if db.Int(`SELECT count(*) FROM rates WHERE id=?`, b.RateID) == 0 {
			return shop.UserError("اختر السعر")
		}
		if db.Int(`SELECT count(*) FROM consoles WHERE active=1 AND id<>? AND (name=? OR (?<>'' AND host_id=?))`, id, name, b.HostID, b.HostID) > 0 {
			return shop.UserError("يوجد جهاز مضاف بهذا الاسم أو هو نفس الجهاز")
		}
		if id == 0 {
			res := db.MustExec(`INSERT INTO consoles(name,type,ip,host_id,rate_id,position,created_at)
				VALUES(?,'PS4',?,nullif(?,''),?,(SELECT coalesce(max(position),0)+1 FROM consoles),?)`, name, ip.String(), b.HostID, b.RateID, a.o.Now())
			id, _ = res.LastInsertId()
			a.o.Shop.Event("console-added", id, 0, r.user.ID, name)
			return nil
		}
		db.MustExec(`UPDATE consoles SET name=?, ip=?, rate_id=?, position=? WHERE id=? AND active=1`, name, ip.String(), b.RateID, b.Position, id)
		return nil
	})
	return map[string]any{"id": id}, err
}

func (a *App) deleteConsole(r *request) (any, error) {
	return nil, a.o.Shop.Do(func(db *store.Store) error {
		if db.Int(`SELECT count(*) FROM sessions WHERE console_id=? AND status='open'`, r.id()) > 0 {
			return shop.UserError("أنهِ الجلسة المفتوحة على هذا الجهاز أولاً")
		}
		db.MustExec(`UPDATE consoles SET active=0, credentials=NULL WHERE id=?`, r.id())
		a.o.Shop.Event("console-removed", r.id(), 0, r.user.ID, "")
		return nil
	})
}

func (a *App) pair(r *request) (any, error) {
	var b struct {
		AccountID int64
		Pin       string
	}
	if err := r.body(&b); err != nil {
		return nil, err
	}
	c := a.o.Shop.Console(r.id())
	if c == nil {
		return nil, shop.UserError("هذا الجهاز غير موجود")
	}
	var sealed []byte
	a.o.Shop.Read(func(db *store.Store) {
		db.Row(`SELECT secret FROM psn_accounts WHERE id=?`, []any{b.AccountID}, &sealed)
	})
	account, err := a.o.Box.Open(sealed)
	if err != nil {
		return nil, shop.UserError("اختر حساب PSN أو أضفه من جديد")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	secret, hostID, err := a.o.Runner.Driver(c.Type).Register(ctx, c.IP, string(account), b.Pin)
	if err != nil {
		return nil, err
	}
	return nil, a.o.Shop.Do(func(db *store.Store) error {
		db.MustExec(`UPDATE consoles SET credentials=?, host_id=coalesce(nullif(?,''),host_id), paired_at=? WHERE id=?`, a.o.Box.Seal(secret), hostID, a.o.Now(), c.ID)
		a.o.Shop.Event("console-paired", c.ID, 0, r.user.ID, "")
		return nil
	})
}

func (a *App) psnList(r *request) (any, error) {
	type account struct {
		ID    int64  `json:"id"`
		Label string `json:"label"`
	}
	list := []account{}
	a.o.Shop.Read(func(db *store.Store) {
		db.Each(`SELECT id, label FROM psn_accounts ORDER BY id`, nil, func(scan func(...any)) {
			var x account
			scan(&x.ID, &x.Label)
			list = append(list, x)
		})
	})
	return map[string]any{"accounts": list, "loginUrl": psn.LoginURL}, nil
}

func (a *App) psnAdd(r *request) (any, error) {
	var b struct{ Link string }
	if err := r.body(&b); err != nil {
		return nil, err
	}
	acc := &psn.Account{ID: "demo", Name: "حساب تجريبي"}
	if a.o.Demo == nil {
		var err error
		if acc, err = psn.FromRedirect(r.Context(), b.Link); err != nil {
			return nil, err
		}
	}
	var id int64
	err := a.o.Shop.Do(func(db *store.Store) error {
		db.MustExec(`DELETE FROM psn_accounts WHERE label=?`, acc.Name)
		res := db.MustExec(`INSERT INTO psn_accounts(label,secret,created_at) VALUES(?,?,?)`, acc.Name, a.o.Box.Seal([]byte(acc.ID)), a.o.Now())
		id, _ = res.LastInsertId()
		return nil
	})
	return map[string]any{"id": id, "label": acc.Name}, err
}

func (a *App) psnDelete(r *request) (any, error) {
	return nil, a.o.Shop.Do(func(db *store.Store) error {
		db.MustExec(`DELETE FROM psn_accounts WHERE id=?`, r.id())
		return nil
	})
}

type rate struct {
	ID                  int64  `json:"id"`
	Name                string `json:"name"`
	PricePerHour        int64  `json:"pricePerHour"`
	IncludedControllers int64  `json:"includedControllers"`
	ExtraPerHour        int64  `json:"extraPerHour"`
	MinCharge           int64  `json:"minCharge"`
	RoundTo             int64  `json:"roundTo"`
	Consoles            int64  `json:"consoles"`
}

func (a *App) rates(r *request) (any, error) {
	list := []rate{}
	a.o.Shop.Read(func(db *store.Store) {
		db.Each(`SELECT id,name,price_per_hour,included_controllers,extra_per_hour,min_charge,round_to,(SELECT count(*) FROM consoles c WHERE c.rate_id=rates.id AND c.active=1) FROM rates ORDER BY id`, nil,
			func(scan func(...any)) {
				var x rate
				scan(&x.ID, &x.Name, &x.PricePerHour, &x.IncludedControllers, &x.ExtraPerHour, &x.MinCharge, &x.RoundTo, &x.Consoles)
				list = append(list, x)
			})
	})
	return map[string]any{"rates": list}, nil
}

func (a *App) saveRate(r *request) (any, error) {
	b := rate{IncludedControllers: 2, RoundTo: 1}
	if err := r.body(&b); err != nil {
		return nil, err
	}
	name, err := validName(b.Name)
	if err != nil {
		return nil, err
	}
	const top = 100_000_000
	for _, v := range []int64{b.PricePerHour, b.ExtraPerHour, b.MinCharge} {
		if v < 0 || v > top {
			return nil, shop.UserError("المبلغ غير صحيح")
		}
	}
	if b.PricePerHour == 0 || b.RoundTo < 1 || b.RoundTo > top || b.IncludedControllers < 1 || b.IncludedControllers > 8 {
		return nil, shop.UserError("راجع أرقام السعر")
	}
	return nil, a.o.Shop.Do(func(db *store.Store) error {
		if r.id() == 0 {
			db.MustExec(`INSERT INTO rates(name,price_per_hour,included_controllers,extra_per_hour,min_charge,round_to) VALUES(?,?,?,?,?,?)`,
				name, b.PricePerHour, b.IncludedControllers, b.ExtraPerHour, b.MinCharge, b.RoundTo)
		} else {
			db.MustExec(`UPDATE rates SET name=?,price_per_hour=?,included_controllers=?,extra_per_hour=?,min_charge=?,round_to=? WHERE id=?`,
				name, b.PricePerHour, b.IncludedControllers, b.ExtraPerHour, b.MinCharge, b.RoundTo, r.id())
		}
		a.o.Shop.Event("rate-saved", 0, 0, r.user.ID, fmt.Sprintf("%s: %d", name, b.PricePerHour))
		return nil
	})
}

func (a *App) deleteRate(r *request) (any, error) {
	return nil, a.o.Shop.Do(func(db *store.Store) error {
		if db.Int(`SELECT count(*) FROM consoles WHERE rate_id=? AND active=1`, r.id()) > 0 {
			return shop.UserError("هذا السعر مستخدم على جهاز. غيّر سعر الجهاز أولاً")
		}
		if db.Int(`SELECT count(*) FROM rates`) == 1 {
			return shop.UserError("يجب أن يبقى سعر واحد على الأقل")
		}
		// Removed consoles still point at a price; move them to any remaining one.
		db.MustExec(`UPDATE consoles SET rate_id=(SELECT min(id) FROM rates WHERE id<>?) WHERE rate_id=?`, r.id(), r.id())
		db.MustExec(`DELETE FROM rates WHERE id=?`, r.id())
		return nil
	})
}

func (a *App) users(r *request) (any, error) {
	type row struct {
		user
		Active bool `json:"active"`
	}
	list := []row{}
	a.o.Shop.Read(func(db *store.Store) {
		db.Each(`SELECT id,name,role,active FROM users ORDER BY active DESC, id`, nil, func(scan func(...any)) {
			var x row
			scan(&x.ID, &x.Name, &x.Role, &x.Active)
			list = append(list, x)
		})
	})
	return map[string]any{"users": list}, nil
}

type userBody struct {
	Name, Role, Pin string
	Active          bool
}

func (b *userBody) check() (err error) {
	if b.Name, err = validName(b.Name); err != nil {
		return err
	}
	if b.Role != "manager" && b.Role != "staff" {
		return shop.UserError("اختر الصلاحية")
	}
	return nil
}

func (a *App) addUser(r *request) (any, error) {
	var b userBody
	if err := errors.Join(r.body(&b)); err != nil {
		return nil, err
	}
	if err := b.check(); err != nil {
		return nil, err
	}
	if err := validPin(b.Pin); err != nil {
		return nil, err
	}
	hash := HashPin(b.Pin)
	var id int64
	err := a.o.Shop.Do(func(db *store.Store) error {
		if db.Int(`SELECT count(*) FROM users WHERE name=?`, b.Name) > 0 {
			return shop.UserError("يوجد مستخدم بهذا الاسم")
		}
		res := db.MustExec(`INSERT INTO users(name,role,pin_hash,created_at) VALUES(?,?,?,?)`, b.Name, b.Role, hash, a.o.Now())
		id, _ = res.LastInsertId()
		a.o.Shop.Event("user-added", 0, 0, r.user.ID, b.Name)
		return nil
	})
	return map[string]any{"id": id}, err
}

func (a *App) saveUser(r *request) (any, error) {
	var b userBody
	if err := r.body(&b); err != nil {
		return nil, err
	}
	if err := b.check(); err != nil {
		return nil, err
	}
	hash := ""
	if b.Pin != "" {
		if err := validPin(b.Pin); err != nil {
			return nil, err
		}
		hash = HashPin(b.Pin)
	}
	return nil, a.o.Shop.Do(func(db *store.Store) error {
		if db.Int(`SELECT count(*) FROM users WHERE name=? AND id<>?`, b.Name, r.id()) > 0 {
			return shop.UserError("يوجد مستخدم بهذا الاسم")
		}
		if (b.Role != "manager" || !b.Active) && db.Int(`SELECT count(*) FROM users WHERE role='manager' AND active=1 AND id<>?`, r.id()) == 0 {
			return shop.UserError("يجب أن يبقى مدير واحد على الأقل")
		}
		db.MustExec(`UPDATE users SET name=?, role=?, active=?, pin_hash=coalesce(nullif(?,''),pin_hash) WHERE id=?`, b.Name, b.Role, b.Active, hash, r.id())
		if hash != "" || !b.Active {
			// A new code or a stopped account ends its logins, except the one making the change.
			keep := ""
			if c, err := r.Cookie(cookieName); err == nil {
				keep = hashToken(c.Value)
			}
			db.MustExec(`DELETE FROM logins WHERE user_id=? AND token_hash<>?`, r.id(), keep)
		}
		a.o.Shop.Event("user-saved", 0, 0, r.user.ID, b.Name)
		return nil
	})
}

func (a *App) titles(r *request) (any, error) {
	type row struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Billable bool   `json:"billable"`
	}
	list := []row{}
	a.o.Shop.Read(func(db *store.Store) {
		db.Each(`SELECT title_id,name,billable FROM titles ORDER BY billable, name`, nil, func(scan func(...any)) {
			var x row
			scan(&x.ID, &x.Name, &x.Billable)
			list = append(list, x)
		})
	})
	return map[string]any{"titles": list}, nil
}

func (a *App) saveTitle(r *request) (any, error) {
	var b struct{ Billable bool }
	if err := r.body(&b); err != nil {
		return nil, err
	}
	return nil, a.o.Shop.SetTitleBillable(r.PathValue("id"), b.Billable)
}

func (a *App) settings(r *request) (any, error) {
	out := map[string]any{"port": a.o.Port}
	values := map[string]string{}
	a.o.Shop.Read(func(db *store.Store) {
		for k := range store.Defaults {
			values[k] = db.Setting(k)
		}
	})
	addrs := []string{}
	for _, n := range lan.Nets() {
		if n.IP.IsPrivate() {
			addrs = append(addrs, fmt.Sprintf("http://%s:%d", n.IP, a.o.Port))
		}
	}
	out["settings"], out["addresses"], out["canQuit"] = values, addrs, a.o.Quit != nil
	if a.o.AutostartGet != nil {
		out["autostart"] = a.o.AutostartGet()
	}
	return out, nil
}

func (a *App) saveSettings(r *request) (any, error) {
	var b map[string]string
	if err := r.body(&b); err != nil {
		return nil, err
	}
	number := func(v string, lo, hi int) bool { n, err := strconv.Atoi(v); return err == nil && n >= lo && n <= hi }
	if v, ok := b["autostart"]; ok {
		if a.o.AutostartSet == nil {
			return nil, shop.UserError("غير متاح على هذا الجهاز")
		}
		if err := a.o.AutostartSet(v == "true"); err != nil {
			return nil, shop.UserError("تعذر تغيير التشغيل التلقائي")
		}
		delete(b, "autostart")
	}
	for k, v := range b {
		v = strings.TrimSpace(v)
		b[k] = v
		ok := false
		switch k {
		case "shop_name":
			ok = utf8.RuneCountInString(v) <= 60
		case "currency":
			ok = v != "" && utf8.RuneCountInString(v) <= 12
		case "grace_minutes":
			ok = number(v, 0, 60)
		case "idle_rest_minutes":
			ok = number(v, 0, 600)
		case "day_start_hour":
			ok = number(v, 0, 23)
		case "limit_action":
			ok = v == "rest" || v == "alert"
		case "backup_dir":
			ok = v == "" || writable(v)
			if !ok {
				return nil, shop.UserError("تعذر الكتابة في هذا المجلد. تأكد أن الفلاش موصول وأن المسار صحيح")
			}
		}
		if !ok {
			return nil, shop.UserError("قيمة غير صحيحة")
		}
	}
	return nil, a.o.Shop.Do(func(db *store.Store) error {
		for k, v := range b {
			db.SetSetting(k, v)
		}
		return nil
	})
}

func (a *App) quit(r *request) (any, error) {
	if a.o.Quit == nil || !isLocal(r.Request) {
		return nil, httpError{403, "إيقاف النظام يتم من الجهاز الرئيسي نفسه"}
	}
	time.AfterFunc(300*time.Millisecond, a.o.Quit)
	return nil, nil
}
