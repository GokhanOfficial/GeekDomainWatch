import type { Domain, NotificationSettings, SslTarget } from "@/types/api";

export type Severity = "crit" | "warn" | "ok" | "idle";

export const CRITICAL_DAYS = 7;
export const WARNING_DAYS = 30;
const URGENT_DOMAIN_DAYS = 14;

export function severityForDays(days: number | null): Severity {
  if (days === null) return "idle";
  if (days <= CRITICAL_DAYS) return "crit";
  return days <= WARNING_DAYS ? "warn" : "ok";
}

export type TargetIssue = "expired" | "soon" | "san" | "ca" | "error";

export function targetIssue(target: SslTarget): TargetIssue | null {
  if (target.remaining_days === 0) return "expired";
  if (target.remaining_days !== null && target.remaining_days <= CRITICAL_DAYS) return "soon";
  if (target.cert_covers_host === false) return "san";
  if (target.chain_trusted === false) return "ca";
  return target.last_error ? "error" : null;
}

export function targetSeverity(target: SslTarget): Severity {
  const issue = targetIssue(target);
  if (issue === "expired" || issue === "soon") return "crit";
  return issue ? "warn" : severityForDays(target.remaining_days);
}

export function isUrgent(domain: Domain): boolean {
  if (domain.notify_paused) return false;
  return (
    (domain.remaining_days !== null && domain.remaining_days <= URGENT_DOMAIN_DAYS) ||
    domain.ssl_targets.some((target) => target.remaining_days !== null && target.remaining_days <= CRITICAL_DAYS)
  );
}

export const hasSslIssue = (domain: Domain) => domain.ssl_targets.some((target) => targetIssue(target) !== null);

export const hasError = (domain: Domain) =>
  domain.last_error !== "" || domain.ssl_targets.some((target) => target.last_error !== "");

/** True until the worker has looked at the domain and every target once. */
export const isAwaitingFirstCheck = (domain: Domain) =>
  domain.last_checked_at === null || domain.ssl_targets.some((target) => target.last_checked_at === null);

export type DomainFilter = "all" | "urgent" | "ssl" | "error" | "paused";
export type DomainSort = "expiry" | "ssl" | "name" | "created";

const FILTERS: Record<DomainFilter, (domain: Domain) => boolean> = {
  all: () => true,
  urgent: isUrgent,
  ssl: hasSslIssue,
  error: hasError,
  paused: (domain) => domain.notify_paused,
};

export function countByFilter(domains: Domain[]): Record<DomainFilter, number> {
  const count = (filter: DomainFilter) => domains.filter(FILTERS[filter]).length;
  return {
    all: domains.length,
    urgent: count("urgent"),
    ssl: count("ssl"),
    error: count("error"),
    paused: count("paused"),
  };
}

const soonest = (days: Array<number | null>) =>
  days.reduce<number>((min, day) => (day === null ? min : Math.min(min, day)), Number.POSITIVE_INFINITY);

const byNumber = (a: number, b: number) => (a === b ? 0 : a < b ? -1 : 1);

const SORTS: Record<DomainSort, (a: Domain, b: Domain) => number> = {
  expiry: (a, b) => byNumber(soonest([a.remaining_days]), soonest([b.remaining_days])),
  ssl: (a, b) =>
    byNumber(soonest(a.ssl_targets.map((t) => t.remaining_days)), soonest(b.ssl_targets.map((t) => t.remaining_days))),
  name: (a, b) => a.name.localeCompare(b.name),
  created: (a, b) => b.created_at - a.created_at,
};

export function selectDomains(domains: Domain[], search: string, filter: DomainFilter, sort: DomainSort): Domain[] {
  const needle = search.trim().toLowerCase();
  return domains
    .filter(FILTERS[filter])
    .filter(
      (domain) =>
        !needle ||
        [domain.name, domain.registrar, domain.notes, ...domain.ssl_targets.map((target) => target.host)].some((text) =>
          text.toLowerCase().includes(needle),
        ),
    )
    .sort((a, b) => SORTS[sort](a, b) || a.name.localeCompare(b.name));
}

export interface ActiveChannels {
  telegram: boolean;
  email: boolean;
}

/** Channels that would really deliver, by the same rules the worker applies. */
export function activeChannels(settings: NotificationSettings | undefined): ActiveChannels {
  if (!settings) return { telegram: false, email: false };
  return {
    telegram:
      settings.telegram_bot_configured &&
      settings.telegram_enabled &&
      settings.telegram_linked &&
      !settings.telegram_blocked,
    email: settings.smtp_configured && settings.email_enabled && hasVerifiedEmail(settings, settings.email_mode),
  };
}

export const hasVerifiedEmail = (settings: NotificationSettings, mode: NotificationSettings["email_mode"]) =>
  mode === "custom" ? settings.custom_email_verified : settings.kratos_email_verified;
