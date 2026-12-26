import { Mail, Send } from "lucide-react";
import { useState } from "react";
import { Pager } from "@/components/Pager";
import { Card, CardHeader } from "@/components/ui/card";
import { Empty, LoadError, Skeleton } from "@/components/ui/feedback";
import { Select } from "@/components/ui/input";
import { Table, Td, Th } from "@/components/ui/table";
import { DEFAULT_HISTORY_PAGE_SIZE, useDomains, useNotificationHistory } from "@/hooks/use-api";
import { useMe } from "@/hooks/use-session";
import { useI18n } from "@/i18n";
import { cn } from "@/lib/utils";
import type { Channel, NotificationItem, NotificationQuery, NotificationStatus } from "@/types/api";
import { NotificationStatusBadge } from "./NotificationStatusBadge";

const PAGE_SIZE = DEFAULT_HISTORY_PAGE_SIZE;
const STATUSES: NotificationStatus[] = ["sent", "pending", "failed", "skipped"];

function Row({ item }: { item: NotificationItem }) {
  const { t } = useI18n();
  const { format } = useMe();
  const Icon = item.channel === "telegram" ? Send : Mail;
  const failure = item.status !== "sent" && item.last_error;
  return (
    <tr className="last:[&>td]:border-b-0">
      <Td className="text-xs whitespace-nowrap text-muted-foreground tabular-nums">
        {format.dateTime(item.sent_at ?? item.created_at)}
      </Td>
      <Td className="min-w-44">
        <span className="block font-medium break-all">
          {item.target_host ? `${item.target_host}:${item.target_port ?? 443}` : item.domain_name}
        </span>
        <span className="text-xs text-muted-foreground">
          {item.kind === "ssl" ? t.common.ssl : t.common.domain} · {t.detail.expiresOn(format.date(item.expires_at))}
        </span>
      </Td>
      <Td className="whitespace-nowrap">{t.schedule.threshold(item.threshold_days)}</Td>
      <Td className="whitespace-nowrap">
        <span className="inline-flex items-center gap-1.5">
          <Icon aria-hidden className="size-3.5 text-muted-foreground" />
          {item.channel === "telegram" ? t.common.telegram : t.common.email}
        </span>
      </Td>
      <Td>
        <NotificationStatusBadge status={item.status} />
        {failure && (
          <span className="mt-1 block max-w-64 truncate text-xs text-muted-foreground" title={item.last_error}>
            {t.history.attempts(item.attempts)} · {item.last_error}
          </span>
        )}
      </Td>
    </tr>
  );
}

export function HistoryCard() {
  const { t } = useI18n();
  const { data: domains } = useDomains();
  const [channel, setChannel] = useState<Channel | "">("");
  const [status, setStatus] = useState<NotificationStatus | "">("");
  const [domainId, setDomainId] = useState("");
  const [page, setPage] = useState(1);
  const queryParams: NotificationQuery = {
    ...(channel ? { channel } : {}),
    ...(status ? { status } : {}),
    ...(domainId ? { domain_id: Number(domainId) } : {}),
    page,
    page_size: PAGE_SIZE,
  };
  const { data, isError, isPlaceholderData, refetch } = useNotificationHistory(queryParams);
  const filtered = Boolean(channel || status || domainId);

  return (
    <Card className="overflow-hidden">
      <CardHeader
        className="flex-wrap"
        title={t.history.title}
        subtitle={t.history.subtitle}
        action={
          <div className="flex flex-wrap gap-2">
            <Select
              aria-label={t.history.channel}
              value={channel}
              onChange={(event) => {
                setChannel(event.target.value as Channel | "");
                setPage(1);
              }}
            >
              <option value="">{t.history.allChannels}</option>
              <option value="telegram">{t.common.telegram}</option>
              <option value="email">{t.common.email}</option>
            </Select>
            <Select
              aria-label={t.history.status}
              value={status}
              onChange={(event) => {
                setStatus(event.target.value as NotificationStatus | "");
                setPage(1);
              }}
            >
              <option value="">{t.history.allStatuses}</option>
              {STATUSES.map((value) => (
                <option key={value} value={value}>
                  {t.history.statuses[value]}
                </option>
              ))}
            </Select>
            <Select
              aria-label={t.history.domain}
              value={domainId}
              className="max-w-52"
              onChange={(event) => {
                setDomainId(event.target.value);
                setPage(1);
              }}
            >
              <option value="">{t.history.allDomains}</option>
              {domains?.map((domain) => (
                <option key={domain.id} value={domain.id}>
                  {domain.name}
                </option>
              ))}
            </Select>
          </div>
        }
      />
      <div className="border-t">
        {isError && !data ? (
          <div className="p-5">
            <LoadError message={t.history.loadError} onRetry={() => void refetch()} />
          </div>
        ) : !data ? (
          <Skeleton className="m-5 h-32" />
        ) : data.items.length === 0 ? (
          <Empty title={filtered ? t.history.emptyFiltered : t.history.empty} />
        ) : (
          <div className={cn("transition-opacity", isPlaceholderData && "opacity-60")}>
            <Table>
              <thead>
                <tr>
                  <Th>{t.history.time}</Th>
                  <Th>{t.history.subject}</Th>
                  <Th>{t.history.threshold}</Th>
                  <Th>{t.history.channel}</Th>
                  <Th>{t.history.status}</Th>
                </tr>
              </thead>
              <tbody>
                {data.items.map((item) => (
                  <Row key={item.id} item={item} />
                ))}
              </tbody>
            </Table>
          </div>
        )}
      </div>
      {data && <Pager page={page} pages={Math.ceil(data.total / data.page_size)} onChange={setPage} />}
    </Card>
  );
}
