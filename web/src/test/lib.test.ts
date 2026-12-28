import { describe, expect, it } from "vitest";
import { isRefreshed } from "@/hooks/use-check";
import { en } from "@/i18n/en";
import { tr } from "@/i18n/tr";
import { ApiError } from "@/lib/api";
import { canAutoRedirect, finishRedirect, loginUrl, markRedirect, safeUrl } from "@/lib/auth-redirect";
import { looksLikeDomain, parsePort, splitDomains } from "@/lib/domain-input";
import { activeChannels, countByFilter, selectDomains, targetIssue } from "@/lib/domain-status";
import { createFormatter } from "@/lib/format";
import { computeHealth } from "@/lib/health";
import { qrPath } from "@/lib/qr";
import { daysToPercent, layoutRadar, radarItems } from "@/lib/radar";
import { parseRoute } from "@/lib/router";
import { sameDays, upcomingAlerts, validateNewDay } from "@/lib/thresholds";
import type { NotificationSettings } from "@/types/api";
import { makeDomain, makeTarget } from "./helpers";

const BOTH = { telegram: true, email: true };
const NONE = { telegram: false, email: false };

describe("health score", () => {
  it.each(["psl", "unpublished"] as const)("excludes %s registrations but counts their SSL checks", (source) => {
    const domain = makeDomain({ remaining_days: null, expires_at: null, expiry_source: source });
    expect(computeHealth([domain], BOTH)).toMatchObject({ domainsTotal: 0, domainScore: null, sslClean: 1, score: 100 });
    expect(countByFilter([domain]).error).toBe(0);
    domain.ssl_targets = [makeTarget({ last_error: "network", remaining_days: null, expires_at: null })];
    expect(countByFilter([domain])).toMatchObject({ error: 1, ssl: 1 });
  });

  it("is 100 for a safe fleet and null without data", () => {
    expect(computeHealth([makeDomain()], BOTH)).toMatchObject({ score: 100, status: "healthy", domainScore: 100, sslScore: 100 });
    expect(computeHealth([], BOTH).score).toBeNull();
    const unchecked = makeDomain({ remaining_days: null, expires_at: null, ssl_targets: [] });
    expect(computeHealth([unchecked], BOTH).score).toBeNull();
  });

  it("does not let a large fleet hide one expired or urgent item", () => {
    const fleet = Array.from({ length: 80 }, () => makeDomain());
    expect(computeHealth([...fleet, makeDomain({ remaining_days: 0 })], BOTH).status).toBe("critical");
    expect(computeHealth([...fleet, makeDomain({ remaining_days: 5 })], BOTH).status).toBe("attention");
    const expiredCert = makeDomain({ ssl_targets: [makeTarget({ remaining_days: 0 })] });
    expect(computeHealth([...fleet, expiredCert], BOTH).status).toBe("critical");
  });

  it("drops with missing channels and broken chains, and ignores paused domains", () => {
    const full = computeHealth([makeDomain()], BOTH).score!;
    expect(computeHealth([makeDomain()], NONE).score).toBeLessThan(full);
    const broken = makeDomain({ ssl_targets: [makeTarget({ chain_trusted: false })] });
    expect(computeHealth([broken], BOTH)).toMatchObject({ sslClean: 0, sslTotal: 1 });
    expect(computeHealth([broken], BOTH).score).toBeLessThan(full);
    const paused = makeDomain({ remaining_days: 0, notify_paused: true });
    expect(computeHealth([makeDomain(), paused], BOTH).score).toBe(100);
  });
});

