import { LoaderCircle, Trash2 } from "lucide-react";
import { useEffect, useState } from "react";
import { Badge, Dot } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { ConfirmDialog, Sheet } from "@/components/ui/dialog";
import { Empty, LoadError, Notice, Skeleton } from "@/components/ui/feedback";
import { SwitchRow } from "@/components/ui/switch";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { toast } from "@/components/ui/toast";
import { keys, useAction, useDomainDetail, useDomains, useNotificationSettings } from "@/hooks/use-api";
import { hasNewerCheck } from "@/hooks/use-check";
import { ME_KEY, useMe } from "@/hooks/use-session";
import { useI18n } from "@/i18n";
import { ApiError, api } from "@/lib/api";
import { severityForDays } from "@/lib/domain-status";
import type { Domain, DomainDetail } from "@/types/api";
import { AlertsTab } from "./AlertsTab";
import { CheckButton } from "./CheckButton";
import { HistoryTab } from "./HistoryTab";
import { RegistrationTab } from "./RegistrationTab";
import { TargetsTab } from "./TargetsTab";

function Facts({ domain }: { domain: Domain }) {
  const { t } = useI18n();
  const { format } = useMe();
  const privateSuffix = domain.expiry_source === "psl";
  const withheld = domain.expiry_source === "unpublished";
  const manual = domain.expiry_source === "manual";
  const missingExpiry = privateSuffix ? t.table.untrackedExpiry : withheld ? t.checkErrors.no_expiry : t.common.unknown;
  const sourceLabel = manual
    ? t.table.manual
    : withheld
      ? t.table.registry
      : domain.expiry_source
        ? domain.expiry_source.toUpperCase()
        : t.common.unknown;
  const facts = [
    {
      label: t.detail.expiry,
      value: domain.expires_at === null ? missingExpiry : format.date(domain.expires_at),
    },
    { label: t.detail.registrar, value: domain.registrar || (privateSuffix ? "—" : t.common.unknown) },
    { label: t.detail.source, value: sourceLabel },
    {
      label: t.detail.lastCheck,
      value: domain.last_checked_at === null ? t.common.never : format.relative(domain.last_checked_at),
    },
  ];
  return (
    <dl className="grid grid-cols-2 gap-x-4 gap-y-3 px-4 pb-4 sm:grid-cols-4 sm:px-5">
      {facts.map((fact) => (
        <div key={fact.label} className="min-w-0">
          <dt className="text-xs text-muted-foreground">{fact.label}</dt>
          <dd className="mt-0.5 text-sm font-medium break-words tabular-nums">{fact.value}</dd>
        </div>
      ))}
    </dl>
  );
}

function SheetBody({
  domain,
  loadingHistory,
  onClose,
}: {
  domain: DomainDetail;
  loadingHistory: boolean;
  onClose: () => void;
}) {
  const { t } = useI18n();
  const { data: settings } = useNotificationSettings();
  const [confirming, setConfirming] = useState(false);
  const pause = useAction((paused: boolean) => api.updateDomain(domain.id, { notify_paused: paused }), {
    invalidate: [keys.domain(domain.id), keys.domains],
    onSuccess: (_, paused) => toast.ok(paused ? t.detail.pausedToast : t.detail.resumedToast),
  });
  const remove = useAction(() => api.deleteDomain(domain.id), {
    invalidate: [keys.domains, keys.notifications, ME_KEY],
    onSuccess: () => {
      toast.ok(t.detail.deleted(domain.name));
      setConfirming(false);
      onClose();
    },
  });

  return (
    <>
      <Facts domain={domain} />
      {domain.last_error && (
        <Notice
          tone="warn"
          title={t.detail.lastError(t.checkErrors[domain.last_error] ?? domain.last_error)}
          className="mx-4 mb-4 sm:mx-5"
        >
          {domain.expires_at !== null && domain.expiry_source !== "manual" && t.detail.keepsOld}
        </Notice>
      )}
      <div className="flex flex-wrap items-center gap-x-5 gap-y-3 border-y bg-card-muted px-4 py-3 sm:px-5">
        <CheckButton domain={domain} />
        <SwitchRow
          label={t.detail.pause}
          checked={pause.isPending ? pause.variables : domain.notify_paused}
          disabled={pause.isPending}
          onCheckedChange={(paused) => pause.mutate(paused)}
          rowClassName="flex-row-reverse gap-2.5"
        />
        <Button variant="dangerOutline" size="sm" className="ml-auto" onClick={() => setConfirming(true)}>
          <Trash2 />
          {t.detail.deleteDomain}
        </Button>
      </div>
      <Tabs defaultValue="ssl" className="flex min-h-0 flex-1 flex-col">
        <TabsList className="shrink-0 pt-1">
          <TabsTrigger value="ssl">
            {t.detail.tabs.ssl}
            <Badge>{domain.ssl_targets.length}</Badge>
          </TabsTrigger>
          <TabsTrigger value="registration">{t.detail.tabs.registration}</TabsTrigger>
          <TabsTrigger value="alerts">{t.detail.tabs.alerts}</TabsTrigger>
          <TabsTrigger value="history">
            {t.detail.tabs.history}
            {loadingHistory && <LoaderCircle aria-hidden className="size-3 animate-spin text-muted-foreground" />}
          </TabsTrigger>
        </TabsList>
        <div className="min-h-0 flex-1 overflow-y-auto">
          <TabsContent value="ssl">
            <TargetsTab domain={domain} />
          </TabsContent>
          <TabsContent value="registration">
            <RegistrationTab
              key={JSON.stringify([domain.manual_expiry, domain.manual_registrar])}
              domain={domain}
            />
          </TabsContent>
          <TabsContent value="alerts">
            {/* Remount on saved changes so the form starts from server values. */}
            <AlertsTab
              key={JSON.stringify([domain.custom_domain_days, domain.custom_ssl_days, domain.notes])}
              domain={domain}
              settings={settings}
            />
          </TabsContent>
          <TabsContent value="history">
            <HistoryTab domain={domain} loading={loadingHistory} />
          </TabsContent>
        </div>
      </Tabs>
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t.detail.deleteTitle(domain.name)}
        body={t.detail.deleteBody}
        confirm={t.common.delete}
        busy={remove.isPending}
        onConfirm={() => remove.mutate()}
      />
    </>
  );
}

