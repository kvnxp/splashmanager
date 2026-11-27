import { h } from "../ui";

export function IntegrationsView(): HTMLElement {
  return h(
    "section",
    { class: "view" },
    h("header", { class: "view-header" }, h("h1", {}, "Integrations")),
    h("div", { class: "placeholder" }, "Client integrations — later."),
  );
}
