import { Button } from "@/components/ui/button";
import { useI18n } from "@/i18n";
import { cn } from "@/lib/utils";

interface Props {
  dirty: boolean;
  busy: boolean;
  onSave: () => void;
  onDiscard: () => void;
  disabled?: boolean;
  className?: string;
}

/** Save row shown only while there is something to save. */
export function SaveBar({ dirty, busy, onSave, onDiscard, disabled, className }: Props) {
  const { t } = useI18n();
  if (!dirty) return null;
  return (
    <div className={cn("flex flex-wrap items-center gap-2 rounded-lg bg-brand-soft py-2 pr-2 pl-3.5", className)}>
      <span role="status" className="mr-auto text-xs font-medium text-brand-ink">
        {t.common.unsaved}
      </span>
      <Button variant="ghost" size="sm" onClick={onDiscard} disabled={busy}>
        {t.common.discard}
      </Button>
      <Button size="sm" onClick={onSave} busy={busy} disabled={disabled}>
        {t.common.save}
      </Button>
    </div>
  );
}
