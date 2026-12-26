import { createContext, useContext, useEffect, useMemo, useState, type ReactNode } from "react";
import { ApiError } from "@/lib/api";
import type { Locale } from "@/types/api";
import { en } from "./en";
import { tr, type Dictionary } from "./tr";

const DICTIONARIES: Record<Locale, Dictionary> = { tr, en };
const LOCALE_KEY = "gdw.locale";
const DIRTY_KEY = "gdw.locale.unsynced";

function read(key: string) {
  try {
    return localStorage.getItem(key);
  } catch {
    return null;
  }
}

function write(key: string, value: string | null) {
  try {
    if (value === null) localStorage.removeItem(key);
    else localStorage.setItem(key, value);
  } catch {
    /* preference lasts for this page only */
  }
}

let memoryDirty = read(DIRTY_KEY) === "1";

/** Tracks a language choice the server has not stored yet, such as one made while signed out. */
export const localeSync = {
  isPending: () => memoryDirty || read(DIRTY_KEY) === "1",
  done: () => {
    memoryDirty = false;
    write(DIRTY_KEY, null);
  },
};

interface I18n {
  locale: Locale;
  t: Dictionary;
  /** User choice: remembered and later pushed to the profile. */
  chooseLocale: (locale: Locale) => void;
  /** Value read from the profile. */
  adoptLocale: (locale: Locale) => void;
  errorText: (error: unknown) => string;
}

const Context = createContext<I18n | null>(null);

export function describeError(error: unknown, t: Dictionary): string {
  if (!(error instanceof ApiError)) return t.errors.unknown!;
  const base = t.errors[error.code] ?? error.message ?? t.errors.unknown!;
  if (error.status === 429 && error.retryAfter) return `${base} ${t.retryIn(error.retryAfter)}`;
  // Delivery failures carry the useful part (the SMTP or Telegram answer) in the message.
  const hasDetail = error.code === "smtp_failed" || error.code === "telegram_failed";
  return hasDetail && error.message !== error.code ? `${base} ${error.message}` : base;
}

export function I18nProvider({ children }: { children: ReactNode }) {
  const [locale, setLocale] = useState<Locale>(() => (read(LOCALE_KEY) === "en" ? "en" : "tr"));

  useEffect(() => {
    document.documentElement.lang = locale;
  }, [locale]);

  const value = useMemo<I18n>(() => {
    const t = DICTIONARIES[locale];
    const apply = (next: Locale) => {
      write(LOCALE_KEY, next);
      setLocale(next);
    };
    return {
      locale,
      t,
      chooseLocale: (next) => {
        memoryDirty = true;
        write(DIRTY_KEY, "1");
        apply(next);
      },
      adoptLocale: apply,
      errorText: (error) => describeError(error, t),
    };
  }, [locale]);

  return <Context value={value}>{children}</Context>;
}

export function useI18n(): I18n {
  const value = useContext(Context);
  if (!value) throw new Error("useI18n needs I18nProvider");
  return value;
}
