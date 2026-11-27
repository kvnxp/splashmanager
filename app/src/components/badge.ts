import { h } from "../ui";

export type BadgeTone = "neutral" | "ok" | "warn" | "error";

export function Badge(text: string, tone: BadgeTone = "neutral") {
  return h("span", { class: `badge badge-${tone}` }, text);
}
