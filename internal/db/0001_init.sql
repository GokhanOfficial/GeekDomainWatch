CREATE TABLE users (
  kratos_id TEXT PRIMARY KEY,
  kratos_email TEXT NOT NULL DEFAULT '',
  kratos_email_verified INTEGER NOT NULL DEFAULT 0,
  display_name TEXT NOT NULL DEFAULT '',
  timezone TEXT NOT NULL DEFAULT 'UTC',
  locale TEXT NOT NULL DEFAULT 'tr',
  domain_limit_override INTEGER,
  target_limit_override INTEGER,
  disabled_at INTEGER,
  created_at INTEGER NOT NULL,
  last_seen_at INTEGER NOT NULL
);

CREATE TABLE user_notification_settings (
  user_id TEXT PRIMARY KEY REFERENCES users(kratos_id) ON DELETE CASCADE,
  telegram_enabled INTEGER NOT NULL DEFAULT 0,
  telegram_chat_id INTEGER UNIQUE,
  telegram_username TEXT NOT NULL DEFAULT '',
  telegram_linked_at INTEGER,
  telegram_blocked INTEGER NOT NULL DEFAULT 0,
  email_enabled INTEGER NOT NULL DEFAULT 0,
  email_mode TEXT NOT NULL DEFAULT 'kratos',
  custom_email TEXT NOT NULL DEFAULT '',
  custom_email_verified_at INTEGER,
  default_domain_days_json TEXT NOT NULL DEFAULT '[90,30,14,7,3,1]',
  default_ssl_days_json TEXT NOT NULL DEFAULT '[30,14,7,3,1]',
  updated_at INTEGER NOT NULL
);

CREATE TABLE verification_tokens (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id TEXT NOT NULL REFERENCES users(kratos_id) ON DELETE CASCADE,
  purpose TEXT NOT NULL,
  token_hash TEXT NOT NULL UNIQUE,
  payload TEXT NOT NULL DEFAULT '',
  failed_attempts INTEGER NOT NULL DEFAULT 0,
  expires_at INTEGER NOT NULL,
  consumed_at INTEGER,
  created_at INTEGER NOT NULL
);

CREATE INDEX idx_verification_tokens_user_purpose ON verification_tokens(user_id, purpose);

CREATE TABLE domains (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id TEXT NOT NULL REFERENCES users(kratos_id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  registrar TEXT NOT NULL DEFAULT '',
  expires_at INTEGER,
  expiry_source TEXT NOT NULL DEFAULT '',
  last_checked_at INTEGER,
  next_check_at INTEGER NOT NULL,
  fail_count INTEGER NOT NULL DEFAULT 0,
  last_error TEXT NOT NULL DEFAULT '',
  notify_paused INTEGER NOT NULL DEFAULT 0,
  custom_domain_days_json TEXT,
  custom_ssl_days_json TEXT,
  notes TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  UNIQUE(user_id, name)
);

CREATE INDEX idx_domains_due ON domains(next_check_at);

CREATE TABLE ssl_targets (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  domain_id INTEGER NOT NULL REFERENCES domains(id) ON DELETE CASCADE,
  host TEXT NOT NULL,
  port INTEGER NOT NULL DEFAULT 443,
  expires_at INTEGER,
  issuer TEXT NOT NULL DEFAULT '',
  cert_covers_host INTEGER,
  chain_trusted INTEGER,
  last_checked_at INTEGER,
  next_check_at INTEGER NOT NULL,
  fail_count INTEGER NOT NULL DEFAULT 0,
  last_error TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  UNIQUE(domain_id, host, port)
);

CREATE INDEX idx_ssl_targets_due ON ssl_targets(next_check_at);

CREATE TABLE check_logs (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  domain_id INTEGER NOT NULL REFERENCES domains(id) ON DELETE CASCADE,
  target_id INTEGER REFERENCES ssl_targets(id) ON DELETE CASCADE,
  kind TEXT NOT NULL,
  status TEXT NOT NULL,
  source TEXT NOT NULL DEFAULT '',
  expires_at INTEGER,
  error_code TEXT NOT NULL DEFAULT '',
  duration_ms INTEGER NOT NULL DEFAULT 0,
  checked_at INTEGER NOT NULL
);

CREATE INDEX idx_check_logs_domain_checked ON check_logs(domain_id, checked_at DESC);

CREATE TABLE notifications (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id TEXT NOT NULL REFERENCES users(kratos_id) ON DELETE CASCADE,
  domain_id INTEGER NOT NULL REFERENCES domains(id) ON DELETE CASCADE,
  target_id INTEGER REFERENCES ssl_targets(id) ON DELETE CASCADE,
  kind TEXT NOT NULL,
  channel TEXT NOT NULL,
  subject_key TEXT NOT NULL,
  expiry_day TEXT NOT NULL,
  expires_at INTEGER NOT NULL,
  threshold_days INTEGER NOT NULL,
  status TEXT NOT NULL,
  attempts INTEGER NOT NULL DEFAULT 0,
  next_attempt_at INTEGER NOT NULL,
  last_error TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  sent_at INTEGER,
  UNIQUE(subject_key, expiry_day, threshold_days, channel)
);

CREATE INDEX idx_notifications_due ON notifications(status, next_attempt_at);

CREATE INDEX idx_notifications_user_created ON notifications(user_id, created_at DESC);

CREATE TABLE system_settings (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL,
  updated_at INTEGER NOT NULL
);

CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
INSERT INTO system_settings(key,value,updated_at) VALUES
 ('default_domain_limit','25',unixepoch()),('default_target_limit','20',unixepoch()),
 ('check_interval_hours','24',unixepoch()),('fail_retry_hours','6',unixepoch());
CREATE INDEX idx_domains_registry ON domains(name,last_checked_at DESC);
