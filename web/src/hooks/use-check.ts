import { useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useSyncExternalStore } from "react";
import { toast } from "@/components/ui/toast";
import { useI18n } from "@/i18n";
import { ApiError, api, isAuthError } from "@/lib/api";
import { hasError } from "@/lib/domain-status";
import type { Domain, DomainDetail } from "@/types/api";
import { keys } from "./use-api";
import { useCountdown } from "./use-now";

const COOLDOWN_MS = 60_000;
const POLL_MS = 2000;
const POLL_LIMIT = 35;

interface CheckState {
  running: boolean;
  /** When the server accepts another check, in ms. */
  readyAt: number | null;
}

const IDLE: CheckState = { running: false, readyAt: null };
// Module state, so a check started from the table is still visible in the sheet.
const states = new Map<number, CheckState>();
const listeners = new Set<() => void>();

function update(id: number, patch: Partial<CheckState>) {
  states.set(id, { ...(states.get(id) ?? IDLE), ...patch });
  listeners.forEach((listener) => listener());
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

const stamps = (domain: Domain) =>
  new Map<string | number, number | null>([
    ["domain", domain.last_checked_at],
    ...domain.ssl_targets.map((target) => [target.id, target.last_checked_at] as const),
  ]);

/** Compares server timestamps only, so a wrong client clock does not matter. */
export function isRefreshed(before: Domain, after: Domain): boolean {
  const old = stamps(before);
  const updated = ([key, checkedAt]: [string | number, number | null]) =>
    checkedAt !== null && checkedAt !== (old.get(key) ?? null);
  // While the registry limits us, the server checks the certificates alone, and
  // only those that are past their own cooldown.
  const skipped = after.last_error === "rate_limited" && after.next_check_at === before.next_check_at;
  if (skipped && after.ssl_targets.length > 0) return [...stamps(after)].some(updated);
  return [...stamps(after)].every(updated);
}

/** Whether the list already shows a check that the loaded detail predates. */
export function hasNewerCheck(listed: Domain, detail: Domain): boolean {
  const known = stamps(detail);
  return [...stamps(listed)].some(([key, checkedAt]) => known.has(key) && (checkedAt ?? 0) > (known.get(key) ?? 0));
}

async function waitForResult(client: QueryClient, before: Domain): Promise<DomainDetail | null> {
  for (let attempt = 0; attempt < POLL_LIMIT; attempt += 1) {
    await new Promise((resolve) => setTimeout(resolve, POLL_MS));
    const detail = await api.domain(before.id);
    client.setQueryData(keys.domain(before.id), detail);
    if (isRefreshed(before, detail)) return detail;
  }
  return null;
}

export function useCheck(domain: Domain) {
  const client = useQueryClient();
  const { t, errorText } = useI18n();
  const state = useSyncExternalStore(subscribe, () => states.get(domain.id) ?? IDLE);
  const cooldown = useCountdown(state.readyAt);

  async function run() {
    if (states.get(domain.id)?.running) return;
    update(domain.id, { running: true });
    try {
      await api.checkDomain(domain.id);
      update(domain.id, { readyAt: Date.now() + COOLDOWN_MS });
      const result = await waitForResult(client, domain);
      if (!result) toast.ok(t.check.slow(domain.name));
      else if (hasError(result)) toast.error(t.check.doneWithError(domain.name));
      else toast.ok(t.check.done(domain.name));
    } catch (error) {
      if (error instanceof ApiError && error.status === 429 && error.retryAfter) {
        update(domain.id, { readyAt: Date.now() + error.retryAfter * 1000 });
        toast.error(t.check.wait(error.retryAfter));
      } else if (!isAuthError(error)) {
        toast.error(errorText(error));
      }
    } finally {
      update(domain.id, { running: false });
      void client.invalidateQueries({ queryKey: keys.domains });
    }
  }

  return { run, running: state.running, cooldown };
}