describe("health score with current errors", () => {
  it("does not let old dates hide a failing check", () => {
    const failingSsl = makeDomain({ ssl_targets: [makeTarget({ last_error: "network" })] });
    expect(computeHealth([failingSsl], BOTH)).toMatchObject({ sslScore: 50, domainScore: 100 });
    expect(computeHealth([makeDomain({ last_error: "timeout" })], BOTH)).toMatchObject({ domainScore: 50, sslScore: 100 });
    expect(computeHealth([makeDomain({ last_error: "not_found" })], BOTH).domainScore).toBe(25);
    const manual = makeDomain({ last_error: "timeout", expiry_source: "manual" });
    expect(computeHealth([manual], BOTH).domainScore).toBe(100);
    // An error never raises a score that is already lower.
    expect(computeHealth([makeDomain({ last_error: "timeout", remaining_days: 0 })], BOTH).domainScore).toBe(0);
  });

  it("counts a domain as safe only while its date is current", () => {
    expect(computeHealth([makeDomain({ last_error: "timeout" })], BOTH)).toMatchObject({ domainsSafe: 0, domainsTotal: 1 });
    expect(computeHealth([makeDomain({ last_error: "timeout", expiry_source: "manual" })], BOTH).domainsSafe).toBe(1);
    expect(computeHealth([makeDomain()], BOTH).domainsSafe).toBe(1);
  });

  it("accepts a partial certificate check while the registry limits us", () => {
    const [first, second] = [makeTarget({ last_checked_at: 10 }), makeTarget({ last_checked_at: 15 })];
    const before = makeDomain({ last_error: "rate_limited", next_check_at: 900, ssl_targets: [first, second] });
    const after = { ...before, ssl_targets: [{ ...first, last_checked_at: 20 }, second] };
    expect(isRefreshed(before, before)).toBe(false);
    expect(isRefreshed(before, after)).toBe(true);
    // An ordinary check covers everything.
    const plain = makeDomain({ ...before, last_error: "" });
    expect(isRefreshed(plain, { ...plain, last_checked_at: 30, ssl_targets: after.ssl_targets })).toBe(false);
  });

  it("finishes a check of a rate limited registry with its certificates", () => {
    const target = makeTarget({ last_checked_at: 10 });
    const before = makeDomain({ last_error: "rate_limited", last_checked_at: 5, next_check_at: 900, ssl_targets: [target] });
    const after = { ...before, ssl_targets: [{ ...target, last_checked_at: 20 }] };
    expect(isRefreshed(before, before)).toBe(false);
    expect(isRefreshed(before, after)).toBe(true);
    // Queued again, so its own result is still to come.
    expect(isRefreshed(before, { ...after, next_check_at: 700 })).toBe(false);
    expect(isRefreshed({ ...before, last_error: "" }, { ...after, last_error: "" })).toBe(false);
  });
});

describe("timeline", () => {
  it("keeps the axis increasing and inside the stage", () => {
    const points = [0, 1, 7, 8, 14, 30, 31, 90, 180, 400, 4000].map(daysToPercent);
    expect(points).toEqual([...points].sort((a, b) => a - b));
    expect(points[0]).toBe(5);
    expect(points.at(-1)).toBeLessThanOrEqual(96.5);
  });

  it("filters by kind and skips unknown dates", () => {
    const domains = [makeDomain({ remaining_days: null }), makeDomain({ notify_paused: true, remaining_days: 3 })];
    expect(radarItems(domains, "all")).toHaveLength(3);
    expect(radarItems(domains, "domain").map((item) => item.severity)).toEqual(["idle"]);
    expect(radarItems(domains, "ssl").every((item) => item.kind === "ssl")).toBe(true);
  });

  it.each([280, 720, 900])("never overlaps marks or loses items at %ipx", (width) => {
    const domains = Array.from({ length: 60 }, (_, index) =>
      makeDomain({ remaining_days: (index * 7) % 95, ssl_targets: [makeTarget({ remaining_days: 60 + (index % 25) })] }),
    );
    const items = radarItems(domains, "all");
    const marks = layoutRadar(items, width);
    expect(marks.flatMap((mark) => mark.items)).toHaveLength(items.length);
    for (const a of marks) {
      for (const b of marks) {
        if (a === b || a.kind !== b.kind) continue;
        const dx = (Math.abs(a.x - b.x) / 100) * width;
        expect(dx >= 17 || Math.abs(a.y - b.y) >= 17).toBe(true);
      }
    }
  });
});

