import { Dot, type Tone } from "@/components/ui/badge";
import { Skeleton } from "@/components/ui/feedback";
import { useMe } from "@/hooks/use-session";
import { useI18n } from "@/i18n";
import type { ActiveChannels } from "@/lib/domain-status";
import type { Health } from "@/lib/health";
import { cn } from "@/lib/utils";

const STATUS_TEXT = { healthy: "text-ok-ink", attention: "text-warn-ink", critical: "text-crit-ink" };

/** Same hemispheres as the logo: domains on top, certificates below. */
const ARCS = {
  domain: { path: "M12 56A48 48 0 0 1 108 56", healthy: "stroke-foreground" },
  ssl: { path: "M12 64A48 48 0 0 0 108 64", healthy: "stroke-brand" },
};

function arcColor(half: keyof typeof ARCS, score: number) {
  if (score >= 78) return ARCS[half].healthy;
  return score >= 55 ? "stroke-warn" : "stroke-crit";
}

function Arc({ half, score }: { half: keyof typeof ARCS; score: number | null }) {
  const { path } = ARCS[half];
  return (
    <>
      <path d={path} className="stroke-border" />
      {score !== null && (
        <path
          d={path}
          pathLength={100}
          strokeDasharray="100 100"
          strokeDashoffset={100 - score}
          className={cn("score-arc", arcColor(half, score))}
        />
      )}
    </>
  );
}

function Hemisphere({ half }: { half: keyof typeof ARCS }) {
  return (
    <svg viewBox="0 0 12 12" aria-hidden className="size-3 shrink-0">
      {half === "domain" ? (
        <path d="M1 6.5A5 5 0 0 1 11 6.5Z" className="fill-foreground" />
      ) : (
        <path d="M1 5.5A5 5 0 0 0 11 5.5Z" className="fill-brand" />
      )}
    </svg>
  );
}

interface Props {
  health: Health | null;
  channels: ActiveChannels;
}

export function HealthPane({ health, channels }: Props) {
  const { t } = useI18n();
  const { format } = useMe();
  if (!health) {
    return (
      <div className="flex h-full flex-col px-5 pt-4.5 pb-4">
        <Skeleton className="h-5 w-44" />
        <div className="flex flex-1 items-center gap-5 py-4 lg:flex-col lg:justify-center lg:gap-3">
          <Skeleton className="size-32 shrink-0 rounded-full lg:size-40" />
          <div className="space-y-1.5">
            <Skeleton className="h-4 w-36 lg:mx-auto" />
            <Skeleton className="h-3 w-44 lg:mx-auto" />
          </div>
        </div>
        <div className="space-y-2 border-t pt-3">
          <Skeleton className="h-4 w-full" />
          <Skeleton className="h-4 w-full" />
          <Skeleton className="h-4 w-full" />
        </div>
      </div>
    );
  }
  const { score, status } = health;
  const channelText =
    channels.telegram && channels.email
      ? t.health.both
      : channels.telegram
        ? t.health.telegramOnly
        : channels.email
          ? t.health.emailOnly
          : t.health.none;
  const channelTone: Tone = channels.telegram || channels.email ? "ok" : "crit";
  const rows = [
    { icon: <Hemisphere half="domain" />, label: t.health.domains, value: t.health.domainsOk(health.domainsSafe, health.domainsTotal) },
    { icon: <Hemisphere half="ssl" />, label: t.health.ssl, value: t.health.sslOk(health.sslClean, health.sslTotal) },
    { icon: <Dot tone={channelTone} className="mx-0.5" />, label: t.health.channels, value: channelText },
  ];
  return (
    <div className="flex h-full flex-col px-5 pt-4.5 pb-4">
      <h2 className="text-[0.9375rem] leading-5 font-semibold tracking-[-0.01em]">{t.health.title}</h2>
      <div className="flex flex-1 items-center gap-5 py-4 lg:flex-col lg:justify-center lg:gap-3 lg:text-center">
        <div
          role="img"
          aria-label={score === null ? t.health.empty : t.health.gauge(score)}
          className="relative size-32 shrink-0 lg:size-40"
        >
          <svg viewBox="0 0 120 120" fill="none" strokeWidth="9" className="size-full">
            <Arc half="domain" score={health.domainScore} />
            <Arc half="ssl" score={health.sslScore} />
          </svg>
          <div className="absolute inset-0 flex flex-col items-center justify-center">
            <span className="text-3xl leading-none font-semibold tracking-[-0.04em] lg:text-4xl">
              {score === null ? "–" : format.percent(score)}
            </span>
            {score !== null && (
              <span className={cn("mt-1.5 text-xs font-semibold", STATUS_TEXT[status])}>{t.health.status[status]}</span>
            )}
          </div>
        </div>
        <div>
          <p className="text-sm font-semibold">{score === null ? t.health.empty : t.health.headline[status]}</p>
          <p className="mt-0.5 text-xs text-muted-foreground">{score === null ? t.health.emptyNote : t.health.note}</p>
        </div>
      </div>
      <dl className="space-y-2 border-t pt-3">
        {rows.map((row) => (
          <div key={row.label} className="flex items-center justify-between gap-3 text-xs">
            <dt className="flex items-center gap-2 text-foreground-2">
              {row.icon}
              {row.label}
            </dt>
            <dd className="font-semibold tabular-nums">{row.value}</dd>
          </div>
        ))}
      </dl>
    </div>
  );
}
