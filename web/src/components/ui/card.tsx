import type { ComponentProps, ReactNode } from "react";
import { cn } from "@/lib/utils";

export function Card({ className, ...props }: ComponentProps<"section">) {
  return <section className={cn("rounded-card border bg-card shadow-card", className)} {...props} />;
}

interface HeaderProps {
  title: ReactNode;
  subtitle?: ReactNode;
  action?: ReactNode;
  className?: string;
  id?: string;
}

export function CardHeader({ title, subtitle, action, className, id }: HeaderProps) {
  return (
    <header className={cn("flex items-start justify-between gap-3 px-4 pt-3.5 pb-3 sm:px-5", className)}>
      <div className="min-w-0">
        <h2 id={id} className="text-[0.9375rem] leading-5 font-semibold tracking-[-0.01em]">
          {title}
        </h2>
        {subtitle && <p className="mt-0.5 text-xs text-muted-foreground">{subtitle}</p>}
      </div>
      {action && <div className="flex max-w-full shrink-0 items-center gap-2">{action}</div>}
    </header>
  );
}
