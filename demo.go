package main

import (
	"fmt"
	"math/rand"
	"time"

	"psshop/internal/billing"
	"psshop/internal/shop"
	"psshop/internal/sim"
	"psshop/internal/store"
	"psshop/internal/web"
)

var demoGames = []string{"EA SPORTS FC 25", "Grand Theft Auto V", "Call of Duty: Black Ops III", "Mortal Kombat XL", "Tekken 7", "UFC 4", "Gran Turismo Sport"}

// seedDemo fills an empty demo database with consoles and two weeks of invented history.
func seedDemo(db *store.Store, d *sim.Driver, box shop.Sealer, now int64) error {
	state := []struct {
		awake bool
		game  string
	}{{true, demoGames[0]}, {true, demoGames[1]}, {false, ""}, {true, demoGames[0]}, {true, ""}, {false, ""}}
	for i, s := range state {
		id := ""
		if s.game != "" {
			id = "SEED" + fmt.Sprint(i)
		}
		d.Add(fmt.Sprintf("10.0.0.%d", 11+i), fmt.Sprintf("DEMO%08d", 654+i), s.awake, id, s.game)
	}
	d.Add("10.0.0.40", "DEMO00000900", true, "", "")
	if db.Int(`SELECT count(*) FROM users`) > 0 {
		// The pretend consoles start fresh each run, so forget what was open.
		db.MustExec(`UPDATE segments SET ended_at=last_seen_at WHERE ended_at IS NULL`)
		db.MustExec(`UPDATE sessions SET status='cancelled', ended_at=opened_at WHERE status='open'`)
		return nil
	}
	rnd := rand.New(rand.NewSource(7))
	return db.Tx(func() error {
		db.SetSetting("shop_name", "صالة التجربة")
		db.MustExec(`INSERT INTO users(id,name,role,pin_hash,created_at) VALUES(1,'المدير','manager',?,?),(2,'الموظف','staff',?,?)`,
			web.HashPin("1234"), now, web.HashPin("1111"), now)
		db.MustExec(`UPDATE rates SET name='عادي', price_per_hour=600, extra_per_hour=200, round_to=10 WHERE id=1`)
		db.MustExec(`INSERT INTO rates(id,name,price_per_hour,extra_per_hour,round_to) VALUES(2,'غرفة خاصة',900,200,10)`)
		db.MustExec(`INSERT INTO psn_accounts(label,secret,created_at) VALUES('حساب تجريبي',?,?)`, box.Seal([]byte("demo")), now)
		for i := range state {
			name, rate := fmt.Sprintf("طاولة %d", i+1), 1
			if i == 5 {
				name, rate = "الغرفة الخاصة", 2
			}
			db.MustExec(`INSERT INTO consoles(id,name,type,ip,host_id,rate_id,position,credentials,paired_at,created_at) VALUES(?,?,'PS4',?,?,?,?,?,?,?)`,
				i+1, name, fmt.Sprintf("10.0.0.%d", 11+i), fmt.Sprintf("DEMO%08d", 654+i), rate, i+1, box.Seal([]byte("demo")), now, now)
		}
		rateJSON := func(c int) (string, billing.Rate) {
			r := billing.Rate{PricePerHour: 600, IncludedControllers: 2, ExtraPerHour: 200, RoundTo: 10}
			if c == 6 {
				r.PricePerHour = 900
			}
			return fmt.Sprintf(`{"pricePerHour":%d,"includedControllers":2,"extraPerHour":200,"minCharge":0,"roundTo":10}`, r.PricePerHour), r
		}
		add := func(console int, start, minutes int64, controllers int64, game, status string, user int) {
			js, r := rateJSON(console)
			end := start + minutes*60_000
			seg := []billing.Seg{{StartedAt: start, EndedAt: &end, Controllers: controllers}}
			total := billing.Quote(seg, r, end)
			var endedAt any = end
			if status == "open" {
				endedAt, minutes, total = nil, 0, 0
			}
			res := db.MustExec(`INSERT INTO sessions(console_id,mode,status,opened_at,ended_at,controllers,rate_json,minutes,total) VALUES(?,'auto',?,?,?,?,?,?,?)`,
				console, status, start, endedAt, controllers, js, minutes, total)
			sid, _ := res.LastInsertId()
			id := fmt.Sprintf("SEED%d", console-1)
			db.MustExec(`INSERT INTO segments(session_id,started_at,ended_at,last_seen_at,controllers,title_id,title_name) VALUES(?,?,?,?,?,?,?)`, sid, start, endedAt, now, controllers, id, game)
			if status == "paid" {
				db.MustExec(`INSERT INTO payments(session_id,kind,amount,paid_at,user_id) VALUES(?,'final',?,?,?)`, sid, total, end+60_000, user)
			}
		}
		midnight := time.UnixMilli(now)
		midnight = time.Date(midnight.Year(), midnight.Month(), midnight.Day(), 0, 0, 0, 0, time.Local)
		for day := 14; day >= 1; day-- {
			for c := 1; c <= 6; c++ {
				t := midnight.AddDate(0, 0, -day).Add(time.Duration(14*60+rnd.Intn(150)) * time.Minute)
				for limit := midnight.AddDate(0, 0, -day).Add(25 * time.Hour); t.Before(limit) && t.UnixMilli() < now-5*3600_000; {
					m := int64(20 + rnd.Intn(110))
					add(c, t.UnixMilli(), m, int64(2+2*(rnd.Intn(5)/4)), demoGames[rnd.Intn(len(demoGames))], "paid", 1+rnd.Intn(2))
					t = t.Add(time.Duration(m+int64(rnd.Intn(90))) * time.Minute)
				}
			}
		}
		add(3, now-95*60_000, 73, 2, demoGames[3], "ended", 1)
		add(1, now-47*60_000, 0, 2, state[0].game, "open", 1)
		add(2, now-112*60_000, 0, 2, state[1].game, "open", 1)
		add(4, now-56*60_000, 0, 4, state[3].game, "open", 1)
		db.MustExec(`UPDATE sessions SET limit_minutes=60 WHERE console_id=4 AND status='open'`)
		return nil
	})
}
