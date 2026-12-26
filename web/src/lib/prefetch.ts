import type { QueryClient } from "@tanstack/react-query";
import { DEFAULT_HISTORY_QUERY, keys } from "@/hooks/use-api";
import { api } from "@/lib/api";
import type { Route } from "@/lib/router";

export const loadNotificationsPage = () => import("@/pages/NotificationsPage");
export const loadAdminPage = () => import("@/pages/AdminPage");
export const loadAddDomainDialog = () => import("@/components/domain/AddDomainDialog");
export const loadQrCode = () => import("@/components/notifications/QrCode");

const ADMIN_HEALTH_KEY = [...keys.admin, "health"];
const ADMIN_TELEGRAM_KEY = [...keys.admin, "telegram"];
const ADMIN_SMTP_KEY = [...keys.admin, "smtp"];
const ADMIN_GENERAL_KEY = [...keys.admin, "general"];
const ADMIN_USERS_KEY = [...keys.admin, "users"];

/** Warms the lazy route chunk and its primary queries on hover or focus. */
export function prefetchRoute(client: QueryClient, page: Route["page"], isAdmin: boolean) {
  if (page === "dashboard") {
    void client.prefetchQuery({ queryKey: keys.domains, queryFn: ({ signal }) => api.allDomains(signal) });
    void client.prefetchQuery({ queryKey: keys.settings, queryFn: ({ signal }) => api.notificationSettings(signal) });
    return;
  }
  if (page === "notifications") {
    void loadNotificationsPage();
    void client.prefetchQuery({ queryKey: keys.settings, queryFn: ({ signal }) => api.notificationSettings(signal) });
    void client.prefetchQuery({
      queryKey: [...keys.notifications, DEFAULT_HISTORY_QUERY],
      queryFn: ({ signal }) => api.notifications(DEFAULT_HISTORY_QUERY, signal),
    });
    return;
  }
  if (page === "admin" && isAdmin) {
    void loadAdminPage();
    void client.prefetchQuery({ queryKey: ADMIN_HEALTH_KEY, queryFn: ({ signal }) => api.admin.health(signal) });
    void client.prefetchQuery({ queryKey: ADMIN_TELEGRAM_KEY, queryFn: ({ signal }) => api.admin.telegram(signal) });
  }
}

export function prefetchAdminTab(client: QueryClient, tab: "bot" | "smtp" | "general" | "users") {
  if (tab === "bot") {
    void client.prefetchQuery({ queryKey: ADMIN_TELEGRAM_KEY, queryFn: ({ signal }) => api.admin.telegram(signal) });
  } else if (tab === "smtp") {
    void client.prefetchQuery({ queryKey: ADMIN_SMTP_KEY, queryFn: ({ signal }) => api.admin.smtp(signal) });
  } else if (tab === "general") {
    void client.prefetchQuery({ queryKey: ADMIN_GENERAL_KEY, queryFn: ({ signal }) => api.admin.general(signal) });
  } else {
    void client.prefetchQuery({ queryKey: ADMIN_USERS_KEY, queryFn: ({ signal }) => api.admin.users(signal) });
  }
}
