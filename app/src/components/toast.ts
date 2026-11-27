import { h } from "../ui";

// Toast: short confirmation near the bottom of the window.
export function Toast(text: string) {
  const t = h("div", { class: "toast" }, text);
  document.body.append(t);
  setTimeout(() => t.classList.add("show"), 10);
  setTimeout(() => t.remove(), 2600);
}
