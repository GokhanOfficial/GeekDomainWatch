# Frontend API Contract

This is the exact HTTP surface that `web/` calls. It refines [SPEC.md §6](SPEC.md) with the JSON shapes the UI needs.
The same types live in `web/src/types/api.ts`, the calls in `web/src/lib/api.ts`, and a working in-memory
implementation in `web/src/demo/backend.ts` (`npm run dev:demo`).

Items marked **(added)** are not in SPEC.md. The UI depends on them.

## Conventions

- Base path: `/api/v1`. Bodies are JSON in both directions. `204` answers have no body.
- **Timestamps are integers in Unix seconds.** Unknown values are `null`, never `0` or `""`.
- Booleans are JSON booleans. `cert_covers_host` and `chain_trusted` may also be `null` (not checked yet).
- `remaining_days` = `max(0, ceil((expires_at - now) / 86400))`, or `null` without a date. `0` means expired.
- Lists are never `null`; send `[]`.
- Mutations send `X-CSRF-Token` with the `csrf_token` from `GET /me`. The browser adds `Origin`. The client keeps
  fetch's default mode, because `Referrer-Policy: no-referrer` would otherwise turn `Origin` into `null`.
- Cookies are sent with `credentials: "same-origin"`.

### Paged lists

```json
{ "items": [], "page": 1, "page_size": 100, "total": 0 }
```

`page` starts at 1. `total` counts all rows that match the filters. **`GET /domains` must accept `page_size=100`**: the
dashboard loads every page, because the score, the timeline and the filter counts need the full list.

### Errors

```json
{ "error": "code", "message": "Human readable text", "details": {} }
```

| Status | `error` | UI behaviour |
|---|---|---|
| 401 | `unauthorized` + top-level `login_url` | Redirects to `login_url`, at most once a minute; then shows a button |
| 403 | `aal2_required` + top-level `login_url` | Same, and makes sure `aal=aal2` is in the URL |
| 403 | `account_disabled` | Suspended-account screen |
| 403 | `forbidden` | Error message |
| 403 | `csrf_invalid` | Reloads `/me` and retries once, only if `kratos_id` is unchanged |
| 503 | `auth_unavailable` | On `/me`: retry screen. Elsewhere: error message |
| 404 | `not_found` | "Not found" |
| 400 | `invalid_input` | Bad domain, host, port, email, days, time zone, notes or limits |
| 400 | `invalid_code` | Wrong or expired email code |
| 400 | `invalid_token` | Malformed bot token, or `getMe` refused it |
| 409 | `duplicate` | Domain or SSL target already exists |
| 409 | `quota_exceeded` | `domain_limit` or `target_limit` reached |
| 409 | `telegram_not_linked` | Test or enable without a linked chat |
| 409 | `email_not_verified` | Test or enable without a verified address |
| 409 | `cannot_disable_self` | Admin tried to suspend themselves |
| 429 | `rate_limited` | Shows a countdown. Send `details.retry_after_secs` (integer) |
| 502 | `smtp_failed`, `telegram_failed` | Shows `message` next to the error, so it must be redacted and safe to display |
| 503 | `telegram_not_configured`, `smtp_not_configured` | Error message |

Unknown codes fall back to `message`. Every endpoint except `/livez` and `/healthz` can return the auth errors.

`login_url` and `logout_url` must be absolute `http(s)` URLs. The client ignores any other scheme. `return_to` should be
`APP_PUBLIC_URL`; the client remembers the page and restores it after sign-in.

## Session and profile

### `GET /me` → 200

```json
{
  "kratos_id": "0d3c…",
  "kratos_email": "ops@example.com",
  "kratos_email_verified": true,
  "display_name": "Ops",
  "timezone": "Europe/Istanbul",
  "locale": "tr",
  "is_admin": false,
  "csrf_token": "hex",
  "auth_urls": {
    "login_url": "https://auth.example.com/login",
    "settings_url": "https://auth.example.com/settings"
  },
  "domain_count": 3,
  "domain_limit": 25,
  "target_limit": 20,
  "telegram_bot_configured": true,
  "telegram_bot_username": "example_watch_bot",
  "smtp_configured": true
}
```

