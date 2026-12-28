import type { Domain } from "@/types/api";
import { CRITICAL_DAYS, WARNING_DAYS, targetIssue, type ActiveChannels } from "@/lib/domain-status";

export type HealthStatus = "healthy" | "attention" | "critical";

export interface Health {
  /** 0–100, or null when there is nothing to score yet. */
  score: number | null;
  status: HealthStatus;
  /** Partial scores behind the two halves of the ring; null without data. */
  domainScore: number | null;
  sslScore: number | null;
  domainsSafe: number;
  domainsTotal: number;
  sslClean: number;
  sslTotal: number;
}

const HEALTHY_FROM = 78;
const ATTENTION_FROM = 55;

function expiryScore(days: number): number {
  if (days === 0) return 0;
  if (days <= CRITICAL_DAYS) return 0.2;
  return days <= WARNING_DAYS ? 0.7 : 1;
}

const average = (values: number[]) => values.reduce((sum, value) => sum + value, 0) / values.length;

/**
 * Weighted average of domain expiry (50), SSL state (35) and alert channels (15).
 * Averages hide a single outage in a large fleet, so an expired item caps the
 * score inside "critical" and one due within a week caps it inside "attention".
 * Paused domains and items that were never checked do not count.
 */
export function computeHealth(domains: Domain[], channels: ActiveChannels): Health {
  const active = domains.filter((domain) => !domain.notify_paused);
  const targets = active.flatMap((domain) => domain.ssl_targets);

  const domainScores = active.flatMap((domain) => {
    if (domain.remaining_days === null) return domain.last_error ? [0.5] : [];
    const expiry = expiryScore(domain.remaining_days);
    // The date is from an older check, unless the user entered it.
    if (!domain.last_error || domain.expiry_source === "manual") return [expiry];
    return [Math.min(expiry, domain.last_error === "not_found" ? 0.25 : 0.5)];
  });
  const sslScores = targets.flatMap((target) => {
    const issue = targetIssue(target);
    if (target.remaining_days === null) return issue ? [0.5] : [];
    const expiry = expiryScore(target.remaining_days);
    if (issue === "san" || issue === "ca") return [Math.min(expiry, 0.4)];
    return [issue === "error" ? Math.min(expiry, 0.5) : expiry];
  });

  const partial = (scores: number[]) => (scores.length ? Math.round(100 * average(scores)) : null);
  const base = {
    domainScore: partial(domainScores),
    sslScore: partial(sslScores),
    domainsSafe: active.filter(
      (domain) =>
        domain.remaining_days !== null &&
        domain.remaining_days > WARNING_DAYS &&
        (!domain.last_error || domain.expiry_source === "manual"),
    ).length,
    domainsTotal: active.filter((domain) => domain.expiry_source !== "psl" && domain.expiry_source !== "unpublished").length,
    sslClean: targets.filter((target) => target.remaining_days !== null && targetIssue(target) === null).length,
    sslTotal: targets.length,
  };
  if (domainScores.length + sslScores.length === 0) return { ...base, score: null, status: "attention" };

  const activeCount = Number(channels.telegram) + Number(channels.email);
  const parts: Array<[weight: number, value: number]> = [[15, [0, 0.8, 1][activeCount]!]];
  if (domainScores.length) parts.push([50, average(domainScores)]);
  if (sslScores.length) parts.push([35, average(sslScores)]);
  const weight = parts.reduce((sum, [w]) => sum + w, 0);
  let score = Math.round((100 * parts.reduce((sum, [w, value]) => sum + w * value, 0)) / weight);

  const soonest = Math.min(...[...active, ...targets].map((item) => item.remaining_days ?? Number.POSITIVE_INFINITY));
  if (soonest === 0) score = Math.min(score, ATTENTION_FROM - 1);
  else if (soonest <= CRITICAL_DAYS) score = Math.min(score, HEALTHY_FROM - 1);

  return {
    ...base,
    score,
    status: score >= HEALTHY_FROM ? "healthy" : score >= ATTENTION_FROM ? "attention" : "critical",
  };
}
