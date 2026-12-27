import { useQueryClient } from "@tanstack/react-query";
import { Mail, Pause, Search, Send, TriangleAlert } from "lucide-react";
import { ToggleGroup } from "radix-ui";
import { useDeferredValue, useMemo, useState } from "react";
import { CheckButton } from "@/components/domain/CheckButton";
import { ExpiryBar } from "@/components/domain/ExpiryBar";
import { SslPill } from "@/components/domain/SslPill";
import { Link } from "@/components/Link";
import { Pager } from "@/components/Pager";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Empty, Skeleton } from "@/components/ui/feedback";
import { Input, Select } from "@/components/ui/input";
import { Table, Td, Th } from "@/components/ui/table";
import { Tooltip } from "@/components/ui/tooltip";
import { prefetchDomainDetail } from "@/hooks/use-api";
import { useMedia } from "@/hooks/use-media";
import { useMe } from "@/hooks/use-session";
import { useI18n } from "@/i18n";
import {
  countByFilter,
  isAwaitingFirstCheck,
  selectDomains,
  severityForDays,
  type ActiveChannels,
  type DomainFilter,
  type DomainSort,
} from "@/lib/domain-status";
import { loadAddDomainDialog } from "@/lib/prefetch";
import { cn } from "@/lib/utils";
import type { Domain } from "@/types/api";

const PAGE_SIZE = 25;
const FILTERS: DomainFilter[] = ["all", "urgent", "ssl", "error", "paused"];
const SORTS: DomainSort[] = ["expiry", "ssl", "name", "created"];
const MAX_PILLS = 3;

function NameCell({ domain }: { domain: Domain }) {
  const { t } = useI18n();
  const client = useQueryClient();
  const warm = () => prefetchDomainDetail(client, domain.id);
  return (
    <div className="min-w-0">
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
        <Link
          href={`/domains/${domain.id}`}
          onMouseEnter={warm}
          onFocus={warm}
          className="rounded-sm text-sm font-semibold break-all outline-none hover:text-brand-ink focus-visible:ring-3 focus-visible:ring-ring"
        >
          {domain.name}
        </Link>
        {domain.notify_paused && (
          <Badge>
            <Pause aria-hidden />
            {t.table.paused}
          </Badge>
        )}
        {domain.last_error && (
          <Tooltip content={t.checkErrors[domain.last_error] ?? domain.last_error}>
            <Badge tone="warn" tabIndex={0}>
              <TriangleAlert aria-hidden />
              {t.add.status.error}
            </Badge>
          </Tooltip>
        )}
      </div>
      <p className="mt-0.5 truncate text-xs text-muted-foreground">
        {domain.registrar || (domain.expiry_source === "psl" ? t.table.privateSuffix : t.table.noRegistrar)}
      </p>
    </div>
  );
}

function ExpiryCell({ domain }: { domain: Domain }) {
  const { t } = useI18n();
  const { format } = useMe();
  if (domain.expiry_source === "unpublished") return <Badge>{t.checkErrors.no_expiry}</Badge>;
  if (domain.expiry_source === "psl") return <Badge>{t.table.untrackedExpiry}</Badge>;
  if (domain.remaining_days === null || domain.expires_at === null) {
    return (
      <span className="text-xs text-muted-foreground">
        {isAwaitingFirstCheck(domain) && !domain.last_error ? t.table.pending : t.common.unknown}
      </span>
    );
  }
  const severity = domain.notify_paused ? "idle" : severityForDays(domain.remaining_days);
  return (
    <div className="flex flex-col gap-1 whitespace-nowrap">
      <span className="flex items-baseline gap-2">
        <span className={cn("font-semibold", severity === "crit" && "text-crit-ink", severity === "warn" && "text-warn-ink")}>
          {domain.remaining_days === 0 ? t.common.expired : t.common.days(domain.remaining_days)}
        </span>
        <span className="text-xs text-muted-foreground tabular-nums">{format.date(domain.expires_at)}</span>
      </span>
      <ExpiryBar days={domain.remaining_days} severity={severity} />
    </div>
  );
}