- `target_limit` is per domain. Both limits are effective values (override, else default).
- `telegram_bot_configured` and `smtp_configured` mean **enabled and complete**, not just "a value is stored".
- Bot usernames are sent without `@`.

### `PATCH /me/preferences` → 200

Request and response: `{"timezone":"Europe/Istanbul","locale":"tr"}`. The client always sends both fields.

### `POST /auth/logout` → 200

`{"logout_url":"https://id.example.com/self-service/logout?token=…"}`

### `DELETE /me/data` → 204

Request: `{"confirm":"DELETE"}`. The next `GET /me` must create a fresh, empty profile.

## Domains

### Domain object

```json
{
  "id": 12,
  "name": "example.com",
  "registrar": "Example Registrar",
  "manual_expiry": null,
  "manual_registrar": null,
  "expires_at": 1830000000,
  "remaining_days": 86,
  "expiry_source": "rdap",
  "last_checked_at": 1822500000,
  "next_check_at": 1822586400,
  "fail_count": 0,
  "last_error": "",
  "notify_paused": false,
  "custom_domain_days": null,
  "custom_ssl_days": [14, 3],
  "effective_domain_days": [90, 30, 14, 7, 3, 1],
  "effective_ssl_days": [14, 3],
  "notes": "",
  "created_at": 1800000000,
  "ssl_targets": [
    {
      "id": 40,
      "host": "example.com",
      "port": 443,
      "expires_at": 1828000000,
      "remaining_days": 63,
      "issuer": "Let's Encrypt E6",
      "cert_covers_host": true,
      "chain_trusted": true,
      "last_checked_at": 1822500000,
      "fail_count": 0,
      "last_error": ""
    }
  ]
}
```

- `expiry_source`: `rdap`, `whois`, `psl`, `unpublished`, `manual` or `""`. `psl` marks private suffixes without a supported expiry lookup; `unpublished` marks registries that confirm registration without publishing an expiry date; `manual` marks a user-supplied expiry date (`manual_expiry` in `YYYY-MM-DD`). Both `psl` and `unpublished` carry a null expiry and no error. SSL targets remain independent.
- `manual_expiry` (`"YYYY-MM-DD"` or `null`) and `manual_registrar` (`string` or `null`) are per-user overrides. When set, they override `expires_at`/`remaining_days`/`expiry_source` and `registrar` respectively and never affect other users or the shared registry cache.
- `last_error`: `""` or one of `not_found`, `no_expiry`, `rate_limited`, `timeout`, `network`, `parse`, `tls`, `blocked`, `other`.
- `last_checked_at` **must change after every finished check, including a failed one**, on the domain and on each target.
  The UI detects the end of a check this way.
- Day lists are sorted from high to low.

### Endpoints

| Method and path | Request | Success |
|---|---|---|
| `GET /domains?q&status&sort&page&page_size` | – | 200, paged Domain list + `summary` |
| `POST /domains` | `{"input":"https://app.example.com","monitor_ssl":true,"ssl_port":443,"notes":""}` | 201, Domain |
| `POST /domains/bulk` | `{"inputs":["example.com"],"monitor_ssl":true,"ssl_port":443}` | 200, results |
| `GET /domains/{id}` | – | 200, Domain + `check_logs` + `notifications` |
| `PATCH /domains/{id}` | any of `manual_expiry`, `manual_registrar`, `notify_paused`, `custom_domain_days`, `custom_ssl_days`, `notes` | 200, Domain |
| `DELETE /domains/{id}` | – | 204 |
| `POST /domains/{id}/check` | – | 202 `{"status":"queued"}` |
| `POST /domains/{id}/targets` | `{"host":"api.example.com","port":443}` | 201, SSL target |
| `DELETE /domains/{id}/targets/{targetId}` | – | 204 |
| `GET /domains/{id}/logs` | – | 200 `{"items":[CheckLog]}` |

