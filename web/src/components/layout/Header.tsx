import { useQueryClient } from "@tanstack/react-query";
import { Plus } from "lucide-react";
import { BrandMark } from "@/components/BrandMark";
import { Link } from "@/components/Link";
import { ThemeAndLocale } from "@/components/ThemeAndLocale";
import { Button } from "@/components/ui/button";
import { useMe } from "@/hooks/use-session";
import { useI18n } from "@/i18n";
import { loadAddDomainDialog, prefetchRoute } from "@/lib/prefetch";
import type { Route } from "@/lib/router";
import { cn } from "@/lib/utils";
import { UserMenu } from "./UserMenu";

function Divider({ className }: { className?: string }) {
  return <span aria-hidden className={cn("h-4.5 w-px shrink-0 bg-border", className)} />;
}

export function Header({ page, pending = false, onAdd }: { page: Route["page"]; pending?: boolean; onAdd: () => void }) {
  const { t } = useI18n();
  const { me } = useMe();
  const client = useQueryClient();
  const tabs: Array<{ page: Route["page"]; href: string; label: string }> = [
    { page: "dashboard", href: "/", label: t.nav.dashboard },
    { page: "notifications", href: "/notifications", label: t.nav.notifications },
    ...(me.is_admin ? [{ page: "admin" as const, href: "/admin", label: t.nav.admin }] : []),
  ];
  const warmRoute = (target: Route["page"]) => prefetchRoute(client, target, me.is_admin);
  const warmAdd = () => {
    void loadAddDomainDialog();
  };
  return (
    <header className="sticky top-0 z-30 border-b bg-card">
      <a
        href="#content"
        className="sr-only z-40 rounded-md bg-foreground px-3 py-2 text-card focus:not-sr-only focus:absolute focus:top-2 focus:left-2"
      >
        {t.nav.skip}
      </a>
      <div className="mx-auto flex max-w-[78rem] flex-wrap items-center gap-x-3.5 px-4 sm:h-13 sm:flex-nowrap sm:px-6">
        <Link
          href="/"
          onMouseEnter={() => warmRoute("dashboard")}
          onFocus={() => warmRoute("dashboard")}
          className="flex h-12 items-center gap-2 rounded-md text-[0.9375rem] font-semibold tracking-[-0.02em] outline-none focus-visible:ring-3 focus-visible:ring-ring sm:h-auto"
        >
          <BrandMark />
          <span>GeekDomainWatch</span>
        </Link>
        <Divider className="max-sm:hidden" />
        <nav
          aria-label={t.nav.label}
          className="order-last -mx-4 flex h-10 w-[calc(100%+2rem)] items-stretch gap-1 border-t px-2 sm:order-none sm:mx-0 sm:h-full sm:w-auto sm:border-t-0 sm:px-0"
        >
          {tabs.map((tab) => {
            const active = tab.page === page;
            return (
              <Link
                key={tab.page}
                href={tab.href}
                aria-current={active ? "page" : undefined}
                onMouseEnter={() => warmRoute(tab.page)}
                onFocus={() => warmRoute(tab.page)}
                className={cn(
                  "relative inline-flex items-center px-2.5 text-sm font-medium outline-none transition-colors after:absolute after:inset-x-2 after:-bottom-px after:h-0.5 after:rounded-t-sm hover:text-foreground focus-visible:bg-subtle dark:focus-visible:bg-card-muted",
                  active ? "text-foreground after:bg-foreground" : "text-muted-foreground",
                )}
              >
                {tab.label}
              </Link>
            );
          })}
        </nav>
        <div className="ml-auto flex items-center gap-1">
          <ThemeAndLocale compact />
          <Divider className="mx-1.5" />
          <Button
            variant="ink"
            size="sm"
            onClick={onAdd}
            onMouseEnter={warmAdd}
            onFocus={warmAdd}
            aria-label={t.nav.addDomain}
          >
            <Plus />
            <span className="max-sm:hidden">{t.nav.addDomain}</span>
          </Button>
          <UserMenu />
        </div>
      </div>
      {pending && (
        <div aria-hidden className="pointer-events-none absolute inset-x-0 bottom-0 h-0.5 overflow-hidden bg-brand/15">
          <div className="h-full w-1/3 rounded-full bg-brand animate-route-bar" />
        </div>
      )}
    </header>
  );
}
