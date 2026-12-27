<div align="center">

<img src="web/public/favicon.svg" alt="GeekDomainWatch Logo" width="72" height="72" />

# GeekDomainWatch

**Self-hosted multi-user domain & SSL certificate expiration monitoring platform.**

[![CI](https://github.com/GokhanOfficial/GeekDomainWatch/actions/workflows/ci.yml/badge.svg)](https://github.com/GokhanOfficial/GeekDomainWatch/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-0d9488.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.24-00ADD8.svg)](go.mod)

*Single static Go binary · Embedded React + shadcn/ui SPA · SQLite WAL · Ory Kratos SSO · Telegram Notifier Bot · SMTP Email Alerts*

</div>

---

## Screenshots

<p align="center">
  <img src="docs/screenshots/dashboard-light.png" alt="Dashboard — Light Mode" width="100%" />
</p>

<details>
<summary><strong>Dark Mode, Notifications &amp; Admin Panel</strong></summary>

<br />

**Dashboard (Dark Mode)**
<img src="docs/screenshots/dashboard-dark.png" alt="Dashboard — Dark Mode" width="100%" />

**Notification Channels &amp; Threshold Studio**
<img src="docs/screenshots/notifications.png" alt="Notifications &amp; Threshold Studio" width="100%" />

**Admin Panel (Telegram Bot, SMTP, Quotas &amp; Health)**
<img src="docs/screenshots/admin.png" alt="Admin Panel" width="100%" />

</details>

---

## Key Features

- **Multi-User Web Service (Ory Kratos SSO):** Strictly fail-closed authentication against Ory Kratos (`/sessions/whoami`, 20s SHA-256 singleflight cache, AAL2 step-up support). Admin authority is dynamically evaluated from Kratos (`metadata_public.role`), never stored in the application database.
- **RDAP → WHOIS Domain Monitoring:** Public Suffix List + IDN punycode normalization, direct IANA RDAP bootstrap (`data.iana.org/rdap/dns.json`, 24h cache) + per-host `Retry-After` backoff with automatic WHOIS fallback, dynamic IANA TLD discovery, multi-IP WHOIS failover, thin-WHOIS referral following, cached registrar handle resolution, withheld-expiry detection, and per-user manual expiry/registrar overrides.
- **Optional SSL/TLS Monitoring:** Monitor `0..N` SSL targets per domain on custom ports (`1–65535`). Inspects expired or self-signed certificates while separately reporting `SAN/CN` wildcard coverage, `CA` chain trust, and issuer.
- **Notifier-Only Telegram Bot (Admin-Managed):** Admins configure the bot token once from the Admin Panel (encrypted at rest with AES-256-GCM; hot-reloaded without restarting). Users pair their private chat with a one-time QR / deep-link (`t.me/<bot>?start=link_...`). All settings stay in the web UI.
- **SMTP Email Alerts (Admin-Managed):** Supports `SMTPS (465)`, `STARTTLS (587)`, and plaintext relay with multipart HTML + text digests. Users can use their verified Kratos email or verify a custom address with a 6-digit OTP code.
- **Flexible Per-Channel Thresholds & Durable Outbox:** Separate customizable alert days (`1–365`) for domains and SSL certificates, per-domain overrides, automatic `0`-day expiry alerts, catch-up deduplication (no spam on missed windows), and channel-isolated retry backoff.
- **Hardened by Default:** Shared IPv4/IPv6 SSRF private-IP dialer guard across RDAP, WHOIS (including referrals), and TLS; HMAC CSRF + `Origin`/`Sec-Fetch-Site` enforcement; trusted-proxy-only `X-Real-IP`; strict zero-CDN CSP; `CGO_ENABLED=0` static distroless container (`read_only: true`, non-root `65532:65532`); TR/EN + Light/Dark UI.

---

## Quick Start

### Option 1 — Standalone (Bundled Ory Kratos + Self-Service UI)

Includes `geekdomainwatch`, `oryd/kratos` (SQLite), and `oryd/kratos-selfservice-ui-node` out of the box:

```bash
git clone https://github.com/GokhanOfficial/GeekDomainWatch.git
cd GeekDomainWatch
cp .env.example .env
# Generate a 32-byte encryption key and add it to .env:
#   APP_ENCRYPTION_KEY=$(openssl rand -base64 32)
docker compose up -d
```

1. Open `http://localhost:8080` — you will be redirected to `http://localhost:4455` to register and sign in.
2. Promote your account to admin:
   ```bash
   docker compose exec kratos sh /etc/config/kratos/user.sh promote you@example.com
   ```
3. Refresh the app and open **Admin** to configure your Telegram notifier bot and SMTP server.

### Option 2 — Central Ory Kratos (Reverse Proxy / Existing SSO)

If you already operate a central Ory Kratos instance (for example behind Traefik, Caddy, or Nginx):

1. Add your `APP_PUBLIC_URL` (e.g. `https://watch.example.com`) to Kratos `selfservice.allowed_return_urls`.
2. Configure `.env` with `APP_ENCRYPTION_KEY`, `APP_PUBLIC_URL`, `KRATOS_PUBLIC_URL`, `KRATOS_INTERNAL_URL`, `AUTH_LOGIN_URL`, and `AUTH_SETTINGS_URL`.
3. Start using the central compose file:
   ```bash
   CENTRAL_NETWORK=traefik-proxy docker compose -f docker-compose.central.yml pull
   CENTRAL_NETWORK=traefik-proxy docker compose -f docker-compose.central.yml up -d
   ```

---

## Configuration

See [`.env.example`](.env.example) for the full list of variables.

| Variable | Required | Default | Description |
|---|:---:|---|---|
| `APP_ENCRYPTION_KEY` | Yes | — | 32-byte base64 or 64-char hex key for AES-256-GCM DB secrets & HKDF CSRF key |
| `APP_PUBLIC_URL` | Yes | `http://localhost:8080` | Canonical external URL (no trailing slash); used in links and `Origin` checks |
| `KRATOS_PUBLIC_URL` | Yes | `https://id.example.com` | Browser-reachable Ory Kratos public URL |
| `KRATOS_INTERNAL_URL` | Yes | `http://ory-kratos:4433` | Internal Ory Kratos URL for `/sessions/whoami` |
| `AUTH_LOGIN_URL` | Yes | `https://auth.example.com/login` | Central login UI URL (`?return_to=...`, `&aal=aal2`) |
| `AUTH_SETTINGS_URL` | Yes | `https://auth.example.com/settings` | Central account security settings URL |
| `ADMIN_ROLE_NAME` | No | `admin` | `identity.metadata_public.role` value granting admin access |
| `ADMIN_EMAILS` | No | *(empty)* | Optional comma-separated **verified** emails granted admin access |
| `TRUSTED_PROXY_CIDRS` | No | private CIDRs | Reverse proxy peers trusted to provide `X-Real-IP` |
| `WORKER_CONCURRENCY` | No | `4` | Concurrent RDAP/WHOIS/SSL checker workers (`1–32`) |
| `BOOTSTRAP_TELEGRAM_BOT_TOKEN` | No | — | Optional first-boot Telegram bot token (seeded encrypted if DB is empty) |
| `BOOTSTRAP_SMTP_*` | No | — | Optional first-boot SMTP settings (seeded encrypted if DB is empty) |

---

## CLI Subcommands

```bash
geekdomainwatch serve          # Start HTTP server, worker pool, and Telegram bot manager (default)
geekdomainwatch healthcheck    # Check /healthz (used by Docker HEALTHCHECK)
geekdomainwatch backup <file>  # Atomic SQLite VACUUM INTO backup (0600 permissions)
geekdomainwatch check <host>   # Run a one-off live RDAP/WHOIS + TLS check
```

---

## Development

```bash
# Frontend (demo mode with in-memory API, dev-only)
cd web && npm install && npm run dev:demo

# Frontend checks & production bundle
cd web && npm run typecheck && npm test && npm run build

# Backend checks & static binary
CGO_ENABLED=0 go build ./...
go vet ./...
go test -race -count=1 ./...
```

---

## Architecture & Docs

- [Technical Specification](docs/SPEC.md)
- [Frontend ↔ Backend API Contract](docs/FRONTEND_API_CONTRACT.md)

## License

[MIT](LICENSE)
