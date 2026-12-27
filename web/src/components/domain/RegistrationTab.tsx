import { useState } from "react";
import { SaveBar } from "@/components/SaveBar";
import { Button } from "@/components/ui/button";
import { Field } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { toast } from "@/components/ui/toast";
import { keys, useAction } from "@/hooks/use-api";
import { useI18n } from "@/i18n";
import { api } from "@/lib/api";
import type { Domain, UpdateDomainBody } from "@/types/api";

const REGISTRAR_MAX = 200;

export function RegistrationTab({ domain }: { domain: Domain }) {
  const { t } = useI18n();
  const [expiry, setExpiry] = useState(domain.manual_expiry ?? "");
  const [registrar, setRegistrar] = useState(domain.manual_registrar ?? "");

  const save = useAction((body: UpdateDomainBody) => api.updateDomain(domain.id, body), {
    invalidate: [keys.domain(domain.id), keys.domains],
    onSuccess: () => toast.ok(t.detail.registrationSaved),
  });

  const nextExpiry = expiry.trim() || null;
  const nextRegistrar = registrar.trim() || null;
  const body: UpdateDomainBody = {};
  if (nextExpiry !== domain.manual_expiry) body.manual_expiry = nextExpiry;
  if (nextRegistrar !== domain.manual_registrar) body.manual_registrar = nextRegistrar;

  return (
    <div>
      <div className="space-y-4 px-4 py-4 sm:px-5">
        <p className="text-xs leading-5 text-muted-foreground">{t.detail.manualIntro}</p>
        <Field label={t.detail.manualExpiry} hint={t.detail.manualExpiryHint}>
          {(control) => (
            <div className="flex items-center gap-2">
              <Input
                {...control}
                type="date"
                min="1970-01-01"
                max="9999-12-31"
                value={expiry}
                className="flex-1"
                onChange={(event) => setExpiry(event.target.value)}
              />
              {expiry && (
                <Button type="button" variant="outline" size="sm" onClick={() => setExpiry("")}>
                  {t.detail.useAuto}
                </Button>
              )}
            </div>
          )}
        </Field>
        <Field label={t.detail.manualRegistrar} hint={t.detail.manualRegistrarHint}>
          {(control) => (
            <div className="flex items-center gap-2">
              <Input
                {...control}
                type="text"
                maxLength={REGISTRAR_MAX}
                value={registrar}
                className="flex-1"
                placeholder={
                  domain.manual_registrar
                    ? t.detail.manualRegistrarPlaceholder
                    : domain.registrar || t.detail.manualRegistrarPlaceholder
                }
                onChange={(event) => setRegistrar(event.target.value)}
              />
              {registrar && (
                <Button type="button" variant="outline" size="sm" onClick={() => setRegistrar("")}>
                  {t.detail.useAuto}
                </Button>
              )}
            </div>
          )}
        </Field>
      </div>
      <div className="sticky bottom-0 bg-card px-4 pb-4 sm:px-5">
        <SaveBar
          dirty={Object.keys(body).length > 0}
          busy={save.isPending}
          onSave={() => save.mutate(body)}
          onDiscard={() => {
            setExpiry(domain.manual_expiry ?? "");
            setRegistrar(domain.manual_registrar ?? "");
          }}
        />
      </div>
    </div>
  );
}
