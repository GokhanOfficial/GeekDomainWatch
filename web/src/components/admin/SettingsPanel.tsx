import type { ReactNode } from "react";
import { LoadError, Skeleton } from "@/components/ui/feedback";
import { useI18n } from "@/i18n";

interface Props<T> {
  query: { data: T | undefined; isError: boolean; refetch: () => unknown };
  children: (data: T) => ReactNode;
}

/** Loading and error states shared by the admin tabs. */
export function SettingsPanel<T>({ query, children }: Props<T>) {
  const { t } = useI18n();
  if (query.data) return children(query.data);
  return (
    <div className="p-5">
      {query.isError ? (
        <LoadError message={t.admin.loadError} onRetry={() => void query.refetch()} />
      ) : (
        <Skeleton className="h-48" />
      )}
    </div>
  );
}
