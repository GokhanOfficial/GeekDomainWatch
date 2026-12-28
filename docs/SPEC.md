# GeekDomainWatch — Technical Specification & API Contract

## 1. Overview
**GeekDomainWatch** is a self-hosted, multi-user domain registration & SSL certificate expiration monitoring web service packaged as a single static Go binary with an embedded SPA frontend and SQLite (WAL) persistence.

### Core Principles
- **Central Auth (Ory Kratos):** No local passwords or custom login forms. Browser sessions authenticate via the `ory_kratos_session` cookie validated against Ory Kratos `/sessions/whoami`. Unauthenticated users redirect to central login (`AUTH_LOGIN_URL?return_to=...`), AAL2 prompts redirect with `&aal=aal2`, and account security links to `AUTH_SETTINGS_URL`.
- **Dynamic Admin Authority:** Admin status is evaluated exclusively from Ory Kratos (`identity.metadata_public.role == ADMIN_ROLE_NAME`, with optional verified `ADMIN_EMAILS` fallback). It is never editable in the app database.
- **Web-First Management:** Every user manages their own domains, optional SSL targets, custom notification threshold days (separately for Domain and SSL), Telegram account linking, and email alerts exclusively from the Web UI.
- **Notifier-Only Telegram Bot (Admin-Managed):** The Telegram bot token is configured and managed by the Admin in the Admin Panel (stored encrypted at rest). The bot does NOT provide domain CRUD or settings menus — it ONLY handles one-time deep-link account binding (`/start link_<token>`) and delivers alert messages.
- **Email Alerts (Admin-Managed SMTP):** SMTP configuration (supporting SMTPS 465 / STARTTLS 587 / None, compatible with Stalwart and external providers) is managed by the Admin in the Admin Panel (password encrypted at rest). Users can receive alerts on their verified Kratos email or verify a custom notification email address.
- **Defense in Depth:** Unified SSRF IPv4/IPv6 private-range dialer guard across RDAP, WHOIS (including referrals), and TLS; CSRF + Origin/Sec-Fetch-Site verification; trusted-proxy-only `X-Real-IP`; secret masking in logs and responses; `CGO_ENABLED=0` static distroless container (`read_only: true`, non-root).

---

## 2. Technology & Package Structure

- **Module:** `github.com/GokhanOfficial/GeekDomainWatch`
- **Go Version:** `1.24` (`CGO_ENABLED=0`)
- **HTTP Router:** `github.com/go-chi/chi/v5` (or Go 1.24 stdlib `http.ServeMux` / `chi/v5`)
- **Database:** SQLite WAL via `modernc.org/sqlite`
- **Core Packages:**
  - `cmd/geekdomainwatch/main.go` — CLI entrypoint: `serve` (default), `healthcheck`, `backup <dest>`, `check <host>`
  - `internal/config` — Environment parsing, defaults, validation, HKDF key derivation
  - `internal/crypto` — AES-256-GCM encryption/decryption for secrets at rest + SHA-256 token hashing + constant-time comparisons
  - `internal/db` — SQLite WAL connection, embedded versioned SQL migrations, CRUD/outbox/heartbeat/backup/prune repository
  - `internal/kratos` — Ory Kratos `/sessions/whoami` client + 20s SHA-256 cookie cache + `singleflight` + `Invalidate` + `revoked` window
  - `internal/auth` — Session middleware, `RequireAuth`, `RequireAdmin`, CSRF (`HMAC-SHA256(csrfKey, sessionID)` + `Origin`/`Sec-Fetch-Site`), trusted `X-Real-IP` extraction, rate limiter
  - `internal/ssrf` — Strict IPv4/IPv6 public-IP validation & custom `DialContext` + safe HTTP transport
  - `internal/domain` — URL/host normalization, IDN punycode (`golang.org/x/net/idna`), ICANN PSL (`golang.org/x/net/publicsuffix`), subdomain validation, threshold day normalization
  - `internal/checker` — Direct IANA RDAP bootstrap (`data.iana.org/rdap/dns.json` 24h cache + direct `.ch`/`.li` RDAP + per-host `Retry-After` backoff) → WHOIS (IANA discovery + TTL cache + multi-IP failover + thin-WHOIS referral + cached registrar handle lookup + ccTLD date/registrar/withheld parsers) & SSL (`tls` `InsecureSkipVerify` for inspection + `x509.Verify` for `chain_trusted` + SAN/CN wildcard check + custom port + IPv4/IPv6 non-starving dial)
  - `internal/notify` — Threshold catch-up planner (`select_thresholds`, `expiry_day` dedup, channel-isolated outbox), HTML/text digest formatters
  - `internal/telegram` — Dynamic `BotManager` (hot-reload from DB config, `getMe`, long-polling `/start link_<token>` handler, non-link redirect reply, `sendMessage` chunking, 403 blocked / 429 retry_after, token redaction)
  - `internal/email` — SMTP sender (`smtps` 465 / `starttls` 587 / `none`), multipart HTML+text digest & verification emails, admin test email
  - `internal/worker` — Concurrent async worker pool (prioritized manual check queue, scheduled domain/SSL checks, notification planning, outbox dispatch, daily pruning, heartbeat updates)
  - `internal/server` — REST API handlers (`/livez`, `/healthz`, `/api/v1/*`), security headers, SPA static serving
  - `internal/webui` — `go:embed` wrapper for `web/dist` (includes minimal placeholder `index.html` until frontend build)

