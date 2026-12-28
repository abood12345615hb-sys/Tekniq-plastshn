// Package store owns the SQLite file: opening, schema, and small query helpers.
package store

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"
	"strconv"
)

//go:embed schema.sql
var schema string

const schemaVersion = 1

// Defaults for every setting the shop can change.
var Defaults = map[string]string{
	"shop_name":         "",
	"currency":          "ريال",
	"grace_minutes":     "3",
	"limit_action":      "rest", // rest | alert
	"idle_rest_minutes": "0",
	"day_start_hour":    "6",
	"backup_dir":        "",
}

// Store runs on one connection. Callers serialise access (shop.Shop holds the lock),
// so a transaction simply routes the helpers through tx.
type Store struct {
	db *sql.DB
	tx *sql.Tx
}

func Open(path string) (*Store, error) {
	db, err := sql.Open(driver, "file:"+path+options)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	var v int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		db.Close()
		return nil, err
	}
	switch {
	case v == 0:
		err = s.Tx(func() error {
			if _, err := s.Exec(schema); err != nil {
				return err
			}
			_, err := s.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, schemaVersion))
			return err
		})
	case v > schemaVersion:
		err = fmt.Errorf("database version %d is newer than this program", v)
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) Exec(q string, args ...any) (sql.Result, error) {
	if s.tx != nil {
		return s.tx.Exec(q, args...)
	}
	return s.db.Exec(q, args...)
}

// MustExec is for statements that can only fail when the disk or the schema is broken.
func (s *Store) MustExec(q string, args ...any) sql.Result {
	r, err := s.Exec(q, args...)
	if err != nil {
		panic(fmt.Errorf("store: %w", err))
	}
	return r
}

// Row scans the first row. found is false when there is none.
func (s *Store) Row(q string, args []any, dest ...any) (found bool) {
	var row *sql.Row
	if s.tx != nil {
		row = s.tx.QueryRow(q, args...)
	} else {
		row = s.db.QueryRow(q, args...)
	}
	switch err := row.Scan(dest...); err {
	case nil:
		return true
	case sql.ErrNoRows:
		return false
	default:
		panic(fmt.Errorf("store: %w", err))
	}
}

func (s *Store) Int(q string, args ...any) (n int64) {
	s.Row(q, args, &n)
	return n
}

// Each reads every row before returning, so f may run further queries only after Each ends.
func (s *Store) Each(q string, args []any, f func(scan func(...any))) {
	var rows *sql.Rows
	var err error
	if s.tx != nil {
		rows, err = s.tx.Query(q, args...)
	} else {
		rows, err = s.db.Query(q, args...)
	}
	if err != nil {
		panic(fmt.Errorf("store: %w", err))
	}
	defer rows.Close()
	for rows.Next() {
		f(func(dest ...any) {
			if err := rows.Scan(dest...); err != nil {
				panic(fmt.Errorf("store: %w", err))
			}
		})
	}
	if err := rows.Err(); err != nil {
		panic(fmt.Errorf("store: %w", err))
	}
}

func (s *Store) Tx(f func() error) (err error) {
	if s.tx != nil {
		return f()
	}
	tx, err := s.db.BeginTx(context.Background(), nil)
	if err != nil {
		return err
	}
	s.tx = tx
	done := false
	defer func() {
		s.tx = nil
		if !done {
			tx.Rollback()
		}
	}()
	if err := f(); err != nil {
		return err
	}
	done = true
	return tx.Commit()
}

func (s *Store) Setting(key string) string {
	var v string
	if s.Row(`SELECT value FROM settings WHERE key=?`, []any{key}, &v) {
		return v
	}
	return Defaults[key]
}

func (s *Store) SettingInt(key string) int64 {
	n, _ := strconv.ParseInt(s.Setting(key), 10, 64)
	return n
}

func (s *Store) SetSetting(key, value string) {
	s.MustExec(`INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
}

// CopyTo writes a consistent copy of the database to a new file.
func (s *Store) CopyTo(path string) error {
	_, err := s.Exec(`VACUUM INTO ?`, path)
	return err
}

// Check reports whether path is a healthy database written by this program.
func Check(path string) error {
	db, err := sql.Open(driver, "file:"+path+"?mode=ro")
	if err != nil {
		return err
	}
	defer db.Close()
	var result string
	if err := db.QueryRow(`PRAGMA integrity_check`).Scan(&result); err != nil || result != "ok" {
		return fmt.Errorf("damaged file: %v %s", err, result)
	}
	var v, tables int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		return err
	}
	db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name IN ('sessions','payments','consoles','users')`).Scan(&tables)
	if v < 1 || v > schemaVersion || tables != 4 {
		return fmt.Errorf("not a backup of this program")
	}
	return nil
}
