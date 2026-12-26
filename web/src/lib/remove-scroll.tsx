import { useLayoutEffect, type ElementType, type ReactNode, type Ref } from "react";

let locks = 0;

interface Props {
  as?: ElementType;
  children?: ReactNode;
  ref?: Ref<unknown>;
  allowPinchZoom?: boolean;
  shards?: unknown;
  [key: string]: unknown;
}

/**
 * Drop-in for the `react-remove-scroll` API that Radix uses (see vite.config.ts).
 * It locks the page with a stylesheet class, so no <style> element is injected.
 */
export function RemoveScroll({ as: Component = "div", allowPinchZoom: _zoom, shards: _shards, ...props }: Props) {
  useLayoutEffect(() => {
    const root = document.documentElement;
    // Keep the width of the hidden scrollbar, so the page does not jump sideways.
    if (locks === 0) root.style.setProperty("--scrollbar-width", `${window.innerWidth - root.clientWidth}px`);
    locks += 1;
    root.classList.add("scroll-locked");
    return () => {
      locks -= 1;
      if (locks === 0) root.classList.remove("scroll-locked");
    };
  }, []);
  return <Component {...props} />;
}
