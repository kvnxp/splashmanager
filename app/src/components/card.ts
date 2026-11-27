import { h } from "../ui";

export function Card(title: string, value: string, subtitle = "") {
  return h(
    "div",
    { class: "card metric-card" },
    h("div", { class: "card-title" }, title),
    h("div", { class: "card-value" }, value),
    subtitle ? h("div", { class: "card-subtitle muted" }, subtitle) : null,
  );
}
