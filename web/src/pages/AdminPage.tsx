import { useQueryClient } from "@tanstack/react-query";
import { BotTab } from "@/components/admin/BotTab";
import { GeneralTab } from "@/components/admin/GeneralTab";
import { HealthCards } from "@/components/admin/HealthCards";
import { SmtpTab } from "@/components/admin/SmtpTab";
import { UsersTab } from "@/components/admin/UsersTab";
import { Link } from "@/components/Link";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Empty } from "@/components/ui/feedback";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useMe } from "@/hooks/use-session";
import { useI18n } from "@/i18n";
import { prefetchAdminTab } from "@/lib/prefetch";

const TABS = { bot: BotTab, smtp: SmtpTab, general: GeneralTab, users: UsersTab };
const NAMES = Object.keys(TABS) as Array<keyof typeof TABS>;

export default function AdminPage() {
  const { t } = useI18n();
  const { me } = useMe();
  const client = useQueryClient();
  // Presentation only. The server checks the role on every admin request.
  if (!me.is_admin) {
    return (
      <Card>
        <Empty
          title={t.admin.forbiddenTitle}
          action={
            <Button variant="outline" asChild>
              <Link href="/">{t.admin.backHome}</Link>
            </Button>
          }
        >
          {t.admin.forbiddenBody}
        </Empty>
      </Card>
    );
  }
  return (
    <>
      <h1 className="sr-only">{t.admin.title}</h1>
      <HealthCards />
      <Card className="overflow-hidden">
        <Tabs defaultValue="bot">
          <TabsList className="pt-1">
            {NAMES.map((name) => (
              <TabsTrigger
                key={name}
                value={name}
                onMouseEnter={() => prefetchAdminTab(client, name)}
                onFocus={() => prefetchAdminTab(client, name)}
              >
                {t.admin.tabs[name]}
              </TabsTrigger>
            ))}
          </TabsList>
          {NAMES.map((name) => {
            const Tab = TABS[name];
            return (
              <TabsContent key={name} value={name}>
                <Tab />
              </TabsContent>
            );
          })}
        </Tabs>
      </Card>
    </>
  );
}
