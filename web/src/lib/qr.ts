import qrcode from "qrcode-generator";

export const QR_MARGIN = 4;

/** Encodes text locally and returns one SVG path of 1×1 modules, plus the matrix size. */
export function qrPath(text: string): { size: number; path: string } {
  const code = qrcode(0, "M");
  code.addData(text, "Byte");
  code.make();
  const count = code.getModuleCount();
  let path = "";
  for (let row = 0; row < count; row += 1) {
    for (let start = 0; start < count; start += 1) {
      if (!code.isDark(row, start)) continue;
      let end = start + 1;
      while (end < count && code.isDark(row, end)) end += 1;
      path += `M${start + QR_MARGIN} ${row + QR_MARGIN}h${end - start}v1h-${end - start}z`;
      start = end;
    }
  }
  return { size: count + QR_MARGIN * 2, path };
}
