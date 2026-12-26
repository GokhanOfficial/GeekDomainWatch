import { Suspense, lazy, useState } from "react";
import { AuthScreen, LoadingScreen } from "@/components/auth/AuthScreen";
import { AddDomainDialog } from "@/components/domain/AddDomainDialog";
import { DomainSheet } from "@/components/domain/DomainSheet";
import { ErrorBoundary } from "@/components/ErrorBoundary";
import { Header } from "@/components/layout/Header";
import { Skeleton } from "@/components/ui/feedback";
import { Toaster } from "@/components/ui/toast";
import { TooltipProvider } from "@/components/ui/tooltip";
import { MeProvider, useSessionState } from "@/hooks/use-session";
import { navigate, useRoute } from "@/lib/router";
import { DashboardPage } from "@/pages/DashboardPage";

const NotificationsPage = lazy(() => import("@/pages/NotificationsPage"));
const AdminPage = lazy(() => import("@/pages/AdminPage"));

function Workspace() {
  const route = useRoute();
  const [adding, setAdding] = useState(false);
  return (
    <>
      <Header page={route.page} onAdd={() => setAdding(true)} />
      <main id="content" tabIndex={-1} className="mx-auto max-w-[78rem] space-y-4 px-4 py-4 outline-none sm:px-6 sm:py-5">
        <ErrorBoundary key={route.page}>
          <Suspense fallback={<Skeleton className="h-96 rounded-card" />}>
            {route.page === "dashboard" && <DashboardPage onAdd={() => setAdding(true)} />}
            {route.page === "notifications" && <NotificationsPage />}
            {route.page === "admin" && <AdminPage />}
          </Suspense>
        </ErrorBoundary>
      </main>
      <DomainSheet id={route.page === "dashboard" ? route.domainId : null} onClose={() => navigate("/")} />
      <AddDomainDialog open={adding} onOpenChange={setAdding} />
    </>
  );
}

export function App() {
  const session = useSessionState();
  return (
    <TooltipProvider delayDuration={150}>
      {session.status === "loading" && <LoadingScreen />}
      {session.status === "blocked" && (
        <AuthScreen error={session.error} retry={session.retry} retrying={session.retrying} />
      )}
      {session.status === "ready" && (
        <MeProvider me={session.me}>
          <Workspace />
        </MeProvider>
      )}
      <Toaster />
    </TooltipProvider>
  );
}
