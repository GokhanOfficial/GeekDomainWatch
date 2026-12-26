import { useState } from "react";
import { SaveBar } from "@/components/SaveBar";
import { Badge, type Tone } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/dialog";
import { Notice } from "@/components/ui/feedback";
import { Field } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { SwitchRow } from "@/components/ui/switch";
import { toast } from "@/components/ui/toast";
import { keys, useAction } from "@/hooks/use-api";
import { ME_KEY, useMe } from "@/hooks/use-session";
import { useI18n } from "@/i18n";
import { api } from "@/lib/api";
import type { AdminTelegramSettings, BotStatus } from "@/types/api";
import { SettingsPanel } from "./SettingsPanel";
import { adminKeys, useAdminTelegram } from "./queries";

const TONE: Record<BotStatus, Tone> = { running: "ok", stopped: "idle", error: "crit", unconfigured: "idle" };
const TOKEN = /^\d{1,20}:[A-Za-z0-9_-]{20,128}$/;

function BotForm({ settings }: { settings: AdminTelegramSettings }) {
  const { t } = useI18n();
  const { format } = useMe();
  const [enabledDraft, setEnabledDraft] = useState<boolean | null>(null);
  const [token, setToken] = useState("");
  const [clearing, setClearing] = useState(false);
  const invalidate = [adminKeys.telegram, adminKeys.health, keys.settings, ME_KEY];

  function reset() {
    setEnabledDraft(null);
    setToken("");
  }

  const save = useAction(api.admin.updateTelegram, {
    invalidate,
    onSuccess: () => {
      reset();
      setClearing(false);
      toast.ok(t.admin.saved);
    },
  });
  const test = useAction(api.admin.testTelegram, {
    invalidate: [adminKeys.telegram],
    onSuccess: (result) => toast.ok(t.admin.bot.tested(result.bot_username.replace(/^@/, ""))),
  });

  const enabled = enabledDraft ?? settings.enabled;
  const newToken = token.trim();
  const tokenError = newToken && !TOKEN.test(newToken) ? t.admin.bot.tokenInvalid : null;
  const missingToken = enabled && !settings.has_token && !newToken;
  const dirty = enabled !== settings.enabled || newToken !== "";
  const facts = [
    {
      label: t.admin.bot.current,
      value: settings.has_token ? <span className="font-mono text-xs">{settings.token_masked}</span> : t.admin.bot.none,
    },
    { label: t.admin.bot.username, value: settings.bot_username ? `@${settings.bot_username.replace(/^@/, "")}` : "–" },
    {
      label: t.admin.bot.heartbeat,
      value: settings.last_heartbeat === null ? t.common.never : format.relative(settings.last_heartbeat),
    },
  ];

  return (
    <div className="max-w-3xl space-y-5 px-4 py-5 sm:px-5">
      <div className="flex flex-wrap items-start gap-x-8 gap-y-4">
        <div className="pt-0.5">
          <Badge tone={TONE[settings.status]}>{t.admin.bot.status[settings.status]}</Badge>
        </div>
        <dl className="flex flex-wrap gap-x-8 gap-y-3">
          {facts.map((fact) => (
            <div key={fact.label}>
              <dt className="text-xs text-muted-foreground">{fact.label}</dt>
              <dd className="mt-0.5 text-sm font-medium break-all">{fact.value}</dd>
            </div>
          ))}
        </dl>
      </div>
      {settings.last_error && (
        <Notice tone="crit" title={t.admin.bot.lastError}>
          <span className="break-words">{settings.last_error}</span>
        </Notice>
      )}
      <SwitchRow
        label={t.admin.bot.enabled}
        hint={t.admin.bot.enabledHint}
        checked={enabled}
        onCheckedChange={setEnabledDraft}
      />
      <Field
        label={t.admin.bot.token}
        hint={t.admin.bot.tokenHint}
        error={tokenError ?? (missingToken && dirty ? t.admin.bot.needsToken : null)}
      >
        {(control) => (
          <Input
            {...control}
            type="password"
            value={token}
            autoComplete="new-password"
            spellCheck={false}
            placeholder={settings.has_token ? t.admin.bot.tokenPlaceholder : "123456:ABC…"}
            className="font-mono"
            onChange={(event) => setToken(event.target.value)}
          />
        )}
      </Field>
      <div className="flex flex-wrap items-center gap-2">
        <Button
          variant="outline"
          busy={test.isPending}
          disabled={!settings.has_token || dirty}
          title={dirty ? t.admin.saveFirst : undefined}
          onClick={() => test.mutate()}
        >
          {t.admin.bot.test}
        </Button>
        {settings.has_token && (
          <Button variant="dangerOutline" onClick={() => setClearing(true)}>
            {t.admin.bot.clear}
          </Button>
        )}
        {dirty && <span className="text-xs text-muted-foreground">{t.admin.saveFirst}</span>}
      </div>
      <SaveBar
        dirty={dirty}
        busy={save.isPending}
        disabled={tokenError !== null || missingToken}
        onDiscard={reset}
        onSave={() => save.mutate({ enabled, ...(newToken && { bot_token: newToken }) })}
      />
      <ConfirmDialog
        open={clearing}
        onOpenChange={setClearing}
        title={t.admin.bot.clearTitle}
        body={t.admin.bot.clearBody}
        confirm={t.admin.bot.clear}
        busy={save.isPending}
        onConfirm={() => save.mutate({ enabled: false, clear_token: true })}
      />
    </div>
  );
}

export function BotTab() {
  return <SettingsPanel query={useAdminTelegram()}>{(settings) => <BotForm settings={settings} />}</SettingsPanel>;
}
