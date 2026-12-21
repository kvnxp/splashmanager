// Formatting helpers shared by the views.

// Binary size units for value+unit inputs (27 + G → 27G = 27 GiB). The
// stored form speaks the Splash size dialect (docs/server.md); mlx-serve's
// stricter <n>{KB,MB,GB} grammar is produced at launch time (Go launcher).
export const SIZE_UNITS = ["B", "K", "M", "G", "T"] as const;
export type SizeUnit = (typeof SIZE_UNITS)[number];

/** Full label shown in the unit selects (stored values stay "G" etc.). */
export const SIZE_UNIT_LABELS: Record<SizeUnit, string> = { B: "B", K: "KB", M: "MB", G: "GB", T: "TB" };

/** Bytes for one unit of `unit` (B=1, K=1024, M=1024², G=1024³, T=1024⁴). */
export function sizeUnitBytes(unit: string): number {
  const i = SIZE_UNITS.indexOf(unit.toUpperCase() as SizeUnit);
  return i < 0 ? 1 : 2 ** (10 * i);
}

/**
 * Splits a stored size into amount + unit for the value+unit inputs.
 * Suffixed values parse into their unit (1200M → 1200, M); raw byte counts
 * keep unit B unless divisible exactly by a larger unit with showable
 * precision (17179869184 → 16, G). Non-size strings (auto/off/…) yield "".
 */
export function parseSizeValue(value: string | number | null | undefined): { amount: string; unit: SizeUnit } {
  const s = String(value ?? "").trim();
  const m = s.match(/^(\d+(?:\.\d+)?)\s*([BKMGT]i?B?)?$/i);
  if (!m) return { amount: "", unit: "G" };
  const amount = m[1] ?? "";
  const unit = ((m[2] ?? "B").toUpperCase().replace(/I?B$/, "") || "B") as SizeUnit;
  if (unit !== "B") return { amount, unit: SIZE_UNITS.includes(unit) ? unit : "B" };
  const n = Number(amount);
  if (!Number.isFinite(n) || n < 1024) return { amount, unit: "B" };
  for (const u of ["T", "G", "M", "K"] as const) {
    const div = sizeUnitBytes(u);
    if (n % div === 0) return { amount: String(n / div), unit: u };
  }
  return { amount, unit: "B" };
}

/** Stored string for amount+unit: bare bytes for B, exact byte count when
 *  `toBytes`, else the suffixed form ("27G") the engines accept. */
export function formatSizeValue(amount: string, unit: string, toBytes = false): string {
  const n = Number(amount);
  if (!Number.isFinite(n) || n <= 0) return "";
  const bytes = n * sizeUnitBytes(unit);
  if (toBytes || unit.toUpperCase() === "B") return String(Math.round(bytes));
  return `${amount}${unit.toUpperCase()}`;
}

// Token counts (max_context, --kv-unified-per-slot): Splash accepts K
// (1024 tokens) and M (1,000,000 tokens) suffixes (docs/server.md). The
// stored form stays the exact token count.
export const TOKEN_UNITS = ["", "K", "M"] as const;
export type TokenUnit = (typeof TOKEN_UNITS)[number];

/** Tokens per unit (""=1, K=1024, M=1000000). */
export function tokenUnitTokens(unit: string): number {
  switch (unit.toUpperCase()) {
    case "K": return 1024;
    case "M": return 1000000;
    default: return 1;
  }
}

/** Splits a stored token count into amount + unit; a raw count divisible
 *  by 1024 or 1,000,000 exactly shows in that unit (131072 → 128 K). */
export function parseTokenValue(value: string | number | null | undefined): { amount: string; unit: TokenUnit } {
  const s = String(value ?? "").trim();
  const m = s.match(/^(\d+(?:\.\d+)?)\s*([KM])?$/i);
  if (!m) return { amount: "", unit: "" };
  const amount = m[1] ?? "";
  const suf = (m[2] ?? "").toUpperCase() as TokenUnit;
  if (suf) return { amount, unit: suf };
  const n = Number(amount);
  if (Number.isFinite(n) && n >= 1000000 && n % 1000000 === 0) return { amount: String(n / 1000000), unit: "M" };
  if (Number.isFinite(n) && n >= 1024 && n % 1024 === 0) return { amount: String(n / 1024), unit: "K" };
  return { amount, unit: "" };
}

