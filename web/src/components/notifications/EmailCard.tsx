import { Mail } from "lucide-react";
import { useState, type FormEvent } from "react";
import { ExternalLink } from "@/components/ExternalLink";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardHeader } from "@/components/ui/card";
import { Notice } from "@/components/ui/feedback";
import { Field } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Segmented } from "@/components/ui/segmented";
import { Switch } from "@/components/ui/switch";
import { toast } from "@/components/ui/toast";
import { keys, useAction } from "@/hooks/use-api";
import { useCooldown } from "@/hooks/use-cooldown";
import { useCountdown } from "@/hooks/use-now";
import { useMe } from "@/hooks/use-session";
import { useI18n } from "@/i18n";
import { api } from "@/lib/api";
import { looksLikeEmail } from "@/lib/domain-input";
import { hasVerifiedEmail } from "@/lib/domain-status";
import type { EmailMode, NotificationSettings } from "@/types/api";
import { OTP_LENGTH, OtpInput } from "./OtpInput";

function Address({ email, verified }: { email: string; verified: boolean }) {
  const { t } = useI18n();
  return (
    <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
      <span className="text-base font-semibold break-all">{email}</span>
      <Badge tone={verified ? "ok" : "warn"}>{verified ? t.mail.verified : t.mail.unverified}</Badge>
    </div>
  );
}

function VerifyForm({ initial, onDone, onCancel }: { initial: string; onDone: () => void; onCancel?: () => void }) {
  const { t, errorText } = useI18n();
  const { format } = useMe();
  const [email, setEmail] = useState(initial);
  const [emailError, setEmailError] = useState<string | null>(null);
  const [sent, setSent] = useState<{ email: string; expiresAt: number } | null>(null);
  const [code, setCode] = useState("");
  const [codeError, setCodeError] = useState<string | null>(null);
  const left = useCountdown(sent ? sent.expiresAt * 1000 : null);

  const request = useAction(api.requestEmailCode, {
    onSuccess: ({ expires_at }, address) => {
      setSent({ email: address, expiresAt: expires_at });
      setCode("");
      setCodeError(null);
    },
    onError: (error) => setEmailError(errorText(error)),
  });
  const confirm = useAction(api.confirmEmailCode, {
    invalidate: [keys.settings],
    onSuccess: () => {
      toast.ok(t.mail.verifiedToast);
      onDone();
    },
    onError: (error) => {
      setCodeError(errorText(error));
      setCode("");
    },
  });

  function send(event?: FormEvent) {
    event?.preventDefault();
    const address = email.trim();
    if (!looksLikeEmail(address)) {
      setEmailError(t.mail.invalid);
      return;
    }
    setEmailError(null);
    request.mutate(address);
  }

  return (
    <div className="space-y-3.5">
      <form onSubmit={send} noValidate className="flex items-start gap-2">
        <Field label={t.mail.address} error={emailError} className="flex-1">
          {(control) => (
            <Input
              {...control}
              type="email"
              value={email}
              autoComplete="email"
              placeholder="alerts@example.com"
              onChange={(event) => {
                setEmail(event.target.value);
                setEmailError(null);
              }}
            />
          )}
        </Field>
        <Button type="submit" variant={sent ? "outline" : "default"} busy={request.isPending} className="mt-[1.4rem]">
          {sent ? t.mail.resend : t.mail.sendCode}
        </Button>
        {onCancel && (
          <Button variant="ghost" className="mt-[1.4rem]" onClick={onCancel}>
            {t.common.cancel}
          </Button>
        )}
      </form>
      {sent && (
        <div className="space-y-2.5 rounded-lg border bg-card-muted p-3.5">
          <p className="text-sm">{t.mail.codeSent(sent.email)}</p>
          <div className="flex flex-wrap items-center gap-3">
            <OtpInput
              value={code}
              onChange={(value) => {
                setCode(value);
                setCodeError(null);
              }}
              onComplete={(value) => confirm.mutate(value)}
              invalid={codeError !== null}
              disabled={confirm.isPending || left === 0}
            />
            <Button
              busy={confirm.isPending}
              disabled={left === 0 || code.replace(/\s/g, "").length !== OTP_LENGTH}
              onClick={() => confirm.mutate(code)}
            >
              {t.mail.verify}
            </Button>
          </div>
          <p role={codeError ? "alert" : undefined} className={codeError ? "text-xs text-crit-ink" : "text-xs text-muted-foreground tabular-nums"}>
            {codeError ?? (left > 0 ? t.mail.codeExpires(format.duration(left)) : t.mail.codeExpired)}
          </p>
        </div>
      )}
    </div>
  );
}

