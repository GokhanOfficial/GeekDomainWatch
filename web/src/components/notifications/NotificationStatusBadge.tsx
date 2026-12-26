import { Badge, type Tone } from "@/components/ui/badge";
import { useI18n } from "@/i18n";
import type { NotificationStatus } from "@/types/api";

const TONE: Record<NotificationStatus, Tone> = { sent: "ok", pending: "warn", failed: "crit", skipped: "idle" };

export function NotificationStatusBadge({ status }: { status: NotificationStatus }) {
  const { t } = useI18n();
  return <Badge tone={TONE[status]}>{t.history.statuses[status]}</Badge>;
}
