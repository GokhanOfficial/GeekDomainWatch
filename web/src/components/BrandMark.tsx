import { cn } from "@/lib/utils";

/** The product mark. To change the logo, edit this file and public/favicon.svg. */
export function BrandMark({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 32 32" fill="none" aria-hidden="true" className={cn("size-6 shrink-0 text-foreground", className)}>
      <path d="M3.59 13.8A12.6 12.6 0 0 1 28.41 13.8H25.75A10 10 0 0 0 6.25 13.8Z" fill="currentColor" />
      <path d="M11.1 16.6V16A4.9 11.3 0 0 1 20.9 16V16.6" stroke="currentColor" strokeWidth="2.4" strokeLinecap="butt" />
      <path
        d="M3.4 16H28.6A12.6 12.6 0 0 1 3.4 16ZM14.75 22.37A2.25 2.25 0 1 1 17.25 22.37V24.9A1.25 1.25 0 0 1 14.75 24.9Z"
        className="fill-(--brand-accent)"
        fillRule="evenodd"
      />
    </svg>
  );
}