function SslCell({ domain }: { domain: Domain }) {
  const { t } = useI18n();
  if (domain.ssl_targets.length === 0) return <span className="text-xs text-muted-foreground">{t.table.noTargets}</span>;
  const extra = domain.ssl_targets.length - MAX_PILLS;
  return (
    <div className="flex max-w-80 flex-wrap gap-1">
      {domain.ssl_targets.slice(0, MAX_PILLS).map((target) => (
        <SslPill key={target.id} target={target} domain={domain.name} />
      ))}
      {extra > 0 && <Badge>{t.table.more(extra)}</Badge>}
    </div>
  );
}

function ChannelCell({ domain, channels }: { domain: Domain; channels: ActiveChannels }) {
  const { t } = useI18n();
  const items = [
    { on: channels.telegram && !domain.notify_paused, name: t.common.telegram, Icon: Send },
    { on: channels.email && !domain.notify_paused, name: t.common.email, Icon: Mail },
  ];
  const days = domain.effective_domain_days;
  return (
    <div className="whitespace-nowrap">
      <div className="flex gap-1">
        {items.map(({ on, name, Icon }) => {
          const label = on ? t.table.channelOn(name) : t.table.channelOff(name);
          return (
            <span
              key={name}
              role="img"
              aria-label={label}
              title={label}
              className={cn(
                "grid h-5 w-6 place-items-center rounded-[5px] border",
                on ? "border-brand/25 bg-brand-soft text-brand-ink" : "text-faint",
              )}
            >
              <Icon aria-hidden className="size-3" />
            </span>
          );
        })}
      </div>
      <p className="mt-1 text-2xs text-muted-foreground tabular-nums">
        {days.slice(0, 3).map(t.common.dayShort).join(", ")}
        {days.length > 3 && ` ${t.table.more(days.length - 3)}`}
      </p>
    </div>
  );
}

function DetailLink({ domain }: { domain: Domain }) {
  const { t } = useI18n();
  const client = useQueryClient();
  const warm = () => prefetchDomainDetail(client, domain.id);
  return (
    <Button variant="outline" size="sm" asChild>
      <Link href={`/domains/${domain.id}`} onMouseEnter={warm} onFocus={warm} aria-label={`${domain.name}: ${t.table.detail}`}>
        {t.table.detail}
      </Link>
    </Button>
  );
}

interface RowsProps {
  domains: Domain[];
  channels: ActiveChannels;
}

function WideTable({ domains, channels }: RowsProps) {
  const { t } = useI18n();
  return (
    <Table>
      <thead>
        <tr>
          <Th>{t.table.domain}</Th>
          <Th>{t.table.renewal}</Th>
          <Th>{t.table.ssl}</Th>
          <Th>{t.table.channels}</Th>
          <Th className="text-right">{t.table.actions}</Th>
        </tr>
      </thead>
      <tbody>
        {domains.map((domain) => (
          <tr key={domain.id} className="transition-colors last:[&>td]:border-b-0 hover:bg-card-muted">
            <Td className="max-w-72">
              <NameCell domain={domain} />
            </Td>
            <Td>
              <ExpiryCell domain={domain} />
            </Td>
            <Td>
              <SslCell domain={domain} />
            </Td>
            <Td>
              <ChannelCell domain={domain} channels={channels} />
            </Td>
            <Td>
              <div className="flex justify-end gap-1.5">
                <CheckButton domain={domain} compact />
                <DetailLink domain={domain} />
              </div>
            </Td>
          </tr>
        ))}
      </tbody>
    </Table>
  );
}

function NarrowList({ domains }: RowsProps) {
  return (
    <ul className="divide-y">
      {domains.map((domain) => (
        <li key={domain.id} className="space-y-2.5 px-4 py-3.5">
          <div className="flex items-start justify-between gap-3">
            <NameCell domain={domain} />
            <CheckButton domain={domain} compact />
          </div>
          <div className="flex items-end justify-between gap-3">
            <ExpiryCell domain={domain} />
            <DetailLink domain={domain} />
          </div>
          <SslCell domain={domain} />
        </li>
      ))}
    </ul>
  );
}

interface Props {
  domains: Domain[] | undefined;
  channels: ActiveChannels;
  onAdd: () => void;
}

