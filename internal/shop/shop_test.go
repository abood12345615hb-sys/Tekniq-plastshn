package shop

import (
	"testing"

	"psshop/internal/store"
)

const minute = 60_000

var (
	fc   = &Obs{Awake: true, TitleID: "CUSA00001", TitleName: "EA SPORTS FC"}
	gta  = &Obs{Awake: true, TitleID: "CUSA00002", TitleName: "GTA V"}
	home = &Obs{Awake: true}
	rest = &Obs{}
)

type rig struct {
	t      *testing.T
	db     *store.Store
	s      *Shop
	now    int64
	slept  []int64
	alerts []string
}

func newRig(t *testing.T) *rig {
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	db.MustExec(`INSERT INTO consoles(id,name,type,ip,rate_id,position,created_at) VALUES(1,'طاولة 1','PS4','10.0.0.1',1,1,0)`)
	db.MustExec(`UPDATE rates SET price_per_hour=600, min_charge=0, round_to=1`)
	r := &rig{t: t, db: db, now: 1_800_000_000_000}
	r.restart()
	return r
}

func (r *rig) restart() {
	r.s = New(r.db, func() int64 { return r.now })
	r.s.OnRest = func(id int64) { r.slept = append(r.slept, id) }
	r.s.OnAlert = func(_ int64, kind string) { r.alerts = append(r.alerts, kind) }
}
func (r *rig) see(o *Obs) { r.s.Observe(1, o) }

// run polls every 3 s, as the real poller does.
func (r *rig) run(ms int64, o *Obs) {
	for end := r.now + ms; r.now < end; {
		r.now += 3000
		r.see(o)
		r.s.Tick()
	}
}
func (r *rig) cur() *Session  { return r.s.OpenSession(1) }
func (r *rig) all() []Session { l, _ := r.s.List(Filter{Limit: 100}); return l }
func (r *rig) cash() int64    { return r.db.Int(`SELECT coalesce(sum(amount),0) FROM payments`) }
func (r *rig) ok(err error) {
	r.t.Helper()
	if err != nil {
		r.t.Fatal(err)
	}
}
func (r *rig) eq(what string, got, want any) {
	r.t.Helper()
	if got != want {
		r.t.Fatalf("%s: got %v want %v", what, got, want)
	}
}
func (r *rig) between(what string, got, lo, hi int64) {
	r.t.Helper()
	if got < lo || got > hi {
		r.t.Fatalf("%s: got %d want %d..%d", what, got, lo, hi)
	}
}

func TestHomeScreenIsFree(t *testing.T) {
	r := newRig(t)
	r.run(5*minute, home)
	r.eq("sessions", len(r.all()), 0)
}

func TestGameStartsAndStopsTheClock(t *testing.T) {
	r := newRig(t)
	r.see(fc)
	r.run(45*minute, fc)
	r.run(4*minute, home)
	r.eq("count", len(r.all()), 1)
	s := r.all()[0]
	r.eq("status", s.Status, "ended")
	r.between("minutes", s.Minutes, 45, 46)
	r.eq("total", s.Total, s.Minutes*10)
}

func TestSwitchingGamesInsideGraceKeepsOneSession(t *testing.T) {
	r := newRig(t)
	r.see(fc)
	r.run(10*minute, fc)
	r.run(2*minute, home)
	r.eq("state", r.cur().State, "grace")
	r.run(10*minute, gta)
	r.eq("count", len(r.all()), 1)
	segs := r.cur().Segments
	r.eq("segments", len(segs), 2)
	r.eq("second", segs[1].TitleName, "GTA V")
	r.between("menus are not billed", r.cur().Minutes, 20, 21)
}

func TestLostRepliesDoNotEndPlay(t *testing.T) {
	r := newRig(t)
	r.see(fc)
	r.run(5*minute, fc)
	r.run(20_000, nil)
	r.run(5*minute, fc)
	r.eq("segments", len(r.cur().Segments), 1)
	r.between("minutes", r.cur().Minutes, 10, 11)
}

func TestOneOddReplyDoesNotSplitTheSession(t *testing.T) {
	r := newRig(t)
	r.see(fc)
	r.run(5*minute, fc)
	r.now += 3000
	r.see(home)
	r.run(minute, fc)
	r.eq("segments", len(r.cur().Segments), 1)
}

func TestClockFreezesWhileUnreachable(t *testing.T) {
	r := newRig(t)
	r.see(fc)
	r.run(10*minute, fc)
	r.run(30*minute, nil)
	r.eq("power", r.s.Console(1).Power, "offline")
	r.eq("frozen", r.cur().Frozen, true)
	r.between("minutes", r.cur().Minutes, 10, 11)
}

func TestLongOutageIsNotBilledWhenSameGameReturns(t *testing.T) {
	r := newRig(t)
	r.see(fc)
	r.run(10*minute, fc)
	r.run(30*minute, nil)
	r.see(fc)
	r.run(5*minute, fc)
	r.between("minutes", r.cur().Minutes, 15, 16)
}

