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

export function pct(r: number | undefined | null): string {
  if (r === undefined || r === null) return "—";
  return `${Math.round(r * 100)}%`;
}

// stageLabel maps the engine load stage to its UI label.
export function stageLabel(stage: string): string {
  switch (stage) {
    case "loading": return "Loading weights";
    case "warming": return "Warming up";
    case "ready": return "Ready";
    default: return "Starting";
  }
}

// uptime formats seconds since started_at as 12m / 3h 4m / 2d 3h.
export function uptime(startedAt: number | undefined | null, now = Date.now() / 1000): string {
  if (!startedAt) return "—";
  let s = Math.max(0, Math.floor(now - startedAt));
  const d = Math.floor(s / 86400);
  s -= d * 86400;
  const h = Math.floor(s / 3600);
  s -= h * 3600;
  const m = Math.floor(s / 60);
  if (d > 0) return `${d}d ${h}h`;
  if (h > 0) return `${h}h ${m}m`;
  return `${m}m`;
}
