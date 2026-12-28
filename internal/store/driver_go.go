//go:build !android && !cgosqlite

package store

import _ "modernc.org/sqlite"

const (
	driver  = "sqlite"
	options = "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=synchronous(FULL)"
)
