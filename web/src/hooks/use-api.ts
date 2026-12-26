import { useMutation, useQuery, useQueryClient, type QueryKey } from "@tanstack/react-query";
import { toast } from "@/components/ui/toast";
import { useI18n } from "@/i18n";
import { api, isAuthError } from "@/lib/api";
import { isAwaitingFirstCheck } from "@/lib/domain-status";
import type { Domain, NotificationQuery } from "@/types/api";

export const keys = {
  domains: ["domains"],
  domain: (id: number) => ["domain", id],
  settings: ["notification-settings"],
  notifications: ["notifications"],
  admin: ["admin"],
};

const FIRST_CHECK_WINDOW_SECS = 180;

function awaitsResults(domains: Domain[] | undefined): boolean {
  const recent = Date.now() / 1000 - FIRST_CHECK_WINDOW_SECS;
  return (domains ?? []).some((domain) => domain.created_at > recent && isAwaitingFirstCheck(domain));
}

export function useDomains() {
  return useQuery({
    queryKey: keys.domains,
    queryFn: ({ signal }) => api.allDomains(signal),
    refetchInterval: (query) => (awaitsResults(query.state.data) ? 3000 : 60_000),
  });
}

export function useDomainDetail(id: number, enabled: boolean) {
  return useQuery({ queryKey: keys.domain(id), queryFn: ({ signal }) => api.domain(id, signal), enabled });
}

export function useNotificationSettings(pollMs: number | false = false) {
  return useQuery({
    queryKey: keys.settings,
    queryFn: ({ signal }) => api.notificationSettings(signal),
    refetchInterval: pollMs,
  });
}

export function useNotificationHistory(params: NotificationQuery) {
  return useQuery({
    queryKey: [...keys.notifications, params],
    queryFn: ({ signal }) => api.notifications(params, signal),
    placeholderData: (previous) => previous,
  });
}

interface Options<V, R> {
  invalidate?: QueryKey[];
  onSuccess?: (result: R, variables: V) => void;
  onError?: (error: unknown) => void;
}

/** Mutation with the shared error toast. Auth errors already replace the page. */
export function useAction<V = void, R = unknown>(run: (variables: V) => Promise<R>, options: Options<V, R> = {}) {
  const client = useQueryClient();
  const { errorText } = useI18n();
  return useMutation({
    mutationFn: run,
    onSuccess: async (result, variables) => {
      options.onSuccess?.(result, variables);
      await Promise.all((options.invalidate ?? []).map((queryKey) => client.invalidateQueries({ queryKey })));
    },
    onError: (error) => {
      if (isAuthError(error)) return;
      if (options.onError) options.onError(error);
      else toast.error(errorText(error));
    },
  });
}
