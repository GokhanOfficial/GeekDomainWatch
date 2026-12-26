import { createDemoBackend, type DemoOptions } from "./backend";

/** Answers `/api/v1/*` from memory by replacing `fetch` in this page. */
export function installDemo(options?: DemoOptions & { latency?: number }) {
  const backend = createDemoBackend(options);
  const latency = options?.latency ?? 180;
  const original = window.fetch;
  window.fetch = async (input, init) => {
    const url = new URL(input instanceof Request ? input.url : input, window.location.origin);
    if (!url.pathname.startsWith("/api/v1/")) return original(input, init);
    await new Promise((resolve) => setTimeout(resolve, latency));
    const { status, body } = backend.handle(
      init?.method ?? "GET",
      url.pathname.slice("/api/v1".length) + url.search,
      init?.body ? JSON.parse(String(init.body)) : undefined,
      new Headers(init?.headers).get("X-CSRF-Token"),
    );
    return new Response(body === undefined ? null : JSON.stringify(body), {
      status,
      headers: { "Content-Type": "application/json" },
    });
  };
  return backend;
}