/** Exact token count for amount+unit ("" = exact tokens). */
export function formatTokenValue(amount: string, unit: string): string {
  const n = Number(amount);
  if (!Number.isFinite(n) || n <= 0) return "";
  return String(Math.round(n * tokenUnitTokens(unit)));
}

// Durations (idle-release): Splash accepts s/m/h suffixes (docs/server.md).
// The stored form stays exact seconds.
export const DURATION_UNITS = ["s", "m", "h"] as const;
export type DurationUnit = (typeof DURATION_UNITS)[number];

/** Seconds per unit (s=1, m=60, h=3600). */
export function durationUnitSeconds(unit: string): number {
  switch (unit.toLowerCase()) {
    case "m": return 60;
    case "h": return 3600;
    default: return 1;
  }
}

/** Splits stored seconds into amount + unit (600 → 10 m, 3600 → 1 h). */
export function parseDurationValue(value: string | number | null | undefined): { amount: string; unit: DurationUnit } {
  const s = String(value ?? "").trim();
  const m = s.match(/^(\d+(?:\.\d+)?)\s*([smh])?$/i);
  if (!m) return { amount: "", unit: "s" };
  const amount = m[1] ?? "";
  const suf = (m[2] ?? "s").toLowerCase() as DurationUnit;
  if ((m[2] ?? "") !== "") return { amount, unit: DURATION_UNITS.includes(suf) ? suf : "s" };
  const n = Number(amount);
  if (Number.isFinite(n) && n >= 3600 && n % 3600 === 0) return { amount: String(n / 3600), unit: "h" };
  if (Number.isFinite(n) && n >= 60 && n % 60 === 0) return { amount: String(n / 60), unit: "m" };
  return { amount, unit: "s" };
}

/** Exact seconds for amount+unit. */
export function formatDurationValue(amount: string, unit: string): string {
  const n = Number(amount);
  if (!Number.isFinite(n) || n <= 0) return "";
  return String(Math.round(n * durationUnitSeconds(unit)));
}

// Pixel counts (--max-image-pixels): the presets are binary megapixels
// (8 MP = 8388608), so K = 1024 and M = 1048576 here, unlike token M.
// The stored form stays the exact pixel count.
export const PIXEL_UNITS = ["", "K", "M"] as const;
export type PixelUnit = (typeof PIXEL_UNITS)[number];

/** Pixels per unit (""=1, K=1024, M=1048576). */
export function pixelUnitPixels(unit: string): number {
  switch (unit.toUpperCase()) {
    case "K": return 1024;
    case "M": return 1048576;
    default: return 1;
  }
}

/** Splits a stored pixel count into amount + unit (4194304 → 4 M). */
export function parsePixelValue(value: string | number | null | undefined): { amount: string; unit: PixelUnit } {
  const s = String(value ?? "").trim();
  const m = s.match(/^(\d+(?:\.\d+)?)\s*([KM])?$/i);
  if (!m) return { amount: "", unit: "" };
  const amount = m[1] ?? "";
  const suf = (m[2] ?? "").toUpperCase() as PixelUnit;
  if (suf) return { amount, unit: suf };
  const n = Number(amount);
  if (Number.isFinite(n) && n >= 1048576 && n % 1048576 === 0) return { amount: String(n / 1048576), unit: "M" };
  if (Number.isFinite(n) && n >= 1024 && n % 1024 === 0) return { amount: String(n / 1024), unit: "K" };
  return { amount, unit: "" };
}

/** Exact pixel count for amount+unit ("" = exact pixels). */
export function formatPixelValue(amount: string, unit: string): string {
  const n = Number(amount);
  if (!Number.isFinite(n) || n <= 0) return "";
  return String(Math.round(n * pixelUnitPixels(unit)));
}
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
