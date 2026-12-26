import { useState, type FormEvent } from "react";
import { Badge, type Tone } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { Notice } from "@/components/ui/feedback";
import { Field } from "@/components/ui/field";
import { Input, Textarea } from "@/components/ui/input";
import { Segmented } from "@/components/ui/segmented";
import { SwitchRow } from "@/components/ui/switch";
import { toast } from "@/components/ui/toast";
import { keys, useAction } from "@/hooks/use-api";
import { ME_KEY, useMe } from "@/hooks/use-session";
import { useI18n } from "@/i18n";
import { api } from "@/lib/api";
import { looksLikeDomain, parsePort, splitDomains } from "@/lib/domain-input";
import type { BulkResult } from "@/types/api";

const BULK_MAX = 100;
const NOTES_MAX = 500;
const RESULT_TONE: Record<BulkResult["status"], Tone> = { added: "ok", skipped: "idle", error: "crit" };

function Results({ results, onDone, onMore }: { results: BulkResult[]; onDone: () => void; onMore: () => void }) {
  const { t } = useI18n();
  const count = (status: BulkResult["status"]) => results.filter((result) => result.status === status).length;
  return (
    <>
      <div className="min-h-0 overflow-y-auto border-y">
        <p role="status" className="bg-card-muted px-5 py-2.5 text-sm font-semibold tabular-nums">
          {t.add.resultSummary(count("added"), count("skipped"), count("error"))}
        </p>
        <ul className="divide-y border-t">
          {results.map((result, index) => (
            <li key={`${index}-${result.input}`} className="flex items-center gap-3 px-5 py-2">
              <div className="min-w-0 flex-1">
                <p className="truncate text-sm font-medium">{result.name || result.input}</p>
                {result.error && (
                  <p className="text-xs text-muted-foreground">{t.errors[result.error] ?? t.errors.unknown}</p>
                )}
              </div>
              <Badge tone={RESULT_TONE[result.status]}>{t.add.status[result.status]}</Badge>
            </li>
          ))}
        </ul>
      </div>
      <div className="flex justify-end gap-2 px-5 py-4">
        <Button variant="outline" onClick={onMore}>
          {t.add.more}
        </Button>
        <Button onClick={onDone}>{t.add.done}</Button>
      </div>
    </>
  );
}

