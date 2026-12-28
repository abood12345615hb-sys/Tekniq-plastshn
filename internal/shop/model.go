// Package shop is the heart of the system: it turns what the consoles report into
// billed sessions, and lets staff act on them.
package shop

import (
	"sync"

	"psshop/internal/billing"
	"psshop/internal/store"
)

// UserError carries a message meant for the person at the counter.
type UserError string

func (e UserError) Error() string { return string(e) }

const (
	errGone       = UserError("هذه الجلسة لم تعد موجودة")
	errNotOpen    = UserError("هذه الجلسة منتهية")
	errNoConsole  = UserError("هذا الجهاز غير موجود")
	errHasSession = UserError("على هذا الجهاز جلسة مفتوحة")
	errPaid       = UserError("هذه الجلسة مدفوعة")
	errControl    = UserError("عدد أيدي التحكم من 1 إلى 8")
	errAmount     = UserError("المبلغ غير صحيح")
	errDiscount   = UserError("الخصم يجب أن يكون بين صفر وقيمة الحساب")
)

// Obs is one confirmed reply from a console. A nil *Obs means no reply.
type Obs struct {
	Awake     bool
	TitleID   string
	TitleName string
}

type Segment struct {
	ID int64 `json:"id"`
	billing.Seg
	LastSeenAt int64  `json:"-"`
	TitleID    string `json:"-"`
	TitleName  string `json:"titleName"`
}

// Session is what the UI sees. State refines an open session:
// waiting (no play yet), playing, grace (left the game), paused.
type Session struct {
	ID           int64        `json:"id"`
	ConsoleID    int64        `json:"consoleId"`
	ConsoleName  string       `json:"consoleName"`
	Mode         string       `json:"mode"`
	Status       string       `json:"status"`
	State        string       `json:"state"`
	OpenedAt     int64        `json:"openedAt"`
	EndedAt      *int64       `json:"endedAt"`
	LimitMinutes *int64       `json:"limitMinutes"`
	Controllers  int64        `json:"controllers"`
	Rate         billing.Rate `json:"rate"`
	Segments     []Segment    `json:"segments"`
	Minutes      int64        `json:"minutes"`
	Total        int64        `json:"total"`
	Discount     int64        `json:"discount"`
	Paid         int64        `json:"paid"`
	Due          int64        `json:"due"`
	GraceUntil   int64        `json:"graceUntil,omitempty"`
	// Frozen: the console stopped answering, so time runs only to CountedTo.
	Frozen    bool   `json:"frozen"`
	CountedTo int64  `json:"countedTo"`
	UserName  string `json:"userName"`
	warned    int64
	paused    bool
}

func (s *Session) segs() []billing.Seg {
	out := make([]billing.Seg, len(s.Segments))
	for i, x := range s.Segments {
		out[i] = x.Seg
	}
	return out
}

func (s *Session) running() *Segment {
	if n := len(s.Segments); n > 0 && s.Segments[n-1].EndedAt == nil {
		return &s.Segments[n-1]
	}
	return nil
}

// Command is the last order sent to a console, shown on its card.
type Command struct {
	Kind  string `json:"kind"`  // wake | rest
	State string `json:"state"` // running | failed
	Error string `json:"error,omitempty"`
}

type Console struct {
	ID        int64    `json:"id"`
	Name      string   `json:"name"`
	Type      string   `json:"type"`
	IP        string   `json:"ip"`
	HostID    string   `json:"hostId"`
	RateID    int64    `json:"rateId"`
	RateName  string   `json:"rateName"`
	Position  int64    `json:"position"`
	Paired    bool     `json:"paired"`
	Power     string   `json:"power"` // awake | rest | offline | unknown
	TitleName string   `json:"titleName"`
	TitleID   string   `json:"titleId"`
	Playing   bool     `json:"playing"`  // a billable game is open
	Unbilled  bool     `json:"unbilled"` // ... but its session was ended by staff
	LastSeen  int64    `json:"lastSeen"`
	Command   *Command `json:"command"`
	Session   *Session `json:"session"`
}

type live struct {
	power     string
	titleID   string
	titleName string
	billable  bool
	lastSeen  int64
	misses    int
	blanks    int
	blankAt   int64
	idleSince int64
	command   *Command
}

type Shop struct {
	mu   sync.Mutex
	db   *store.Store
	now  func() int64
	live map[int64]*live

	// Hooks. They are called with the lock held and must not call back into Shop synchronously.
	OnRest   func(consoleID int64)
	OnAlert  func(consoleID int64, kind string)
	OnChange func()
}

func New(db *store.Store, now func() int64) *Shop {
	return &Shop{
		db: db, now: now, live: map[int64]*live{},
		OnRest: func(int64) {}, OnAlert: func(int64, string) {}, OnChange: func() {},
	}
}

// Do runs f with exclusive access to the database, then announces a change.
func (s *Shop) Do(f func(db *store.Store) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	err := s.db.Tx(func() error { return f(s.db) })
	if err == nil {
		s.OnChange()
	}
	return err
}

// Read is Do without a transaction or a change notice.
func (s *Shop) Read(f func(db *store.Store)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f(s.db)
}

// Swap replaces the database, for restoring a backup.
func (s *Shop) Swap(f func(old *store.Store) (*store.Store, error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	db, err := f(s.db)
	if db != nil {
		s.db = db
		s.live = map[int64]*live{}
	}
	s.OnChange()
	return err
}

func (s *Shop) liveOf(id int64) *live {
	l := s.live[id]
	if l == nil {
		l = &live{power: "unknown"}
		s.live[id] = l
	}
	return l
}

func (s *Shop) Event(kind string, consoleID, sessionID, userID int64, detail string) {
	s.db.MustExec(`INSERT INTO events(at,type,console_id,session_id,user_id,detail) VALUES(?,?,nullif(?,0),nullif(?,0),nullif(?,0),?)`,
		s.now(), kind, consoleID, sessionID, userID, detail)
}