---

## 3. Configuration (Environment Variables)

| Variable | Default | Notes |
|---|---|---|
| `HTTP_ADDR` | `:8080` | HTTP listen address |
| `APP_PUBLIC_URL` | `http://localhost:8080` | Canonical external URL (no trailing slash); used in links & Origin checks |
| `DATA_DIR` | `/data` | Base directory for SQLite DB |
| `DB_PATH` | `$DATA_DIR/geekdomainwatch.db` | Explicit SQLite path override |
| `APP_ENCRYPTION_KEY` | *(required for `serve`)* | 32-byte key (base64 or 64-char hex). Used for AES-256-GCM DB secrets & HKDF-derived CSRF key |
| `KRATOS_PUBLIC_URL` | `https://id.example.com` | External Kratos URL (used for logout flow info if needed) |
| `KRATOS_INTERNAL_URL` | `http://ory-kratos:4433` | Internal Kratos URL for `/sessions/whoami` |
| `AUTH_LOGIN_URL` | `https://auth.example.com/login` | Central portal login URL (`?return_to=...`, `&aal=aal2`) |
| `AUTH_SETTINGS_URL` | `https://auth.example.com/settings` | Central portal account security settings URL |
| `ADMIN_ROLE_NAME` | `admin` | Required `identity.metadata_public.role` value |
| `ADMIN_EMAILS` | *(empty)* | Optional comma-separated verified emails granted admin fallback |
| `TRUSTED_PROXY_CIDRS` | `127.0.0.1/32,::1/128,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16` | Peers allowed to supply `X-Real-IP` |
| `WORKER_CONCURRENCY` | `4` | Concurrent check goroutines (`1..32`) |
| `HEALTH_MAX_AGE_SECS` | `300` | Max heartbeat age before `/healthz` & `healthcheck` fail (min `60`) |
| `TELEGRAM_API_BASE` | `https://api.telegram.org` | Overridable in tests |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` (`log/slog` JSON/text) |

---

## 4. Database Schema (SQLite WAL — Migration `0001_init.sql`)

PRAGMAs on open: `journal_mode=WAL`, `synchronous=NORMAL`, `foreign_keys=ON`, `busy_timeout=5000`.

### Tables
1. **`users`**
   - `kratos_id TEXT PRIMARY KEY`
   - `kratos_email TEXT NOT NULL DEFAULT ''`
   - `kratos_email_verified INTEGER NOT NULL DEFAULT 0`
   - `display_name TEXT NOT NULL DEFAULT ''`
   - `timezone TEXT NOT NULL DEFAULT 'UTC'` (validated IANA TZ)
   - `locale TEXT NOT NULL DEFAULT 'tr'` (`tr` | `en`)
   - `domain_limit_override INTEGER` (nullable; overrides global limit)
   - `target_limit_override INTEGER` (nullable; overrides global limit)
   - `disabled_at INTEGER` (nullable unix timestamp; blocks non-admin app access)
   - `created_at INTEGER NOT NULL`
   - `last_seen_at INTEGER NOT NULL`

2. **`user_notification_settings`**
   - `user_id TEXT PRIMARY KEY REFERENCES users(kratos_id) ON DELETE CASCADE`
   - `telegram_enabled INTEGER NOT NULL DEFAULT 0`
   - `telegram_chat_id INTEGER UNIQUE` (nullable; 1 Telegram chat → at most 1 user)
   - `telegram_username TEXT NOT NULL DEFAULT ''`
   - `telegram_linked_at INTEGER`
   - `telegram_blocked INTEGER NOT NULL DEFAULT 0`
   - `email_enabled INTEGER NOT NULL DEFAULT 0`
   - `email_mode TEXT NOT NULL DEFAULT 'kratos'` (`kratos` | `custom`)
   - `custom_email TEXT NOT NULL DEFAULT ''`
   - `custom_email_verified_at INTEGER`
   - `default_domain_days_json TEXT NOT NULL DEFAULT '[90,30,14,7,3,1]'`
   - `default_ssl_days_json TEXT NOT NULL DEFAULT '[30,14,7,3,1]'`
   - `updated_at INTEGER NOT NULL`

3. **`verification_tokens`**
   - `id INTEGER PRIMARY KEY AUTOINCREMENT`
   - `user_id TEXT NOT NULL REFERENCES users(kratos_id) ON DELETE CASCADE`
   - `purpose TEXT NOT NULL` (`telegram_link` | `email_verify`)
   - `token_hash TEXT NOT NULL UNIQUE` (hex SHA-256)
   - `payload TEXT NOT NULL DEFAULT ''` (e.g. target custom email address)
   - `expires_at INTEGER NOT NULL`
   - `consumed_at INTEGER`
   - `created_at INTEGER NOT NULL`
   - Index: `idx_verification_tokens_user_purpose(user_id, purpose)`

4. **`domains`**
   - `id INTEGER PRIMARY KEY AUTOINCREMENT`
   - `user_id TEXT NOT NULL REFERENCES users(kratos_id) ON DELETE CASCADE`
   - `name TEXT NOT NULL` (normalized registrable ASCII/punycode domain)
   - `registrar TEXT NOT NULL DEFAULT ''`
   - `expires_at INTEGER` (nullable unix timestamp)
   - `expiry_source TEXT NOT NULL DEFAULT ''` (`rdap` | `whois` | `psl` | `''`)
   - `last_checked_at INTEGER`
   - `next_check_at INTEGER NOT NULL`
   - `fail_count INTEGER NOT NULL DEFAULT 0`
   - `last_error TEXT NOT NULL DEFAULT ''` (normalized error code)
   - `notify_paused INTEGER NOT NULL DEFAULT 0`
   - `custom_domain_days_json TEXT` (nullable; null = inherit user default)
   - `custom_ssl_days_json TEXT` (nullable; null = inherit user default)
   - `notes TEXT NOT NULL DEFAULT ''` (max 500 chars)
   - `manual_registrar TEXT`, `manual_expiry_date TEXT` (nullable user overrides; `YYYY-MM-DD`)
   - `manual_expires_at INTEGER` (end of `manual_expiry_date` in the account's timezone; recomputed when that changes)
   - `created_at INTEGER NOT NULL`
   - `UNIQUE(user_id, name)`
   - Index: `idx_domains_due(next_check_at)`

5. **`ssl_targets`**
   - `id INTEGER PRIMARY KEY AUTOINCREMENT`
   - `domain_id INTEGER NOT NULL REFERENCES domains(id) ON DELETE CASCADE`
   - `host TEXT NOT NULL` (normalized ASCII/punycode host equal to domain or subdomain of domain)
   - `port INTEGER NOT NULL DEFAULT 443` (`1..=65535`)
   - `expires_at INTEGER` (nullable unix timestamp)
   - `issuer TEXT NOT NULL DEFAULT ''`
   - `cert_covers_host INTEGER` (nullable 0/1)
   - `chain_trusted INTEGER` (nullable 0/1)
   - `last_checked_at INTEGER`
   - `next_check_at INTEGER NOT NULL`
   - `fail_count INTEGER NOT NULL DEFAULT 0`
   - `last_error TEXT NOT NULL DEFAULT ''`
   - `created_at INTEGER NOT NULL`
   - `UNIQUE(domain_id, host, port)`
   - Index: `idx_ssl_targets_due(next_check_at)`

6. **`check_logs`**
   - `id INTEGER PRIMARY KEY AUTOINCREMENT`
   - `domain_id INTEGER NOT NULL REFERENCES domains(id) ON DELETE CASCADE`
   - `target_id INTEGER REFERENCES ssl_targets(id) ON DELETE CASCADE`
   - `kind TEXT NOT NULL` (`domain` | `ssl`)
   - `status TEXT NOT NULL` (`ok` | `error`)
   - `source TEXT NOT NULL DEFAULT ''` (`rdap` | `whois` | `psl` | `tls`)
   - `expires_at INTEGER`
   - `error_code TEXT NOT NULL DEFAULT ''`
   - `duration_ms INTEGER NOT NULL DEFAULT 0`
   - `checked_at INTEGER NOT NULL`
   - Index: `idx_check_logs_domain_checked(domain_id, checked_at DESC)`

7. **`notifications`** (channel-isolated durable outbox & delivery log)
   - `id INTEGER PRIMARY KEY AUTOINCREMENT`
   - `user_id TEXT NOT NULL REFERENCES users(kratos_id) ON DELETE CASCADE`
   - `domain_id INTEGER NOT NULL REFERENCES domains(id) ON DELETE CASCADE`
   - `target_id INTEGER REFERENCES ssl_targets(id) ON DELETE CASCADE`
   - `kind TEXT NOT NULL` (`domain` | `ssl`)
   - `channel TEXT NOT NULL` (`telegram` | `email`)
   - `subject_key TEXT NOT NULL` (`d:{domain_id}` or `t:{target_id}`)
   - `expiry_day TEXT NOT NULL` (`YYYY-MM-DD` UTC normalized date of `expires_at`, prevents duplicate alerts from RDAP↔WHOIS hour drift)
   - `expires_at INTEGER NOT NULL`
   - `threshold_days INTEGER NOT NULL` (`0` = expired, or `1..=365`)
   - `status TEXT NOT NULL` (`pending` | `sent` | `skipped` | `failed`)
   - `attempts INTEGER NOT NULL DEFAULT 0`
   - `next_attempt_at INTEGER NOT NULL`
   - `last_error TEXT NOT NULL DEFAULT ''`
   - `created_at INTEGER NOT NULL`
   - `sent_at INTEGER`
   - `UNIQUE(subject_key, expiry_day, threshold_days, channel)`
   - Indexes: `idx_notifications_due(status, next_attempt_at)`, `idx_notifications_user_created(user_id, created_at DESC)`

8. **`system_settings`** (singleton `id = 1` or key-value table)
   - `key TEXT PRIMARY KEY`
   - `value TEXT NOT NULL` (plaintext JSON/string for non-secrets; `enc:v1:<base64>` AES-256-GCM ciphertext for secrets)
   - `updated_at INTEGER NOT NULL`
   - Standard keys:
     - `telegram_enabled` (`"true"`/`"false"`)
     - `telegram_bot_token_enc` (encrypted)
     - `telegram_bot_username` (cached from `getMe`)
     - `telegram_bot_id` (cached from `getMe`)
     - `smtp_enabled` (`"true"`/`"false"`)
     - `smtp_host`, `smtp_port`, `smtp_tls_mode` (`smtps`|`starttls`|`none`), `smtp_username`, `smtp_password_enc` (encrypted), `smtp_from_address`, `smtp_from_name`
     - `default_domain_limit` (default `25`)
     - `default_target_limit` (default `20`)
     - `check_interval_hours` (default `24`)
     - `fail_retry_hours` (default `6`)

9. **`meta`**
   - `key TEXT PRIMARY KEY`, `value TEXT NOT NULL`
   - Keys: `bot_last_update_id`, `bot_processing_update_id`, `worker_heartbeat`, `bot_heartbeat`, `bot_last_error`.

---

## 5. Domain/SSL Checker & Worker Behavioral Rules

### Error Codes (Normalized)
`not_found`, `no_expiry`, `rate_limited`, `timeout`, `network`, `parse`, `tls`, `blocked`, `other`.

### Domain Lookup Flow
1. Normalize input (`domain.ParseInput`): strip scheme/userinfo/path/query/fragment/port/trailing dot, lowercase, IDN punycode (`idna.Lookup.ToASCII`), validate labels (`<=63`, total `<=253`, no leading/trailing `-`, reject IPv4/IPv6), resolve the registrable domain with the Public Suffix List (PSL) and require a recognized top-level domain. For private suffixes without a supported registry endpoint, skip RDAP and WHOIS, report source `psl` with null expiry and no error, and continue SSL monitoring.
2. **RDAP (Direct IANA Bootstrap `https://data.iana.org/rdap/dns.json` + Registry Overrides):** Resolve endpoints in order: zone-specific 2LD RDAP (CentralNic zones), RDAP-only registries (`.ch`/`.li`), IANA RFC 9224 bootstrap (cached 24h, 5m retry on failure, preserving last valid copy), and known unlisted official ccTLD RDAP endpoints (with WHOIS fallback on error; falling back to `https://rdap.org/domain/{domain}` only if bootstrap never loaded). 10s timeout, 1 MB response cap, SSRF-guarded HTTP transport (max 5 redirects, each hop SSRF-guarded), and per-host `Retry-After` cooldowns. Parse `events` (`expiration`/`expiry`, with `registrar expiration`/`soft expiration` fallback), `entities` (jCard and JSContact), and `redacted` / policy-withheld registries (`unpublished`).
3. **WHOIS Fallback:** Triggered whenever RDAP returns `NoExpiry`, `RateLimited` (429), `NotFound`, `Timeout`, `Network`, `Parse`, or `Other`.
   - Resolve TLD WHOIS host via `whois.iana.org:43` (cached in memory with 24h TTL, validated hostname).
   - Query port 43 over SSRF-guarded TCP (`connect=5s`, `rw=8s`, max 256 KB). If read times out before EOF, treat as `timeout` (never treat truncated partial read as `no_expiry`).
   - If registry response lacks an expiry field and contains `Registrar WHOIS Server:` / `Whois Server:` / `refer:` pointing to a different valid hostname, perform at most 1 SSRF-guarded referral hop.
   - Parse expiry with priority-ordered keys (normalizing TRABIS dot padding like `Expires on..............:`) and flexible date parser (`RFC3339`, `UTC`/`GMT`, `2028-Sep-13.`, `YYYY-MM-DD`, `YYYY.MM.DD`, `DD.MM.YYYY`, `DD-Mon-YYYY`, etc.).
   - For TRABIS, read `Organization Name` only within the `** Registrar:` section when the inline registrar is blank.
   - Detect text rate-limit (`limit exceeded`, `query rate exceeded`, `too many requests`, `try again later`, …) and not-found phrases. Not-found wins, and `%`/`#` comment lines count as a limit only if the reply has nothing else.

