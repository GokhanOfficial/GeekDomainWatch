import { QueryClientProvider } from "@tanstack/react-query";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { App } from "@/App";
import { I18nProvider } from "@/i18n";
import { createQueryClient } from "@/lib/query-client";
import "./index.css";

// Local preview only: `DEV` is false in every build, so the bundler drops this branch.
if (import.meta.env.DEV && import.meta.env.VITE_DEMO_MODE === "true") {
  const { installDemo } = await import("@/demo/install");
  installDemo();
}

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <QueryClientProvider client={createQueryClient()}>
      <I18nProvider>
        <App />
      </I18nProvider>
    </QueryClientProvider>
  </StrictMode>,
);
