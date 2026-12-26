import type { ComponentProps, MouseEvent } from "react";
import { navigate } from "@/lib/router";

/** In-app link that keeps the browser's own behaviour for new tabs and windows. */
export function Link({ href, onClick, ...props }: ComponentProps<"a"> & { href: string }) {
  function handleClick(event: MouseEvent<HTMLAnchorElement>) {
    onClick?.(event);
    if (event.defaultPrevented || event.button !== 0) return;
    if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    event.preventDefault();
    navigate(href);
  }
  return <a href={href} onClick={handleClick} {...props} />;
}
