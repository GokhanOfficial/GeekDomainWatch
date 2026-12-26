import { Mail, Search, Send } from "lucide-react";
import { useState } from "react";
import { Badge } from "@/components/ui/badge";
import { ConfirmDialog } from "@/components/ui/dialog";
import { Empty } from "@/components/ui/feedback";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { Table, Td, Th } from "@/components/ui/table";
import { toast } from "@/components/ui/toast";
import { useAction } from "@/hooks/use-api";
import { ME_KEY, useMe } from "@/hooks/use-session";
import { useI18n } from "@/i18n";
import { api } from "@/lib/api";
import { cn } from "@/lib/utils";
import type { AdminUser, UpdateAdminUserBody } from "@/types/api";
import { SettingsPanel } from "./SettingsPanel";
import { adminKeys, useAdminUsers } from "./queries";

const QUOTA_MAX = 10_000;

interface QuotaProps {
  label: string;
  value: number | null;
  busy: boolean;
  onSave: (value: number | null) => void;
}

/** Saves on blur or Enter. Empty means "use the general limit". */
function QuotaInput({ label, value, busy, onSave }: QuotaProps) {
  const { t } = useI18n();
  const [draft, setDraft] = useState<string | null>(null);
  const text = draft ?? (value === null ? "" : String(value));
  const parsed = text.trim() === "" ? null : Number(text);
  const valid = parsed === null || (/^\d+$/.test(text.trim()) && parsed >= 1 && parsed <= QUOTA_MAX);

  function commit() {
    if (draft === null || !valid) return;
    setDraft(null);
    if (parsed !== value) onSave(parsed);
  }

  return (
    <Input
      aria-label={label}
      aria-invalid={valid ? undefined : true}
      title={valid ? t.admin.people.quotaHint : t.admin.general.range(1, QUOTA_MAX)}
      inputMode="numeric"
      value={text}
      disabled={busy}
      placeholder={t.admin.people.default}
      className="h-8 w-24 tabular-nums"
      onChange={(event) => setDraft(event.target.value)}
      onBlur={commit}
      onKeyDown={(event) => {
        if (event.key === "Enter") commit();
        if (event.key === "Escape") setDraft(null);
      }}
    />
  );
}

