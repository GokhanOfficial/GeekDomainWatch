import { CircleAlert, CircleCheck, X } from "lucide-react";
import { useSyncExternalStore } from "react";
import { useI18n } from "@/i18n";

interface Toast {
  id: number;
  tone: "ok" | "error";
  text: string;
}

let toasts: Toast[] = [];
let nextId = 1;
const listeners = new Set<() => void>();

function set(next: Toast[]) {
  toasts = next;
  listeners.forEach((listener) => listener());
}

const dismiss = (id: number) => set(toasts.filter((toast) => toast.id !== id));

function show(tone: Toast["tone"], text: string) {
  const id = nextId;
  nextId += 1;
  set([...toasts.filter((toast) => toast.text !== text).slice(-3), { id, tone, text }]);
  // Errors need time to read, and the message is not shown anywhere else.
  setTimeout(() => dismiss(id), tone === "error" ? 8000 : 4000);
}

export const toast = {
  ok: (text: string) => show("ok", text),
  error: (text: string) => show("error", text),
};

export function Toaster() {
  const { t } = useI18n();
  const items = useSyncExternalStore(
    (listener) => {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
    () => toasts,
  );
  return (
    <div
      role="status"
      aria-live="polite"
      className="pointer-events-none fixed inset-x-4 bottom-4 z-[70] flex flex-col items-end gap-2"
    >
      {items.map((item) => (
        <div
          key={item.id}
          className="pointer-events-auto flex max-w-sm animate-toast-in items-start gap-2.5 rounded-lg bg-foreground py-2.5 pr-2 pl-3 text-sm text-card shadow-float"
        >
          {item.tone === "ok" ? (
            <CircleCheck aria-hidden className="mt-0.5 size-4 shrink-0 text-teal-400 dark:text-teal-700" />
          ) : (
            <CircleAlert aria-hidden className="mt-0.5 size-4 shrink-0 text-rose-400 dark:text-rose-600" />
          )}
          <span className="min-w-0 py-px break-words">{item.text}</span>
          <button
            type="button"
            aria-label={t.common.close}
            onClick={() => dismiss(item.id)}
            className="rounded p-0.75 opacity-60 outline-none hover:opacity-100 focus-visible:opacity-100 focus-visible:ring-2 focus-visible:ring-ring"
          >
            <X className="size-3.5" />
          </button>
        </div>
      ))}
    </div>
  );
}
