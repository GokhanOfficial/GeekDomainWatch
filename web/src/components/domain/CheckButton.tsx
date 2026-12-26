import { RefreshCw } from "lucide-react";
import { Button } from "@/components/ui/button";
import { useCheck } from "@/hooks/use-check";
import { useI18n } from "@/i18n";
import { cn } from "@/lib/utils";
import type { Domain } from "@/types/api";

export function CheckButton({ domain, compact = false }: { domain: Domain; compact?: boolean }) {
  const { t } = useI18n();
  const { run, running, cooldown } = useCheck(domain);
  const waiting = !running && cooldown > 0;
  const text = running ? t.check.running : waiting ? t.check.cooldown(cooldown) : t.check.now;
  const icon = <RefreshCw aria-hidden className={cn(running && "animate-spin")} />;
  if (!compact) {
    return (
      <Button onClick={run} disabled={running || waiting} className="min-w-36 tabular-nums">
        {icon}
        {text}
      </Button>
    );
  }
  return (
    <Button
      variant="outline"
      size="icon"
      onClick={run}
      disabled={running || waiting}
      title={text}
      aria-label={`${domain.name}: ${text}`}
    >
      {waiting ? <span className="text-2xs tabular-nums">{cooldown}</span> : icon}
    </Button>
  );
}
