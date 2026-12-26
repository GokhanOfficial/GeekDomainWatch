import { CircleAlert, Info, TriangleAlert } from "lucide-react";
import type { ReactNode } from "react";
import { useI18n } from "@/i18n";
import { cn } from "@/lib/utils";
import { Button } from "./button";

export function Skeleton({ className }: { className?: string }) {
  return <div aria-hidden className={cn("animate-pulse rounded-md bg-border/70", className)} />;
}

const NOTICE = {
  info: { box: "border-border bg-card-muted", icon: Info, color: "text-muted-foreground" },
  warn: { box: "border-warn/25 bg-warn-soft", icon: TriangleAlert, color: "text-warn-ink" },
  crit: { box: "border-crit/25 bg-crit-soft", icon: CircleAlert, color: "text-crit-ink" },
};

interface NoticeProps {
  tone?: keyof typeof NOTICE;
  title?: ReactNode;
  children?: ReactNode;
  action?: ReactNode;
  className?: string;
}

export function Notice({ tone = "info", title, children, action, className }: NoticeProps) {
  const { box, icon: Icon, color } = NOTICE[tone];
  return (
    <div className={cn("flex flex-wrap items-center gap-x-3 gap-y-2 rounded-lg border px-3 py-2.5", box, className)}>
      <Icon aria-hidden className={cn("size-4 shrink-0 self-start", color)} />
      <div className="min-w-40 flex-1 text-xs text-foreground-2">
        {title && <p className={cn("text-sm font-semibold", tone === "info" ? "text-foreground" : color)}>{title}</p>}
        {children}
      </div>
      {action}
    </div>
  );
}

export function LoadError({ message, onRetry }: { message: string; onRetry: () => void }) {
  const { t } = useI18n();
  return (
    <Notice
      tone="crit"
      action={
        <Button variant="outline" size="sm" onClick={onRetry}>
          {t.common.retry}
        </Button>
      }
    >
      <p role="alert" className="text-sm">
        {message}
      </p>
    </Notice>
  );
}

export function Empty({ title, children, action }: { title: ReactNode; children?: ReactNode; action?: ReactNode }) {
  return (
    <div className="flex flex-col items-center gap-1 px-6 py-10 text-center">
      <p className="text-sm font-semibold">{title}</p>
      {children && <p className="max-w-sm text-sm text-muted-foreground">{children}</p>}
      {action && <div className="mt-3">{action}</div>}
    </div>
  );
}
