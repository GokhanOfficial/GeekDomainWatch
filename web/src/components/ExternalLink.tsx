import type { ComponentProps } from "react";
import { safeUrl } from "@/lib/auth-redirect";

/** Link to an address the server supplied. Renders nothing unless it is http(s). */
export function ExternalLink({ href, ...props }: ComponentProps<"a">) {
  const url = safeUrl(href);
  return url ? <a href={url} rel="noopener noreferrer" {...props} /> : null;
}
