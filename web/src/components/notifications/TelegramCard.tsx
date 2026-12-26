import { ExternalLink as ExternalIcon, LoaderCircle, Send, Unlink } from "lucide-react";
import { Suspense, lazy, useEffect, useState } from "react";
import { CopyButton } from "@/components/CopyButton";
import { ExternalLink } from "@/components/ExternalLink";
import { Button } from "@/components/ui/button";
import { Card, CardHeader } from "@/components/ui/card";
import { ConfirmDialog } from "@/components/ui/dialog";
import { Notice, Skeleton } from "@/components/ui/feedback";
import { Switch } from "@/components/ui/switch";
import { toast } from "@/components/ui/toast";
import { keys, useAction, useNotificationSettings } from "@/hooks/use-api";
import { useCooldown } from "@/hooks/use-cooldown";
import { useCountdown } from "@/hooks/use-now";
import { useMe } from "@/hooks/use-session";
import { useI18n } from "@/i18n";
import { api } from "@/lib/api";
import { loadQrCode } from "@/lib/prefetch";
import { isTelegramLinked } from "@/lib/telegram-link";
import type { NotificationSettings, TelegramLink } from "@/types/api";

const QrCode = lazy(loadQrCode);
const warmQr = () => {
  void loadQrCode();
};

const POLL_MS = 3000;

function PairingPanel({ link, onRenew, renewing }: { link: TelegramLink; onRenew: () => void; renewing: boolean }) {
  const { t } = useI18n();
  const { format } = useMe();
  const left = useCountdown(link.expires_at * 1000);
  if (left === 0) {
    return (
      <Notice
        tone="warn"
        action={
          <Button size="sm" variant="outline" onClick={onRenew} busy={renewing}>
            {t.telegram.newLink}
          </Button>
        }
      >
        <p className="text-sm">{t.telegram.linkExpired}</p>
      </Notice>
    );
  }
  return (
    <div className="flex gap-4 max-sm:flex-col sm:gap-5">
      <Suspense fallback={<Skeleton className="size-40 shrink-0 rounded-lg" />}>
        <QrCode text={link.deep_link} label={t.telegram.qr} />
      </Suspense>
      <div className="flex min-w-0 flex-1 flex-col items-start gap-3">
        <p className="text-sm text-foreground-2">{t.telegram.step}</p>
        <Button asChild>
          <ExternalLink href={link.deep_link} target="_blank">
            <ExternalIcon />
            {t.telegram.open}
          </ExternalLink>
        </Button>
        <div className="w-full">
          <p className="mb-1 text-xs text-muted-foreground">{t.telegram.command}</p>
          <div className="flex items-center gap-1.5">
            <code className="min-w-0 flex-1 truncate rounded-md border bg-card-muted px-2 py-1.5 font-mono text-2xs select-all">
              {link.command}
            </code>
            <CopyButton text={link.command} label={t.telegram.copyCommand} />
          </div>
        </div>
        <p className="flex flex-wrap items-center gap-x-1.5 text-xs text-muted-foreground">
          <LoaderCircle aria-hidden className="size-3 animate-spin text-brand" />
          <span role="status">{t.telegram.waiting}</span>
          <span className="tabular-nums">{t.telegram.expiresIn(format.duration(left))}</span>
        </p>
      </div>
    </div>
  );
}

