import { ShieldAlert, ShieldCheck, ShieldQuestion } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { Tooltip } from "@/components/ui/tooltip";
import { useI18n } from "@/i18n";
import { targetIssue, targetSeverity, type TargetIssue } from "@/lib/domain-status";
import type { SslTarget } from "@/types/api";

/** Compact target state for table rows: subdomain, days left and the main issue. */
export function SslPill({ target, domain }: { target: SslTarget; domain: string }) {
  const { t } = useI18n();
  const issue = targetIssue(target);
  const severity = targetSeverity(target);
  const Icon = issue ? ShieldAlert : target.remaining_days === null ? ShieldQuestion : ShieldCheck;
  const sub = target.host === domain ? "" : target.host.slice(0, -(domain.length + 1));
  const short: Partial<Record<TargetIssue, string>> = { san: "SAN", ca: "CA", error: t.detail.error };
  const text = [
    sub,
    target.remaining_days === null ? null : t.common.dayShort(target.remaining_days),
    issue && short[issue],
  ].filter(Boolean);
  const status = issue
    ? issue === "error"
      ? (t.checkErrors[target.last_error] ?? t.radar.issue.error)
      : t.radar.issue[issue]
    : target.remaining_days === null
      ? t.table.pending
      : t.common.days(target.remaining_days);
  const label = `${target.host}:${target.port}`;
  return (
    <Tooltip
      content={
        <>
          <strong className="block font-semibold">{label}</strong>
          {status}
          {target.issuer && ` · ${target.issuer}`}
        </>
      }
    >
      <Badge tone={severity} className="max-w-36" tabIndex={0} aria-label={`${label}, ${status}`}>
        <Icon aria-hidden />
        <span className="truncate">{text.join(" · ") || "…"}</span>
      </Badge>
    </Tooltip>
  );
}
