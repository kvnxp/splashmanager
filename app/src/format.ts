// Formatting helpers shared by the views.
export function bytes(n: number | undefined | null): string {
  if (n === undefined || n === null) return "—";
  const units = ["B", "KB", "MB", "GB", "TB"];
  let v = n;
  let i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return `${v >= 10 || i === 0 ? Math.round(v) : v.toFixed(1)} ${units[i]}`;
}

export function num(n: number | undefined | null, digits = 0): string {
  if (n === undefined || n === null) return "—";
  return n.toLocaleString("en-US", { maximumFractionDigits: digits });
}

export function ms(n: number | undefined | null): string {
  if (n === undefined || n === null) return "—";
  return `${n.toFixed(0)} ms`;
}
