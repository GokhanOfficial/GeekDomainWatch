import { Moon, Sun } from "lucide-react";
import { Button } from "@/components/ui/button";
import { setTheme, useTheme } from "@/hooks/use-theme";
import { useI18n } from "@/i18n";

/** `compact` hides the theme button on phones, where the account menu offers it. */
export function ThemeAndLocale({ compact = false }: { compact?: boolean }) {
  const { t, locale, chooseLocale } = useI18n();
  const { dark } = useTheme();
  return (
    <>
      <Button
        variant="ghost"
        size="sm"
        aria-label={`${locale.toUpperCase()}, ${t.nav.language}`}
        title={t.nav.language}
        className="px-2 font-semibold"
        onClick={() => chooseLocale(locale === "tr" ? "en" : "tr")}
      >
        {locale.toUpperCase()}
      </Button>
      <Button
        variant="ghost"
        size="icon"
        className={compact ? "max-sm:hidden" : undefined}
        aria-label={dark ? t.nav.toLight : t.nav.toDark}
        title={dark ? t.nav.toLight : t.nav.toDark}
        onClick={() => setTheme(dark ? "light" : "dark")}
      >
        {dark ? <Sun /> : <Moon />}
      </Button>
    </>
  );
}
