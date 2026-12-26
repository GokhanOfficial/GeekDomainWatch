import type { Severity } from "@/lib/domain-status";
import { cn } from "@/lib/utils";

const FILL: Record<Severity, string> = { crit: "fill-crit", warn: "fill-warn", ok: "fill-brand", idle: "fill-idle" };

/** Share of a one-year registration that is left. */
export function ExpiryBar({ days, severity }: { days: number; severity: Severity }) {
  const width = Math.max(2, Math.min(100, (days / 365) * 100));
  return (
    <svg aria-hidden viewBox="0 0 100 3" preserveAspectRatio="none" className="h-0.75 w-20 overflow-hidden rounded-full">
      <rect width="100" height="3" className="fill-border" />
      <rect width={width} height="3" className={cn(FILL[severity])} />
    </svg>
  );
}
