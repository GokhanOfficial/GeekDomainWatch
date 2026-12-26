import { Suspense, lazy, useCallback, useEffect, useRef, useState } from "react";
import { AuthScreen, LoadingScreen } from "@/components/auth/AuthScreen";
import { DomainSheet } from "@/components/domain/DomainSheet";
import { ErrorBoundary } from "@/components/ErrorBoundary";
import { Header } from "@/components/layout/Header";
import { PageSkeleton } from "@/components/layout/PageSkeleton";
import { Toaster } from "@/components/ui/toast";
import { TooltipProvider } from "@/components/ui/tooltip";
import { MeProvider, useSessionState } from "@/hooks/use-session";
import { loadAddDomainDialog, loadAdminPage, loadNotificationsPage } from "@/lib/prefetch";
import { navigate, useRouteState } from "@/lib/router";
import { DashboardPage } from "@/pages/DashboardPage";

const NotificationsPage = lazy(loadNotificationsPage);
const AdminPage = lazy(loadAdminPage);
const AddDomainDialog = lazy(loadAddDomainDialog);

function Workspace() {
  const { route, pending } = useRouteState();
  const [adding, setAdding] = useState(false);
  const [mountedAdd, setMountedAdd] = useState(false);
  const prevPage = useRef(route.page);

  const openAdd = useCallback(() => {
    setMountedAdd(true);
    setAdding(true);
  }, []);
  const closeSheet = useCallback(() => navigate("/"), []);

  // Reset scroll when switching top-level pages, but keep scroll position when opening DomainSheet.
  useEffect(() => {
    if (prevPage.current === route.page) return;
    prevPage.current = route.page;
    if (typeof window.scrollTo === "function") window.scrollTo({ top: 0, behavior: "instant" });
  }, [route.page]);

  return (
    <>
      <Header page={route.page} pending={pending} onAdd={openAdd} />
      <main id="content" tabIndex={-1} className="mx-auto max-w-[78rem] space-y-4 px-4 py-4 outline-none sm:px-6 sm:py-5">
        <ErrorBoundary key={route.page}>
          <Suspense fallback={<PageSkeleton page={route.page} />}>
            {route.page === "dashboard" && <DashboardPage onAdd={openAdd} />}
            {route.page === "notifications" && <NotificationsPage />}
            {route.page === "admin" && <AdminPage />}
          </Suspense>
        </ErrorBoundary>
      </main>
      <DomainSheet id={route.page === "dashboard" ? route.domainId : null} onClose={closeSheet} />
      {mountedAdd && (
        <Suspense fallback={null}>
          <AddDomainDialog open={adding} onOpenChange={setAdding} />
        </Suspense>
      )}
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
