import { useEffect, useState } from "react";

/** Current time in ms, refreshed every second while `active`. */
export function useNow(active: boolean): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!active) return;
    setNow(Date.now());
    const timer = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(timer);
  }, [active]);
  return now;
}

/** Whole seconds until `deadline` (ms), or 0. */
export function useCountdown(deadline: number | null): number {
  const [done, setDone] = useState<number | null>(null);
  const active = deadline !== null && done !== deadline;
  const now = useNow(active);
  const left = deadline === null ? 0 : Math.max(0, Math.ceil((deadline - now) / 1000));
  useEffect(() => {
    if (active && left === 0) setDone(deadline);
  }, [active, left, deadline]);
  return left;
}
