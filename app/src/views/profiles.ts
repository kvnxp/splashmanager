import { h, clear } from "../ui";
import { Modal, openModal } from "../components/modal";
import { Toast } from "../components/toast";
import { API, type Profile, type ProfileFieldSpec } from "../mygo";

// ProfilesView manages the generation-parameter presets (profiles): cards,
// an editor modal, and the general default profile. A profile's fields are
// injected by the relay into API requests for models assigned to it.

const NONE = "__none";

export function ProfilesView(): HTMLElement {
  const root = h("section", { class: "view" },
    h("header", { class: "view-header" },
      h("h1", {}, "Profiles"),
      h("div", { class: "view-header-right" },
        h("button", { class: "btn btn-primary", onclick: () => void editorModal().then(openModal) }, "New Profile"),
      ),
    ),
    h("p", { class: "muted" },
      "Generation parameters applied to API requests for the models assigned to a profile. Client-set values always win; empty fields are left at the engine default."),
  );
  const body = h("div", {});
  root.append(body);

  void (async () => {
    const [profiles, assigns, def] = await Promise.all([
      API.profiles(), API.modelProfiles(), API.defaultProfile().catch(() => ""),
    ]);
    const count = (id: string) => Object.values(assigns ?? {}).filter((v) => v === id).length;

    const defaultSel = h("select", { class: "select" },
      h("option", { value: "" }, "None"),
      ...profiles.map((p) => h("option", { value: p.id }, p.name)),
    ) as HTMLSelectElement;
    defaultSel.value = def ?? "";
    defaultSel.onchange = async () => {
      try { await API.setDefaultProfile(defaultSel.value); Toast("Default profile saved"); } catch (e) { alert(String(e)); }
    };

    const cards = h("div", { class: "model-list" },
      h("div", { class: "sidebar-section", style: "padding-left:0" }, "DEFAULT PROFILE"),
      h("div", { class: "settings-card", style: "margin-bottom:0.75rem" },
        h("div", { class: "setting-row" },
          h("div", { class: "setting-text" },
            h("div", { class: "setting-title" }, "General default"),
            h("div", { class: "setting-desc" }, "Applied to every model without its own assignment (models set to None are excluded).")),
          h("div", { class: "setting-control" }, defaultSel)),
      ),
      h("div", { class: "sidebar-section", style: "padding-left:0" }, "PROFILES"),
      ...(profiles.length === 0
        ? [h("p", { class: "muted", style: "padding:0.5rem 0" }, "No profiles yet — create one to set generation defaults for models.")]
        : profiles.map((p) => profileCard(p, count(p.id), () => void refresh(body)))),
    );
    body.replaceChildren(cards);
  })();

  return root;
}

// refresh re-renders the list in place.
async function refresh(body: HTMLElement) {
  const view = body.closest("section");
  if (view) view.replaceWith(ProfilesView());
}

function profileCard(p: Profile, assigned: number, onChange: () => void) {
  const chips = Object.entries(p.fields ?? {})
    .filter(([, v]) => v !== "" && v != null)
    .map(([k, v]) => h("span", { class: "chip" }, `${k}=${v}`));
  return h("div", {
    class: "model-row", role: "button", tabIndex: 0,
    onclick: () => void editorModal(p).then(openModal),
    onkeydown: (e: KeyboardEvent) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); void editorModal(p).then(openModal); } },
  },
    h("div", { class: "model-main" },
      h("div", { class: "model-name" }, p.name),
      chips.length ? h("div", { class: "model-sub muted" }, ...interleave(chips, " ")) : h("div", { class: "model-sub muted" }, "no fields — no injection"),
    ),
    h("div", { class: "model-actions" },
      h("span", { class: "model-side muted" }, assigned === 0 ? "unassigned" : `${assigned} model${assigned === 1 ? "" : "s"}`),
    ),
  );
}

function interleave(arr: Node[], sep: string): Node[] {
  return arr.flatMap((n, i) => (i ? [sep as unknown as Node, n] : [n]));
}

