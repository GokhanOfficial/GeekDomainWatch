import { QueryClientProvider } from "@tanstack/react-query";
import { render } from "@testing-library/react";
import { vi } from "vitest";
import { App } from "@/App";
import { createDemoBackend, type DemoOptions } from "@/demo/backend";
import { I18nProvider } from "@/i18n";
import { createQueryClient } from "@/lib/query-client";
import type { Domain, SslTarget } from "@/types/api";

export interface Call {
  method: string;
  path: string;
  body: unknown;
  csrf: string | null;
}

type Reply = { status: number; body?: unknown };

export function json({ status, body }: Reply, headers: Record<string, string> = {}) {
  return new Response(body === undefined ? null : JSON.stringify(body), { status, headers });
}

/** Replaces `fetch`. `override` may answer first; otherwise the demo backend does. */
export function mockApi(options: DemoOptions = {}, override?: (call: Call) => Reply | undefined) {
  const backend = createDemoBackend({ checkDelay: 0, ...options });
  const calls: Call[] = [];
  vi.stubGlobal("fetch", async (url: string, init: RequestInit = {}) => {
    const call: Call = {
      method: init.method ?? "GET",
      path: url.replace("/api/v1", ""),
      body: init.body ? JSON.parse(String(init.body)) : undefined,
      csrf: new Headers(init.headers).get("X-CSRF-Token"),
    };
    calls.push(call);
    return json(override?.(call) ?? backend.handle(call.method, call.path, call.body, call.csrf));
  });
  return { backend, calls };
}

export function renderApp(client = createQueryClient()) {
  return render(
    <QueryClientProvider client={client}>
      <I18nProvider>
        <App />
      </I18nProvider>
    </QueryClientProvider>,
  );
}

let nextId = 1;

export function makeTarget(patch: Partial<SslTarget> = {}): SslTarget {
  return {
    id: nextId++,
    host: "example.com",
    port: 443,
    expires_at: 1_800_000_000,
    remaining_days: 60,
    issuer: "Test CA",
    cert_covers_host: true,
    chain_trusted: true,
    last_checked_at: 1,
    fail_count: 0,
    last_error: "",
    ...patch,
  };
}

export function makeDomain(patch: Partial<Domain> = {}): Domain {
  return {
    id: nextId++,
    name: "example.com",
    registrar: "Example Registrar",
    manual_expiry: null,
    manual_registrar: null,
    expires_at: 1_800_000_000,
    remaining_days: 200,
    expiry_source: "rdap",
    last_checked_at: 1,
    next_check_at: 2,
    fail_count: 0,
    last_error: "",
    notify_paused: false,
    custom_domain_days: null,
    custom_ssl_days: null,
    effective_domain_days: [30, 7],
    effective_ssl_days: [14, 7],
    notes: "",
    created_at: 1,
    ssl_targets: [makeTarget()],
    ...patch,
  };
}
