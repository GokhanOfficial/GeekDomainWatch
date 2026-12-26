import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/dialog";
import { Field } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { toast } from "@/components/ui/toast";
import { useAction } from "@/hooks/use-api";
import { useMe } from "@/hooks/use-session";
import { useI18n } from "@/i18n";
import { api } from "@/lib/api";
import { navigate } from "@/lib/router";

const CONFIRM_WORD = "DELETE";

export function DangerZone() {
  const { t } = useI18n();
  const { me } = useMe();
  const client = useQueryClient();
  const [step, setStep] = useState<0 | 1 | 2>(0);
  const [typed, setTyped] = useState("");

  function close() {
    setStep(0);
    setTyped("");
  }

  const remove = useAction(api.deleteMyData, {
    onSuccess: () => {
      close();
      toast.ok(t.danger.done);
      navigate("/");
      void client.resetQueries();
    },
  });

  return (
    <section className="flex flex-wrap items-center justify-between gap-4 rounded-card border border-crit/25 px-4 py-4 sm:px-5">
      <div className="min-w-56 flex-1">
        <h2 className="text-sm font-semibold">{t.danger.title}</h2>
        <p className="mt-0.5 text-sm text-muted-foreground">{t.danger.body}</p>
      </div>
      <Button variant="dangerOutline" onClick={() => setStep(1)}>
        {t.danger.button}
      </Button>
      <ConfirmDialog
        open={step > 0}
        onOpenChange={(open) => !open && close()}
        title={step === 2 ? t.danger.step2Title : t.danger.step1Title}
        body={t.danger.step1Body(me.domain_count)}
        confirm={step === 2 ? t.danger.confirm : t.danger.continue}
        busy={remove.isPending}
        disabled={step === 2 && typed !== CONFIRM_WORD}
        onConfirm={() => (step === 2 ? remove.mutate() : setStep(2))}
      >
        {step === 2 && (
          <Field label={t.danger.step2Label}>
            {(control) => (
              <Input
                {...control}
                autoFocus
                value={typed}
                autoComplete="off"
                spellCheck={false}
                className="font-mono"
                onChange={(event) => setTyped(event.target.value)}
              />
            )}
          </Field>
        )}
      </ConfirmDialog>
    </section>
  );
}
