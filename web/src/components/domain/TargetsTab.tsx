import { Plus, Trash2 } from "lucide-react";
import { useState, type FormEvent } from "react";
import { Badge, Dot } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/dialog";
import { Field } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { toast } from "@/components/ui/toast";
import { keys, useAction } from "@/hooks/use-api";
import { useMe } from "@/hooks/use-session";
import { useI18n } from "@/i18n";
import { api } from "@/lib/api";
import { looksLikeDomain, parsePort } from "@/lib/domain-input";
import { severityForDays } from "@/lib/domain-status";
import type { Domain, SslTarget } from "@/types/api";

const name = (target: SslTarget) => `${target.host}:${target.port}`;

function TargetRow({ target, onRemove }: { target: SslTarget; onRemove: () => void }) {
  const { t } = useI18n();
  const { format } = useMe();
  const tone = severityForDays(target.remaining_days);
  return (
    <li className="flex items-start gap-3 px-4 py-3.5 sm:px-5">
      <Dot tone={tone} className="mt-1.5" />
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-baseline gap-x-2.5 gap-y-1">
          <span className="font-mono text-sm font-medium break-all">{name(target)}</span>
          <span className="text-xs text-muted-foreground tabular-nums">
            {target.expires_at === null || target.remaining_days === null
              ? target.last_checked_at === null
                ? t.table.pending
                : t.common.unknown
              : `${target.remaining_days === 0 ? t.common.expired : t.common.days(target.remaining_days)} · ${format.date(target.expires_at)}`}
          </span>
        </div>
        <div className="mt-1.5 flex flex-wrap items-center gap-1.5">
          {target.cert_covers_host !== null && (
            <Badge tone={target.cert_covers_host ? "ok" : "warn"}>
              {target.cert_covers_host ? t.detail.sanOk : t.detail.sanBad}
            </Badge>
          )}
          {target.chain_trusted !== null && (
            <Badge tone={target.chain_trusted ? "ok" : "warn"}>
              {target.chain_trusted ? t.detail.caOk : t.detail.caBad}
            </Badge>
          )}
          {target.last_error && <Badge tone="warn">{t.checkErrors[target.last_error] ?? target.last_error}</Badge>}
          <span className="text-xs text-muted-foreground">{target.issuer || t.detail.unknownIssuer}</span>
        </div>
      </div>
      <Button variant="ghost" size="icon" aria-label={t.detail.removeTarget(name(target))} onClick={onRemove}>
        <Trash2 />
      </Button>
    </li>
  );
}

export function TargetsTab({ domain }: { domain: Domain }) {
  const { t, errorText } = useI18n();
  const { me } = useMe();
  const [host, setHost] = useState("");
  const [port, setPort] = useState("443");
  const [error, setError] = useState<{ host?: string; port?: string }>({});
  const [removing, setRemoving] = useState<SslTarget | null>(null);
  const invalidate = [keys.domain(domain.id), keys.domains];

  const add = useAction((body: { host: string; port: number }) => api.addTarget(domain.id, body), {
    invalidate,
    onError: (failure) => setError({ host: errorText(failure) }),
    onSuccess: (target) => {
      toast.ok(t.detail.targetAdded(name(target)));
      setHost("");
    },
  });
  const remove = useAction((target: SslTarget) => api.deleteTarget(domain.id, target.id), {
    invalidate,
    onSuccess: (_, target) => {
      toast.ok(t.detail.targetRemoved(name(target)));
      setRemoving(null);
    },
  });

  function submit(event: FormEvent) {
    event.preventDefault();
    const value = host.trim().toLowerCase().replace(/\.$/, "");
    const number = parsePort(port);
    const belongs = looksLikeDomain(value) && (value === domain.name || value.endsWith(`.${domain.name}`));
    // Unicode hosts are compared by the server after punycode conversion.
    const plain = /^[\x20-\x7e]*$/.test(value);
    const next = {
      host: !value || (plain && !belongs) ? t.detail.hostHint(domain.name) : undefined,
      port: number === null ? t.add.invalidPort : undefined,
    };
    setError(next);
    if (!next.host && number !== null) add.mutate({ host: value, port: number });
  }

  const full = domain.ssl_targets.length >= me.target_limit;
  return (
    <>
      {domain.ssl_targets.length === 0 ? (
        <p className="px-4 py-6 text-sm text-muted-foreground sm:px-5">{t.detail.noTargets}</p>
      ) : (
        <ul className="divide-y">
          {domain.ssl_targets.map((target) => (
            <TargetRow key={target.id} target={target} onRemove={() => setRemoving(target)} />
          ))}
        </ul>
      )}
      <form onSubmit={submit} noValidate className="border-t px-4 py-4 sm:px-5">
        <div className="mb-3 flex items-baseline justify-between gap-3">
          <h3 className="text-sm font-semibold">{t.detail.addTarget}</h3>
          <span className="text-xs text-muted-foreground tabular-nums">
            {t.detail.targetLimit(domain.ssl_targets.length, me.target_limit)}
          </span>
        </div>
        <div className="flex flex-wrap items-start gap-2.5">
          <Field label={t.detail.host} hint={t.detail.hostHint(domain.name)} error={error.host} className="min-w-52 flex-1">
            {(control) => (
              <Input
                {...control}
                value={host}
                onChange={(event) => setHost(event.target.value)}
                placeholder={`www.${domain.name}`}
                autoCapitalize="none"
                spellCheck={false}
                disabled={full}
              />
            )}
          </Field>
          <Field label={t.detail.port} error={error.port} className="w-24">
            {(control) => (
              <Input
                {...control}
                inputMode="numeric"
                value={port}
                onChange={(event) => setPort(event.target.value)}
                disabled={full}
              />
            )}
          </Field>
          <Button type="submit" busy={add.isPending} disabled={full} className="mt-[1.4rem] max-sm:mt-0">
            {!add.isPending && <Plus />}
            {t.common.add}
          </Button>
        </div>
      </form>
      <ConfirmDialog
        open={removing !== null}
        onOpenChange={(open) => !open && setRemoving(null)}
        title={t.detail.removeTargetTitle}
        body={removing && t.detail.removeTargetBody(name(removing))}
        confirm={t.common.remove}
        busy={remove.isPending}
        onConfirm={() => removing && remove.mutate(removing)}
      />
    </>
  );
}
