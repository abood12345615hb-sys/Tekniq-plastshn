package shop

import (
	"encoding/json"

	"psshop/internal/billing"
)

const sessionCols = `SELECT s.id, s.console_id, c.name, s.mode, s.status, s.opened_at, s.ended_at, s.paused, s.limit_minutes, s.warned,
  s.controllers, s.rate_json, s.minutes, s.total, s.discount, coalesce(u.name,''),
  (SELECT coalesce(sum(amount),0) FROM payments p WHERE p.session_id = s.id)
  FROM sessions s JOIN consoles c ON c.id = s.console_id LEFT JOIN users u ON u.id = s.user_id `

func (s *Shop) query(where string, args ...any) []Session {
	list := []Session{}
	s.db.Each(sessionCols+where, args, func(scan func(...any)) {
		var x Session
		var rate string
		scan(&x.ID, &x.ConsoleID, &x.ConsoleName, &x.Mode, &x.Status, &x.OpenedAt, &x.EndedAt, &x.paused, &x.LimitMinutes, &x.warned,
			&x.Controllers, &rate, &x.Minutes, &x.Total, &x.Discount, &x.UserName, &x.Paid)
		json.Unmarshal([]byte(rate), &x.Rate)
		list = append(list, x)
	})
	for i := range list {
		s.fill(&list[i])
	}
	return list
}

// fill loads the segments and, for an open session, prices it as of now.
func (s *Shop) fill(x *Session) {
	x.Segments = []Segment{}
	s.db.Each(`SELECT id, started_at, ended_at, last_seen_at, controllers, title_id, title_name FROM segments WHERE session_id=? ORDER BY id`,
		[]any{x.ID}, func(scan func(...any)) {
			var g Segment
			scan(&g.ID, &g.StartedAt, &g.EndedAt, &g.LastSeenAt, &g.Controllers, &g.TitleID, &g.TitleName)
			x.Segments = append(x.Segments, g)
		})
	x.State = x.Status
	x.CountedTo = s.now()
	if x.Status == "open" {
		run := x.running()
		switch {
		case x.paused:
			x.State = "paused"
		case run != nil:
			x.State = "playing"
			if at, frozen := s.confirmedUntil(x, run); frozen {
				x.Frozen, x.CountedTo = true, at
			}
		case len(x.Segments) == 0:
			x.State = "waiting"
		default:
			x.State = "grace"
			x.GraceUntil = *x.Segments[len(x.Segments)-1].EndedAt + s.db.SettingInt("grace_minutes")*60_000
		}
		x.Minutes = billing.Minutes(x.segs(), x.CountedTo)
		x.Total = billing.Quote(x.segs(), x.Rate, x.CountedTo)
	}
	x.Due = x.Total - x.Discount - x.Paid
	if x.Status == "refunded" || x.Status == "cancelled" {
		x.Due = 0
	}
}

// confirmedUntil tells how far an automatic session may count when its console is silent.
func (s *Shop) confirmedUntil(x *Session, run *Segment) (int64, bool) {
	if x.Mode == "manual" {
		return 0, false
	}
	l := s.liveOf(x.ConsoleID)
	if l.power == "offline" || l.power == "unknown" {
		return max(run.LastSeenAt, l.lastSeen), true
	}
	return 0, false
}

func (s *Shop) one(id int64) (*Session, error) {
	l := s.query(`WHERE s.id=?`, id)
	if len(l) == 0 {
		return nil, errGone
	}
	return &l[0], nil
}

func (s *Shop) oneOpen(id int64) (*Session, error) {
	x, err := s.one(id)
	if err == nil && x.Status != "open" {
		err = errNotOpen
	}
	return x, err
}

func (s *Shop) openFor(consoleID int64) *Session {
	l := s.query(`WHERE s.console_id=? AND s.status='open'`, consoleID)
	if len(l) == 0 {
		return nil
	}
	return &l[0]
}

func (s *Shop) OpenSession(consoleID int64) *Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.openFor(consoleID)
}

type Filter struct {
	From, To  int64
	ConsoleID int64
	Status    string
	Limit     int
	Offset    int
}

// List returns sessions newest first, and whether more follow.
func (s *Shop) List(f Filter) ([]Session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if f.To == 0 {
		f.To = 1 << 62
	}
	l := s.query(`WHERE s.opened_at >= ? AND s.opened_at < ? AND (?=0 OR s.console_id=?) AND (?='' OR s.status=?) ORDER BY s.id DESC LIMIT ? OFFSET ?`,
		f.From, f.To, f.ConsoleID, f.ConsoleID, f.Status, f.Status, f.Limit+1, f.Offset)
	if len(l) > f.Limit {
		return l[:f.Limit], true
	}
	return l, false
}

type OpenOpts struct {
	ConsoleID    int64  `json:"consoleId"`
	Mode         string `json:"mode"`
	LimitMinutes int64  `json:"limitMinutes"`
	Controllers  int64  `json:"controllers"`
	Prepaid      int64  `json:"prepaid"`
	UserID       int64  `json:"-"`
}

