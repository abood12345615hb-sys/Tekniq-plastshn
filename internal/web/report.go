package web

import (
	"sort"
	"strconv"
	"time"

	"psshop/internal/store"
)

// dayStart is when the working day containing t began. A shop open past midnight
// counts those hours to the day before.
func dayStart(t time.Time, hour int) time.Time {
	d := time.Date(t.Year(), t.Month(), t.Day(), hour, 0, 0, 0, t.Location())
	if t.Before(d) {
		d = time.Date(t.Year(), t.Month(), t.Day()-1, hour, 0, 0, 0, t.Location())
	}
	return d
}

type dayRow struct {
	Date    string `json:"date"`
	Income  int64  `json:"income"`
	Minutes int64  `json:"minutes"`
}
type namedRow struct {
	Name     string `json:"name"`
	Income   int64  `json:"income"`
	Minutes  int64  `json:"minutes"`
	Sessions int64  `json:"sessions"`
}

func (a *App) report(r *request) (any, error) {
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	if days < 1 || days > 366 {
		days = 7
	}
	out := map[string]any{}
	a.o.Shop.Read(func(db *store.Store) {
		hour := int(db.SettingInt("day_start_hour"))
		now := time.UnixMilli(a.o.Now())
		first := dayStart(now, hour)
		first = first.AddDate(0, 0, -(days - 1))
		from := first.UnixMilli()

		rows, index := make([]dayRow, days), map[string]int{}
		for i := range rows {
			rows[i].Date = first.AddDate(0, 0, i).Format("2006-01-02")
			index[rows[i].Date] = i
		}
		dayOf := func(ms int64) int {
			i, ok := index[dayStart(time.UnixMilli(ms), hour).Format("2006-01-02")]
			if !ok {
				return days - 1
			}
			return i
		}
		consoles, staff, games := map[string]*namedRow{}, map[string]*namedRow{}, map[string]*namedRow{}
		at := func(m map[string]*namedRow, k string) *namedRow {
			if m[k] == nil {
				m[k] = &namedRow{Name: k}
			}
			return m[k]
		}
		var income, refunds int64
		db.Each(`SELECT p.amount, p.paid_at, p.kind, c.name, coalesce(u.name,'') FROM payments p JOIN sessions s ON s.id=p.session_id
			JOIN consoles c ON c.id=s.console_id LEFT JOIN users u ON u.id=p.user_id WHERE p.paid_at>=?`, []any{from}, func(scan func(...any)) {
			var amount, paidAt int64
			var kind, console, who string
			scan(&amount, &paidAt, &kind, &console, &who)
			income += amount
			if kind == "refund" {
				refunds -= amount
			}
			rows[dayOf(paidAt)].Income += amount
			at(consoles, console).Income += amount
			if who != "" {
				at(staff, who).Income += amount
			}
		})
		var minutes, sessions int64
		db.Each(`SELECT s.ended_at, s.minutes, c.name FROM sessions s JOIN consoles c ON c.id=s.console_id WHERE s.ended_at>=? AND s.status IN ('ended','paid')`, []any{from}, func(scan func(...any)) {
			var ended, m int64
			var console string
			scan(&ended, &m, &console)
			minutes += m
			sessions++
			rows[dayOf(ended)].Minutes += m
			c := at(consoles, console)
			c.Minutes += m
			c.Sessions++
		})
		hours := make([]int64, 24)
		db.Each(`SELECT g.started_at, g.ended_at, g.title_name FROM segments g JOIN sessions s ON s.id=g.session_id
			WHERE g.ended_at>=? AND s.status IN ('ended','paid')`, []any{from}, func(scan func(...any)) {
			var start, end int64
			var title string
			scan(&start, &end, &title)
			if title != "" {
				at(games, title).Minutes += (end - start) / 60_000
			}
			for t := max(start, from); t < end; {
				lt := time.UnixMilli(t)
				next := time.Date(lt.Year(), lt.Month(), lt.Day(), lt.Hour()+1, 0, 0, 0, lt.Location()).UnixMilli()
				hours[lt.Hour()] += (min(next, end) - t) / 60_000
				t = next
			}
		})
		out["days"], out["hours"], out["dayStartHour"] = rows, hours, hour
		out["consoles"] = sorted(consoles, func(x *namedRow) int64 { return x.Income }, 50)
		out["staff"] = sorted(staff, func(x *namedRow) int64 { return x.Income }, 50)
		out["games"] = sorted(games, func(x *namedRow) int64 { return x.Minutes }, 8)
		out["income"], out["refunds"], out["minutes"], out["sessions"] = income, refunds, minutes, sessions
		out["discounts"] = db.Int(`SELECT coalesce(sum(discount),0) FROM sessions WHERE status='paid' AND ended_at>=?`, from)
		out["unpaid"] = db.Int(`SELECT coalesce(sum(total),0) FROM sessions WHERE status='ended'`)
		prev := first.AddDate(0, 0, -days).UnixMilli()
		out["previousIncome"] = db.Int(`SELECT coalesce(sum(amount),0) FROM payments WHERE paid_at>=? AND paid_at<?`, prev, from)
	})
	return out, nil
}

func sorted(m map[string]*namedRow, by func(*namedRow) int64, top int) []*namedRow {
	list := make([]*namedRow, 0, len(m))
	for _, x := range m {
		list = append(list, x)
	}
	sort.Slice(list, func(i, j int) bool {
		if by(list[i]) != by(list[j]) {
			return by(list[i]) > by(list[j])
		}
		return list[i].Name < list[j].Name
	})
	return list[:min(top, len(list))]
}

func (a *App) events(r *request) (any, error) {
	type row struct {
		ID      int64  `json:"id"`
		At      int64  `json:"at"`
		Type    string `json:"type"`
		Console string `json:"console"`
		User    string `json:"user"`
		Session int64  `json:"sessionId"`
		Detail  string `json:"detail"`
	}
	before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
	if before == 0 {
		before = 1 << 62
	}
	list := []row{}
	a.o.Shop.Read(func(db *store.Store) {
		db.Each(`SELECT e.id, e.at, e.type, coalesce(c.name,''), coalesce(u.name,''), coalesce(e.session_id,0), e.detail FROM events e
			LEFT JOIN consoles c ON c.id=e.console_id LEFT JOIN users u ON u.id=e.user_id WHERE e.id<? ORDER BY e.id DESC LIMIT 100`, []any{before}, func(scan func(...any)) {
			var x row
			scan(&x.ID, &x.At, &x.Type, &x.Console, &x.User, &x.Session, &x.Detail)
			list = append(list, x)
		})
	})
	return map[string]any{"events": list}, nil
}
