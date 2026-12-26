import type { Locale } from "@/types/api";

const TAG: Record<Locale, string> = { tr: "tr-TR", en: "en-GB" };

function dateFormat(locale: Locale, timeZone: string | undefined, options: Intl.DateTimeFormatOptions) {
  try {
    return new Intl.DateTimeFormat(TAG[locale], { ...options, timeZone });
  } catch {
    // The server may know a zone this browser does not.
    return new Intl.DateTimeFormat(TAG[locale], options);
  }
}

export interface Formatter {
  date: (seconds: number) => string;
  dateTime: (seconds: number) => string;
  percent: (value: number) => string;
  /** "3 days ago" / "in 5 hours", relative to now. */
  relative: (seconds: number, now?: number) => string;
  duration: (seconds: number) => string;
}

export function createFormatter(locale: Locale, timeZone?: string): Formatter {
  const date = dateFormat(locale, timeZone, { day: "2-digit", month: "short", year: "numeric" });
  const dateTime = dateFormat(locale, timeZone, { day: "2-digit", month: "short", hour: "2-digit", minute: "2-digit" });
  const calendar = dateFormat("en", timeZone, { year: "numeric", month: "2-digit", day: "2-digit" });
  /** Days since the epoch on the user's calendar, so "tomorrow" matches the date next to it. */
  const dayNumber = (seconds: number) => {
    const parts = calendar.formatToParts(seconds * 1000);
    const part = (type: string) => Number(parts.find((entry) => entry.type === type)?.value);
    return Date.UTC(part("year"), part("month") - 1, part("day")) / 86_400_000;
  };
  const percent = new Intl.NumberFormat(TAG[locale], { style: "percent", maximumFractionDigits: 0 });
  const relative = new Intl.RelativeTimeFormat(TAG[locale], { numeric: "auto" });
  return {
    date: (seconds) => date.format(seconds * 1000),
    dateTime: (seconds) => dateTime.format(seconds * 1000),
    percent: (value) => percent.format(value / 100),
    relative: (seconds, now = Date.now() / 1000) => {
      const delta = seconds - now;
      const size = Math.abs(delta);
      if (size < 60) return relative.format(0, "second");
      if (size < 3600) return relative.format(Math.trunc(delta / 60), "minute");
      if (size < 86_400) return relative.format(Math.trunc(delta / 3600), "hour");
      return relative.format(dayNumber(seconds) - dayNumber(now), "day");
    },
    duration: (seconds) => `${Math.floor(seconds / 60)}:${String(Math.floor(seconds % 60)).padStart(2, "0")}`,
  };
}

export function timeZones(...include: string[]): string[] {
  return [...new Set(["UTC", ...include.filter(Boolean), ...Intl.supportedValuesOf("timeZone")])].sort();
}

export const browserTimeZone = () => Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";
