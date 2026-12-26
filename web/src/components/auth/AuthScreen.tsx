import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useState, type ReactNode } from "react";
import { BrandMark } from "@/components/BrandMark";
import { ThemeAndLocale } from "@/components/ThemeAndLocale";
import { Button } from "@/components/ui/button";
import { useI18n } from "@/i18n";
import type { ApiError } from "@/lib/api";
import { browser, canAutoRedirect, loginUrl, markRedirect, redirectKind, type RedirectKind } from "@/lib/auth-redirect";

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
  return (
    <div role="status" className="grid min-h-dvh place-items-center">
      <BrandMark className="size-12 animate-pulse" />
      <span className="sr-only">{t.auth.loading}</span>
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