### SSL Lookup Flow
1. Resolve host IPs via SSRF guard (reject all private/reserved IPv4 & IPv6 CIDRs).
2. Dial `host:port` using a dual-stack strategy that gives IPv4 a fair budget even if IPv6 is unreachable (e.g., interleave IPv4/IPv6 or split per-attempt connect timeout 4s with total 12s, preferring IPv4 fallback if first IPv6 fails).
3. Perform TLS handshake with `ServerName: host`, `InsecureSkipVerify: true`, `MinVersion: tls.VersionTLS10` and full inspectable cipher suites (inspection only, no sensitive payload) so expired, self-signed, or legacy-TLS certs still yield `not_after`, `issuer`, and `cert_covers_host` (SAN `DNSNames` with single-level wildcard `*.example.com` or Subject CN fallback if SAN is empty).
4. Separately verify trust chain (`leaf.Verify` with received intermediates against system roots) → `chain_trusted` (`true`/`false`).

### Worker Scheduling & Notification Planning
- **Concurrency:** `WORKER_CONCURRENCY` goroutines consuming prioritized manual checks + scheduled due checks. At most one registration job per TLD, one worker is kept free for SSL if there are several, and each job is limited to 60s.
- **Transient Error Preservation:** On error, preserve existing `expires_at`, `registrar`, `cert_covers_host`, `chain_trusted`; increment `fail_count`; record `last_error`; write `check_logs`.
- **Next Check Backoff:**
  - Success: `now + check_interval_hours*3600 + rand(0..3600)`
  - `not_found` / `no_expiry`: `+24h`
  - `rate_limited`: the announced `Retry-After` (at least 60s, plus jitter), `+12h` for an exhausted WHOIS quota
  - Other errors: fail 1 → `+1h`, fail 2 → `+clamp(fail_retry_hours, 1, 24)h`, fail 3+ → `+24h`
