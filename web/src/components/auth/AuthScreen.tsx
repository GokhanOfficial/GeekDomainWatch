import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useState, type ReactNode } from "react";
import { BrandMark } from "@/components/BrandMark";
import { PageSkeleton } from "@/components/layout/PageSkeleton";
import { ThemeAndLocale } from "@/components/ThemeAndLocale";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/feedback";
import { useI18n } from "@/i18n";
import type { ApiError } from "@/lib/api";
import { browser, canAutoRedirect, loginUrl, markRedirect, redirectKind, type RedirectKind } from "@/lib/auth-redirect";
import { parseRoute } from "@/lib/router";

function Shell({ title, children, action }: { title: string; children?: ReactNode; action?: ReactNode }) {
  return (
    <div className="flex min-h-dvh flex-col">
      <div className="flex justify-end gap-1 p-3">
        <ThemeAndLocale />
      </div>
      <main className="flex flex-1 flex-col items-center justify-center px-6 pb-28 text-center">
        <BrandMark className="size-14" />
        <h1 className="mt-6 text-xl font-semibold tracking-[-0.02em]">{title}</h1>
        {children && <p className="mt-2 max-w-sm text-sm leading-5.5 text-muted-foreground">{children}</p>}
        {action && <div className="mt-6">{action}</div>}
      </main>
    </div>
  );
}

export function LoadingScreen() {
  const { t } = useI18n();
  const route = parseRoute(window.location.pathname);
  return (
    <div role="status" aria-busy="true">
      <span className="sr-only">{t.auth.loading}</span>
      <header aria-hidden className="sticky top-0 z-30 border-b bg-card">
        <div className="mx-auto flex max-w-[78rem] flex-wrap items-center gap-x-3.5 px-4 sm:h-13 sm:flex-nowrap sm:px-6">
          <div className="flex h-12 items-center gap-2 text-[0.9375rem] font-semibold tracking-[-0.02em] sm:h-auto">
            <BrandMark />
            <span>GeekDomainWatch</span>
          </div>
          <span className="h-4.5 w-px shrink-0 bg-border max-sm:hidden" />
          <div className="order-last -mx-4 flex h-10 w-[calc(100%+2rem)] items-center gap-3 border-t px-4 sm:order-none sm:mx-0 sm:h-full sm:w-auto sm:border-t-0 sm:px-0">
            <Skeleton className="h-4 w-12" />
            <Skeleton className="h-4 w-20" />
          </div>
          <div className="ml-auto flex items-center gap-2">
            <Skeleton className="h-7.5 w-24" />
            <Skeleton className="size-7.5" />
          </div>
        </div>
      </header>
      <main className="mx-auto max-w-[78rem] space-y-4 px-4 py-4 sm:px-6 sm:py-5">
        <PageSkeleton page={route.page} />
      </main>
    </div>
  );
}

const REDIRECT_DELAY_MS = 500;

function RedirectScreen({ kind, url }: { kind: RedirectKind; url: string | null }) {
  const { t } = useI18n();
  // Decided once: marking the redirect below must not flip the screen.
  const [automatic] = useState(() => url !== null && canAutoRedirect(kind));

  function go() {
    if (!url) return;
    markRedirect(kind);
    browser.go(url);
  }

  useEffect(() => {
    if (!automatic) return;
    const timer = setTimeout(go, REDIRECT_DELAY_MS);
    return () => clearTimeout(timer);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [automatic, url]);

  const aal2 = kind === "aal2";
  const body = aal2 ? t.auth.aal2Body : automatic || !url ? t.auth.loginBody : t.auth.loopBody;
  return (
    <Shell
      title={aal2 ? t.auth.aal2Title : t.auth.loginTitle}
      action={
        url && (
          <>
            <Button onClick={go}>{aal2 ? t.auth.aal2Button : t.auth.loginButton}</Button>
            {automatic && (
              <p role="status" className="mt-3 text-xs text-muted-foreground">
                {t.auth.redirecting}
              </p>
            )}
          </>
        )
      }
    >
      {url ? body : t.auth.noLoginUrl}
    </Shell>
  );
}

interface Props {
  error: ApiError;
  retry: () => void;
  retrying: boolean;
}

export function AuthScreen({ error, retry, retrying }: Props) {
  const { t } = useI18n();
  const client = useQueryClient();
  const kind = redirectKind(error);

  // Drop the previous user's data from memory. `/me` stays, to allow a retry.
  useEffect(() => {
    client.removeQueries({ predicate: (query) => query.queryKey[0] !== "me" });
  }, [client]);

  if (kind) return <RedirectScreen key={kind} kind={kind} url={loginUrl(error)} />;
  if (error.code === "session_changed") {
    return (
      <Shell
        title={t.auth.changedTitle}
        action={<Button onClick={() => window.location.reload()}>{t.auth.changedButton}</Button>}
      >
        {t.auth.changedBody}
      </Shell>
    );
  }
  const retryButton = (
    <Button variant="outline" onClick={retry} busy={retrying}>
      {t.common.retry}
    </Button>
  );
  if (error.code === "account_disabled") {
    return (
      <Shell title={t.auth.disabledTitle} action={retryButton}>
        {t.auth.disabledBody}
      </Shell>
    );
  }
  const unavailable = error.code === "auth_unavailable";
  return (
    <Shell title={unavailable ? t.auth.unavailableTitle : t.auth.errorTitle} action={retryButton}>
      {unavailable ? t.auth.unavailableBody : t.auth.errorBody}
    </Shell>
  );
}
