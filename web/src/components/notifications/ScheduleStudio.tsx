import { useQueryClient } from "@tanstack/react-query";
import { useMemo, useState } from "react";
import { DayEditor } from "@/components/domain/DayEditor";
import { Link } from "@/components/Link";
import { SaveBar } from "@/components/SaveBar";
import { Badge, Dot } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardHeader } from "@/components/ui/card";
import { Notice } from "@/components/ui/feedback";
import { Field } from "@/components/ui/field";
import { Select } from "@/components/ui/input";
import { toast } from "@/components/ui/toast";
import { keys, useAction, useDomains } from "@/hooks/use-api";
import { ME_KEY, useMe } from "@/hooks/use-session";
import { useI18n } from "@/i18n";
import { api } from "@/lib/api";
import { activeChannels } from "@/lib/domain-status";
import { browserTimeZone, timeZones } from "@/lib/format";
import { sameDays, upcomingAlerts, type UpcomingAlert } from "@/lib/thresholds";
import type { Locale, Me, NotificationSettings } from "@/types/api";

const PREVIEW_COUNT = 6;

function Preview({ alerts, draft, silent }: { alerts: UpcomingAlert[]; draft: boolean; silent: boolean }) {
  const { t } = useI18n();
  const { format } = useMe();
  return (
    <section className="border-t bg-card-muted px-4 py-4 sm:px-5 lg:border-t-0 lg:border-l">
      <div className="flex items-center justify-between gap-2">
        <h3 className="text-sm font-semibold">{t.schedule.preview}</h3>
        <Badge tone={draft ? "warn" : "ok"}>{draft ? t.schedule.previewDraft : t.schedule.previewLive}</Badge>
      </div>
      {silent && alerts.length > 0 && (
        <Notice tone="warn" className="mt-3">
          {t.schedule.noChannel}
        </Notice>
      )}
      {alerts.length === 0 ? (
        <p className="mt-2 text-sm text-muted-foreground">{t.schedule.previewEmpty}</p>
      ) : (
        <ol className="mt-2 divide-y">
          {alerts.slice(0, PREVIEW_COUNT).map((alert) => (
            <li key={alert.key} className="flex items-baseline gap-2.5 py-2.5">
              <Dot tone={alert.threshold === 0 ? "crit" : alert.kind === "ssl" ? "brand" : "idle"} />
              <div className="min-w-0 flex-1">
                <Link
                  href={`/domains/${alert.domainId}`}
                  className="block truncate rounded-sm text-sm font-medium outline-none hover:text-brand-ink focus-visible:ring-3 focus-visible:ring-ring"
                >
                  {alert.label}
                </Link>
                <p className="text-xs text-muted-foreground">
                  {alert.kind === "ssl" ? t.common.ssl : t.common.domain} · {t.schedule.threshold(alert.threshold)}
                </p>
              </div>
              <p className="shrink-0 text-right text-xs tabular-nums">
                <span className="block font-semibold">{format.relative(alert.at)}</span>
                <span className="text-muted-foreground">{format.dateTime(alert.at)}</span>
              </p>
            </li>
          ))}
        </ol>
      )}
    </section>
  );
}

function PreferenceFields() {
  const { t, locale, chooseLocale } = useI18n();
  const { me } = useMe();
  const client = useQueryClient();
  const detected = browserTimeZone();
  const zones = useMemo(() => timeZones(me.timezone, detected), [me.timezone, detected]);
  const save = useAction((timezone: string) => api.updatePreferences({ timezone, locale }), {
    // Manual expiry days end at midnight of the account's zone.
    invalidate: [keys.domains, ["domain"], keys.notifications],
    onSuccess: (_, timezone) => {
      client.setQueryData<Me>(ME_KEY, (old) => old && { ...old, timezone });
      toast.ok(t.schedule.preferencesSaved);
    },
  });
  return (
    <div className="grid gap-4 border-t px-4 py-4 sm:grid-cols-2 sm:px-5">
      <Field
        label={t.schedule.timezone}
        hint={
          detected !== me.timezone && (
            <Button variant="link" size="inline" onClick={() => save.mutate(detected)}>
              {t.schedule.useBrowser(detected)}
            </Button>
          )
        }
      >
        {(control) => (
          <Select
            {...control}
            value={save.isPending ? save.variables : me.timezone}
            disabled={save.isPending}
            onChange={(event) => save.mutate(event.target.value)}
          >
            {zones.map((zone) => (
              <option key={zone} value={zone}>
                {zone.replaceAll("_", " ")}
              </option>
            ))}
          </Select>
        )}
      </Field>
      <Field label={t.schedule.language}>
        {(control) => (
          <Select {...control} value={locale} onChange={(event) => chooseLocale(event.target.value as Locale)}>
            <option value="tr">Türkçe</option>
            <option value="en">English</option>
          </Select>
        )}
      </Field>
    </div>
  );
}

export function ScheduleStudio({ settings }: { settings: NotificationSettings }) {
  const { t } = useI18n();
  const { data: domains } = useDomains();
  // Null means "as saved", so a background refetch never overwrites a draft.
  const [domainDraft, setDomainDraft] = useState<number[] | null>(null);
  const [sslDraft, setSslDraft] = useState<number[] | null>(null);
  const domainDays = domainDraft ?? settings.default_domain_days;
  const sslDays = sslDraft ?? settings.default_ssl_days;
  const domainDirty = !sameDays(domainDays, settings.default_domain_days);
  const sslDirty = !sameDays(sslDays, settings.default_ssl_days);
  const dirty = domainDirty || sslDirty;

  function discard() {
    setDomainDraft(null);
    setSslDraft(null);
  }

  const save = useAction(api.updateNotificationSettings, {
    invalidate: [keys.settings, keys.domains, keys.notifications],
    onSuccess: () => {
      discard();
      toast.ok(t.schedule.saved);
    },
  });
  const alerts = useMemo(
    () => upcomingAlerts(domains ?? [], { domain: domainDays, ssl: sslDays }),
    [domains, domainDays, sslDays],
  );
  const channels = activeChannels(settings);

  return (
    <Card className="overflow-hidden">
      <CardHeader title={t.schedule.title} subtitle={t.schedule.subtitle} />
      <div className="grid grid-cols-1 border-t lg:grid-cols-[minmax(0,1.15fr)_minmax(0,1fr)]">
        <div className="flex flex-col">
          <div className="flex-1 space-y-6 px-4 py-4 sm:px-5">
            <DayEditor kind="domain" days={domainDays} onChange={setDomainDraft} />
            <DayEditor kind="ssl" days={sslDays} onChange={setSslDraft} />
            <SaveBar
              dirty={dirty}
              busy={save.isPending}
              onDiscard={discard}
              onSave={() =>
                save.mutate({
                  ...(domainDirty && { default_domain_days: domainDays }),
                  ...(sslDirty && { default_ssl_days: sslDays }),
                })
              }
            />
          </div>
          <PreferenceFields />
        </div>
        <Preview alerts={alerts} draft={dirty} silent={!channels.telegram && !channels.email} />
      </div>
    </Card>
  );
}
