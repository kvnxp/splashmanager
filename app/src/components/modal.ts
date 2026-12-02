import { h, clear } from "../ui";

// Modal builds on the native <dialog> element (a11y semantics, focus
// containment, top layer, Esc dismissal come from the browser). Light
// dismiss (click outside) is added with the pointer-position fallback, since
// closedby="any" is unsupported in WebKit.
export function Modal(title: string, body: HTMLElement, opts: { wide?: boolean; full?: boolean; className?: string } = {}): { el: HTMLDialogElement; close: () => void } {
  const dlg = document.createElement("dialog");
  dlg.className = `modal-sheet ${opts.full ? "modal-full" : opts.wide ? "modal-wide" : ""}${opts.className ? ` ${opts.className}` : ""}`;
  dlg.setAttribute("closedby", "any");

  const id = `modal-title-${Math.random().toString(36).slice(2, 8)}`;
  const heading = h("h1", { id, class: "modal-title" }, title);
  const head = h("div", { class: "modal-head" }, heading, h("button", { class: "btn btn-ghost", "aria-label": "Close", onclick: () => dlg.close() }, "✕"));
  dlg.setAttribute("aria-labelledby", id);
  dlg.append(head, h("div", { class: "modal-body" }, body));

  // Light dismiss: press and release both outside the sheet (pointer
  // position, not event.target — the dialog is the target of its own padding).
  let pressedOutside = false;
  const outside = (e: PointerEvent) => {
    const r = dlg.getBoundingClientRect();
    return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom;
  };
  dlg.addEventListener("pointerdown", (e) => { pressedOutside = outside(e as PointerEvent); });
  dlg.addEventListener("pointerup", (e) => {
    if (pressedOutside && outside(e as PointerEvent)) dlg.close();
  });

  const close = () => {
    if (dlg.open) dlg.close();
  };

  return { el: dlg, close };
}

// openModal shows the dialog modally and removes it from the DOM on close.
export function openModal(m: { el: HTMLDialogElement }) {
  const dlg = m.el;
  document.body.append(dlg);
  dlg.addEventListener("close", () => dlg.remove());
  dlg.showModal();
}

export { clear };
