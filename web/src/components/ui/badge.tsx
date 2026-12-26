import type { ComponentProps } from "react";
import type { Severity } from "@/lib/domain-status";
import { cn } from "@/lib/utils";

export type Tone = Severity | "brand";

const TONES: Record<Tone, string> = {
  brand: "bg-brand-soft text-brand-ink",
  ok: "bg-ok-soft text-ok-ink",
  warn: "bg-warn-soft text-warn-ink",
  crit: "bg-crit-soft text-crit-ink",
  idle: "bg-idle-soft text-muted-foreground",
};

export const TONE_BG: Record<Tone, string> = {
  brand: "bg-brand",
  ok: "bg-ok",
  warn: "bg-warn",
  crit: "bg-crit",
  idle: "bg-idle",
};

export function Badge({ tone = "idle", className, ...props }: ComponentProps<"span"> & { tone?: Tone }) {
  return (
    <span
      className={cn(
        "inline-flex w-fit shrink-0 items-center gap-1 rounded-[5px] px-1.5 py-0.5 text-2xs font-semibold whitespace-nowrap tabular-nums [&_svg]:size-3 [&_svg]:shrink-0",
        TONES[tone],
        className,
      )}
      {...props}
    />
  );
}

export function Dot({ tone, className }: { tone: Tone; className?: string }) {
  return <span aria-hidden className={cn("inline-block size-1.75 shrink-0 rounded-full", TONE_BG[tone], className)} />;
}
