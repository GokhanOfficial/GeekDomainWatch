import { LoaderCircle } from "lucide-react";
import { NotificationStatusBadge } from "@/components/notifications/NotificationStatusBadge";
import { Badge } from "@/components/ui/badge";
import { Skeleton } from "@/components/ui/feedback";
import { Table, Td, Th } from "@/components/ui/table";
import { useMe } from "@/hooks/use-session";
import { useI18n } from "@/i18n";
import type { CheckLog, DomainDetail } from "@/types/api";

export function HistoryTab({ domain, loading = false }: { domain: DomainDetail; loading?: boolean }) {
  const { t } = useI18n();
  const { format } = useMe();

  if (loading) {
    return (
      <div role="status" aria-busy="true" className="space-y-3 px-4 py-4 sm:px-5">
        <div className="flex items-center gap-2 text-xs text-muted-foreground">
          <LoaderCircle aria-hidden className="size-3.5 animate-spin text-brand" />
          <span>{t.common.loading}</span>
        </div>
        <Skeleton className="h-9" />
        <Skeleton className="h-9" />
        <Skeleton className="h-9" />
      </div>
    );
  }

  function subject(log: CheckLog) {
    if (log.kind === "domain") return domain.name;
    const target = domain.ssl_targets.find((item) => item.id === log.target_id);
    return target ? `${target.host}:${target.port}` : t.detail.removedTarget;
  }

  return (
    <>
      {domain.check_logs.length === 0 ? (
        <p className="px-4 py-6 text-sm text-muted-foreground sm:px-5">{t.detail.historyEmpty}</p>
      ) : (
        <Table>
          <thead>
            <tr>
              <Th>{t.detail.time}</Th>
              <Th>{t.detail.check}</Th>
              <Th>{t.detail.result}</Th>
              <Th className="text-right">{t.detail.duration}</Th>
            </tr>
          </thead>
          <tbody>
            {domain.check_logs.map((log) => (
              <tr key={log.id}>
                <Td className="text-xs whitespace-nowrap text-muted-foreground tabular-nums">
                  {format.dateTime(log.checked_at)}
                </Td>
                <Td>
                  <span className="block text-xs font-medium break-all">{subject(log)}</span>
                  <span className="text-2xs text-muted-foreground">
                    {log.source === "unpublished" ? t.table.registry : (log.source || (log.kind === "ssl" ? "tls" : "rdap")).toUpperCase()}
                  </span>
                </Td>
                <Td>
                  <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                    {log.source === "unpublished" ? (
                      <Badge>{t.checkErrors.no_expiry}</Badge>
                    ) : log.source === "psl" ? (
                      <Badge>{t.table.untrackedExpiry}</Badge>
                    ) : (
                      <Badge tone={log.status === "ok" ? "ok" : "warn"}>
                        {log.status === "ok" ? t.detail.ok : t.detail.error}
                      </Badge>
                    )}
                    <span className="text-xs text-muted-foreground tabular-nums">
                      {log.status === "error"
                        ? (t.checkErrors[log.error_code] ?? log.error_code)
                        : log.expires_at !== null && t.detail.expiresOn(format.date(log.expires_at))}
                    </span>
                  </div>
                </Td>
                <Td className="text-right text-xs whitespace-nowrap text-muted-foreground tabular-nums">
                  {log.duration_ms} ms
                </Td>
              </tr>
            ))}
          </tbody>
        </Table>
      )}
      <section className="px-4 py-4 sm:px-5">
        <h3 className="text-sm font-semibold">{t.detail.recentAlerts}</h3>
        {domain.notifications.length === 0 ? (
          <p className="mt-1 text-sm text-muted-foreground">{t.detail.noAlerts}</p>
        ) : (
          <ul className="mt-2 space-y-2">
            {domain.notifications.map((item) => (
              <li key={item.id} className="flex items-center gap-2.5 text-xs">
                <span className="w-24 shrink-0 text-muted-foreground tabular-nums">
                  {format.dateTime(item.sent_at ?? item.created_at)}
                </span>
                <span className="min-w-0 flex-1 truncate">
                  {item.channel === "telegram" ? t.common.telegram : t.common.email}
                  {" · "}
                  {item.kind === "ssl" ? (item.target_host ?? t.common.ssl) : t.common.domain}
                  {" · "}
                  {t.schedule.threshold(item.threshold_days)}
                </span>
                <NotificationStatusBadge status={item.status} />
              </li>
            ))}
          </ul>
        )}
      </section>
    </>
  );
}
