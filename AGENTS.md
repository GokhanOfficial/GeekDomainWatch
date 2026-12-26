# AGENTS.md

- This is a **public repository**: never commit personal domains, personal email addresses, server names, IP addresses, or secrets. Use RFC 2606 domains (`example.com`) in all docs, tests, and example compose files.
- Authentication is strictly **fail-closed** against Ory Kratos (`/sessions/whoami`): never add dev auth bypass flags, never trust unverified `traits.email` for admin fallback, and never store admin role authority in the application database.
- All outbound network checks (RDAP HTTP, WHOIS TCP including referrals, TLS/SSL handshakes) MUST pass through the shared SSRF private-IP dialer guard.
- Client IP for rate limiting MUST be read from `X-Real-IP` only when the peer belongs to `TRUSTED_PROXY_CIDRS`; never key rate limits on `X-Forwarded-For`.
- Never log or return plaintext Telegram bot tokens, SMTP passwords, session cookies, or encryption keys in logs, errors, or API responses.
- Keep `CGO_ENABLED=0` compatibility (`modernc.org/sqlite`) so static multi-arch distroless builds work cleanly.
- Never use self-hosted GitHub Actions runners in workflows (public repo security rule).
- Frontend must avoid external CDNs/fonts (strict CSP, self-hosted assets only) and support TR/EN + Light/Dark themes.
