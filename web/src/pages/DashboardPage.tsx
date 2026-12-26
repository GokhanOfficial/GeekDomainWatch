import { useMemo } from "react";
import { DomainList } from "@/components/dashboard/DomainList";
import { HealthPane } from "@/components/dashboard/HealthPane";
import { HorizonPane } from "@/components/dashboard/HorizonPane";
import { Card } from "@/components/ui/card";
import { LoadError } from "@/components/ui/feedback";
import { useDomains, useNotificationSettings } from "@/hooks/use-api";
import { useI18n } from "@/i18n";
import { activeChannels } from "@/lib/domain-status";
import { computeHealth } from "@/lib/health";

export function DashboardPage({ onAdd }: { onAdd: () => void }) {
  const { t } = useI18n();
  const { data: domains, isError, refetch } = useDomains();
  const { data: settings, isError: settingsFailed, refetch: refetchSettings } = useNotificationSettings();
  const channels = useMemo(() => activeChannels(settings), [settings]);
  const health = useMemo(
    () => (domains && settings ? computeHealth(domains, channels) : null),
    [domains, settings, channels],
  );

  return (
    <>
      <h1 className="sr-only">{t.nav.dashboard}</h1>
      {isError && <LoadError message={t.table.loadError} onRetry={() => void refetch()} />}
      {settingsFailed && !settings && (
        <LoadError message={t.schedule.loadError} onRetry={() => void refetchSettings()} />
      )}
      {(domains || !isError) && (
        <>
          <Card className="grid grid-cols-1 lg:grid-cols-[19rem_minmax(0,1fr)]">
            <HealthPane health={health} channels={channels} />
            <div className="min-w-0 border-t lg:border-t-0 lg:border-l">
              <HorizonPane domains={domains} />
            </div>
          </Card>
          <DomainList domains={domains} channels={channels} onAdd={onAdd} />
        </>
      )}
    </>
  );
}