describe("domain list", () => {
  const urgent = makeDomain({ name: "b.example", remaining_days: 3 });
  const paused = makeDomain({ name: "a.example", remaining_days: 1, notify_paused: true });
  const failing = makeDomain({ name: "c.example", remaining_days: null, last_error: "timeout" });
  const mismatch = makeDomain({ name: "d.example", ssl_targets: [makeTarget({ host: "api.d.example", cert_covers_host: false })] });
  const all = [mismatch, failing, urgent, paused];

  it("counts, filters, searches and sorts", () => {
    expect(countByFilter(all)).toEqual({ all: 4, urgent: 1, ssl: 1, error: 1, paused: 1 });
    expect(selectDomains(all, "", "ssl", "expiry")).toEqual([mismatch]);
    expect(selectDomains(all, "API.d", "all", "expiry")).toEqual([mismatch]);
    expect(selectDomains(all, "", "all", "expiry").map((d) => d.name[0])).toEqual(["a", "b", "d", "c"]);
    expect(selectDomains(all, "", "all", "name").map((d) => d.name[0])).toEqual(["a", "b", "c", "d"]);
  });

  it("reports the most serious target issue", () => {
    expect(targetIssue(makeTarget({ remaining_days: 0, chain_trusted: false }))).toBe("expired");
    expect(targetIssue(makeTarget({ remaining_days: 7 }))).toBe("soon");
    expect(targetIssue(makeTarget({ chain_trusted: false }))).toBe("ca");
    expect(targetIssue(makeTarget({ chain_trusted: null, cert_covers_host: null }))).toBeNull();
  });

  it("treats a channel as active only when it can deliver", () => {
    const settings = {
      telegram_bot_configured: true, telegram_enabled: true, telegram_linked: true, telegram_blocked: false,
      smtp_configured: true, email_enabled: true, email_mode: "custom", kratos_email_verified: true, custom_email_verified: false,
    } as NotificationSettings;
    expect(activeChannels(settings)).toEqual({ telegram: true, email: false });
    expect(activeChannels({ ...settings, telegram_blocked: true, email_mode: "kratos" })).toEqual({ telegram: false, email: true });
  });
});

describe("thresholds", () => {
  it("validates new days", () => {
    expect(validateNewDay("45", [30])).toEqual({ day: 45 });
    for (const raw of ["0", "366", "1.5", "-3", "", "abc", "1e2"]) expect(validateNewDay(raw, [])).toEqual({ error: "range" });
    expect(validateNewDay("30", [30])).toEqual({ error: "duplicate" });
    expect(validateNewDay("99", Array.from({ length: 12 }, (_, i) => i + 1))).toEqual({ error: "limit" });
    expect([sameDays([1, 7], [7, 1]), sameDays(null, []), sameDays(null, null)]).toEqual([true, false, true]);
  });

  it("previews the next alert at the moment the worker fires it", () => {
    const now = 1_000_000;
    const day = 86_400;
    const domain = makeDomain({ expires_at: now + 10 * day, custom_ssl_days: [2], ssl_targets: [makeTarget({ expires_at: now + day })] });
    const alerts = upcomingAlerts([domain, makeDomain({ notify_paused: true })], { domain: [30, 7, 1], ssl: [14] }, now);
    // The 2-day certificate alert is already behind us, so the expiry-day alert is next.
    expect(alerts.map(({ kind, threshold, at }) => [kind, threshold, (at - now) / day])).toEqual([
      ["ssl", 0, 1],
      ["domain", 7, 3],
    ]);
  });
});

