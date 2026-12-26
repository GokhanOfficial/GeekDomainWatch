import { useSyncExternalStore } from "react";

export type Route =
  | { page: "dashboard"; domainId: number | null }
  | { page: "notifications" }
  | { page: "admin" };

export function parseRoute(path: string): Route {
  if (path === "/notifications") return { page: "notifications" };
  if (path === "/admin") return { page: "admin" };
  const match = /^\/domains\/(\d+)$/.exec(path);
  return { page: "dashboard", domainId: match ? Number(match[1]) : null };
}

const listeners = new Set<() => void>();

function subscribe(listener: () => void) {
  listeners.add(listener);
  window.addEventListener("popstate", listener);
  return () => {
    listeners.delete(listener);
    window.removeEventListener("popstate", listener);
  };
}

export function navigate(path: string, options: { replace?: boolean } = {}) {
  if (path === window.location.pathname) return;
  window.history[options.replace ? "replaceState" : "pushState"](null, "", path);
  listeners.forEach((listener) => listener());
}

export function useRoute(): Route {
  return parseRoute(useSyncExternalStore(subscribe, () => window.location.pathname));
}