export function EmailCard({ settings }: { settings: NotificationSettings }) {
  const { t } = useI18n();
  const { me } = useMe();
  // The tab can point at an unverified custom address that is not the saved mode yet.
  const [tab, setTab] = useState<EmailMode>(settings.email_mode);
  const [editing, setEditing] = useState(false);
  const cooldown = useCooldown();
  const update = useAction(api.updateNotificationSettings, { invalidate: [keys.settings] });
  const test = useAction(api.testEmail, {
    onSuccess: () => {
      cooldown.start();
      toast.ok(t.mail.testSent);
    },
    onError: cooldown.fromError,
  });

  const configured = settings.smtp_configured;
  const tabReady = hasVerifiedEmail(settings, tab);
  const canEnable = configured && hasVerifiedEmail(settings, settings.email_mode);

  function choose(mode: EmailMode) {
    setTab(mode);
    setEditing(false);
    if (mode !== settings.email_mode && hasVerifiedEmail(settings, mode)) update.mutate({ email_mode: mode });
  }

  const testButton = (
    <Button
      variant="outline"
      size="sm"
      busy={test.isPending}
      disabled={!canEnable || tab !== settings.email_mode || cooldown.left > 0}
      onClick={() => test.mutate()}
    >
      {!test.isPending && <Mail />}
      {cooldown.left > 0 ? t.check.cooldown(cooldown.left) : t.mail.test}
    </Button>
  );

  return (
    <Card>
      <CardHeader
        title={t.mail.title}
        subtitle={t.mail.subtitle}
        action={
          <Switch
            aria-label={t.mail.toggle}
            title={canEnable ? undefined : t.mail.needsVerified}
            checked={settings.email_enabled}
            disabled={update.isPending || (!canEnable && !settings.email_enabled)}
            onCheckedChange={(enabled) => update.mutate({ email_enabled: enabled })}
          />
        }
      />
      <div className="space-y-3.5 px-4 pb-4.5 sm:px-5">
        {!configured ? (
          <Notice title={t.mail.unconfiguredTitle}>{t.mail.unconfiguredBody}</Notice>
        ) : (
          <>
            <Segmented
              label={t.mail.mode}
              value={tab}
              onChange={choose}
              className="flex"
              options={[
                { value: "kratos", label: t.mail.account },
                { value: "custom", label: t.mail.custom },
              ]}
            />
            {tab === "kratos" ? (
              <>
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <Address email={settings.kratos_email} verified={settings.kratos_email_verified} />
                  {tabReady && testButton}
                </div>
                {!tabReady && (
                  <Notice
                    tone="warn"
                    action={
                      <Button variant="outline" size="sm" asChild>
                        <ExternalLink href={me.auth_urls.settings_url}>{t.mail.openSettings}</ExternalLink>
                      </Button>
                    }
                  >
                    {t.mail.accountUnverified}
                  </Notice>
                )}
              </>
            ) : tabReady && !editing ? (
              <div className="flex flex-wrap items-center justify-between gap-3">
                <Address email={settings.custom_email} verified />
                <div className="flex gap-2">
                  <Button variant="ghost" size="sm" onClick={() => setEditing(true)}>
                    {t.mail.change}
                  </Button>
                  {testButton}
                </div>
              </div>
            ) : (
              <VerifyForm
                initial={tabReady ? "" : settings.custom_email}
                onDone={() => setEditing(false)}
                onCancel={editing ? () => setEditing(false) : undefined}
              />
            )}
          </>
        )}
      </div>
    </Card>
  );
}