- **`PATCH`: an absent field and `null` differ.** Absent keeps the value; `null` clears the override. The client sends only changed fields.
- `summary`: `{"total_domains":0,"expiring_soon":0,"expired":0,"ssl_issues":0,"errors":0}`. The UI computes its own counts and does not read it yet.
- The dashboard only sends `sort=expiry`, `page` and `page_size`. Search and filters run in the browser.
- `ssl_port` on `/domains/bulk` is **(added)**; default 443.
- `/domains/bulk` accepts up to 100 inputs. Per-item failures never fail the request:

```json
{
  "results": [
    { "input": "https://example.com", "status": "added", "domain_id": 12, "name": "example.com" },
    { "input": "www.example.com", "status": "skipped", "error": "duplicate" },
    { "input": "bad_name", "status": "error", "error": "invalid_input" }
  ]
}
```

- `POST /domains/{id}/check` answers `429` within 60 seconds of the previous one. While the domain's `last_error` is `rate_limited`, only its SSL targets are queued and the domain's own timestamps stay unchanged; without SSL targets the answer is `429` until the registry may be asked again.
- The UI does not call `/domains/{id}/logs` yet; the detail response already carries the last 20 rows.

### CheckLog

```json
{
  "id": 900, "target_id": null, "kind": "domain", "status": "ok", "source": "rdap",
  "expires_at": 1830000000, "error_code": "", "duration_ms": 142, "checked_at": 1822500000
}
```

### Notification

Used in `GET /domains/{id}` and `GET /notifications`. `domain_name`, `target_host` and `target_port` are **(added)** joins.

```json
{
  "id": 77, "domain_id": 12, "domain_name": "example.com",
  "target_id": 40, "target_host": "example.com", "target_port": 443,
  "kind": "ssl", "channel": "telegram", "threshold_days": 14, "expires_at": 1828000000,
  "status": "sent", "attempts": 1, "last_error": "", "created_at": 1822500000, "sent_at": 1822500060
}
```

The three `target_*` fields are `null` for domain alerts. `last_error` is shown to the user, so it must be redacted.

## Notification settings

### `GET /settings/notifications` → 200

```json
{
  "telegram_enabled": true,
  "telegram_linked": true,
  "telegram_username": "ops_user",
  "telegram_linked_at": 1822000000,
  "telegram_blocked": false,
  "telegram_bot_configured": true,
  "telegram_bot_username": "example_watch_bot",
  "email_enabled": false,
  "email_mode": "kratos",
  "kratos_email": "ops@example.com",
  "kratos_email_verified": true,
  "custom_email": "",
  "custom_email_verified": false,
  "smtp_configured": true,
  "default_domain_days": [90, 30, 14, 7, 3, 1],
  "default_ssl_days": [30, 14, 7, 3, 1]
}
```

| Method and path | Request | Success |
|---|---|---|
| `PATCH /settings/notifications` | any of `telegram_enabled`, `email_enabled`, `email_mode`, `default_domain_days`, `default_ssl_days` | 200, same object |
| `POST /settings/telegram/link` | – | 200, link object |
| `DELETE /settings/telegram` | – | 204 |
| `POST /settings/telegram/test` | – | 204 |
| `POST /settings/email/verify-request` | `{"email":"alerts@example.net"}` | 202 `{"expires_at":1822500900}` |
| `POST /settings/email/verify-confirm` | `{"code":"123456"}` | 204 |
| `POST /settings/email/test` | – | 204 |
| `GET /notifications?channel&status&domain_id&page&page_size` | – | 200, paged Notification list, newest first |

Link object:

```json
{
  "deep_link": "https://t.me/example_watch_bot?start=link_TOKEN",
  "command": "/start link_TOKEN",
  "bot_username": "example_watch_bot",
  "expires_at": 1822500600
}
```

- **Telegram allows at most 64 characters in the `start` value**, limited to `A-Z a-z 0-9 _ -`. `link_` plus unpadded base64url of 32 bytes is 48 characters, which fits. Hex (69) does not.
- While pairing, the UI polls `GET /settings/notifications` every 3 seconds. Pairing is done when `telegram_linked` is
  true, `telegram_blocked` is false and `telegram_linked_at` has changed. So linking must always update `telegram_linked_at`.
