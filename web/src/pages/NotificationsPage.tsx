import { DangerZone } from "@/components/notifications/DangerZone";
import { EmailCard } from "@/components/notifications/EmailCard";
import { HistoryCard } from "@/components/notifications/HistoryCard";
import { ScheduleStudio } from "@/components/notifications/ScheduleStudio";
import { TelegramCard } from "@/components/notifications/TelegramCard";
import { LoadError, Skeleton } from "@/components/ui/feedback";
import { useNotificationSettings } from "@/hooks/use-api";
import { useI18n } from "@/i18n";

export default function NotificationsPage() {
  const { t } = useI18n();
  const { data: settings, isError, refetch } = useNotificationSettings();
  return (
    <>
      <h1 className="sr-only">{t.nav.notifications}</h1>
      {settings ? (
        <>
          <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
            <TelegramCard settings={settings} />
            <EmailCard settings={settings} />
          </div>
          <ScheduleStudio settings={settings} />
        </>
      ) : isError ? (
        <LoadError message={t.schedule.loadError} onRetry={() => void refetch()} />
      ) : (
        <>
          <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
            <Skeleton className="h-44 rounded-card" />
            <Skeleton className="h-44 rounded-card" />
          </div>
          <Skeleton className="h-80 rounded-card" />
        </>
      )}
      <HistoryCard />
      <DangerZone />
    </>
  );
}