- **Expiry Renewal Cleanup:** When `new_expiry_day != old_expiry_day`, delete `pending` notifications for that `subject_key`.
- **Threshold Selection (`select_thresholds`):**
  - `remaining_days = ceil((expires_at - now) / 86400)` clamped to `>= 0`.
  - Candidate list = active thresholds (`1..=365`, plus `0` if `remaining_days == 0`).
  - For each enabled channel (`telegram` if `telegram_enabled && telegram_chat_id != NULL && !telegram_blocked`, `email` if `email_enabled && verifiedEmail != ""`):
    - Find already recorded thresholds for `(subject_key, channel)` within `abs(expires_at - expiry) < 2*86400` for domains (prevents duplicate alerts from timezone changes or RDAP↔WHOIS 1-day drift while keeping renewals distinct) and by exact `expiry_day` for SSL targets.
    - Among candidate thresholds with `remaining_days <= t` that are strictly smaller than the minimum already-recorded threshold (if any):
      - Insert the **smallest** such candidate as `pending`.
      - Insert any larger skipped candidates as `skipped` (catch-up without spam).
- **Outbox Dispatch Backoff:** `60s, 300s, 900s, 3600s, 21600s, 43200s`; mark `failed` if `expires_at + 7 days < now` or on permanent errors (`telegram 403 blocked` → sets `telegram_blocked = 1`).
- **Digest Batching:** Group pending notifications per `(user_id, channel)` so a user gets one clean digest per tick (split at 3800 bytes for Telegram HTML).

