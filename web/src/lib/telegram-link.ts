import type { NotificationSettings } from "@/types/api";

/** True once a link newer than `before` exists. Relinking a blocked chat keeps `linked` true throughout. */
export function isTelegramLinked(settings: NotificationSettings, before: number | null): boolean {
  return settings.telegram_linked && !settings.telegram_blocked && settings.telegram_linked_at !== before;
}