// act runs a staff action in one transaction and announces it.
func (s *Shop) act(f func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	err := s.db.Tx(f)
	if err == nil {
		s.OnChange()
	}
	return err
}

func (s *Shop) Open(o OpenOpts) (x *Session, err error) {
	err = s.act(func() error { x, err = s.open(o); return err })
	return x, err
}

func (s *Shop) open(o OpenOpts) (*Session, error) {
	switch {
	case o.Controllers < 1 || o.Controllers > 8:
		return nil, errControl
	case o.Prepaid < 0 || o.Prepaid > 1e9:
		return nil, errAmount
	case o.LimitMinutes < 0 || o.LimitMinutes > 24*60:
		return nil, UserError("المدة يجب أن تكون بين دقيقة و24 ساعة")
	case o.Mode != "auto" && o.Mode != "manual":
		return nil, UserError("نوع الجلسة غير معروف")
	case s.openFor(o.ConsoleID) != nil:
		return nil, errHasSession
	}
	var r billing.Rate
	if !s.db.Row(`SELECT r.price_per_hour, r.included_controllers, r.extra_per_hour, r.min_charge, r.round_to
		FROM consoles c JOIN rates r ON r.id=c.rate_id WHERE c.id=? AND c.active=1`, []any{o.ConsoleID},
		&r.PricePerHour, &r.IncludedControllers, &r.ExtraPerHour, &r.MinCharge, &r.RoundTo) {
		return nil, errNoConsole
	}
	rate, _ := json.Marshal(r)
	now := s.now()
	res := s.db.MustExec(`INSERT INTO sessions(console_id,mode,status,opened_at,limit_minutes,controllers,rate_json,user_id) VALUES(?,?,'open',?,nullif(?,0),?,?,nullif(?,0))`,
		o.ConsoleID, o.Mode, now, o.LimitMinutes, o.Controllers, string(rate), o.UserID)
	id, _ := res.LastInsertId()
	s.db.MustExec(`UPDATE consoles SET hold_title='' WHERE id=?`, o.ConsoleID)
	if o.Prepaid > 0 {
		s.pay(id, "prepaid", o.Prepaid, o.UserID)
	}
	l := s.liveOf(o.ConsoleID)
	if o.Mode == "manual" {
		s.startSegment(id, o.Controllers, "", "", now)
	} else if l.power == "awake" && l.billable {
		s.startSegment(id, o.Controllers, l.titleID, l.titleName, now)
	}
	kind := "session-open"
	if o.UserID == 0 {
		kind = "session-auto"
	}
	s.Event(kind, o.ConsoleID, id, o.UserID, l.titleName)
	return s.one(id)
}

func (s *Shop) startSegment(sessionID, controllers int64, titleID, titleName string, at int64) {
	s.db.MustExec(`INSERT INTO segments(session_id,started_at,last_seen_at,controllers,title_id,title_name) VALUES(?,?,?,?,?,?)`,
		sessionID, at, at, controllers, titleID, titleName)
}

func (s *Shop) stopSegment(g *Segment, at int64) {
	at = max(at, g.StartedAt)
	s.db.MustExec(`UPDATE segments SET ended_at=? WHERE id=?`, at, g.ID)
	g.EndedAt = &at
}

func (s *Shop) pay(sessionID int64, kind string, amount, userID int64) {
	s.db.MustExec(`INSERT INTO payments(session_id,kind,amount,paid_at,user_id) VALUES(?,?,?,?,nullif(?,0))`, sessionID, kind, amount, s.now(), userID)
}

// finish closes an open session at the given moment. Very short automatic play is dropped.
func (s *Shop) finish(x *Session, at, userID int64, why string) {
	if run := x.running(); run != nil {
		s.stopSegment(run, at)
	}
	segs := x.segs()
	if x.Mode == "auto" && x.Paid == 0 && billing.PlayedMs(segs, at) < 60_000 {
		s.db.MustExec(`DELETE FROM sessions WHERE id=?`, x.ID)
		s.Event("session-dropped", x.ConsoleID, 0, userID, why)
		return
	}
	end := at
	if n := len(x.Segments); n > 0 {
		end = *x.Segments[n-1].EndedAt
	}
	s.db.MustExec(`UPDATE sessions SET status='ended', ended_at=?, paused=0, minutes=?, total=? WHERE id=?`,
		end, billing.Minutes(segs, at), billing.Quote(segs, x.Rate, at), x.ID)
	s.Event("session-end", x.ConsoleID, x.ID, userID, why)
}

// hold remembers the game left open after its bill was closed, so it is not billed again by itself.
func (s *Shop) hold(consoleID int64) {
	if l := s.liveOf(consoleID); l.power == "awake" && l.billable {
		s.db.MustExec(`UPDATE consoles SET hold_title=? WHERE id=?`, l.titleID, consoleID)
	}
}

// End closes the bill by hand. It returns nil when the play was too short to keep.
func (s *Shop) End(id, userID int64) (x *Session, err error) {
	err = s.act(func() error {
		if x, err = s.oneOpen(id); err != nil {
			return err
		}
		s.finish(x, x.CountedTo, userID, "staff")
		s.hold(x.ConsoleID)
		if x, err = s.one(id); err == errGone {
			x, err = nil, nil
		}
		return err
	})
	return x, err
}