---

## 6. REST API Contract (`/api/v1`)

All JSON error responses use a uniform shape:
```json
{
  "error": "error_code",
  "message": "Human readable message",
  "details": {}
}
```
Common auth errors:
- `401` `{"error":"unauthorized","login_url":"https://auth.example.com/login?return_to=..."}`
- `403` `{"error":"aal2_required","login_url":"https://auth.example.com/login?return_to=...&aal=aal2"}`
- `403` `{"error":"account_disabled","message":"..."}`
- `403` `{"error":"forbidden","message":"..."}`
- `403` `{"error":"csrf_invalid","message":"..."}`
- `503` `{"error":"auth_unavailable","message":"..."}`

### Infrastructure Endpoints (Public, No Auth)
- `GET /livez` → `200 {"status":"ok"}`
- `GET /healthz` → verifies DB ping + `worker_heartbeat` freshness (`<= HEALTH_MAX_AGE_SECS`) → `200 {"status":"ok","worker_age_secs":12}` or `503`

### Auth & Profile Endpoints
- `GET /api/v1/me`
  - Returns current user profile, `is_admin`, `csrf_token`, `auth_urls` (`login_url`, `settings_url`), quota usage (`domain_count`, `domain_limit`, `target_limit`), and high-level channel capability (`telegram_bot_configured`, `telegram_bot_username`, `smtp_configured`).
