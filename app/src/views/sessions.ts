import { h } from "../ui";
import { API } from "../mygo";
import type { Session, SlotState } from "../mygo";
import { Badge } from "../components/badge";
import { Modal, openModal } from "../components/modal";
import { Toast } from "../components/toast";
import { bytes } from "../format";

// Sessions view: llama.cpp slot sessions — the engine's slot save/restore
// persists a slot's KV state (a conversation in progress) to disk; this
// view lists the live slots, saves them into the session library, and
// restores/deletes saved sessions. Needs the engine serving a model with
// llama.cpp and the "Slot save/restore" engine option on.

function alertErr(e: unknown) {
  alert(String(e));
}

// saveModal asks for the session name.
function saveModal(slot: number, onSaved: () => void) {
  const input = h("input", { class: "input input-wide", type: "text", value: `session-${new Date().toISOString().slice(0, 16).replace("T", "-")}` }) as HTMLInputElement;
  const body = h("div", {},
    h("p", { class: "muted", style: "margin-top:0" }, `Saves slot ${slot}'s current KV state (the conversation in progress) into the session library.`),
    h("div", { class: "setting-row" },
      h("div", { class: "setting-text" },
        h("div", { class: "setting-title" }, "Session name"),
        h("div", { class: "setting-desc" }, "Letters, digits, dot, dash, underscore. Restoring later replaces that slot's state.")),
      input),
    h("div", { class: "row", style: "margin-top:14px" },
      h("button", { class: "btn btn-primary", onclick: async () => {
        const name = input.value.trim();
        try {
          await API.saveSlot(slot, name);
          Toast(`Slot ${slot} saved as ${name}`);
          m.close();
          onSaved();
        } catch (e) { alertErr(e); }
      } }, "Save")),
  );
  const m = Modal(`Save slot ${slot}`, body);
  openModal(m);
  input.focus();
}

export function SessionsView(): HTMLElement {
  const slotsBox = h("div", { class: "model-list" });
  const sessionsBox = h("div", { class: "model-list" });
  let slots: SlotState[] = [];
  let target = 0; // the slot the session actions apply to
  let guardErr = "";

  const targetSel = h("select", { class: "select", style: "width:auto" }) as HTMLSelectElement;

  const renderSlots = () => {
    if (guardErr) {
      slotsBox.replaceChildren(h("div", { class: "placeholder" }, guardErr));
      return;
    }
    if (slots.length === 0) {
      slotsBox.replaceChildren(h("div", { class: "placeholder" }, "No slots reported — load a model first."));
      return;
    }
    slotsBox.replaceChildren(
      ...slots.map((s) =>
        h("div", { class: "model-row" },
          h("div", { class: "model-main" },
            h("div", { class: "model-name", style: "display:flex;gap:6px;align-items:center" },
              `Slot ${s.id}`,
              s.processing ? Badge("processing", "warn") : Badge("idle", "neutral"),
              s.tokens > 0 ? h("span", { class: "muted" }, `${s.tokens} / ${s.context || "?"} tok`) : null),
            s.prompt_preview ? h("div", { class: "model-sub muted", style: "white-space:nowrap;overflow:hidden;text-overflow:ellipsis" }, s.prompt_preview) : null),
          h("div", { class: "model-side muted" }, target === s.id ? "target" : ""),
          h("div", { class: "row", style: "gap:6px" },
            h("button", { class: "btn", onclick: async () => { saveModal(s.id, render); } }, "Save"),
            s.tokens > 0 && !s.processing
              ? h("button", { class: "btn btn-danger", title: "Free this slot's state", onclick: async () => {
                  // restore into an empty filename is not a thing in
                  // llama.cpp; clearing = save nothing — reload resets it
                  Toast("Reload the model to reset a slot's state");
                } }, "Reset")
              : null),
        ),
      ),
    );
  };

  const renderSessions = (ss: Session[]) => {
    if (ss.length === 0) {
      sessionsBox.replaceChildren(h("div", { class: "placeholder" }, "No saved sessions yet — Save a slot above."));
      return;
    }
    sessionsBox.replaceChildren(
      ...ss.map((se) =>
        h("div", { class: "model-row" },
          h("div", { class: "model-main" },
            h("div", { class: "model-name" }, se.name),
            h("div", { class: "model-sub muted" }, `${bytes(se.bytes)} · ${new Date(se.mod_time).toLocaleString()}`)),
          h("div", { class: "row", style: "gap:6px" },
            h("button", { class: "btn btn-primary", title: `Restore into slot ${target}`, onclick: async () => {
              try {
                await API.restoreSlot(target, se.name);
                Toast(`${se.name} restored into slot ${target}`);
                void render();
              } catch (e) { alertErr(e); }
            } }, "Restore"),
            h("button", { class: "btn btn-danger", onclick: async () => {
              if (!confirm(`Delete ${se.name}?`)) return;
              try {
                await API.deleteSession(se.name);
                void render();
              } catch (e) { alertErr(e); }
            } }, "Delete"),
          ),
        ),
      ),
    );
  };

  const render = async () => {
    const [slotsRes, sessions] = await Promise.all([
      API.slots().catch((e) => { guardErr = String(e); return null; }),
      API.listSessions().catch(() => [] as Session[]),
    ]);
    if (slotsRes) {
      guardErr = "";
      slots = slotsRes ?? [];
      targetSel.replaceChildren(...(slots.length ? slots.map((s) => h("option", { value: String(s.id) }, `Slot ${s.id}${s.processing ? " (busy)" : ""}`)) : [h("option", { value: "0" }, "Slot 0")]));
      if (!slots.some((s) => s.id === target)) target = slots[0]?.id ?? 0;
      targetSel.value = String(target);
    }
    renderSlots();
    renderSessions(sessions ?? []);
  };

  targetSel.onchange = () => { target = parseInt(targetSel.value, 10) || 0; renderSlots(); };

  const root = h(
    "section",
    { class: "view" },
    h(
      "header",
      { class: "view-header" },
      h("h1", {}, "Sessions"),
      h("div", { class: "view-header-right" },
        h("span", { class: "muted", style: "font-size:0.75rem" }, "Actions apply to"),
        targetSel,
        h("button", { class: "btn", onclick: () => void render() }, "Refresh")),
    ),
    h("p", { class: "muted", style: "font-size:0.75rem;margin:0 0 0.5rem" },
      "llama.cpp slot sessions: save a slot's KV state (a conversation in progress) to disk and restore it later — even after a model reload. Needs the engine serving with the Slot save/restore option (Settings → Engine → llama.cpp)."),
    h("h3", { style: "margin:0 0 6px" }, "Live slots"),
    slotsBox,
    h("h3", { style: "margin:16px 0 6px" }, "Saved sessions"),
    sessionsBox,
  );
  void render();
  return root;
}
