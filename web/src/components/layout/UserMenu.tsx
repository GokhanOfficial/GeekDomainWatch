import { LogOut, Settings } from "lucide-react";
import {
  Menu,
  MenuContent,
  MenuItem,
  MenuLabel,
  MenuRadioGroup,
  MenuRadioItem,
  MenuSeparator,
  MenuTrigger,
} from "@/components/ui/menu";
import { toast } from "@/components/ui/toast";
import { useAction } from "@/hooks/use-api";
import { useMe } from "@/hooks/use-session";
import { setTheme, useTheme, type ThemeChoice } from "@/hooks/use-theme";
import { useI18n } from "@/i18n";
import { api } from "@/lib/api";
import { browser, safeUrl } from "@/lib/auth-redirect";

export function initials(name: string, email: string): string {
  const words = (name || email.split("@")[0] || "?").split(/[\s._-]+/).filter(Boolean);
  const letters = words.length > 1 ? words[0]!.charAt(0) + words[1]!.charAt(0) : (words[0] ?? "?").slice(0, 2);
  return letters.toUpperCase();
}

export function UserMenu() {
  const { t } = useI18n();
  const { me } = useMe();
  const { choice } = useTheme();
  const settingsUrl = safeUrl(me.auth_urls.settings_url);
  const logout = useAction(api.logout, {
    onSuccess: ({ logout_url }) => {
      const url = safeUrl(logout_url);
      if (url) browser.go(url);
      else toast.error(t.errors.unknown!);
    },
  });
  return (
    <Menu>
      <MenuTrigger
        aria-label={`${initials(me.display_name, me.kratos_email)}, ${t.nav.account}`}
        className="ml-1.5 grid size-7.5 shrink-0 place-items-center rounded-md border bg-subtle text-2xs font-semibold text-foreground-2 outline-none hover:border-border-strong focus-visible:ring-3 focus-visible:ring-ring data-[state=open]:border-border-strong"
      >
        {initials(me.display_name, me.kratos_email)}
      </MenuTrigger>
      <MenuContent align="end" className="w-60">
        <MenuLabel>
          {me.display_name && <span className="block truncate text-sm font-semibold text-foreground">{me.display_name}</span>}
          <span className="block truncate">{me.kratos_email}</span>
          <span className="mt-1 block tabular-nums">{t.nav.quota(me.domain_count, me.domain_limit)}</span>
        </MenuLabel>
        <MenuSeparator />
        <MenuLabel>{t.nav.theme}</MenuLabel>
        <MenuRadioGroup value={choice} onValueChange={(value) => setTheme(value as ThemeChoice)}>
          <MenuRadioItem value="system">{t.nav.themeSystem}</MenuRadioItem>
          <MenuRadioItem value="light">{t.nav.themeLight}</MenuRadioItem>
          <MenuRadioItem value="dark">{t.nav.themeDark}</MenuRadioItem>
        </MenuRadioGroup>
        <MenuSeparator />
        {settingsUrl && (
          <MenuItem onSelect={() => browser.go(settingsUrl)}>
            <Settings />
            {t.nav.accountSettings}
          </MenuItem>
        )}
        <MenuItem onSelect={() => logout.mutate()}>
          <LogOut />
          {t.nav.logout}
        </MenuItem>
      </MenuContent>
    </Menu>
  );
}