- `POST /api/v1/auth/logout` (CSRF)
  - Invalidates Kratos session in local cache and returns `{"logout_url":"..."}` (obtained via Kratos `/self-service/logout/browser` forwarding session cookie, or fallback `KRATOS_PUBLIC_URL` browser logout URL).
- `PATCH /api/v1/me/preferences` (CSRF)
  - Body: `{"timezone":"Europe/Istanbul","locale":"tr"}`
- `DELETE /api/v1/me/data` (CSRF)
  - Body: `{"confirm":"DELETE"}` — deletes user's local rows (`ON DELETE CASCADE`) without touching Ory Kratos identity.

### Domain & SSL Endpoints (Authenticated User, Scoped to `user_id`)
- `GET /api/v1/domains`
  - Query params: `q` (search), `status` (`all`|`expiring`|`expired`|`error`|`paused`), `sort` (`expiry`|`name`|`created`), `page`, `page_size`.
  - Returns paginated domains including embedded `ssl_targets[]` summary, computed `remaining_days`, `effective_domain_days`, `effective_ssl_days`, and `summary` stats (`total_domains`, `expiring_soon`, `expired`, `ssl_issues`, `errors`).
- `POST /api/v1/domains` (CSRF, rate-limited)
  - Body: `{"input":"https://sub.example.com","monitor_ssl":true,"ssl_port":443,"notes":""}`
  - Also supports bulk add via `POST /api/v1/domains/bulk` (`{"inputs":["a.com","b.com"],"monitor_ssl":true}`) returning per-item `added`/`skipped`/`error`.
  - Enforces user's `domain_limit`. If `monitor_ssl=true`: adds apex domain target (and if user passed a subdomain like `app.example.com`, also adds `app.example.com`). Queues immediate check in worker pool.
  - Returns `201` with created domain + targets.
