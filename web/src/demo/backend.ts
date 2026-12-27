/**
 * In-memory stand-in for `/api/v1`, used by `npm run dev:demo` and the tests.
 * It is never part of a production build and never grants access to a real server.
 */
import type {
  AdminGeneralSettings,
  AdminSmtpSettings,
  AdminTelegramSettings,
  AdminUser,
  CheckLog,
  Domain,
  Me,
  NotificationItem,
  NotificationSettings,
  SslTarget,
} from "@/types/api";

export interface DemoResponse {
  status: number;
  body?: unknown;
}

const DAY = 86_400;
const now = () => Math.floor(Date.now() / 1000);
const OTP = "482910";

type StoredTarget = Omit<SslTarget, "remaining_days">;
type StoredDomain = Omit<Domain, "remaining_days" | "ssl_targets" | "effective_domain_days" | "effective_ssl_days"> & {
  ssl_targets: StoredTarget[];
  logs: CheckLog[];
};

class Failure extends Error {
  readonly status: number;
  readonly body: Record<string, unknown>;
  constructor(status: number, error: string, extra: Record<string, unknown> = {}) {
    super(error);
    this.status = status;
    this.body = { error, message: error, details: {}, ...extra };
  }
}

export interface DemoOptions {
  admin?: boolean;
  empty?: boolean;
  /** Milliseconds until a queued check finishes. */
  checkDelay?: number;
}

