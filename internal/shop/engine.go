package shop

import "strings"

const (
	offlineAfter = 3           // missed polls before a console counts as unreachable
	shortGapMs   = 15_000      // silence this short is ordinary packet loss
	longGapMs    = 10 * 60_000 // silence this long is never billed
	touchMs      = 15_000      // how often "still playing" is written to disk
	waitingMs    = 10 * 60_000 // a session opened but never played disappears
	warnMinutes  = 5
)

// Apps carry the same kind of id as games, so well known ones are recognised by name.
var knownApps = []string{"youtube", "netflix", "spotify", "disney+", "prime video", "twitch", "crunchyroll", "plex", "browser", "media player", "shahid", "شاهد", "tod", "starzplay", "osn"}

func looksLikeApp(id, name string) bool {
	if strings.HasPrefix(id, "NPXS") {
		return true
	}
	name = strings.ToLower(strings.TrimSpace(name))
	for _, app := range knownApps {
		if name == app || strings.HasPrefix(name, app+" ") || strings.HasSuffix(name, " "+app) {
			return true
		}
	}
	return false
}

func (s *Shop) billableTitle(o *Obs) bool {
	if o.TitleID == "" {
		return false
	}
	var billable bool
	if s.db.Row(`SELECT billable FROM titles WHERE title_id=?`, []any{o.TitleID}, &billable) {
		return billable
	}
	billable = !looksLikeApp(o.TitleID, o.TitleName)
	s.db.MustExec(`INSERT INTO titles(title_id,name,billable,seen_at) VALUES(?,?,?,?)`, o.TitleID, o.TitleName, billable, s.now())
	return billable
}

func (s *Shop) SetTitleBillable(id string, billable bool) error {
	return s.act(func() error {
		s.db.MustExec(`UPDATE titles SET billable=? WHERE title_id=?`, billable, id)
		return nil
	})
}

// Observe feeds one poll result into the meter. o is nil when the console did not answer.
func (s *Shop) Observe(id int64, o *Obs) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var active bool
	if !s.db.Row(`SELECT active FROM consoles WHERE id=?`, []any{id}, &active) || !active {
		return
	}
	l := s.liveOf(id)
	before := *l
	if o == nil {
		l.misses++
		if l.misses >= offlineAfter && l.power != "offline" {
			l.power, l.titleID, l.titleName, l.billable, l.idleSince = "offline", "", "", false, 0
			s.Event("console-offline", id, 0, 0, "")
			s.OnChange()
		}
		return
	}
	s.db.Tx(func() error { s.reply(id, l, o); return nil })
	if before.power != l.power || before.titleID != l.titleID || before.billable != l.billable {
		s.OnChange()
	}
}

func (s *Shop) reply(id int64, l *live, o *Obs) {
	now := s.now()
	x := s.openFor(id)
	last := l.lastSeen
	if last == 0 {
		last = now
		if x != nil {
			if run := x.running(); run != nil {
				last = run.LastSeenAt
			}
		}
	}
	gap := now - last
	leftAt := now
	if gap > shortGapMs {
		leftAt = last
	}
	l.misses, l.lastSeen = 0, now
	l.billable = o.Awake && s.billableTitle(o)
	l.titleID, l.titleName = o.TitleID, o.TitleName

	if !o.Awake {
		l.power, l.titleID, l.titleName = "rest", "", ""
		l.blanks, l.idleSince = 0, 0
		s.release(id)
		// Money may already be paid for a session whose console is still waking up.
		if x != nil && x.Mode == "auto" && len(x.Segments) > 0 && !x.paused {
			s.finish(x, leftAt, 0, "rest")
			s.OnChange()
		}
		return
	}
	l.power = "awake"

	if !l.billable {
		l.blanks++
		if l.blanks == 1 {
			l.blankAt = leftAt
			return // one empty reply can be a glitch
		}
		if l.idleSince == 0 {
			l.idleSince = l.blankAt
		}
		s.release(id)
		if x != nil && x.Mode == "auto" {
			if run := x.running(); run != nil {
				s.stopSegment(run, l.blankAt)
				s.OnChange()
			}
		}
		return
	}

	l.blanks, l.idleSince = 0, 0
	if x == nil {
		var held string
		s.db.Row(`SELECT hold_title FROM consoles WHERE id=?`, []any{id}, &held)
		if held == o.TitleID {
			return
		}
		if _, err := s.open(OpenOpts{ConsoleID: id, Mode: "auto", Controllers: 2}); err == nil {
			s.OnChange()
		}
		return
	}
	if x.Mode == "manual" || x.paused {
		return
	}
	run := x.running()
	switch {
	case run == nil:
		s.startSegment(x.ID, x.Controllers, o.TitleID, o.TitleName, now)
		s.OnChange()
	case run.TitleID != o.TitleID || gap > longGapMs:
		if gap > longGapMs {
			s.Event("gap-not-billed", id, x.ID, 0, "")
		}
		s.stopSegment(run, leftAt)
		s.startSegment(x.ID, x.Controllers, o.TitleID, o.TitleName, now)
		s.OnChange()
	case now-run.LastSeenAt >= touchMs:
		s.db.MustExec(`UPDATE segments SET last_seen_at=? WHERE id=?`, now, run.ID)
	}
}

// release allows the next game on this console to be billed.
func (s *Shop) release(id int64) {
	s.db.MustExec(`UPDATE consoles SET hold_title='' WHERE id=? AND hold_title<>''`, id)
}

// Tick handles everything that happens because time passed.
func (s *Shop) Tick() {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for _, x := range s.query(`WHERE s.status='open'`) {
		x := x
		s.db.Tx(func() error { s.tickSession(&x, now); return nil })
	}
	if idle := s.db.SettingInt("idle_rest_minutes") * 60_000; idle > 0 {
		for id, l := range s.live {
			if l.power == "awake" && l.idleSince > 0 && now-l.idleSince >= idle && s.openFor(id) == nil {
				l.idleSince = now
				s.Event("idle-rest", id, 0, 0, "")
				s.OnRest(id)
			}
		}
	}
}

func (s *Shop) tickSession(x *Session, now int64) {
	switch x.State {
	case "waiting":
		if x.Mode == "auto" && x.Paid == 0 && now-x.OpenedAt > waitingMs {
			s.finish(x, now, 0, "never played")
			s.OnChange()
		}
	case "grace":
		if now >= x.GraceUntil {
			s.finish(x, now, 0, "left the game")
			s.OnChange()
		}
	case "playing":
		if x.LimitMinutes == nil {
			return
		}
		limit := *x.LimitMinutes * 60_000
		var played int64
		for _, g := range x.Segments {
			end := x.CountedTo
			if g.EndedAt != nil {
				end = *g.EndedAt
			}
			played += max(0, end-g.StartedAt)
		}
		left := limit - played
		switch {
		case left <= 0 && x.warned < 2:
			s.db.MustExec(`UPDATE sessions SET warned=2 WHERE id=?`, x.ID)
			s.Event("time-up", x.ConsoleID, x.ID, 0, "")
			if s.db.Setting("limit_action") == "rest" {
				s.finish(x, x.CountedTo+left, 0, "time up")
				s.hold(x.ConsoleID)
				s.OnRest(x.ConsoleID)
			}
			s.OnAlert(x.ConsoleID, "time-up")
			s.OnChange()
		case left > 0 && left <= warnMinutes*60_000 && x.warned < 1 && limit > warnMinutes*60_000:
			s.db.MustExec(`UPDATE sessions SET warned=1 WHERE id=?`, x.ID)
			s.OnAlert(x.ConsoleID, "ending-soon")
			s.OnChange()
		}
	}
}
