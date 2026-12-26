import { useState } from "react";
import { SaveBar } from "@/components/SaveBar";
import { Button } from "@/components/ui/button";
import { Notice } from "@/components/ui/feedback";
import { Field } from "@/components/ui/field";
import { Input, Select } from "@/components/ui/input";
import { SwitchRow } from "@/components/ui/switch";
import { toast } from "@/components/ui/toast";
import { keys, useAction } from "@/hooks/use-api";
import { ME_KEY, useMe } from "@/hooks/use-session";
import { useI18n } from "@/i18n";
import { api } from "@/lib/api";
import { looksLikeEmail, parsePort } from "@/lib/domain-input";
import type { AdminSmtpSettings, TlsMode } from "@/types/api";
import { SettingsPanel } from "./SettingsPanel";
import { adminKeys, useAdminSmtp } from "./queries";

const DEFAULT_PORT: Record<TlsMode, string> = { smtps: "465", starttls: "587", none: "25" };

const toForm = (settings: AdminSmtpSettings) => ({
  enabled: settings.enabled,
  host: settings.host,
  port: String(settings.port),
  tls_mode: settings.tls_mode,
  username: settings.username,
  from_address: settings.from_address,
  from_name: settings.from_name,
  password: "",
});
type Form = ReturnType<typeof toForm>;

function SmtpForm({ settings }: { settings: AdminSmtpSettings }) {
  const { t } = useI18n();
  const { me } = useMe();
  const saved = toForm(settings);
  const [draft, setDraft] = useState<Partial<Form>>({});
  const [recipient, setRecipient] = useState(me.kratos_email);
  const form: Form = { ...saved, ...draft };
  const set = (patch: Partial<Form>) => setDraft((old) => ({ ...old, ...patch }));
  const text = (key: "host" | "username" | "password" | "from_address" | "from_name" | "port") => ({
    value: form[key],
    onChange: (event: { target: { value: string } }) => set({ [key]: event.target.value }),
  });

  const save = useAction(api.admin.updateSmtp, {
    invalidate: [adminKeys.smtp, keys.settings, ME_KEY],
    onSuccess: () => {
      setDraft({});
      toast.ok(t.admin.saved);
    },
  });
  const test = useAction(api.admin.testSmtp, { onSuccess: (_, to) => toast.ok(t.admin.smtp.tested(to)) });

  const dirty = (Object.keys(form) as Array<keyof Form>).some((key) => form[key] !== saved[key]);
  const port = parsePort(form.port);
  const from = form.from_address.trim();
  const username = form.username.trim();
  const incomplete = form.enabled && (!form.host.trim() || !from);
  const mismatch = username.includes("@") && from !== "" && username.toLowerCase() !== from.toLowerCase();

  function changeMode(mode: TlsMode) {
    // Follow the mode's usual port unless a custom one was typed.
    const usual = Object.values(DEFAULT_PORT).includes(form.port);
    set({ tls_mode: mode, ...(usual && { port: DEFAULT_PORT[mode] }) });
  }

  return (
    <div className="max-w-3xl space-y-5 px-4 py-5 sm:px-5">
      <SwitchRow
        label={t.admin.smtp.enabled}
        hint={t.admin.smtp.enabledHint}
        checked={form.enabled}
        onCheckedChange={(enabled) => set({ enabled })}
      />
      <div className="grid gap-4 sm:grid-cols-[minmax(0,1fr)_11rem_7rem]">
        <Field label={t.admin.smtp.host} error={incomplete && !form.host.trim() ? t.admin.smtp.required : null}>
          {(control) => <Input {...control} {...text("host")} placeholder="mail.example.com" spellCheck={false} />}
        </Field>
        <Field label={t.admin.smtp.tls}>
          {(control) => (
            <Select {...control} value={form.tls_mode} onChange={(event) => changeMode(event.target.value as TlsMode)}>
              {(["smtps", "starttls", "none"] as const).map((mode) => (
                <option key={mode} value={mode}>
                  {t.admin.smtp.modes[mode]}
                </option>
              ))}
            </Select>
          )}
        </Field>
        <Field label={t.admin.smtp.port} error={port === null ? t.add.invalidPort : null}>
          {(control) => <Input {...control} {...text("port")} inputMode="numeric" />}
        </Field>
      </div>
      {form.tls_mode === "none" && <Notice tone="warn">{t.admin.smtp.noneWarning}</Notice>}
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t.admin.smtp.username}>
          {(control) => (
            <Input {...control} {...text("username")} autoComplete="off" placeholder="alerts@example.com" spellCheck={false} />
          )}
        </Field>
        <Field label={t.admin.smtp.password}>
          {(control) => (
            <Input
              {...control}
              {...text("password")}
              type="password"
              autoComplete="new-password"
              placeholder={settings.has_password ? t.admin.smtp.passwordKeep : t.admin.smtp.passwordNew}
            />
          )}
        </Field>
        <Field
          label={t.admin.smtp.fromAddress}
          hint={
            mismatch ? <span className="text-warn-ink">{t.admin.smtp.fromMismatch}</span> : t.admin.smtp.fromHint
          }
          error={from && !looksLikeEmail(from) ? t.mail.invalid : null}
        >
          {(control) => <Input {...control} {...text("from_address")} type="email" placeholder="alerts@example.com" />}
        </Field>
        <Field label={t.admin.smtp.fromName}>
          {(control) => <Input {...control} {...text("from_name")} placeholder="GeekDomainWatch" />}
        </Field>
      </div>
      <SaveBar
        dirty={dirty}
        busy={save.isPending}
        disabled={port === null || incomplete || (from !== "" && !looksLikeEmail(from))}
        onDiscard={() => setDraft({})}
        onSave={() => {
          const { password, ...rest } = form;
          save.mutate({
            ...rest,
            host: form.host.trim(),
            port: port!,
            username,
            from_address: from,
            from_name: form.from_name.trim(),
            ...(password && { password }),
          });
        }}
      />
      <form
        noValidate
        className="flex flex-wrap items-end gap-2.5 border-t pt-5"
        onSubmit={(event) => {
          event.preventDefault();
          if (looksLikeEmail(recipient)) test.mutate(recipient.trim());
        }}
      >
        <Field label={t.admin.smtp.testTo} className="min-w-56 flex-1 sm:max-w-80">
          {(control) => (
            <Input {...control} type="email" value={recipient} onChange={(event) => setRecipient(event.target.value)} />
          )}
        </Field>
        <Button
          type="submit"
          variant="outline"
          busy={test.isPending}
          disabled={!settings.enabled || dirty || !looksLikeEmail(recipient)}
        >
          {t.admin.smtp.test}
        </Button>
        {dirty && <p className="w-full text-xs text-muted-foreground">{t.admin.saveFirst}</p>}
      </form>
    </div>
  );
}

export function SmtpTab() {
  return <SettingsPanel query={useAdminSmtp()}>{(settings) => <SmtpForm settings={settings} />}</SettingsPanel>;
}
