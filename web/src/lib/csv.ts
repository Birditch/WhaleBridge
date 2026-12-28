// Safe RFC 4180 CSV serialization for clipboard export (neutralizes spreadsheet formulas).

function cell(raw: string | number | null | undefined): string {
  const s = raw === null || raw === undefined ? '' : String(raw)
  // Guard against spreadsheet formula execution if opened in Excel/Sheets.
  const safe = /^[=+\-@\t\r]/.test(s) ? "'" + s : s
  return /[",\r\n]/.test(safe) ? `"${safe.replaceAll('"', '""')}"` : safe
}

export function toCsv(headers: readonly string[], rows: readonly (readonly (string | number | null | undefined)[])[]): string {
  return [headers.map(cell).join(','), ...rows.map((r) => r.map(cell).join(','))].join('\n')
}
