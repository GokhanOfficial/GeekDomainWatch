import { Card } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/feedback";
import type { Route } from "@/lib/router";

/** Route-matched placeholder geometry so slow-network loads settle with zero layout shift. */
export function PageSkeleton({ page }: { page: Route["page"] }) {
  if (page === "notifications") {
    return (
      <>
        <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
          <Skeleton className="h-44 rounded-card" />
          <Skeleton className="h-44 rounded-card" />
        </div>
        <Skeleton className="h-80 rounded-card" />
        <Skeleton className="h-52 rounded-card" />
      </>
    );
  }
  if (page === "admin") {
    return (
      <>
        <Skeleton className="h-30 rounded-card" />
        <Skeleton className="h-80 rounded-card" />
      </>
    );
  }
  return (
    <>
      <Card className="grid grid-cols-1 lg:grid-cols-[19rem_minmax(0,1fr)]">
        <div className="flex h-full flex-col px-5 pt-4.5 pb-4">
          <Skeleton className="h-5 w-44" />
          <div className="flex flex-1 items-center gap-5 py-4 lg:flex-col lg:justify-center lg:gap-3">
            <Skeleton className="size-32 shrink-0 rounded-full lg:size-40" />
            <div className="space-y-1.5">
              <Skeleton className="h-4 w-36 lg:mx-auto" />
              <Skeleton className="h-3 w-44 lg:mx-auto" />
            </div>
          </div>
          <div className="space-y-2 border-t pt-3">
            <Skeleton className="h-4 w-full" />
            <Skeleton className="h-4 w-full" />
            <Skeleton className="h-4 w-full" />
          </div>
        </div>
        <div className="flex min-w-0 flex-col border-t lg:border-t-0 lg:border-l">
          <div className="flex flex-wrap items-start justify-between gap-4 px-5 pt-4.5">
            <div className="space-y-1.5">
              <Skeleton className="h-5 w-36" />
              <Skeleton className="h-3.5 w-52" />
            </div>
            <Skeleton className="h-8 w-44" />
          </div>
          <div className="mt-auto pt-3">
            <Skeleton className="mx-5 mb-4 h-62" />
          </div>
        </div>
      </Card>
      <Card className="overflow-hidden">
        <div className="flex flex-wrap items-center gap-2.5 border-b px-4 py-3 sm:px-5">
          <Skeleton className="h-8.5 w-full sm:w-64" />
          <Skeleton className="h-7.5 w-60" />
          <Skeleton className="ml-auto h-8.5 w-36 max-sm:w-full" />
        </div>
        <div className="space-y-3 p-4 sm:p-5">
          {[0, 1, 2, 3].map((row) => (
            <Skeleton key={row} className="h-11" />
          ))}
        </div>
      </Card>
    </>
  );
}
