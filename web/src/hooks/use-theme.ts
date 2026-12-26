import { useSyncExternalStore } from "react";

/** Key shared with public/theme-init.js, which applies it before first paint. */
const KEY = "gdw.theme";
export type ThemeChoice = "system" | "light" | "dark";

const listeners = new Set<() => void>();
const media = () => (typeof window.matchMedia === "function" ? window.matchMedia("(prefers-color-scheme: dark)") : null);

function readChoice(): ThemeChoice {
  try {
    const saved = localStorage.getItem(KEY);
    return saved === "light" || saved === "dark" ? saved : "system";
  } catch {
    return "system";
  }
}

let choice = readChoice();

const isDark = () => (choice === "system" ? (media()?.matches ?? false) : choice === "dark");

function apply() {
  document.documentElement.classList.toggle("dark", isDark());
  listeners.forEach((listener) => listener());
}

export function setTheme(next: ThemeChoice) {
  choice = next;
  try {
    if (next === "system") localStorage.removeItem(KEY);
    else localStorage.setItem(KEY, next);
  } catch {
    /* applies to this page only */
  }
  apply();
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  const query = media();
  query?.addEventListener("change", apply);
  return () => {
    listeners.delete(listener);
    query?.removeEventListener("change", apply);
  };
}

export function useTheme() {
  const current = useSyncExternalStore(subscribe, () => choice);
  const dark = useSyncExternalStore(subscribe, isDark);
  return { choice: current, dark };
}