func (s *Shop) Pause(id, userID int64) error {
	return s.act(func() error {
		x, err := s.oneOpen(id)
		if err != nil {
			return err
		}
		if x.paused {
			return nil
		}
		if run := x.running(); run != nil {
			s.stopSegment(run, x.CountedTo)
		}
		s.db.MustExec(`UPDATE sessions SET paused=1 WHERE id=?`, id)
		s.Event("session-pause", x.ConsoleID, id, userID, "")
		return nil
	})
}

func (s *Shop) Resume(id, userID int64) error {
	return s.act(func() error {
		x, err := s.oneOpen(id)
		if err != nil {
			return err
		}
		if !x.paused {
			return nil
		}
		s.db.MustExec(`UPDATE sessions SET paused=0 WHERE id=?`, id)
		l := s.liveOf(x.ConsoleID)
		if x.Mode == "manual" {
			s.startSegment(id, x.Controllers, "", "", s.now())
		} else if l.power == "awake" && l.billable {
			s.startSegment(id, x.Controllers, l.titleID, l.titleName, s.now())
		} else if n := len(x.Segments); n > 0 {
			// The game is closed: give the customer a fresh grace window from now.
			s.startSegment(id, x.Controllers, "", "", s.now())
			s.db.MustExec(`UPDATE segments SET ended_at=started_at WHERE session_id=? AND ended_at IS NULL`, id)
		}
		s.Event("session-resume", x.ConsoleID, id, userID, "")
		return nil
	})
}

func (s *Shop) SetControllers(id, n, userID int64) error {
	return s.act(func() error {
		x, err := s.oneOpen(id)
		if err != nil {
			return err
		}
		if n < 1 || n > 8 {
			return errControl
		}
		if n == x.Controllers {
			return nil
		}
		s.db.MustExec(`UPDATE sessions SET controllers=? WHERE id=?`, n, id)
		if run := x.running(); run != nil {
			s.stopSegment(run, x.CountedTo)
			s.startSegment(id, n, run.TitleID, run.TitleName, x.CountedTo)
		}
		s.Event("session-controllers", x.ConsoleID, id, userID, "")
		return nil
	})
}

// SetLimit sets the total allowed minutes. Zero removes the limit.
func (s *Shop) SetLimit(id, minutes, userID int64) error {
	return s.act(func() error {
		x, err := s.oneOpen(id)
		if err != nil {
			return err
		}
		if minutes != 0 && (minutes <= x.Minutes || minutes > 24*60) {
			return UserError("المدة يجب أن تكون أكثر من الوقت الذي لعبه الزبون")
		}
		s.db.MustExec(`UPDATE sessions SET limit_minutes=nullif(?,0), warned=0 WHERE id=?`, minutes, id)
		s.Event("session-limit", x.ConsoleID, id, userID, "")
		return nil
	})
}

func (s *Shop) Pay(id, discount, userID int64) error {
	return s.act(func() error {
		x, err := s.one(id)
		if err != nil {
			return err
		}
		if x.Status != "ended" {
			if x.Status == "open" {
				return UserError("أنهِ الجلسة أولاً")
			}
			return errPaid
		}
		if discount < 0 || discount > x.Total {
			return errDiscount
		}
		if amount := x.Total - discount - x.Paid; amount != 0 {
			s.pay(id, "final", amount, userID)
		}
		s.db.MustExec(`UPDATE sessions SET status='paid', discount=? WHERE id=?`, discount, id)
		s.Event("session-paid", x.ConsoleID, id, userID, "")
		return nil
	})
}

// Refund reverses a paid session. The original record stays.
func (s *Shop) Refund(id, userID int64) error {
	return s.act(func() error {
		x, err := s.one(id)
		if err != nil {
			return err
		}
		if x.Status != "paid" {
			return UserError("هذه الجلسة ليست مدفوعة")
		}
		if x.Paid != 0 {
			s.pay(id, "refund", -x.Paid, userID)
		}
		s.db.MustExec(`UPDATE sessions SET status='refunded' WHERE id=?`, id)
		s.Event("session-refund", x.ConsoleID, id, userID, "")
		return nil
	})
}

// Cancel drops an unpaid session without collecting anything, returning money paid in advance.
func (s *Shop) Cancel(id, userID int64) error {
	return s.act(func() error {
		x, err := s.one(id)
		if err != nil {
			return err
		}
		if x.Status != "open" && x.Status != "ended" {
			return errPaid
		}
		if x.Status == "open" {
			if run := x.running(); run != nil {
				s.stopSegment(run, x.CountedTo)
			}
			s.hold(x.ConsoleID)
		}
		if x.Paid != 0 {
			s.pay(id, "refund", -x.Paid, userID)
		}
		s.db.MustExec(`UPDATE sessions SET status='cancelled', paused=0, ended_at=coalesce(ended_at,?), minutes=?, total=? WHERE id=?`, s.now(), x.Minutes, x.Total, id)
		s.Event("session-cancel", x.ConsoleID, id, userID, "")
		return nil
	})
}
