//go:build android || cgosqlite

package store

// Android kills programs that use system calls outside its list, and the pure Go SQLite does.
// Built with the NDK, the C library goes through Android's own libc instead.
// The cgosqlite tag runs the tests against this driver on a computer.
import _ "github.com/mattn/go-sqlite3"

const (
	driver  = "sqlite3"
	options = "?_busy_timeout=5000&_foreign_keys=1&_journal_mode=WAL&_synchronous=FULL"
)
