package store

import (
	"errors"
	"strings"
	"testing"
)

const ins = `INSERT INTO sessions(console_id,mode,status,opened_at,controllers,rate_json) VALUES(1,'auto',?,0,2,'{}')`

func open(t *testing.T) *Store {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	s.MustExec(`INSERT INTO consoles(id,name,type,ip,rate_id,position,created_at) VALUES(1,'A','PS4','1.1.1.1',1,1,0)`)
	return s
}

func TestOneOpenSessionPerConsole(t *testing.T) {
	s := open(t)
	s.MustExec(ins, "open")
	if _, err := s.Exec(ins, "open"); err == nil || !strings.Contains(err.Error(), "UNIQUE") {
		t.Fatalf("want UNIQUE, got %v", err)
	}
	s.MustExec(ins, "ended")
}

func TestPaidSessionIsImmutable(t *testing.T) {
	s := open(t)
	s.MustExec(ins, "paid")
	if _, err := s.Exec(`UPDATE sessions SET total=5`); err == nil || !strings.Contains(err.Error(), "paid") {
		t.Fatalf("want refusal, got %v", err)
	}
	s.MustExec(`UPDATE sessions SET status='refunded'`)
}

func TestTxRollsBack(t *testing.T) {
	s := open(t)
	boom := errors.New("x")
	if err := s.Tx(func() error { s.MustExec(ins, "open"); return boom }); err != boom {
		t.Fatal(err)
	}
	if n := s.Int(`SELECT count(*) FROM sessions`); n != 0 {
		t.Fatalf("rows left: %d", n)
	}
}

func TestSettings(t *testing.T) {
	s := open(t)
	if s.SettingInt("grace_minutes") != 3 {
		t.Fatal("default grace")
	}
	s.SetSetting("grace_minutes", "5")
	if s.SettingInt("grace_minutes") != 5 {
		t.Fatal("changed grace")
	}
}