describe("sign-in redirects", () => {
  const error = (status: number, code: string, login_url?: string) => new ApiError(status, { error: code, login_url });

  it("accepts only http(s) targets and adds aal2 when needed", () => {
    expect(safeUrl("javascript:alert(1)")).toBeNull();
    expect(safeUrl("")).toBeNull();
    const url = "https://auth.example.com/login?return_to=https%3A%2F%2Fwatch.example.com";
    expect(loginUrl(error(401, "unauthorized", url))).toBe(url);
    expect(new URL(loginUrl(error(403, "aal2_required", url))!).searchParams.get("aal")).toBe("aal2");
  });

  it("allows one automatic redirect per minute and kind", () => {
    expect(canAutoRedirect("login", 1e6)).toBe(true);
    markRedirect("login", 1e6);
    expect([canAutoRedirect("login", 1e6 + 5000), canAutoRedirect("aal2", 1e6 + 5000), canAutoRedirect("login", 1e6 + 61_000)]).toEqual([false, true, true]);
  });

  it("restores only a local path", () => {
    window.history.replaceState(null, "", "/notifications");
    markRedirect("login");
    expect([finishRedirect(), finishRedirect()]).toEqual(["/notifications", null]);
    sessionStorage.setItem("gdw.return", "//evil.example");
    expect(finishRedirect()).toBeNull();
  });
});

describe("i18n and formatting", () => {
  function shape(value: unknown): unknown {
    if (value === null || typeof value !== "object") return typeof value;
    return Object.fromEntries(Object.entries(value).sort().map(([key, entry]) => [key, shape(entry)]));
  }
  function texts(value: unknown): string[] {
    if (typeof value === "string") return [value];
    return value && typeof value === "object" ? Object.values(value).flatMap(texts) : [];
  }

  it("has the same complete keys in both languages", () => {
    expect(shape(en)).toEqual(shape(tr));
    expect([...texts(tr), ...texts(en)].filter((text) => !text.trim())).toEqual([]);
  });

  it("names relative days by the calendar of the chosen zone", () => {
    const at = (iso: string) => Date.parse(iso) / 1000;
    const utc = createFormatter("en", "UTC");
    expect(utc.relative(at("2026-12-28T18:00Z"), at("2026-12-26T19:00Z"))).toBe("in 2 days");
    expect(utc.relative(at("2026-12-27T20:00Z"), at("2026-12-26T19:00Z"))).toBe("tomorrow");
    expect(utc.relative(at("2026-12-26T18:00Z"), at("2026-12-26T19:00Z"))).toBe("1 hour ago");
    expect(createFormatter("tr", "Europe/Istanbul").dateTime(at("2026-12-26T22:30Z"))).toContain("27");
    expect(createFormatter("tr", "Not/AZone").percent(82)).toBe("%82");
  });
});

it("parses routes, domains and ports", () => {
  expect(parseRoute("/domains/42")).toEqual({ page: "dashboard", domainId: 42 });
  expect(parseRoute("/domains/x")).toEqual({ page: "dashboard", domainId: null });
  expect(parseRoute("/admin")).toEqual({ page: "admin" });
  expect(splitDomains("a.com\n b.com,a.com;\r\nc.com")).toEqual(["a.com", "b.com", "c.com"]);
  expect(["example.com", "https://u@app.example.com:8443/x?y", "münchen.example"].every(looksLikeDomain)).toBe(true);
  expect(["", "localhost", "192.0.2.1", "a b.com", "http://"].some(looksLikeDomain)).toBe(false);
  expect([parsePort("443"), parsePort("0"), parsePort("65536"), parsePort("4 4")]).toEqual([443, null, null, null]);
});

it("builds a QR matrix with a quiet zone", () => {
  const { size, path } = qrPath("https://t.me/example_watch_bot?start=link_abc");
  expect((size - 8 - 17) % 4).toBe(0);
  expect(path.startsWith("M4 4h7v1h-7z")).toBe(true);
});