function LinkedPanel({ settings }: { settings: NotificationSettings }) {
  const { t } = useI18n();
  const { format } = useMe();
  const [confirming, setConfirming] = useState(false);
  const cooldown = useCooldown();
  const test = useAction(api.testTelegram, {
    invalidate: [keys.settings],
    onSuccess: () => {
      cooldown.start();
      toast.ok(t.telegram.testSent);
    },
    onError: (err) => {
      cooldown.fromError(err);
    },
  });
  const unlink = useAction(api.unlinkTelegram, {
    invalidate: [keys.settings],
    onSuccess: () => {
      setConfirming(false);
      toast.ok(t.telegram.unlinked);
    },
  });
  return (
    <div className="flex flex-wrap items-center gap-x-4 gap-y-3">
      <div className="min-w-40 flex-1">
        <p className="text-xs text-muted-foreground">{t.telegram.connectedAs}</p>
        <p className="text-base font-semibold break-all">
          {settings.telegram_username ? `@${settings.telegram_username.replace(/^@/, "")}` : t.telegram.noUsername}
        </p>
        {settings.telegram_linked_at !== null && (
          <p className="text-xs text-muted-foreground">{t.telegram.linkedSince(format.date(settings.telegram_linked_at))}</p>
        )}
      </div>
      <div className="flex flex-wrap gap-2">
        <Button
          variant="outline"
          size="sm"
          busy={test.isPending}
          disabled={cooldown.left > 0 || settings.telegram_blocked}
          onClick={() => test.mutate()}
        >
          {!test.isPending && <Send />}
          {cooldown.left > 0 ? t.check.cooldown(cooldown.left) : t.telegram.test}
        </Button>
        <Button variant="dangerOutline" size="sm" onClick={() => setConfirming(true)}>
          <Unlink />
          {t.telegram.unlink}
        </Button>
      </div>
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t.telegram.unlinkTitle}
        body={t.telegram.unlinkBody}
        confirm={t.telegram.unlink}
        busy={unlink.isPending}
        onConfirm={() => unlink.mutate()}
      />
    </div>
  );
}

export function TelegramCard({ settings }: { settings: NotificationSettings }) {
  const { t } = useI18n();
  /** The pairing in progress, with the link time that was current when it started. */
  const [pairing, setPairing] = useState<{ link: TelegramLink; before: number | null } | null>(null);
  const expired = useCountdown(pairing ? pairing.link.expires_at * 1000 : null) === 0;
  useNotificationSettings(pairing && !expired ? POLL_MS : false);

  const create = useAction(api.createTelegramLink, {
    onSuccess: (link) => setPairing({ link, before: settings.telegram_linked_at }),
  });
  const toggle = useAction((enabled: boolean) => api.updateNotificationSettings({ telegram_enabled: enabled }), {
    invalidate: [keys.settings],
  });
  const enable = toggle.mutate;

  const finished = pairing !== null && isTelegramLinked(settings, pairing.before);
  useEffect(() => {
    if (!finished) return;
    setPairing(null);
    toast.ok(t.telegram.linkedToast);
    // Linking only stores the chat. The person asked for alerts, so switch them on.
    if (!settings.telegram_enabled) enable(true);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [finished]);

  const configured = settings.telegram_bot_configured;
  const linked = settings.telegram_linked;
  return (
    <Card>
      <CardHeader
        title={t.telegram.title}
        subtitle={t.telegram.subtitle}
        action={
          <Switch
            aria-label={t.telegram.toggle}
            checked={linked && (toggle.isPending ? toggle.variables : settings.telegram_enabled)}
            disabled={(!configured && !settings.telegram_enabled) || !linked || toggle.isPending}
            onCheckedChange={(enabled) => toggle.mutate(enabled)}
          />
        }
      />
      <div className="space-y-3.5 px-4 pb-4.5 sm:px-5">
        {!configured && <Notice title={t.telegram.unconfiguredTitle}>{t.telegram.unconfiguredBody}</Notice>}
        {linked && settings.telegram_blocked && !pairing && (
          <Notice
            tone="crit"
            title={t.telegram.blockedTitle}
            action={
              configured && (
                <Button
                  variant="outline"
                  size="sm"
                  busy={create.isPending}
                  onMouseEnter={warmQr}
                  onFocus={warmQr}
                  onClick={() => {
                    warmQr();
                    create.mutate();
                  }}
                >
                  {t.telegram.reconnect}
                </Button>
              )
            }
          >
            {t.telegram.blockedBody}
          </Notice>
        )}
        {pairing ? (
          <PairingPanel link={pairing.link} onRenew={() => create.mutate()} renewing={create.isPending} />
        ) : linked ? (
          <LinkedPanel settings={settings} />
        ) : (
          configured && (
            <div className="flex flex-wrap items-center justify-between gap-3">
              <p className="min-w-48 flex-1 text-sm text-muted-foreground">{t.telegram.connectBody}</p>
              <Button
                busy={create.isPending}
                onMouseEnter={warmQr}
                onFocus={warmQr}
                onClick={() => {
                  warmQr();
                  create.mutate();
                }}
              >
                {!create.isPending && <Send />}
                {t.telegram.connect}
              </Button>
            </div>
          )
        )}
      </div>
    </Card>
  );
}
