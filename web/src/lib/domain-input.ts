/** Splits pasted text on lines, commas, semicolons and spaces, without duplicates. */
export function splitDomains(text: string): string[] {
  return [...new Set(text.split(/[\s,;]+/).filter(Boolean))];
}

/** Cheap typo guard. The server owns the real rules (IDN, public suffixes). */
export function looksLikeDomain(input: string): boolean {
  const host = input
    .trim()
    .replace(/^[a-z][a-z0-9+.-]*:\/\//i, "")
    .replace(/[/?#].*$/, "")
    .replace(/^.*@/, "")
    .replace(/:\d+$/, "")
    .replace(/\.$/, "");
  return /^[^\s.]+(\.[^\s.]+)+$/.test(host) && !/^\d+(\.\d+){3}$/.test(host);
}

export function parsePort(text: string): number | null {
  const port = Number(text);
  return /^\d+$/.test(text.trim()) && port >= 1 && port <= 65_535 ? port : null;
}

export const looksLikeEmail = (text: string) => /^[^\s@]+@[^\s@]+\.[^\s@.]+$/.test(text.trim());
