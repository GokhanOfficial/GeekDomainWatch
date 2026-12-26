import { cva, type VariantProps } from "class-variance-authority";
import { LoaderCircle } from "lucide-react";
import { Slot } from "radix-ui";
import type { ComponentProps } from "react";
import { cn } from "@/lib/utils";

const buttonVariants = cva(
  "inline-flex shrink-0 items-center justify-center gap-1.5 rounded-md border border-transparent font-medium whitespace-nowrap outline-none transition-colors focus-visible:ring-3 focus-visible:ring-ring disabled:pointer-events-none disabled:opacity-50 aria-disabled:pointer-events-none aria-disabled:opacity-50 [&_svg]:size-3.5 [&_svg]:shrink-0",
  {
    variants: {
      variant: {
        default: "bg-primary text-primary-foreground hover:bg-primary-hover",
        ink: "bg-foreground text-card hover:bg-foreground/85",
        outline: "border-border bg-card text-foreground hover:border-border-strong hover:bg-card-muted",
        ghost: "text-muted-foreground hover:bg-subtle hover:text-foreground dark:hover:bg-card-muted",
        danger: "bg-crit-ink text-white hover:bg-crit-ink/85 dark:text-background",
        dangerOutline: "border-crit/25 text-crit-ink hover:bg-crit-soft",
        link: "text-brand-ink underline-offset-4 hover:underline",
      },
      size: {
        default: "h-8.5 px-3.5 text-sm",
        sm: "h-7.5 px-2.5 text-xs",
        icon: "size-7.5",
        inline: "h-auto text-xs",
      },
    },
    defaultVariants: { variant: "default", size: "default" },
  },
);

interface Props extends ComponentProps<"button">, VariantProps<typeof buttonVariants> {
  asChild?: boolean;
  busy?: boolean;
}

export function Button({ className, variant, size, asChild, busy, disabled, children, type, ...props }: Props) {
  const classes = cn(buttonVariants({ variant, size }), className);
  if (asChild) {
    return (
      <Slot.Root className={classes} {...props}>
        {children}
      </Slot.Root>
    );
  }
  return (
    <button
      type={type ?? "button"}
      className={classes}
      disabled={disabled || busy}
      aria-busy={busy || undefined}
      {...props}
    >
      {busy && <LoaderCircle className="animate-spin" aria-hidden />}
      {children}
    </button>
  );
}