func TestOutageThenHomeBillsOnlyToLastConfirmation(t *testing.T) {
	r := newRig(t)
	r.see(fc)
	r.run(10*minute, fc)
	r.run(8*minute, nil)
	r.run(4*minute, home)
	r.between("minutes", r.all()[0].Minutes, 10, 11)
}

func TestRestModeEndsAtOnce(t *testing.T) {
	r := newRig(t)
	r.see(fc)
	r.run(10*minute, fc)
	r.now += 3000
	r.see(rest)
	r.eq("open", r.cur() == nil, true)
	r.eq("status", r.all()[0].Status, "ended")
}

func TestRestartContinuesTheSession(t *testing.T) {
	r := newRig(t)
	r.see(fc)
	r.run(10*minute, fc)
	r.now += 2 * minute
	r.restart()
	r.between("frozen until confirmed", r.cur().Minutes, 9, 11)
	r.see(fc)
	r.run(5*minute, fc)
	r.eq("count", len(r.all()), 1)
	r.between("minutes", r.cur().Minutes, 17, 18)
}

func TestAppsAreFree(t *testing.T) {
	r := newRig(t)
	r.run(5*minute, &Obs{Awake: true, TitleID: "CUSA00127", TitleName: "Netflix"})
	r.run(5*minute, &Obs{Awake: true, TitleID: "NPXS20001", TitleName: "Internet Browser"})
	r.eq("sessions", len(r.all()), 0)
}

func TestTitleMarkedNotBillableStopsTheClock(t *testing.T) {
	r := newRig(t)
	r.see(fc)
	r.run(5*minute, fc)
	r.ok(r.s.SetTitleBillable("CUSA00001", false))
	r.run(5*minute, fc)
	r.eq("open", r.cur() == nil, true)
	r.between("minutes", r.all()[0].Minutes, 5, 6)
}

func TestPlayUnderAMinuteIsDropped(t *testing.T) {
	r := newRig(t)
	r.see(fc)
	r.run(30_000, fc)
	r.run(4*minute, home)
	r.eq("sessions", len(r.all()), 0)
}

func TestPriceChangeDoesNotTouchARunningSession(t *testing.T) {
	r := newRig(t)
	r.see(fc)
	r.db.MustExec(`UPDATE rates SET price_per_hour=6000`)
	r.run(10*minute, fc)
	r.between("total", r.cur().Total, 100, 110)
}

func TestEndingWhileGameIsOpenMakesNoPhantomSession(t *testing.T) {
	r := newRig(t)
	r.see(fc)
	r.run(10*minute, fc)
	_, err := r.s.End(r.cur().ID, 0)
	r.ok(err)
	r.run(5*minute, fc)
	r.restart()
	r.run(minute, fc)
	r.eq("count", len(r.all()), 1)
	r.eq("unbilled", r.s.Console(1).Unbilled, true)
	r.run(10_000, home)
	r.run(minute, fc)
	r.eq("count after reopening the game", len(r.all()), 2)
}

func TestStaffCanBillAnUnbilledGame(t *testing.T) {
	r := newRig(t)
	r.see(fc)
	r.run(10*minute, fc)
	r.s.End(r.cur().ID, 0)
	r.run(minute, fc)
	_, err := r.s.Open(OpenOpts{ConsoleID: 1, Mode: "auto", Controllers: 2})
	r.ok(err)
	r.run(5*minute, fc)
	r.between("minutes", r.cur().Minutes, 5, 6)
}

func TestTimeLimitWarnsThenEndsAndRests(t *testing.T) {
	r := newRig(t)
	_, err := r.s.Open(OpenOpts{ConsoleID: 1, Mode: "auto", LimitMinutes: 30, Controllers: 2})
	r.ok(err)
	r.see(fc)
	for r.run(3000, fc); len(r.slept) == 0; r.run(3000, fc) {
	}
	r.run(minute, rest)
	r.eq("alerts", len(r.alerts), 2)
	r.eq("first", r.alerts[0], "ending-soon")
	r.eq("second", r.alerts[1], "time-up")
	r.eq("slept once", len(r.slept), 1)
	s := r.all()[0]
	r.eq("minutes", s.Minutes, int64(30))
	r.eq("total", s.Total, int64(300))
}

func TestTimeLimitAlertOnly(t *testing.T) {
	r := newRig(t)
	r.db.SetSetting("limit_action", "alert")
	r.s.Open(OpenOpts{ConsoleID: 1, Mode: "auto", LimitMinutes: 10, Controllers: 2})
	r.see(fc)
	r.run(15*minute, fc)
	r.eq("slept", len(r.slept), 0)
	r.between("minutes", r.cur().Minutes, 15, 16)
}

