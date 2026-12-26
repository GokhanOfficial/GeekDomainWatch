import { useState } from "react";
import { toast } from "@/components/ui/toast";
import { useI18n } from "@/i18n";
import { ApiError } from "@/lib/api";
import { useCountdown } from "./use-now";

/** Mirrors a server rate limit on a button. */
export function useCooldown(seconds = 60) {
  const { errorText } = useI18n();
  const [until, setUntil] = useState<number | null>(null);
  const left = useCountdown(until);
  return {
    left,
    start: () => setUntil(Date.now() + seconds * 1000),
    fromError: (error: unknown) => {
      if (error instanceof ApiError && error.status === 429 && error.retryAfter) {
        setUntil(Date.now() + error.retryAfter * 1000);
      }
      toast.error(errorText(error));
    },
  };
}
