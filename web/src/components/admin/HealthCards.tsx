import { RotateCw } from "lucide-react";
import type { ReactNode } from "react";
import { Dot, type Tone } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { LoadError, Skeleton } from "@/components/ui/feedback";
import { toast } from "@/components/ui/toast";
import { useAction } from "@/hooks/use-api";
import { useMe } from "@/hooks/use-session";
import { useI18n } from "@/i18n";
import { api } from "@/lib/api";
import type { AdminHealth, BotStatus } from "@/types/api";
import { adminKeys, useAdminHealth } from "./queries";

interface StatProps {
  label: string;
  value: ReactNode;
  tone?: Tone;
  detail: ReactNode;
  action?: ReactNode;
}

function Stat({ label, value, tone, detail, action }: StatProps) {
  return (
    <div className="flex flex-col bg-card px-4 py-4 sm:px-5">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="mt-1 flex flex-1 flex-col">
        <span className="flex items-center gap-2 text-2xl leading-8 font-semibold tracking-[-0.03em]">
          {tone && <Dot tone={tone} className="size-2" />}
          {value}
        </span>
        <span className="text-xs text-muted-foreground tabular-nums">{detail}</span>
        {action && <span className="mt-2.5">{action}</span>}
      </dd>
    </div>
  );
}

/** A stopped or missing bot is a choice, not an outage. */
const BOT_FAULT: Record<BotStatus, boolean> = { running: false, stopped: false, unconfigured: false, error: true };

export function serviceTone(health: AdminHealth): "ok" | "crit" {
  const fresh = (age: number | null) => age !== null && age <= health.health_max_age_secs;
  const botDown = BOT_FAULT[health.bot_status] || (health.bot_status === "running" && !fresh(health.bot_heartbeat_age_secs));
  return fresh(health.worker_heartbeat_age_secs) && !botDown ? "ok" : "crit";
}

export function HealthCards() {
  const { t } = useI18n();
  const { format } = useMe();
  const { data: health, isError, refetch } = useAdminHealth();
  const retry = useAction(api.admin.retryFailed, {
    invalidate: [adminKeys.health],
    onSuccess: ({ retried }) => toast.ok(t.admin.retried(retried)),
  });

  if (!health) {
    return isError ? (
      <LoadError message={t.admin.loadError} onRetry={() => void refetch()} />
    ) : (
      <Skeleton className="h-30 rounded-card" />
    );
  }
  const age = (seconds: number | null) =>
    seconds === null ? t.admin.noHeartbeat : format.relative(Date.now() / 1000 - seconds);
  const tone = serviceTone(health);
  return (
    <Card className="overflow-hidden">
      <dl className="grid gap-px bg-border sm:grid-cols-2 lg:grid-cols-4">
        <Stat label={t.admin.users} value={health.total_users} detail={t.admin.usersSub(health.active_users)} />
        <Stat
          label={t.admin.watched}
          value={`${health.total_domains} / ${health.total_ssl_targets}`}
          detail={t.admin.watchedSub}
        />
        <Stat
          label={t.admin.services}
          tone={tone}
          value={tone === "ok" ? t.admin.servicesOk : t.admin.servicesDown}
          detail={
            <>
              {t.admin.workerAge(age(health.worker_heartbeat_age_secs))}
              {" · "}
              {t.admin.botAge(
                health.bot_status === "running"
                  ? age(health.bot_heartbeat_age_secs)
                  : t.admin.bot.status[health.bot_status].toLocaleLowerCase(document.documentElement.lang),
              )}
            </>
          }
        />
        <Stat
          label={t.admin.outbox}
          tone={health.notifications_failed > 0 ? "warn" : "ok"}
          value={health.notifications_pending}
          detail={t.admin.outboxSub(health.notifications_sent, health.notifications_failed)}
          action={
            health.notifications_failed > 0 && (
              <Button variant="outline" size="sm" busy={retry.isPending} onClick={() => retry.mutate()}>
                {!retry.isPending && <RotateCw />}
                {t.admin.retryFailed}
              </Button>
            )
          }
        />
      </dl>
    </Card>
  );
}
