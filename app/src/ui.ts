// Tiny DOM helper: h("div", {class: "x"}, children...) — the whole
// component layer builds on this instead of innerHTML strings.
export type Attrs = Partial<Record<string, unknown>> & {
  class?: string;
  onclick?: (e: MouseEvent) => void;
};

export function h(tag: string, attrs: Attrs = {}, ...children: (Node | string | null | undefined)[]): HTMLElement {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs)) {
    if (v === undefined || v === null) continue;
    if (k === "class") el.className = v as string;
    else if (k === "onclick") el.addEventListener("click", v as (e: MouseEvent) => void);
    else if (k.includes("-")) el.setAttribute(k, String(v));
    else (el as unknown as Record<string, unknown>)[k] = v as string;
  }
  for (const c of children) {
    if (c === null || c === undefined) continue;
    el.append(c);
  }
  return el;
}

export function clear(el: HTMLElement) {
  el.replaceChildren();
}
