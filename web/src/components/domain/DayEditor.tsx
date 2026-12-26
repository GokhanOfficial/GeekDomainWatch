import { Lock, Plus, X } from "lucide-react";
import { useId, useState, type KeyboardEvent } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Tooltip } from "@/components/ui/tooltip";
import { useI18n } from "@/i18n";
import { MAX_DAYS, normalizeDays, validateNewDay, type DayError } from "@/lib/thresholds";
import type { CheckKind } from "@/types/api";

interface Props {
  kind: CheckKind;
  days: number[];
  /** Omit to show the days read-only. */
  onChange?: (days: number[]) => void;
}

/** Threshold chips with free entry. The expiry-day alert is fixed and always shown. */
export function DayEditor({ kind, days, onChange }: Props) {
  const { t } = useI18n();
  const id = useId();
  const [draft, setDraft] = useState("");
  const [error, setError] = useState<DayError | null>(null);
  const title = kind === "domain" ? t.days.domain : t.days.ssl;

  function add() {
    const result = validateNewDay(draft, days);
    if ("error" in result) {
      setError(result.error);
      return;
    }
    onChange?.(normalizeDays([...days, result.day]));
    setDraft("");
    setError(null);
  }

  function handleKey(event: KeyboardEvent) {
    if (event.key !== "Enter") return;
    event.preventDefault();
    add();
  }

  return (
    <div role="group" aria-labelledby={`${id}-title`}>
      <div className="flex items-baseline justify-between gap-2">
        <h3 id={`${id}-title`} className="text-sm font-semibold">
          {title}
        </h3>
        <span className="text-2xs text-muted-foreground tabular-nums">{t.days.count(days.length, MAX_DAYS)}</span>
      </div>
      <ul className="mt-2 flex flex-wrap gap-1.5">
        {normalizeDays(days).map((day) => (
          <li
            key={day}
            className="inline-flex h-7 items-center gap-0.5 rounded-md border border-border-strong bg-card pr-1 pl-2.5 text-xs font-semibold tabular-nums"
          >
            <span className={onChange ? undefined : "pr-1.5"}>{t.common.dayShort(day)}</span>
            {onChange && (
              <button
                type="button"
                aria-label={t.days.removeDay(day)}
                disabled={days.length <= 1}
                title={days.length <= 1 ? t.days.atLeastOne : undefined}
                onClick={() => onChange(days.filter((value) => value !== day))}
                className="grid size-5 place-items-center rounded text-muted-foreground outline-none hover:bg-crit-soft hover:text-crit-ink focus-visible:ring-2 focus-visible:ring-ring disabled:pointer-events-none disabled:opacity-35"
              >
                <X className="size-3" />
              </button>
            )}
          </li>
        ))}
        <li>
          <Tooltip content={t.days.locked}>
            <span
              tabIndex={0}
              className="inline-flex h-7 items-center gap-1.5 rounded-md border border-dashed px-2.5 text-xs font-semibold text-muted-foreground tabular-nums outline-none focus-visible:ring-3 focus-visible:ring-ring"
            >
              {t.common.dayShort(0)}
              <Lock aria-hidden className="size-3" />
              <span className="sr-only">{t.days.locked}</span>
            </span>
          </Tooltip>
        </li>
      </ul>
      {onChange && (
        <div className="mt-2.5">
          <div className="flex gap-1.5">
            <Input
              inputMode="numeric"
              maxLength={3}
              value={draft}
              placeholder={t.days.input}
              aria-label={`${title}: ${t.days.input}`}
              aria-invalid={error ? true : undefined}
              aria-describedby={error ? `${id}-error` : undefined}
              className="w-32"
              onKeyDown={handleKey}
              onChange={(event) => {
                setDraft(event.target.value);
                setError(null);
              }}
            />
            <Button variant="outline" onClick={add} disabled={!draft.trim()}>
              <Plus />
              {t.common.add}
            </Button>
          </div>
          {error && (
            <p id={`${id}-error`} role="alert" className="mt-1.5 text-xs text-crit-ink">
              {t.days.errors[error]}
            </p>
          )}
        </div>
      )}
    </div>
  );
}