- The UI then sends `{"telegram_enabled":true}` if it is still off.
- `email_mode: "custom"` is only sent when `custom_email_verified` is true.
- `verify-confirm` stores the address and sets `email_mode` to `custom`. It leaves `email_enabled` alone.

## Admin

All of these need the admin role. Regular users get `403 forbidden`.

| Method and path | Request | Success |
|---|---|---|
| `GET /admin/health` | – | 200, health object |
| `POST /admin/notifications/retry-failed` | – | 200 `{"retried":2}` **(added)** |
| `GET /admin/settings/telegram` | – | 200, bot object |
| `PUT /admin/settings/telegram` | `{"enabled":true,"bot_token":"…"}` or `{"enabled":false,"clear_token":true}` | 200, bot object |
| `POST /admin/settings/telegram/test` | – | 200 `{"status":"running","bot_username":"example_watch_bot","bot_id":"123456"}` |
| `GET /admin/settings/smtp` | – | 200, SMTP object |
| `PUT /admin/settings/smtp` | SMTP object without `has_password`, optional `password` | 200, SMTP object |
| `POST /admin/settings/smtp/test` | `{"to":"admin@example.com"}` | 204 |
| `GET` / `PUT /admin/settings/general` | general object | 200, general object |
| `GET /admin/users` | – | 200 `{"items":[AdminUser]}` |
| `PATCH /admin/users/{kratosId}` | any of `disabled`, `domain_limit_override`, `target_limit_override` | 200, AdminUser |

Health object. The heartbeat ages are `null` before the first heartbeat; `health_max_age_secs` **(added)** mirrors `HEALTH_MAX_AGE_SECS`:

```json
{
  "total_users": 3, "active_users": 2, "total_domains": 17, "total_ssl_targets": 34,
  "notifications_pending": 4, "notifications_sent": 128, "notifications_failed": 2,
  "worker_heartbeat_age_secs": 9, "bot_heartbeat_age_secs": 14, "bot_status": "running",
  "health_max_age_secs": 300
}
```

`active_users` counts users that are not suspended. `bot_status` is `running`, `stopped`, `error` or `unconfigured`.

Bot object. The full token is never returned:

```json
{
  "enabled": true, "has_token": true, "token_masked": "123456:***abcd",
  "bot_username": "example_watch_bot", "bot_id": "123456",
  "status": "running", "last_error": "", "last_heartbeat": 1822500000
}
```

`bot_id` is a string. An absent or empty `bot_token` keeps the stored one.

SMTP object. `tls_mode` is `smtps`, `starttls` or `none`. An absent or empty `password` keeps the stored one:

```json
{
  "enabled": true, "host": "mail.example.com", "port": 465, "tls_mode": "smtps",
  "username": "alerts@example.com", "has_password": true,
  "from_address": "alerts@example.com", "from_name": "GeekDomainWatch"
}
```

General object, with the bounds the UI enforces: `default_domain_limit` 1–10000, `default_target_limit` 1–1000,
`check_interval_hours` 1–168, `fail_retry_hours` 1–24.

```json
{ "default_domain_limit": 25, "default_target_limit": 20, "check_interval_hours": 24, "fail_retry_hours": 6 }
```

AdminUser. An override of `null` means the general limit applies; overrides are 1–10000:

```json
{
  "kratos_id": "0d3c…", "kratos_email": "ops@example.com", "display_name": "Ops",
  "domain_count": 3, "ssl_target_count": 6,
  "telegram_linked": true, "telegram_enabled": true, "email_enabled": false,
  "domain_limit_override": 50, "target_limit_override": null,
  "disabled_at": null, "created_at": 1800000000, "last_seen_at": 1822500000
}
```

## Static files

- Client routes: `/`, `/domains/{id}`, `/notifications`, `/admin`. All of them must serve `index.html`.
- The build needs no CSP exceptions: no inline scripts, no `<style>` elements and no external hosts.