export function createDemoBackend({ admin = true, empty = false, checkDelay = 2500 }: DemoOptions = {}) {
  const csrf = "demo-csrf-token";
  let nextId = 1000;
  const id = () => (nextId += 1);
  const cooldowns = new Map<number, number>();
  let telegramLinkAt: number | null = null;
  let pendingEmail = "";

  const profile = {
    kratos_id: "demo-user-1",
    kratos_email: "ops@example.com",
    kratos_email_verified: true,
    display_name: "Demo Operator",
    timezone: "UTC",
    locale: "tr" as Me["locale"],
  };
  const settings = {
    telegram_enabled: false,
    telegram_linked: false,
    telegram_username: "",
    telegram_linked_at: null as number | null,
    telegram_blocked: false,
    email_enabled: true,
    email_mode: "kratos" as NotificationSettings["email_mode"],
    custom_email: "",
    custom_email_verified: false,
    default_domain_days: [90, 30, 14, 7, 3, 1],
    default_ssl_days: [30, 14, 7, 3, 1],
  };
  const telegram: AdminTelegramSettings = {
    enabled: true,
    has_token: true,
    token_masked: "123456:***abcd",
    bot_username: "example_watch_bot",
    bot_id: "123456",
    status: "running",
    last_error: "",
    last_heartbeat: now() - 12,
  };
  const smtp: AdminSmtpSettings = {
    enabled: true,
    host: "mail.example.com",
    port: 465,
    tls_mode: "smtps",
    username: "alerts@example.com",
    has_password: true,
    from_address: "alerts@example.com",
    from_name: "GeekDomainWatch",
  };
  let general: AdminGeneralSettings = {
    default_domain_limit: 25,
    default_target_limit: 20,
    check_interval_hours: 24,
    fail_retry_hours: 6,
  };

  function target(host: string, days: number | null, patch: Partial<StoredTarget> = {}): StoredTarget {
    return {
      id: id(),
      host,
      port: 443,
      expires_at: days === null ? null : now() + days * DAY - 3600,
      issuer: "Let's Encrypt E6",
      cert_covers_host: true,
      chain_trusted: true,
      last_checked_at: now() - 5400,
      fail_count: 0,
      last_error: "",
      ...patch,
    };
  }

  function domain(name: string, days: number | null, targets: StoredTarget[], patch: Partial<StoredDomain> = {}): StoredDomain {
    const checked = now() - 5400;
    const expires = days === null ? null : now() + days * DAY - 3600;
    const log = (index: number, item: Partial<CheckLog>): CheckLog => ({
      id: id(),
      target_id: null,
      kind: "domain",
      status: "ok",
      source: "rdap",
      expires_at: expires,
      error_code: "",
      duration_ms: 118 + index * 31,
      checked_at: checked - index * DAY,
      ...item,
    });
    return {
      id: id(),
      name,
      registrar: "Example Registrar Ltd.",
      manual_expiry: null,
      manual_registrar: null,
      expires_at: expires,
      expiry_source: "rdap",
      last_checked_at: checked,
      next_check_at: checked + DAY,
      fail_count: 0,
      last_error: "",
      notify_paused: false,
      custom_domain_days: null,
      custom_ssl_days: null,
      notes: "",
      created_at: now() - 90 * DAY,
      ssl_targets: targets,
      logs: [
        log(0, {}),
        ...targets.map((item) =>
          log(0, {
            target_id: item.id,
            kind: "ssl",
            source: "tls",
            expires_at: item.expires_at,
            status: item.last_error ? "error" : "ok",
            error_code: item.last_error,
          }),
        ),
        log(1, { source: "whois" }),
        log(2, {}),
      ],
      ...patch,
    };
  }

  let domains: StoredDomain[] = empty
    ? []
    : [
        domain("example.org", 2, [
          target("example.org", 64),
          target("status.example.org", 18, { cert_covers_host: false }),
        ]),
        domain("example.com", 11, [target("example.com", 5), target("api.example.com", 41, { port: 8443 })], {
          custom_domain_days: [14, 7, 3, 1],
          notes: "Yıllık yenileme: altyapı ekibi",
        }),
        domain("shop.example", 24, [
          target("shop.example", 31, { chain_trusted: false, issuer: "Example Intermediate CA" }),
          target("pay.shop.example", 82),
        ]),
        domain("cdn.example", 48, [
          target("cdn.example", 12),
          target("edge.cdn.example", 54),
          target("img.cdn.example", 54),
          target("static.cdn.example", 57),
          target("video.cdn.example", 58),
        ]),
        domain("example.net", 86, [target("example.net", 74)], { registrar: "Sample Names Inc." }),
        domain("auth.example", 135, [target("auth.example", 19), target("sso.auth.example", 61)]),
        domain("mail.example", 210, [target("mail.example", 95)], { notify_paused: true }),
        domain("docs.example", 312, [target("docs.example", null, { last_error: "timeout", fail_count: 2, issuer: "", cert_covers_host: null, chain_trusted: null })]),
        domain("legacy.example", 160, [], { last_error: "rate_limited", fail_count: 1, registrar: "" }),
      ];

  const notifications: NotificationItem[] = domains.slice(0, 4).flatMap((item, index) =>
    (["sent", "sent", "failed", "pending", "skipped"] as const).map((status, step) => ({
      id: id(),
      domain_id: item.id,
      domain_name: item.name,
      target_id: step % 2 ? (item.ssl_targets[0]?.id ?? null) : null,
      target_host: step % 2 ? (item.ssl_targets[0]?.host ?? null) : null,
      target_port: step % 2 ? 443 : null,
      kind: step % 2 ? ("ssl" as const) : ("domain" as const),
      channel: step % 2 ? ("telegram" as const) : ("email" as const),
      threshold_days: [30, 14, 7, 3, 1][step]!,
      expires_at: item.expires_at ?? now(),
      status,
      attempts: status === "failed" ? 5 : 1,
      last_error: status === "failed" ? "550 mailbox unavailable" : "",
      created_at: now() - (index * 3 + step + 1) * DAY,
      sent_at: status === "sent" ? now() - (index * 3 + step + 1) * DAY + 60 : null,
    })),
  );

  const user = (kratos_id: string, email: string, patch: Partial<AdminUser> = {}): AdminUser => ({
    kratos_id,
    kratos_email: email,
    display_name: "",
    domain_count: 4,
    ssl_target_count: 9,
    telegram_linked: true,
    telegram_enabled: true,
    email_enabled: false,
    domain_limit_override: null,
    target_limit_override: null,
    disabled_at: null,
    created_at: now() - 200 * DAY,
    last_seen_at: now() - 3 * 3600,
    ...patch,
  });
  const users = [
    user(profile.kratos_id, profile.kratos_email, { display_name: profile.display_name, telegram_linked: false, email_enabled: true, last_seen_at: now() }),
    user("demo-user-2", "sec@example.org", { domain_limit_override: 50 }),
    user("demo-user-3", "audit@example.net", { disabled_at: now() - 5 * DAY, telegram_linked: false }),
  ];

  const remaining = (expires: number | null) => (expires === null ? null : Math.max(0, Math.ceil((expires - now()) / DAY)));

  function view(item: StoredDomain): Domain {
    const { logs: _logs, ...rest } = item;
    const manualStamp = item.manual_expiry ? Math.floor(Date.parse(`${item.manual_expiry}T23:59:59Z`) / 1000) : null;
    const expiresAt = manualStamp ?? item.expires_at;
    const expirySource = manualStamp !== null ? "manual" : item.expiry_source;
    const registrar = item.manual_registrar ?? item.registrar;
    return {
      ...rest,
      registrar,
      expires_at: expiresAt,
      expiry_source: expirySource,
      remaining_days: remaining(expiresAt),
      effective_domain_days: item.custom_domain_days ?? settings.default_domain_days,
      effective_ssl_days: item.custom_ssl_days ?? settings.default_ssl_days,
      ssl_targets: item.ssl_targets.map((entry) => ({ ...entry, remaining_days: remaining(entry.expires_at) })),
    };
  }

  function find(raw: string | undefined): StoredDomain {
    const found = domains.find((item) => item.id === Number(raw));
    if (!found) throw new Failure(404, "not_found");
    return found;
  }

  function settingsView(): NotificationSettings {
    if (telegramLinkAt !== null && now() >= telegramLinkAt) {
      telegramLinkAt = null;
      Object.assign(settings, {
        telegram_linked: true,
        telegram_blocked: false,
        telegram_username: "demo_operator",
        telegram_linked_at: now(),
      });
    }
    return {
      ...settings,
      kratos_email: profile.kratos_email,
      kratos_email_verified: profile.kratos_email_verified,
      telegram_bot_configured: telegram.enabled && telegram.has_token,
      telegram_bot_username: telegram.bot_username,
      smtp_configured: smtp.enabled,
    };
  }

  function finishCheck(item: StoredDomain) {
    const at = Math.max(now(), (item.last_checked_at ?? 0) + 1);
    const fresh = item.expires_at === null;
    item.expires_at ??= now() + 240 * DAY;
    if (fresh) Object.assign(item, { registrar: "Example Registrar Ltd.", expiry_source: "rdap" });
    Object.assign(item, { last_checked_at: at, last_error: "", fail_count: 0 });
    for (const entry of item.ssl_targets) {
      Object.assign(entry, { last_checked_at: at, last_error: "", fail_count: 0 });
      entry.expires_at ??= now() + 76 * DAY;
      entry.issuer ||= "Let's Encrypt E6";
      entry.cert_covers_host ??= true;
      entry.chain_trusted ??= true;
    }
    item.logs.unshift({
      id: id(),
      target_id: null,
      kind: "domain",
      status: "ok",
      source: "rdap",
      expires_at: item.expires_at,
      error_code: "",
      duration_ms: 142,
      checked_at: at,
    });
  }

  function create(input: string, monitorSsl: boolean, port: number, notes: string): StoredDomain {
    const host = input.replace(/^\w+:\/\//, "").replace(/[/:?#].*$/, "").toLowerCase();
    const labels = host.split(".");
    if (labels.length < 2 || labels.some((label) => !/^[a-z0-9-]+$/.test(label))) throw new Failure(400, "invalid_input");
    const name = labels.slice(-2).join(".");
    if (domains.some((item) => item.name === name)) throw new Failure(409, "duplicate");
    if (domains.length >= general.default_domain_limit) throw new Failure(409, "quota_exceeded");
    const unchecked = { port, last_checked_at: null, issuer: "", cert_covers_host: null, chain_trusted: null };
    const hosts = monitorSsl ? [...new Set([name, host])] : [];
    const item = domain(name, null, hosts.map((entry) => target(entry, null, unchecked)), {
      registrar: "",
      expiry_source: "",
      last_checked_at: null,
      created_at: now(),
      notes,
      logs: [],
    });
    domains.push(item);
    setTimeout(() => finishCheck(item), checkDelay);
    return item;
  }

  function validDays(value: unknown): number[] {
    const ok =
      Array.isArray(value) &&
      value.length >= 1 &&
      value.length <= 12 &&
      new Set(value).size === value.length &&
      value.every((day) => Number.isInteger(day) && day >= 1 && day <= 365);
    if (!ok) throw new Failure(400, "invalid_input");
    return [...(value as number[])].sort((a, b) => b - a);
  }

  type Input = Record<string, unknown>;
  type Handler = (args: { params: string[]; body: Input; query: URLSearchParams }) => DemoResponse;
  const ok = (body?: unknown, status = body === undefined ? 204 : 200): DemoResponse => ({ status, body });

  const routes: Array<[string, RegExp, Handler]> = [
    [
      "GET",
      /^\/me$/,
      () =>
        ok({
          ...profile,
          is_admin: admin,
          csrf_token: csrf,
          auth_urls: { login_url: "https://auth.example.com/login", settings_url: "https://auth.example.com/settings" },
          domain_count: domains.length,
          domain_limit: general.default_domain_limit,
          target_limit: general.default_target_limit,
          telegram_bot_configured: telegram.enabled && telegram.has_token,
          telegram_bot_username: telegram.bot_username,
          smtp_configured: smtp.enabled,
        } satisfies Me),
    ],
    ["POST", /^\/auth\/logout$/, () => ok({ logout_url: "https://auth.example.com/logout" })],
    ["PATCH", /^\/me\/preferences$/, ({ body }) => ok(Object.assign(profile, body))],
    [
      "DELETE",
      /^\/me\/data$/,
      ({ body }) => {
        if (body.confirm !== "DELETE") throw new Failure(400, "invalid_input");
        domains = [];
        notifications.length = 0;
        return ok();
      },
    ],
    [
      "GET",
      /^\/domains$/,
      ({ query }) => {
        const page = Number(query.get("page") ?? 1);
        const size = Number(query.get("page_size") ?? 25);
        const items = domains.map(view).sort((a, b) => (a.remaining_days ?? 1e9) - (b.remaining_days ?? 1e9));
        return ok({
          items: items.slice((page - 1) * size, page * size),
          page,
          page_size: size,
          total: items.length,
          summary: { total_domains: items.length, expiring_soon: 0, expired: 0, ssl_issues: 0, errors: 0 },
        });
      },
    ],
    [
      "POST",
      /^\/domains$/,
      ({ body }) =>
        ok(view(create(String(body.input), Boolean(body.monitor_ssl), Number(body.ssl_port ?? 443), String(body.notes ?? ""))), 201),
    ],
    [
      "POST",
      /^\/domains\/bulk$/,
      ({ body }) =>
        ok({
          results: (body.inputs as string[]).map((input) => {
            try {
              const item = create(input, Boolean(body.monitor_ssl), Number(body.ssl_port ?? 443), "");
              return { input, status: "added", domain_id: item.id, name: item.name };
            } catch (error) {
              const code = error instanceof Failure ? error.message : "unknown";
              return { input, status: code === "duplicate" ? "skipped" : "error", error: code };
            }
          }),
        }),
    ],
    [
      "GET",
      /^\/domains\/(\d+)$/,
      ({ params }) => {
        const item = find(params[0]);
        return ok({
          ...view(item),
          check_logs: item.logs.slice(0, 20),
          notifications: notifications.filter((entry) => entry.domain_id === item.id).slice(0, 20),
        });
      },
    ],
    [
      "PATCH",
      /^\/domains\/(\d+)$/,
      ({ params, body }) => {
        const item = find(params[0]);
        for (const key of ["custom_domain_days", "custom_ssl_days"] as const) {
          if (key in body) item[key] = body[key] === null ? null : validDays(body[key]);
        }
        if ("manual_expiry" in body) {
          if (body.manual_expiry === null) {
            item.manual_expiry = null;
          } else {
            const raw = String(body.manual_expiry);
            if (!/^\d{4}-\d{2}-\d{2}$/.test(raw) || Number.isNaN(Date.parse(`${raw}T00:00:00Z`))) {
              throw new Failure(400, "invalid_input");
            }
            item.manual_expiry = raw;
          }
        }
        if ("manual_registrar" in body) {
          if (body.manual_registrar === null) {
            item.manual_registrar = null;
          } else {
            const name = String(body.manual_registrar).trim();
            if (!name || name.length > 200) throw new Failure(400, "invalid_input");
            item.manual_registrar = name;
          }
        }
        if ("notify_paused" in body) item.notify_paused = Boolean(body.notify_paused);
        if ("notes" in body) item.notes = String(body.notes);
        return ok(view(item));
      },
    ],
    [
      "DELETE",
      /^\/domains\/(\d+)$/,
      ({ params }) => {
        const item = find(params[0]);
        domains = domains.filter((entry) => entry !== item);
        return ok();
      },
    ],
    [
      "POST",
      /^\/domains\/(\d+)\/check$/,
      ({ params }) => {
        const item = find(params[0]);
        const wait = (cooldowns.get(item.id) ?? 0) - now();
        if (wait > 0) throw new Failure(429, "rate_limited", { details: { retry_after_secs: wait } });
        cooldowns.set(item.id, now() + 60);
        setTimeout(() => finishCheck(item), checkDelay);
        return ok({ status: "queued" }, 202);
      },
    ],
    [
      "POST",
      /^\/domains\/(\d+)\/targets$/,
      ({ params, body }) => {
        const item = find(params[0]);
        const host = String(body.host);
        if (host !== item.name && !host.endsWith(`.${item.name}`)) throw new Failure(400, "invalid_input");
        if (item.ssl_targets.some((entry) => entry.host === host && entry.port === body.port)) {
          throw new Failure(409, "duplicate");
        }
        const entry = target(host, null, {
          port: Number(body.port),
          last_checked_at: null,
          issuer: "",
          cert_covers_host: null,
          chain_trusted: null,
        });
        item.ssl_targets.push(entry);
        setTimeout(() => finishCheck(item), checkDelay);
        return ok({ ...entry, remaining_days: null }, 201);
      },
    ],
    [
      "DELETE",
      /^\/domains\/(\d+)\/targets\/(\d+)$/,
      ({ params }) => {
        const item = find(params[0]);
        item.ssl_targets = item.ssl_targets.filter((entry) => entry.id !== Number(params[1]));
        return ok();
      },
    ],
    ["GET", /^\/domains\/(\d+)\/logs$/, ({ params }) => ok({ items: find(params[0]).logs })],
    ["GET", /^\/settings\/notifications$/, () => ok(settingsView())],
    [
      "PATCH",
      /^\/settings\/notifications$/,
      ({ body }) => {
        const next = { ...settings, ...body } as typeof settings;
        if (body.telegram_enabled && !settings.telegram_linked) throw new Failure(409, "telegram_not_linked");
        const verified = next.email_mode === "custom" ? next.custom_email_verified : profile.kratos_email_verified;
        if (next.email_enabled && !verified) throw new Failure(409, "email_not_verified");
        if ("default_domain_days" in body) next.default_domain_days = validDays(body.default_domain_days);
        if ("default_ssl_days" in body) next.default_ssl_days = validDays(body.default_ssl_days);
        Object.assign(settings, next);
        return ok(settingsView());
      },
    ],
    [
      "POST",
      /^\/settings\/telegram\/link$/,
      () => {
        if (!telegram.enabled || !telegram.has_token) throw new Failure(503, "telegram_not_configured");
        const token = "demo0000000000000000000000000000000000000000";
        telegramLinkAt = now() + 12;
        return ok({
          deep_link: `https://t.me/${telegram.bot_username}?start=link_${token}`,
          command: `/start link_${token}`,
          bot_username: telegram.bot_username,
          expires_at: now() + 600,
        });
      },
    ],
    [
      "DELETE",
      /^\/settings\/telegram$/,
      () => {
        Object.assign(settings, { telegram_linked: false, telegram_enabled: false, telegram_username: "", telegram_linked_at: null, telegram_blocked: false });
        return ok();
      },
    ],
    ["POST", /^\/settings\/telegram\/test$/, () => ok()],
    [
      "POST",
      /^\/settings\/email\/verify-request$/,
      ({ body }) => {
        pendingEmail = String(body.email);
        return ok({ expires_at: now() + 900 }, 202);
      },
    ],
    [
      "POST",
      /^\/settings\/email\/verify-confirm$/,
      ({ body }) => {
        if (body.code !== OTP || !pendingEmail) throw new Failure(400, "invalid_code");
        Object.assign(settings, { custom_email: pendingEmail, custom_email_verified: true, email_mode: "custom" });
        return ok();
      },
    ],
    ["POST", /^\/settings\/email\/test$/, () => ok()],
    [
      "GET",
      /^\/notifications$/,
      ({ query }) => {
        const page = Number(query.get("page") ?? 1);
        const size = Number(query.get("page_size") ?? 15);
        const items = notifications.filter(
          (item) =>
            (!query.get("channel") || item.channel === query.get("channel")) &&
            (!query.get("status") || item.status === query.get("status")) &&
            (!query.get("domain_id") || item.domain_id === Number(query.get("domain_id"))),
        );
        return ok({ items: items.slice((page - 1) * size, page * size), page, page_size: size, total: items.length });
      },
    ],
    [
      "GET",
      /^\/admin\/health$/,
      () =>
        ok({
          total_users: users.length,
          active_users: users.filter((entry) => entry.disabled_at === null).length,
          total_domains: domains.length + 8,
          total_ssl_targets: domains.reduce((sum, item) => sum + item.ssl_targets.length, 18),
          notifications_pending: 4,
          notifications_sent: 128,
          notifications_failed: notifications.filter((item) => item.status === "failed").length,
          worker_heartbeat_age_secs: 9,
          bot_heartbeat_age_secs: telegram.status === "running" ? 14 : null,
          bot_status: telegram.status,
          health_max_age_secs: 300,
        }),
    ],
    [
      "POST",
      /^\/admin\/notifications\/retry-failed$/,
      () => {
        const failed = notifications.filter((item) => item.status === "failed");
        failed.forEach((item) => Object.assign(item, { status: "pending", last_error: "" }));
        return ok({ retried: failed.length });
      },
    ],
    ["GET", /^\/admin\/settings\/telegram$/, () => ok(telegram)],
    [
      "PUT",
      /^\/admin\/settings\/telegram$/,
      ({ body }) => {
        if (body.clear_token) Object.assign(telegram, { has_token: false, token_masked: "", bot_username: "", bot_id: "" });
        if (body.bot_token) {
          const token = String(body.bot_token);
          Object.assign(telegram, {
            has_token: true,
            token_masked: `${token.split(":")[0]}:***${token.slice(-4)}`,
            bot_username: "example_watch_bot",
          });
        }
        telegram.enabled = Boolean(body.enabled);
        telegram.status = !telegram.has_token ? "unconfigured" : telegram.enabled ? "running" : "stopped";
        return ok(telegram);
      },
    ],
    [
      "POST",
      /^\/admin\/settings\/telegram\/test$/,
      () => ok({ status: telegram.status, bot_username: telegram.bot_username, bot_id: telegram.bot_id }),
    ],
    ["GET", /^\/admin\/settings\/smtp$/, () => ok(smtp)],
    [
      "PUT",
      /^\/admin\/settings\/smtp$/,
      ({ body: { password, ...rest } }) => ok(Object.assign(smtp, rest, { has_password: smtp.has_password || Boolean(password) })),
    ],
    [
      "POST",
      /^\/admin\/settings\/smtp\/test$/,
      ({ body }) => {
        if (String(body.to).endsWith("@example.invalid")) {
          throw new Failure(502, "smtp_failed", { message: "550 5.7.1 relay denied" });
        }
        return ok();
      },
    ],
    ["GET", /^\/admin\/settings\/general$/, () => ok(general)],
    [
      "PUT",
      /^\/admin\/settings\/general$/,
      ({ body }) => {
        general = body as unknown as AdminGeneralSettings;
        return ok(general);
      },
    ],
    ["GET", /^\/admin\/users$/, () => ok({ items: users })],
    [
      "PATCH",
      /^\/admin\/users\/([^/]+)$/,
      ({ params, body }) => {
        const entry = users.find((item) => item.kratos_id === decodeURIComponent(params[0] ?? ""));
        if (!entry) throw new Failure(404, "not_found");
        const { disabled, ...rest } = body;
        if (disabled && entry.kratos_id === profile.kratos_id) throw new Failure(409, "cannot_disable_self");
        Object.assign(entry, rest);
        if (disabled !== undefined) entry.disabled_at = disabled ? now() : null;
        return ok(entry);
      },
    ],
  ];

  /** `path` is relative to `/api/v1` and may carry a query string. */
  function handle(method: string, path: string, body: unknown, csrfToken: string | null): DemoResponse {
    const [pathname = "", search] = path.split("?");
    try {
      if (method !== "GET" && csrfToken !== csrf) throw new Failure(403, "csrf_invalid");
      if (pathname.startsWith("/admin/") && !admin) throw new Failure(403, "forbidden");
      for (const [verb, pattern, handler] of routes) {
        const match = verb === method ? pattern.exec(pathname) : null;
        if (match) {
          const result = handler({ params: match.slice(1), body: (body ?? {}) as Input, query: new URLSearchParams(search) });
          // Copy, so the UI can never share state with the backend by reference.
          return result.body === undefined ? result : { ...result, body: structuredClone(result.body) };
        }
      }
      throw new Failure(404, "not_found");
    } catch (error) {
      if (error instanceof Failure) return { status: error.status, body: error.body };
      throw error;
    }
  }

  return { handle, settings, domains: () => domains };
}
