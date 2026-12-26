import { useEffect, useMemo, useState, useTransition } from "react";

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

export function navigate(path: string, options: { replace?: boolean } = {}) {
  if (path === window.location.pathname) return;
  window.history[options.replace ? "replaceState" : "pushState"](null, "", path);
  listeners.forEach((listener) => listener());
}

/** Keeps the current page visible while a lazy target route chunk resolves. */
export function useRouteState(): { route: Route; pending: boolean } {
  const [path, setPath] = useState(() => window.location.pathname);
  const [pending, startTransition] = useTransition();

  useEffect(() => {
    const update = () => {
      const next = window.location.pathname;
      startTransition(() => setPath((prev) => (prev === next ? prev : next)));
    };
    listeners.add(update);
    window.addEventListener("popstate", update);
    update();
    return () => {
      listeners.delete(update);
      window.removeEventListener("popstate", update);
    };
  }, []);

  const route = useMemo(() => parseRoute(path), [path]);
  return { route, pending };
}

export function useRoute(): Route {
  return useRouteState().route;
}
