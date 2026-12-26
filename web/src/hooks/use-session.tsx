import { useQuery, useQueryClient } from "@tanstack/react-query";
import { createContext, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { localeSync, useI18n } from "@/i18n";
import { ApiError, api, fetchMe, isAuthError, onAuthError } from "@/lib/api";
import { finishRedirect } from "@/lib/auth-redirect";
import { createFormatter, type Formatter } from "@/lib/format";
import { navigate } from "@/lib/router";
import type { Me } from "@/types/api";

export type SessionState =
  | { status: "loading" }
  | { status: "blocked"; error: ApiError; retry: () => void; retrying: boolean }
  | { status: "ready"; me: Me };

export const ME_KEY = ["me"];

/** Owns the `/me` request and decides whether the app or an auth screen is shown. */
export function useSessionState(): SessionState {
  const client = useQueryClient();
  const { locale, adoptLocale } = useI18n();
  const [interrupted, setInterrupted] = useState<ApiError | null>(null);
  const restored = useRef(false);
  const { data: me, error, isFetching, refetch } = useQuery({
    queryKey: ME_KEY,
    queryFn: ({ signal }) => fetchMe(signal),
    retry: false,
    staleTime: 60_000,
    refetchOnWindowFocus: true,
  });

  useEffect(() => {
    onAuthError(setInterrupted);
    return () => onAuthError(null);
  }, []);

  useEffect(() => {
    if (!me || restored.current) return;
    restored.current = true;
    const path = finishRedirect();
    if (path && window.location.pathname === "/") navigate(path, { replace: true });
  }, [me]);

  // The profile wins, unless the user picked a language that was not saved yet.
  useEffect(() => {
    if (!me) return;
    if (!localeSync.isPending()) {
      if (me.locale !== locale) adoptLocale(me.locale);
      return;
    }
    if (me.locale === locale) {
      localeSync.done();
      return;
    }
    let stale = false;
    api.updatePreferences({ timezone: me.timezone, locale }).then(
      () => {
        if (stale) return;
        localeSync.done();
        client.setQueryData<Me>(ME_KEY, (old) => old && { ...old, locale });
      },
      () => {
        /* stays pending and is sent again on the next visit */
      },
    );
    return () => {
      stale = true;
    };
  }, [me, locale, adoptLocale, client]);

  const blocking = interrupted ?? (error && (!me || isAuthError(error)) ? error : null);
  if (blocking) {
    const failure = blocking instanceof ApiError ? blocking : new ApiError(0, { error: "unknown" });
    return {
      status: "blocked",
      error: failure,
      retrying: isFetching,
      retry: () => {
        void refetch().then((result) => {
          if (result.isSuccess) setInterrupted(null);
        });
      },
    };
  }
  return me ? { status: "ready", me } : { status: "loading" };
}

const MeContext = createContext<{ me: Me; format: Formatter } | null>(null);

export function MeProvider({ me, children }: { me: Me; children: ReactNode }) {
  const { locale } = useI18n();
  const value = useMemo(() => ({ me, format: createFormatter(locale, me.timezone) }), [me, locale]);
  return <MeContext value={value}>{children}</MeContext>;
}

export function useMe() {
  const value = useContext(MeContext);
  if (!value) throw new Error("useMe needs MeProvider");
  return value;
}
