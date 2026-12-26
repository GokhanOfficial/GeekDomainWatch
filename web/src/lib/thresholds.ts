import type { CheckKind, Domain } from "@/types/api";

export const MAX_DAYS = 12;
const DAY = 86_400;

export function normalizeDays(days: number[]): number[] {
  return [...new Set(days)].sort((a, b) => b - a);
}

export type DayError = "range" | "duplicate" | "limit";

export function validateNewDay(raw: string, days: number[]): { day: number } | { error: DayError } {
  const day = Number(raw);
  if (!/^\d+$/.test(raw.trim()) || day < 1 || day > 365) return { error: "range" };
  if (days.includes(day)) return { error: "duplicate" };
  return days.length >= MAX_DAYS ? { error: "limit" } : { day };
}

export function sameDays(a: number[] | null, b: number[] | null): boolean {
  if (a === null || b === null) return a === b;
  return normalizeDays(a).join() === normalizeDays(b).join();
}

export interface UpcomingAlert {
  key: string;
  domainId: number;
  kind: CheckKind;
  label: string;
  threshold: number;
  /** Unix seconds. */
  at: number;
}

/** First threshold still ahead. The worker fires `t` once ceil(remaining days) <= t. */
function nextThreshold(expiresAt: number, days: number[], now: number) {
  for (const threshold of [...normalizeDays(days), 0]) {
    const at = expiresAt - threshold * DAY;
    if (at > now) return { threshold, at };
  }
  return null;
}

export function upcomingAlerts(
  domains: Domain[],
  defaults: { domain: number[]; ssl: number[] },
  now = Math.floor(Date.now() / 1000),
): UpcomingAlert[] {
  const alerts: UpcomingAlert[] = [];
  for (const domain of domains) {
    if (domain.notify_paused) continue;
    const add = (kind: CheckKind, key: string, label: string, expiresAt: number | null, days: number[]) => {
      const next = expiresAt === null ? null : nextThreshold(expiresAt, days, now);
      if (next) alerts.push({ key, domainId: domain.id, kind, label, ...next });
    };
    add("domain", `d${domain.id}`, domain.name, domain.expires_at, domain.custom_domain_days ?? defaults.domain);
    for (const target of domain.ssl_targets) {
      const label = `${target.host}:${target.port}`;
      add("ssl", `t${target.id}`, label, target.expires_at, domain.custom_ssl_days ?? defaults.ssl);
    }
  }
  return alerts.sort((a, b) => a.at - b.at);
}