function UsersTable({ users }: { users: AdminUser[] }) {
  const { t } = useI18n();
  const { me, format } = useMe();
  const [search, setSearch] = useState("");
  const [suspending, setSuspending] = useState<AdminUser | null>(null);
  const update = useAction(
    ({ user, body }: { user: AdminUser; body: UpdateAdminUserBody }) => api.admin.updateUser(user.kratos_id, body),
    {
      invalidate: [adminKeys.users, adminKeys.health, ME_KEY],
      onSuccess: (_, { user, body }) => {
        setSuspending(null);
        if (body.disabled === undefined) toast.ok(t.admin.people.quotaSaved(user.kratos_email));
        else if (body.disabled) toast.ok(t.admin.people.suspendedToast(user.kratos_email));
        else toast.ok(t.admin.people.restoredToast(user.kratos_email));
      },
    },
  );
  const busyId = update.isPending ? update.variables.user.kratos_id : null;
  const needle = search.trim().toLowerCase();
  const visible = users.filter((user) => `${user.kratos_email} ${user.display_name}`.toLowerCase().includes(needle));

  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-3 sm:px-5">
        <div className="relative w-full sm:w-64">
          <Search
            aria-hidden
            className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground"
          />
          <Input
            type="search"
            value={search}
            aria-label={t.admin.people.search}
            placeholder={t.admin.people.search}
            className="pl-8"
            onChange={(event) => setSearch(event.target.value)}
          />
        </div>
        <p className="text-xs text-muted-foreground">{t.admin.people.quotaHint}</p>
      </div>
      {visible.length === 0 ? (
        <Empty title={t.admin.people.empty} />
      ) : (
        <div className="border-t">
          <Table>
            <thead>
              <tr>
                <Th>{t.admin.people.user}</Th>
                <Th>{t.admin.people.usage}</Th>
                <Th>{t.admin.people.channels}</Th>
                <Th>{t.admin.people.domainQuota}</Th>
                <Th>{t.admin.people.targetQuota}</Th>
                <Th className="text-right">{t.admin.people.access}</Th>
              </tr>
            </thead>
            <tbody>
              {visible.map((user) => {
                const self = user.kratos_id === me.kratos_id;
                const suspended = user.disabled_at !== null;
                const busy = busyId === user.kratos_id;
                const channels = [
                  { on: user.telegram_linked && user.telegram_enabled, name: t.common.telegram, Icon: Send },
                  { on: user.email_enabled, name: t.common.email, Icon: Mail },
                ];
                return (
                  <tr key={user.kratos_id} className="last:[&>td]:border-b-0">
                    <Td className="min-w-52">
                      <span className="flex flex-wrap items-center gap-2 font-medium break-all">
                        {user.kratos_email}
                        {self && <Badge tone="brand">{t.admin.people.you}</Badge>}
                      </span>
                      <span className="text-xs text-muted-foreground">
                        {t.admin.people.lastSeen(format.relative(user.last_seen_at))}
                      </span>
                    </Td>
                    <Td className="whitespace-nowrap tabular-nums">
                      {t.admin.people.usageText(user.domain_count, user.ssl_target_count)}
                    </Td>
                    <Td>
                      <span className="flex gap-2">
                        {channels.map(({ on, name, Icon }) => (
                          <span
                            key={name}
                            role="img"
                            title={on ? t.table.channelOn(name) : t.table.channelOff(name)}
                            aria-label={on ? t.table.channelOn(name) : t.table.channelOff(name)}
                          >
                            <Icon aria-hidden className={cn("size-3.5", on ? "text-brand-ink" : "text-faint opacity-60")} />
                          </span>
                        ))}
                      </span>
                    </Td>
                    <Td>
                      <QuotaInput
                        label={`${user.kratos_email}: ${t.admin.people.domainQuota}`}
                        value={user.domain_limit_override}
                        busy={busy}
                        onSave={(value) => update.mutate({ user, body: { domain_limit_override: value } })}
                      />
                    </Td>
                    <Td>
                      <QuotaInput
                        label={`${user.kratos_email}: ${t.admin.people.targetQuota}`}
                        value={user.target_limit_override}
                        busy={busy}
                        onSave={(value) => update.mutate({ user, body: { target_limit_override: value } })}
                      />
                    </Td>
                    <Td>
                      <span className="flex items-center justify-end gap-2.5">
                        <Badge tone={suspended ? "crit" : "ok"}>
                          {suspended ? t.admin.people.suspended : t.common.active}
                        </Badge>
                        <Switch
                          aria-label={t.admin.people.toggle(user.kratos_email)}
                          title={self ? t.admin.people.selfLocked : undefined}
                          checked={!suspended}
                          disabled={self || busy}
                          onCheckedChange={(active) =>
                            active ? update.mutate({ user, body: { disabled: false } }) : setSuspending(user)
                          }
                        />
                      </span>
                    </Td>
                  </tr>
                );
              })}
            </tbody>
          </Table>
        </div>
      )}
      <ConfirmDialog
        open={suspending !== null}
        onOpenChange={(open) => !open && setSuspending(null)}
        title={suspending && t.admin.people.suspendTitle(suspending.kratos_email)}
        body={t.admin.people.suspendBody}
        confirm={t.admin.people.suspend}
        busy={update.isPending}
        onConfirm={() => suspending && update.mutate({ user: suspending, body: { disabled: true } })}
      />
    </>
  );
}

export function UsersTab() {
  return <SettingsPanel query={useAdminUsers()}>{({ items }) => <UsersTable users={items} />}</SettingsPanel>;
}
