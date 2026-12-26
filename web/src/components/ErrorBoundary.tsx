import { Component, type ReactNode } from "react";
import { Button } from "@/components/ui/button";
import { Empty } from "@/components/ui/feedback";
import { useI18n } from "@/i18n";

function Fallback() {
  const { t } = useI18n();
  return (
    <div role="alert">
      <Empty
        title={t.errors.unknown}
        action={<Button onClick={() => window.location.reload()}>{t.auth.changedButton}</Button>}
      />
    </div>
  );
}

/** Also catches page chunks that a new release removed; a reload fetches the new ones. */
export class ErrorBoundary extends Component<{ children: ReactNode }, { failed: boolean }> {
  override state = { failed: false };

  static getDerivedStateFromError() {
    return { failed: true };
  }

  override render() {
    return this.state.failed ? <Fallback /> : this.props.children;
  }
}
