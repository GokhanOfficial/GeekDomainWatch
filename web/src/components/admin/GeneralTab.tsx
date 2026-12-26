import { useState } from "react";
import { SaveBar } from "@/components/SaveBar";
import { Field } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { toast } from "@/components/ui/toast";
import { useAction } from "@/hooks/use-api";
import { ME_KEY } from "@/hooks/use-session";
import { useI18n } from "@/i18n";
import { api } from "@/lib/api";
import type { AdminGeneralSettings } from "@/types/api";
import { SettingsPanel } from "./SettingsPanel";
import { adminKeys, useAdminGeneral } from "./queries";

/** Same bounds as docs/FRONTEND_API_CONTRACT.md. */
const RANGE: Record<keyof AdminGeneralSettings, [min: number, max: number]> = {
  default_domain_limit: [1, 10_000],
  default_target_limit: [1, 1000],
  check_interval_hours: [1, 168],
  fail_retry_hours: [1, 24],
};
const FIELDS = Object.keys(RANGE) as Array<keyof AdminGeneralSettings>;

function GeneralForm({ settings }: { settings: AdminGeneralSettings }) {
  const { t } = useI18n();
  const [draft, setDraft] = useState<Partial<Record<keyof AdminGeneralSettings, string>>>({});
  const save = useAction(api.admin.updateGeneral, {
    invalidate: [adminKeys.general, adminKeys.users, ME_KEY],
    onSuccess: () => {
      setDraft({});
      toast.ok(t.admin.saved);
    },
  });

  const text = (key: keyof AdminGeneralSettings) => draft[key] ?? String(settings[key]);
  const valid = (key: keyof AdminGeneralSettings) => {
    const value = Number(text(key));
    const [min, max] = RANGE[key];
    return /^\d+$/.test(text(key).trim()) && value >= min && value <= max;
  };
  const labels: Record<keyof AdminGeneralSettings, { label: string; hint?: string }> = {
    default_domain_limit: { label: t.admin.general.domainLimit },
    default_target_limit: { label: t.admin.general.targetLimit },
    check_interval_hours: { label: t.admin.general.interval, hint: t.admin.general.intervalHint },
    fail_retry_hours: { label: t.admin.general.retry, hint: t.admin.general.retryHint },
  };

  return (
    <div className="max-w-3xl space-y-5 px-4 py-5 sm:px-5">
      <div className="grid gap-x-6 gap-y-5 sm:grid-cols-2">
        {FIELDS.map((key) => (
          <Field
            key={key}
            label={labels[key].label}
            hint={labels[key].hint}
            error={valid(key) ? null : t.admin.general.range(...RANGE[key])}
          >
            {(control) => (
              <Input
                {...control}
                inputMode="numeric"
                value={text(key)}
                className="tabular-nums"
                onChange={(event) => setDraft((old) => ({ ...old, [key]: event.target.value }))}
              />
            )}
          </Field>
        ))}
      </div>
      <SaveBar
        dirty={FIELDS.some((key) => text(key) !== String(settings[key]))}
        busy={save.isPending}
        disabled={!FIELDS.every(valid)}
        onDiscard={() => setDraft({})}
        onSave={() =>
          save.mutate(Object.fromEntries(FIELDS.map((key) => [key, Number(text(key))])) as unknown as AdminGeneralSettings)
        }
      />
    </div>
  );
}

export function GeneralTab() {
  return <SettingsPanel query={useAdminGeneral()}>{(settings) => <GeneralForm settings={settings} />}</SettingsPanel>;
}
