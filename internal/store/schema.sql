CREATE TABLE rates (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL,
  price_per_hour INTEGER NOT NULL CHECK (price_per_hour >= 0),
  included_controllers INTEGER NOT NULL DEFAULT 2 CHECK (included_controllers >= 1),
  extra_per_hour INTEGER NOT NULL DEFAULT 0 CHECK (extra_per_hour >= 0),
  min_charge INTEGER NOT NULL DEFAULT 0 CHECK (min_charge >= 0),
  round_to INTEGER NOT NULL DEFAULT 1 CHECK (round_to >= 1)
);
INSERT INTO rates(id, name, price_per_hour, round_to) VALUES (1, 'PS4', 600, 1);

CREATE TABLE psn_accounts (
  id INTEGER PRIMARY KEY,
  label TEXT NOT NULL,
  secret BLOB NOT NULL,
  created_at INTEGER NOT NULL
);

CREATE TABLE consoles (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL,
  type TEXT NOT NULL CHECK (type IN ('PS4','PS5')),
  ip TEXT NOT NULL,
  host_id TEXT,
  rate_id INTEGER NOT NULL REFERENCES rates(id),
  position INTEGER NOT NULL,
  credentials BLOB,
  paired_at INTEGER,
  hold_title TEXT NOT NULL DEFAULT '',
  active INTEGER NOT NULL DEFAULT 1,
  created_at INTEGER NOT NULL
);
CREATE UNIQUE INDEX consoles_host ON consoles(host_id) WHERE active = 1 AND host_id IS NOT NULL;

CREATE TABLE users (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL UNIQUE,
  role TEXT NOT NULL CHECK (role IN ('manager','staff')),
  pin_hash TEXT NOT NULL,
  active INTEGER NOT NULL DEFAULT 1,
  created_at INTEGER NOT NULL
);
CREATE TABLE logins (
  token_hash TEXT PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES users(id),
  expires_at INTEGER NOT NULL
);

CREATE TABLE sessions (
  id INTEGER PRIMARY KEY,
  console_id INTEGER NOT NULL REFERENCES consoles(id),
  mode TEXT NOT NULL CHECK (mode IN ('auto','manual')),
  status TEXT NOT NULL CHECK (status IN ('open','ended','paid','refunded','cancelled')),
  opened_at INTEGER NOT NULL,
  ended_at INTEGER,
  paused INTEGER NOT NULL DEFAULT 0,
  limit_minutes INTEGER CHECK (limit_minutes > 0),
  warned INTEGER NOT NULL DEFAULT 0,
  controllers INTEGER NOT NULL CHECK (controllers BETWEEN 1 AND 8),
  rate_json TEXT NOT NULL,
  minutes INTEGER NOT NULL DEFAULT 0,
  total INTEGER NOT NULL DEFAULT 0,
  discount INTEGER NOT NULL DEFAULT 0 CHECK (discount >= 0),
  user_id INTEGER REFERENCES users(id)
);
CREATE UNIQUE INDEX sessions_one_open ON sessions(console_id) WHERE status = 'open';
CREATE INDEX sessions_ended ON sessions(ended_at);
CREATE TRIGGER sessions_paid_locked BEFORE UPDATE ON sessions
WHEN OLD.status IN ('paid','refunded') AND NOT (OLD.status = 'paid' AND NEW.status = 'refunded' AND NEW.total = OLD.total AND NEW.discount = OLD.discount)
BEGIN SELECT RAISE(ABORT, 'a paid session cannot change'); END;

CREATE TABLE segments (
  id INTEGER PRIMARY KEY,
  session_id INTEGER NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
  started_at INTEGER NOT NULL,
  ended_at INTEGER,
  last_seen_at INTEGER NOT NULL,
  controllers INTEGER NOT NULL,
  title_id TEXT NOT NULL DEFAULT '',
  title_name TEXT NOT NULL DEFAULT ''
);
CREATE INDEX segments_session ON segments(session_id);
CREATE UNIQUE INDEX segments_one_open ON segments(session_id) WHERE ended_at IS NULL;

CREATE TABLE payments (
  id INTEGER PRIMARY KEY,
  session_id INTEGER NOT NULL REFERENCES sessions(id),
  kind TEXT NOT NULL CHECK (kind IN ('prepaid','final','refund')),
  amount INTEGER NOT NULL,
  paid_at INTEGER NOT NULL,
  user_id INTEGER REFERENCES users(id)
);
CREATE INDEX payments_at ON payments(paid_at);
CREATE INDEX payments_session ON payments(session_id);

CREATE TABLE titles (
  title_id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  billable INTEGER NOT NULL,
  seen_at INTEGER NOT NULL
);

CREATE TABLE events (
  id INTEGER PRIMARY KEY,
  at INTEGER NOT NULL,
  type TEXT NOT NULL,
  console_id INTEGER,
  session_id INTEGER,
  user_id INTEGER,
  detail TEXT NOT NULL DEFAULT ''
);
CREATE INDEX events_at ON events(at);

CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
