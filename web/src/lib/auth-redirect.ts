import type { ApiError } from "@/lib/api";

const REDIRECT_KEY = "gdw.redirect.";
const RETURN_KEY = "gdw.return";
/** A second bounce inside this window means the portal cannot give us a session. */
const LOOP_WINDOW_MS = 60_000;

export type RedirectKind = "login" | "aal2";

export function redirectKind(error: ApiError): RedirectKind | null {
  if (error.status === 401) return "login";
  if (error.status === 403 && error.code === "aal2_required") return "aal2";
  return null;
}

/** Accepts only http(s) URLs, so a bad server value can never run script. */
export function safeUrl(raw: string | null | undefined): string | null {
  if (!raw) return null;
  try {
    const url = new URL(raw, window.location.origin);
    return url.protocol === "https:" || url.protocol === "http:" ? url.toString() : null;
  } catch {
    return null;
  }
}

export function loginUrl(error: ApiError): string | null {
  const safe = safeUrl(error.loginUrl);
  if (!safe || redirectKind(error) !== "aal2") return safe;
  const url = new URL(safe);
  url.searchParams.set("aal", "aal2");
  return url.toString();
}

export function canAutoRedirect(kind: RedirectKind, now = Date.now()): boolean {
  try {
    const last = Number(sessionStorage.getItem(REDIRECT_KEY + kind) ?? 0);
    return now - last > LOOP_WINDOW_MS;
  } catch {
    // Without storage a loop cannot be detected, so wait for a click.
    return false;
  }
}

export function markRedirect(kind: RedirectKind, now = Date.now()) {
  try {
    sessionStorage.setItem(REDIRECT_KEY + kind, String(now));
    sessionStorage.setItem(RETURN_KEY, window.location.pathname);
  } catch {
    /* the manual button still works */
  }
}

/** Clears loop guards after a good session and returns the page to restore. */
export function finishRedirect(): string | null {
  try {
    const path = sessionStorage.getItem(RETURN_KEY);
    sessionStorage.removeItem(RETURN_KEY);
    sessionStorage.removeItem(`${REDIRECT_KEY}login`);
    sessionStorage.removeItem(`${REDIRECT_KEY}aal2`);
    return path && /^\/(?!\/)/.test(path) ? path : null;
  } catch {
    return null;
  }
}

/** Indirection so tests can observe full-page navigation. */
export const browser = { go: (url: string) => window.location.assign(url) };