function AddForm({ onClose }: { onClose: () => void }) {
  const { t, errorText } = useI18n();
  const { me } = useMe();
  const [mode, setMode] = useState<"single" | "bulk">("single");
  const [input, setInput] = useState("");
  const [list, setList] = useState("");
  const [notes, setNotes] = useState("");
  const [monitorSsl, setMonitorSsl] = useState(true);
  const [port, setPort] = useState("443");
  const [submitted, setSubmitted] = useState(false);
  const [failure, setFailure] = useState<string | null>(null);
  const [results, setResults] = useState<BulkResult[] | null>(null);

  const invalidate = [keys.domains, ME_KEY];
  const fail = (error: unknown) => setFailure(errorText(error));
  const single = useAction(api.createDomain, {
    invalidate,
    onError: fail,
    onSuccess: (domain) => {
      toast.ok(t.add.added(domain.name));
      onClose();
    },
  });
  const bulk = useAction(api.createDomains, {
    invalidate,
    onError: fail,
    onSuccess: (response) => setResults(response.results),
  });

  if (results) {
    return (
      <Results
        results={results}
        onDone={onClose}
        onMore={() => {
          // Keep only the lines that still need attention.
          setList(results.filter((result) => result.status === "error").map((result) => result.input).join("\n"));
          setResults(null);
          setSubmitted(false);
        }}
      />
    );
  }

  const inputs = splitDomains(list);
  const portNumber = parsePort(port);
  const portError = submitted && monitorSsl && portNumber === null ? t.add.invalidPort : null;
  const inputError = submitted && !looksLikeDomain(input) ? t.add.invalid : null;
  const listError =
    inputs.length > BULK_MAX ? t.add.listLimit(BULK_MAX) : submitted && inputs.length === 0 ? t.add.invalid : null;
  const left = Math.max(0, me.domain_limit - me.domain_count);

  function submit(event: FormEvent) {
    event.preventDefault();
    setSubmitted(true);
    setFailure(null);
    if (monitorSsl && portNumber === null) return;
    const ssl = { monitor_ssl: monitorSsl, ssl_port: portNumber ?? 443 };
    if (mode === "single") {
      if (looksLikeDomain(input)) single.mutate({ input: input.trim(), notes: notes.trim(), ...ssl });
    } else if (inputs.length > 0 && inputs.length <= BULK_MAX) {
      bulk.mutate({ inputs, ...ssl });
    }
  }

  return (
    <form onSubmit={submit} noValidate className="flex min-h-0 flex-col">
      <div className="min-h-0 space-y-4 overflow-y-auto px-5 pt-1 pb-5">
        <Segmented
          label={t.add.title}
          value={mode}
          className="flex"
          onChange={(value) => {
            setMode(value);
            setSubmitted(false);
            setFailure(null);
          }}
          options={[
            { value: "single", label: t.add.single },
            { value: "bulk", label: t.add.bulk },
          ]}
        />
        {mode === "single" ? (
          <Field label={t.add.input} hint={t.add.inputHint} error={inputError}>
            {(control) => (
              <Input
                {...control}
                autoFocus
                value={input}
                onChange={(event) => setInput(event.target.value)}
                placeholder="app.example.com"
                autoComplete="off"
                autoCapitalize="none"
                spellCheck={false}
              />
            )}
          </Field>
        ) : (
          <Field label={t.add.list} hint={t.add.listCount(inputs.length)} error={listError}>
            {(control) => (
              <Textarea
                {...control}
                autoFocus
                rows={6}
                value={list}
                onChange={(event) => setList(event.target.value)}
                placeholder={"example.com\nexample.net\nexample.org"}
                autoCapitalize="none"
                spellCheck={false}
                className="font-mono text-xs"
              />
            )}
          </Field>
        )}
        <div className="flex flex-wrap items-start justify-between gap-4">
          <SwitchRow
            label={t.add.monitorSsl}
            checked={monitorSsl}
            onCheckedChange={setMonitorSsl}
            rowClassName="min-h-8.5 flex-1 self-end"
          />
          <Field label={t.add.port} error={portError} className="w-28">
            {(control) => (
              <Input
                {...control}
                inputMode="numeric"
                value={port}
                disabled={!monitorSsl}
                onChange={(event) => setPort(event.target.value)}
              />
            )}
          </Field>
        </div>
        {mode === "single" && (
          <Field label={t.add.notes}>
            {(control) => (
              <Textarea
                {...control}
                rows={2}
                maxLength={NOTES_MAX}
                value={notes}
                onChange={(event) => setNotes(event.target.value)}
                placeholder={t.detail.notesPlaceholder}
                className="min-h-14"
              />
            )}
          </Field>
        )}
        {failure && (
          <Notice tone="crit">
            <p role="alert" className="text-sm">
              {failure}
            </p>
          </Notice>
        )}
      </div>
      <div className="flex flex-wrap items-center justify-end gap-2 border-t px-5 py-3.5">
        <span className="mr-auto text-xs text-muted-foreground tabular-nums">{t.add.remaining(left)}</span>
        <Button variant="outline" onClick={onClose}>
          {t.common.cancel}
        </Button>
        <Button type="submit" busy={single.isPending || bulk.isPending} disabled={left === 0}>
          {t.add.submit}
        </Button>
      </div>
    </form>
  );
}

export function AddDomainDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const { t } = useI18n();
  return (
    <Dialog open={open} onOpenChange={onOpenChange} title={t.add.title} description={t.add.description}>
      <AddForm onClose={() => onOpenChange(false)} />
    </Dialog>
  );
}

export default AddDomainDialog;