function ExpiryBadge({ domain }: { domain: Domain }) {
  const { t } = useI18n();
  if (domain.expiry_source === "unpublished") return <Badge>{t.table.withheld}</Badge>;
  if (domain.expiry_source === "psl") return <Badge>{t.table.privateSuffix}</Badge>;
  if (domain.remaining_days === null) {
    return <Badge>{domain.last_checked_at === null ? t.table.pending : t.common.unknown}</Badge>;
  }
  const tone = domain.notify_paused ? "idle" : severityForDays(domain.remaining_days);
  return (
    <Badge tone={tone}>
      <Dot tone={tone} className="size-1.5" />
      {domain.remaining_days === 0 ? t.common.expired : t.common.days(domain.remaining_days)}
    </Badge>
  );
}

function SheetForDomain({ id, open, onClose }: { id: number; open: boolean; onClose: () => void }) {
  const { t } = useI18n();
  const { data: list, dataUpdatedAt: listUpdatedAt } = useDomains();
  const { data: detail, error, isPlaceholderData, refetch } = useDomainDetail(id, open);
  const missing = error instanceof ApiError && error.status === 404;
  // The list already knows the domain fields, so the sheet opens instantaneously.
  const listed = list?.find((domain) => domain.id === id);
  const known = detail ?? listed;
  // A check may end after its button stopped polling. Only the list refreshes
  // by itself, so let it bring the open detail along.
  const outdated = open && !isPlaceholderData && !!listed && !!detail && hasNewerCheck(listed, detail);
  useEffect(() => {
    if (outdated) void refetch();
  }, [outdated, listUpdatedAt, refetch]);
  return (
    <Sheet
      open={open}
      onOpenChange={(next) => !next && onClose()}
      title={known?.name ?? (missing ? t.errors.not_found : t.common.loading)}
      description={t.detail.description}
      header={
        known && !missing ? (
          <div className="mt-1.5">
            <ExpiryBadge domain={known} />
          </div>
        ) : null
      }
    >
      {missing ? (
        <Empty title={t.detail.notFound} />
      ) : detail ? (
        <SheetBody domain={detail} loadingHistory={isPlaceholderData} onClose={onClose} />
      ) : error ? (
        <div className="px-4 sm:px-5">
          <LoadError message={t.detail.loadError} onRetry={() => void refetch()} />
        </div>
      ) : (
        <div className="space-y-4 px-4 sm:px-5">
          <Skeleton className="h-10" />
          <Skeleton className="h-12" />
          <Skeleton className="h-40" />
        </div>
      )}
    </Sheet>
  );
}

export function DomainSheet({ id, onClose }: { id: number | null; onClose: () => void }) {
  // Keep the last domain mounted, so the closing animation has content.
  const [shown, setShown] = useState(id);
  if (id !== null && id !== shown) setShown(id);
  return shown === null ? null : <SheetForDomain key={shown} id={shown} open={id !== null} onClose={onClose} />;
}
