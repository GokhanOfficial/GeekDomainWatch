import { useState } from "react";
import { SaveBar } from "@/components/SaveBar";
import { Skeleton } from "@/components/ui/feedback";
import { Field } from "@/components/ui/field";
import { Textarea } from "@/components/ui/input";
import { SwitchRow } from "@/components/ui/switch";
import { toast } from "@/components/ui/toast";
import { keys, useAction } from "@/hooks/use-api";
import { useI18n } from "@/i18n";
import { api } from "@/lib/api";
import { sameDays } from "@/lib/thresholds";
import type { CheckKind, Domain, NotificationSettings, UpdateDomainBody } from "@/types/api";
import { DayEditor } from "./DayEditor";

const NOTES_MAX = 500;

interface SectionProps {
  kind: CheckKind;
  custom: number[] | null;
  defaults: number[];
  onChange: (days: number[] | null) => void;
}

function DaysSection({ kind, custom, defaults, onChange }: SectionProps) {
  const { t } = useI18n();
  return (
    <section className="space-y-3.5 border-b px-4 py-4 sm:px-5">
      <SwitchRow
        label={kind === "domain" ? t.detail.inheritDomain : t.detail.inheritSsl}
        checked={custom === null}
        onCheckedChange={(inherit) => onChange(inherit ? null : defaults)}
      />
      <DayEditor kind={kind} days={custom ?? defaults} onChange={custom === null ? undefined : onChange} />
    </section>
  );
}

export function AlertsTab({ domain, settings }: { domain: Domain; settings: NotificationSettings | undefined }) {
  const { t } = useI18n();
  const [domainDays, setDomainDays] = useState(domain.custom_domain_days);
  const [sslDays, setSslDays] = useState(domain.custom_ssl_days);
  const [notes, setNotes] = useState(domain.notes);
  const save = useAction((body: UpdateDomainBody) => api.updateDomain(domain.id, body), {
    invalidate: [keys.domain(domain.id), keys.domains],
    onSuccess: () => toast.ok(t.schedule.saved),
  });

  if (!settings) return <Skeleton className="m-5 h-40" />;

  // Send only what changed: rewriting thresholds makes the server drop pending alerts.
  const body: UpdateDomainBody = {};
  if (!sameDays(domainDays, domain.custom_domain_days)) body.custom_domain_days = domainDays;
  if (!sameDays(sslDays, domain.custom_ssl_days)) body.custom_ssl_days = sslDays;
  if (notes !== domain.notes) body.notes = notes;

  return (
    <div>
      <DaysSection kind="domain" custom={domainDays} defaults={settings.default_domain_days} onChange={setDomainDays} />
      <DaysSection kind="ssl" custom={sslDays} defaults={settings.default_ssl_days} onChange={setSslDays} />
      <div className="px-4 py-4 sm:px-5">
        <Field label={t.detail.notes} hint={<span className="tabular-nums">{`${notes.length} / ${NOTES_MAX}`}</span>}>
          {(control) => (
            <Textarea
              {...control}
              rows={3}
              maxLength={NOTES_MAX}
              value={notes}
              placeholder={t.detail.notesPlaceholder}
              onChange={(event) => setNotes(event.target.value)}
            />
          )}
        </Field>
      </div>
      <div className="sticky bottom-0 bg-card px-4 pb-4 sm:px-5">
        <SaveBar
          dirty={Object.keys(body).length > 0}
          busy={save.isPending}
          onSave={() => save.mutate(body)}
          onDiscard={() => {
            setDomainDays(domain.custom_domain_days);
            setSslDays(domain.custom_ssl_days);
            setNotes(domain.notes);
          }}
        />
      </div>
    </div>
  );
}
