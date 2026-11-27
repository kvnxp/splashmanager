import { h } from "../ui";

export function StatusDot(online: boolean) {
  return h("span", { class: `status-dot ${online ? "status-ok" : "status-off"}` });
}