export function DomainList({ domains, channels, onAdd }: Props) {
  const { t } = useI18n();
  const wide = useMedia("(min-width: 48rem)", true);
  const [search, setSearch] = useState("");
  const [filter, setFilter] = useState<DomainFilter>("all");
  const [sort, setSort] = useState<DomainSort>("expiry");
  const [page, setPage] = useState(1);
  const query = useDeferredValue(search);
  const counts = useMemo(() => countByFilter(domains ?? []), [domains]);
  const matches = useMemo(() => selectDomains(domains ?? [], query, filter, sort), [domains, query, filter, sort]);

  if (!domains) {
    return (
      <Card className="overflow-hidden">
        <div className="flex flex-wrap items-center gap-2.5 border-b px-4 py-3 sm:px-5">
          <Skeleton className="h-8.5 w-full sm:w-64" />
          <Skeleton className="h-7.5 w-60" />
          <Skeleton className="ml-auto h-8.5 w-36 max-sm:w-full" />
        </div>
        <div className="space-y-3 p-4 sm:p-5">
          {[0, 1, 2, 3].map((row) => (
            <Skeleton key={row} className="h-11" />
          ))}
        </div>
      </Card>
    );
  }
  if (domains.length === 0) {
    const warmAdd = () => {
      void loadAddDomainDialog();
    };
    return (
      <Card>
        <Empty
          title={t.table.emptyTitle}
          action={
            <Button onClick={onAdd} onMouseEnter={warmAdd} onFocus={warmAdd}>
              {t.nav.addDomain}
            </Button>
          }
        >
          {t.table.emptyBody}
        </Empty>
      </Card>
    );
  }

  const pages = Math.max(1, Math.ceil(matches.length / PAGE_SIZE));
  const current = Math.min(page, pages);
  const visible = matches.slice((current - 1) * PAGE_SIZE, current * PAGE_SIZE);
  const Rows = wide ? WideTable : NarrowList;

  return (
    <Card aria-label={t.table.title} className="overflow-hidden">
      <div className="flex flex-wrap items-center gap-2.5 border-b px-4 py-3 sm:px-5">
        <div className="relative w-full sm:w-64">
          <Search aria-hidden className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground" />
          <Input
            type="search"
            value={search}
            placeholder={t.table.search}
            aria-label={t.table.search}
            className="pl-8"
            onChange={(event) => {
              setSearch(event.target.value);
              setPage(1);
            }}
          />
        </div>
        <ToggleGroup.Root
          type="single"
          value={filter}
          aria-label={t.table.filters}
          className="-mx-1 flex min-w-0 gap-1 overflow-x-auto px-1 py-0.5"
          onValueChange={(value) => {
            setFilter((value || "all") as DomainFilter);
            setPage(1);
          }}
        >
          {FILTERS.map((value) => (
            <ToggleGroup.Item
              key={value}
              value={value}
              className="inline-flex h-7.5 shrink-0 items-center gap-1.5 rounded-md px-2.5 text-xs font-medium whitespace-nowrap text-muted-foreground outline-none transition-colors hover:bg-subtle hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring data-[state=on]:bg-brand-soft data-[state=on]:text-brand-ink dark:hover:bg-card-muted"
            >
              {t.table.filter[value]}
              <span
                className={cn(
                  "text-2xs tabular-nums",
                  value !== "all" && value !== "paused" && counts[value] > 0 ? "font-semibold text-crit-ink" : "opacity-80",
                )}
              >
                {counts[value]}
              </span>
            </ToggleGroup.Item>
          ))}
        </ToggleGroup.Root>
        <Select
          aria-label={t.table.sort}
          value={sort}
          onChange={(event) => setSort(event.target.value as DomainSort)}
          className="ml-auto max-sm:w-full"
        >
          {SORTS.map((value) => (
            <option key={value} value={value}>
              {t.table.sorts[value]}
            </option>
          ))}
        </Select>
      </div>
      {visible.length === 0 ? (
        <Empty
          title={t.table.noMatches}
          action={
            <Button
              variant="outline"
              size="sm"
              onClick={() => {
                setSearch("");
                setFilter("all");
              }}
            >
              {t.table.clearFilters}
            </Button>
          }
        />
      ) : (
        <Rows domains={visible} channels={channels} />
      )}
      <Pager page={current} pages={pages} onChange={setPage} />
    </Card>
  );
}
