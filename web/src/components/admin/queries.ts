import { useQuery } from "@tanstack/react-query";
import { keys } from "@/hooks/use-api";
import { api } from "@/lib/api";

export const adminKeys = {
  health: [...keys.admin, "health"],
  telegram: [...keys.admin, "telegram"],
  smtp: [...keys.admin, "smtp"],
  general: [...keys.admin, "general"],
  users: [...keys.admin, "users"],
};

export const useAdminHealth = () =>
  useQuery({ queryKey: adminKeys.health, queryFn: ({ signal }) => api.admin.health(signal), refetchInterval: 15_000 });
export const useAdminTelegram = () =>
  useQuery({ queryKey: adminKeys.telegram, queryFn: ({ signal }) => api.admin.telegram(signal), refetchInterval: 15_000 });
export const useAdminSmtp = () =>
  useQuery({ queryKey: adminKeys.smtp, queryFn: ({ signal }) => api.admin.smtp(signal) });
export const useAdminGeneral = () =>
  useQuery({ queryKey: adminKeys.general, queryFn: ({ signal }) => api.admin.general(signal) });
export const useAdminUsers = () =>
  useQuery({ queryKey: adminKeys.users, queryFn: ({ signal }) => api.admin.users(signal) });