func TestWaitingSessionExpiresUnused(t *testing.T) {
	r := newRig(t)
	r.s.Open(OpenOpts{ConsoleID: 1, Mode: "auto", Controllers: 2})
	r.run(5*minute, home)
	r.eq("state", r.cur().State, "waiting")
	r.eq("total", r.cur().Total, int64(0))
	r.run(12*minute, home)
	r.eq("count", len(r.all()), 0)
}

func TestWaitingSessionWithPrepaidMoneyStays(t *testing.T) {
	r := newRig(t)
	s, err := r.s.Open(OpenOpts{ConsoleID: 1, Mode: "auto", LimitMinutes: 60, Controllers: 2, Prepaid: 600})
	r.ok(err)
	r.run(20*minute, home)
	r.eq("same", r.cur().ID, s.ID)
}

func TestPauseStopsTheClock(t *testing.T) {
	r := newRig(t)
	r.see(fc)
	r.run(10*minute, fc)
	r.ok(r.s.Pause(r.cur().ID, 0))
	r.run(20*minute, fc)
	r.between("paused", r.cur().Minutes, 10, 11)
	r.ok(r.s.Resume(r.cur().ID, 0))
	r.run(5*minute, fc)
	r.between("resumed", r.cur().Minutes, 15, 16)
}

func TestManualSessionNeedsNoDetection(t *testing.T) {
	r := newRig(t)
	r.s.Open(OpenOpts{ConsoleID: 1, Mode: "manual", Controllers: 2})
	r.run(20*minute, nil)
	s, err := r.s.End(r.cur().ID, 0)
	r.ok(err)
	r.eq("total", s.Total, int64(200))
}

func TestIdleConsoleRests(t *testing.T) {
	r := newRig(t)
	r.db.SetSetting("idle_rest_minutes", "10")
	r.run(11*minute, home)
	r.eq("slept", len(r.slept), 1)
}

func (r *rig) ended() int64 {
	s, err := r.s.Open(OpenOpts{ConsoleID: 1, Mode: "manual", Controllers: 2})
	r.ok(err)
	r.now += 30 * minute
	_, err = r.s.End(s.ID, 0)
	r.ok(err)
	return s.ID
}

func TestPayingTwiceRecordsOnePayment(t *testing.T) {
	r := newRig(t)
	id := r.ended()
	r.ok(r.s.Pay(id, 0, 0))
	if r.s.Pay(id, 0, 0) == nil {
		t.Fatal("second pay accepted")
	}
	r.eq("cash", r.cash(), int64(300))
}

func TestDiscount(t *testing.T) {
	r := newRig(t)
	id := r.ended()
	if r.s.Pay(id, 301, 0) == nil || r.s.Pay(id, -5, 0) == nil {
		t.Fatal("bad discount accepted")
	}
	r.ok(r.s.Pay(id, 50, 0))
	r.eq("cash", r.cash(), int64(250))
}

func TestPrepaidIsSettledAtTheEnd(t *testing.T) {
	r := newRig(t)
	s, _ := r.s.Open(OpenOpts{ConsoleID: 1, Mode: "manual", LimitMinutes: 60, Controllers: 2, Prepaid: 600})
	r.now += 30 * minute
	e, _ := r.s.End(s.ID, 0)
	r.eq("due", e.Due, int64(-300))
	r.ok(r.s.Pay(s.ID, 0, 0))
	r.eq("cash", r.cash(), int64(300))
}

func TestRefundReturnsMoneyAndKeepsTheRecord(t *testing.T) {
	r := newRig(t)
	id := r.ended()
	r.ok(r.s.Pay(id, 0, 0))
	r.ok(r.s.Refund(id, 0))
	r.eq("cash", r.cash(), int64(0))
	r.eq("status", r.all()[0].Status, "refunded")
}

func TestCancelReturnsPrepaidMoney(t *testing.T) {
	r := newRig(t)
	s, _ := r.s.Open(OpenOpts{ConsoleID: 1, Mode: "manual", Controllers: 2, Prepaid: 500})
	r.ok(r.s.Cancel(s.ID, 0))
	r.eq("cash", r.cash(), int64(0))
	r.eq("open", r.cur() == nil, true)
}

func TestControllersChangePricesEachPart(t *testing.T) {
	r := newRig(t)
	r.db.MustExec(`UPDATE rates SET extra_per_hour=120`)
	s, _ := r.s.Open(OpenOpts{ConsoleID: 1, Mode: "manual", Controllers: 2})
	r.now += 30 * minute
	r.ok(r.s.SetControllers(s.ID, 4, 0))
	r.now += 30 * minute
	r.eq("total", r.cur().Total, int64(720))
}

func TestSecondOpenIsRefused(t *testing.T) {
	r := newRig(t)
	r.s.Open(OpenOpts{ConsoleID: 1, Mode: "manual", Controllers: 2})
	if _, err := r.s.Open(OpenOpts{ConsoleID: 1, Mode: "manual", Controllers: 2}); err == nil {
		t.Fatal("two open sessions")
	}
}