// editorModal: create/edit a profile — name + one row per field spec.
// Exported so the model detail modal can create/edit profiles in place.
export async function editorModal(p?: Profile) {
  const specs = (await API.profileFieldSpecs()) ?? [];
  const isNew = !p;
  const fields = (p?.fields ?? {}) as Record<string, unknown>;

  const nameInput = h("input", { class: "input", type: "text", value: p?.name ?? "", placeholder: "Profile name" }) as HTMLInputElement;
  const nameRow = h("div", { class: "setting-row" },
    h("div", { class: "setting-text" }, h("div", { class: "setting-title" }, "Name")),
    h("div", { class: "setting-control" }, nameInput));

  const controls: { key: string; read: () => string }[] = [];
  const fieldRows = specs.map((spec: ProfileFieldSpec) => {
    const saved = fields[spec.key];
    let input: HTMLElement;
    let read: () => string;
    if (spec.kind === "select") {
      const sel = h("select", { class: "select" },
        h("option", { value: "" }, "Default"),
        ...(spec.options ?? []).map((o) => h("option", { value: o }, o))) as HTMLSelectElement;
      sel.value = saved != null ? String(saved) : "";
      input = sel;
      read = () => sel.value;
    } else {
      const num = h("input", {
        class: "input", type: "number",
        step: spec.step || "any",
        placeholder: `default ${trimNum(spec.min ?? 0)}–${trimNum(spec.max ?? 0)}`,
        value: saved != null && saved !== "" ? String(saved) : "",
      }) as HTMLInputElement;
      input = num;
      read = () => num.value.trim();
    }
    controls.push({ key: spec.key, read });
    return h("div", { class: "setting-row" },
      h("div", { class: "setting-text" },
        h("div", { class: "setting-title" }, spec.label),
        h("div", { class: "setting-desc" }, fieldDesc(spec.key))),
      h("div", { class: "setting-control" }, input));
  });

  const save = async () => {
    const fieldsNext: Record<string, unknown> = {};
    for (const c of controls) {
      const v = c.read();
      if (v !== "") fieldsNext[c.key] = c.key === "reasoning_effort" ? v : Number(v);
    }
    const prof: Profile = {
      id: p?.id ?? crypto.randomUUID().replace(/-/g, "").slice(0, 12),
      name: nameInput.value.trim(),
      fields: fieldsNext,
    };
    try {
      await API.saveProfile(prof);
      Toast(isNew ? "Profile created" : "Profile saved");
      m.close();
    } catch (e) { alert(String(e)); }
  };

  const dup = async () => {
    const fieldsNext: Record<string, unknown> = {};
    for (const c of controls) {
      const v = c.read();
      if (v !== "") fieldsNext[c.key] = c.key === "reasoning_effort" ? v : Number(v);
    }
    try {
      await API.saveProfile({
        id: crypto.randomUUID().replace(/-/g, "").slice(0, 12),
        name: `${nameInput.value.trim() || "Profile"} copy`,
        fields: fieldsNext,
      });
      Toast("Profile duplicated");
      m.close();
    } catch (e) { alert(String(e)); }
  };

  const del = async () => {
    if (!p) return;
    try {
      await API.deleteProfile(p.id);
      Toast("Profile deleted");
      m.close();
    } catch (e) { alert(String(e)); }
  };

  const body = h("div", {},
    h("div", { class: "settings-card" }, nameRow, ...fieldRows),
    h("div", { class: "row", style: "margin-top:14px" },
      ...(!isNew ? [h("button", { class: "btn btn-danger", onclick: del }, "Delete")] : []),
      ...(!isNew ? [h("button", { class: "btn", onclick: dup }, "Duplicate")] : []),
      h("button", { class: "btn btn-primary", onclick: save }, isNew ? "Create" : "Save"),
    ),
    h("p", { class: "muted", style: "margin-top:8px" },
      "Empty field = omit (engine/client default). Injected only when the API client leaves the field out."),
  );

  const m = Modal(isNew ? "New Profile" : p!.name, body, { wide: true });
  return m;
}

function trimNum(n: number): string {
  return Number.isInteger(n) ? String(n) : n.toFixed(2).replace(/0+$/, "").replace(/\.$/, "");
}

// fieldDesc: one-line explanation per field (docs/model-parameters.md).
function fieldDesc(key: string): string {
  switch (key) {
    case "temperature": return "Randomness of sampling (0 = deterministic).";
    case "top_p": return "Nucleus sampling cut.";
    case "top_k": return "Keep only the top K tokens (0 = all, -1 = disabled).";
    case "min_p": return "Minimum probability relative to the top token.";
    case "presence_penalty": return "Penalize tokens that appeared at all.";
    case "frequency_penalty": return "Penalize tokens proportional to frequency.";
    case "repetition_penalty": return "Multiplier over seen-token logits (>1 repeats less).";
    case "seed": return "Deterministic seed (-1 = random).";
    case "reasoning_effort": return "Thinking effort (OpenAI-style requests only).";
    default: return "";
  }
}