- `GET /api/v1/domains/{id}`
  - Returns full domain detail, all `ssl_targets[]`, effective & custom threshold days, recent `check_logs` (last 20), and recent `notifications` (last 20).
- `PATCH /api/v1/domains/{id}` (CSRF)
  - Body (partial): `{"notify_paused":false,"custom_domain_days":[90,30,7,1],"custom_ssl_days":null,"notes":"..."}` (`null` clears custom override to inherit user default; non-null array validates `1..=365`, unique, `1..=12` items). Updating thresholds cleans removed pending notifications.
- `DELETE /api/v1/domains/{id}` (CSRF) → `204`
- `POST /api/v1/domains/{id}/check` (CSRF)
  - Triggers immediate async check for domain + all SSL targets. 60s per-domain cooldown (`429` with `retry_after_secs`). While the registry is rate limited, only the SSL targets are queued. Returns `202 {"status":"queued"}`.
- `POST /api/v1/domains/{id}/targets` (CSRF)
  - Body: `{"host":"api.example.com","port":443}` — validates host is domain or subdomain of domain, enforces `target_limit`, inserts and queues immediate SSL check. Returns `201`.
- `DELETE /api/v1/domains/{id}/targets/{targetId}` (CSRF)
  - Deletes SSL target (0 targets allowed!). Returns `204`.
- `GET /api/v1/domains/{id}/logs`
  - Returns recent `check_logs` for the domain/targets.

### Notification Settings & History (Authenticated User)
- `GET /api/v1/settings/notifications`
  - Returns `telegram_enabled`, `telegram_linked`, `telegram_username`, `telegram_linked_at`, `telegram_blocked`, `telegram_bot_configured`, `telegram_bot_username`, `email_enabled`, `email_mode`, `kratos_email`, `kratos_email_verified`, `custom_email`, `custom_email_verified`, `smtp_configured`, `default_domain_days`, `default_ssl_days`.
- `PATCH /api/v1/settings/notifications` (CSRF)
  - Body: `{"telegram_enabled":true,"email_enabled":true,"email_mode":"kratos","default_domain_days":[90,30,14,7,3,1],"default_ssl_days":[30,14,7,3,1]}`.
  - Rejects enabling `telegram_enabled` if Telegram is not linked; rejects enabling `email_enabled` if selected mode has no verified email.
- `POST /api/v1/settings/telegram/link` (CSRF, rate-limited)
  - Requires Admin to have configured an active Telegram bot (`503` if unconfigured).
  - Generates cryptographically random 32-byte URL-safe token (10 min TTL), stores SHA-256 hash in `verification_tokens` (invalidating prior unconsumed link tokens for user), returns `{"deep_link":"https://t.me/<bot>?start=link_<token>","command":"/start link_<token>","bot_username":"...","expires_at":...}`.
- `DELETE /api/v1/settings/telegram` (CSRF)
  - Unlinks Telegram account (`telegram_chat_id=NULL`, `telegram_enabled=0`, `telegram_blocked=0`).
- `POST /api/v1/settings/telegram/test` (CSRF, rate-limited 1/60s)
  - Sends a test Telegram notification to user's linked chat.
- `POST /api/v1/settings/email/verify-request` (CSRF, rate-limited)
  - Body: `{"email":"alerts@example.com"}` — requires SMTP configured; generates 6-digit code + token (15 min TTL), sends verification email, returns `202 {"expires_at":...}`.
