export function csvCell(value: string | number): string {
  const text = String(value);
  // Spreadsheet applications may interpret even quoted, user-supplied text as a formula.
  const safe =
    typeof value === 'string' && /^[\s\p{Cc}]*[=+\-@＝＋－＠]|^[\t\r\n]/u.test(text)
      ? "'" + text
      : text;
  return `"${safe.replaceAll('"', '""')}"`;
}