- `POST /api/v1/settings/email/verify-confirm` (CSRF, rate-limited)
  - Body: `{"code":"123456"}` — verifies code, sets `custom_email`, `custom_email_verified_at = now`, `email_mode = "custom"`.
- `POST /api/v1/settings/email/test` (CSRF, rate-limited 1/60s)
  - Sends a test email to user's currently active verified notification email.
- `GET /api/v1/notifications`
  - Query params: `channel`, `status`, `domain_id`, `page`, `page_size`. Returns user's notification history.

### Admin Endpoints (`/api/v1/admin/*`, `RequireAuth` + `RequireAdmin` + CSRF on mutations)
- `GET /api/v1/admin/settings/telegram`
  - Returns `enabled`, `has_token`, `token_masked` (e.g. `123456:***abcd`), `bot_username`, `bot_id`, `status` (`running`|`stopped`|`error`|`unconfigured`), `last_error`, `last_heartbeat`. Never returns plaintext token!
- `PUT /api/v1/admin/settings/telegram` (CSRF)
  - Body: `{"enabled":true,"bot_token":"..."}` (omitting `bot_token` or empty string keeps existing encrypted token; explicit `clear_token: true` removes it). Validates token format (`id:secret`), calls `getMe` when enabling/updating token, encrypts & saves, reloads `BotManager` live.
- `POST /api/v1/admin/settings/telegram/test` (CSRF)
  - Calls `getMe` against configured bot token and returns live status + `@username`.
- `GET /api/v1/admin/settings/smtp`
  - Returns `enabled`, `host`, `port`, `tls_mode`, `username`, `has_password`, `from_address`, `from_name`. Never returns plaintext password!
- `PUT /api/v1/admin/settings/smtp` (CSRF)
  - Body: `{"enabled":true,"host":"mail.example.com","port":465,"tls_mode":"smtps","username":"alerts@example.com","password":"...","from_address":"alerts@example.com","from_name":"GeekDomainWatch"}` (empty password keeps existing).
- `POST /api/v1/admin/settings/smtp/test` (CSRF)
  - Body: `{"to":"admin@example.com"}` — sends test email synchronously and returns detailed error if SMTP fails.
- `GET /api/v1/admin/settings/general` & `PUT /api/v1/admin/settings/general` (CSRF)
  - `default_domain_limit`, `default_target_limit`, `check_interval_hours`, `fail_retry_hours`.
- `GET /api/v1/admin/users`
  - Lists users with domain count, SSL target count, linked Telegram/Email status, `disabled_at`, limit overrides, `last_seen_at`.
- `PATCH /api/v1/admin/users/{kratosId}` (CSRF)
  - Body: `{"disabled":false,"domain_limit_override":50,"target_limit_override":null}` (admin cannot disable themselves).
- `GET /api/v1/admin/health`
  - Global stats: total users, active users, total domains, total SSL targets, pending/sent/failed notifications, worker heartbeat age, bot heartbeat age & status.
- `POST /api/v1/admin/notifications/retry-failed` (CSRF)
  - Resets recent failed notifications (`attempts < 10` and `expires_at + 7d > now`, excluding blocked users) back to `pending` for immediate retry.

---

## 7. Frontend Requirements (For Phase 4 — `claude-opus-5-6`)
- **Stack:** React 19 + Vite + TypeScript + Tailwind CSS (self-hosted fonts/assets, zero external CDN calls).
- **Build Target:** `web/dist` embedded into Go binary via `internal/webui/embed.go`.
- **Features:**
  - TR + EN i18n toggle, Light + Dark theme toggle (system preference default, persisted in `localStorage`).
  - Automatic Kratos redirect handling (`401` → `login_url`, `403 aal2_required` → `login_url` with `aal=aal2`, `503 auth_unavailable` → clean retry error screen).
  - Automatic `X-CSRF-Token` header attachment on all mutations from `/api/v1/me`.
  - Pages: Dashboard (summary cards, search/filter, urgency badges, single/bulk add modal), Domain Detail (RDAP/WHOIS card, SSL targets table with `SAN/CN` & `CA Trust` badges, custom thresholds, logs), Notification Settings (Telegram link card with QR + auto-polling status check, Email card with custom email verification modal, Domain & SSL threshold chip+custom editors), Notification History, Admin Panel (Telegram Bot, SMTP + test, Users/Quotas, System Health).
