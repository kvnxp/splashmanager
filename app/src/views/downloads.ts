import { h } from "../ui";
import { Modal, openModal } from "../components/modal";
import { Toast } from "../components/toast";
import { API } from "../mygo";
import type { ModelEntry } from "../mygo";
import { bytes } from "../format";

// compact renders a count for the row's side cell: 159.9M / 12.3K.
function compact(n: number): string {
  if (n >= 1e9) return `${(n / 1e9).toFixed(1)}B`;
  if (n >= 1e6) return `${(n / 1e6).toFixed(1)}M`;
  if (n >= 1e3) return `${(n / 1e3).toFixed(1)}K`;
  return String(n);
}

const TABS = [
  { id: "hf", label: "HuggingFace" },
  { id: "modelscope", label: "ModelScope" },
] as const;
type TabID = (typeof TABS)[number]["id"];

function listFor(tab: TabID): Promise<ModelEntry[]> {
  return tab === "hf" ? API.listHFModels() : API.listModelScopeModels();
}

function gearIcon() {
  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  svg.setAttribute("viewBox", "0 0 16 16");
  svg.setAttribute("class", "btn-svg");
  svg.innerHTML = '<circle cx="8" cy="8" r="2.2"/><path d="M8 1.8v2M8 12.2v2M1.8 8h2M12.2 8h2M3.6 3.6 5 5M11 11l1.4 1.4M12.4 3.6 11 5M5 11l-1.4 1.4"/>';
  return svg;
}

// keysModal: one field per provider, prefilled from the stored tokens.
// onSaved re-lists the active tab (a token can unlock private repos).
function keysModal(onSaved: () => void) {
  const hfInput = h("input", { class: "input input-wide", type: "text", placeholder: "hf_…" }) as HTMLInputElement;
  const msInput = h("input", { class: "input input-wide", type: "text", placeholder: "(empty = public models only)" }) as HTMLInputElement;
  void API.downloadKeys().then((k) => {
    hfInput.value = k.hf;
    msInput.value = k.modelscope;
  }).catch(() => { /* store not ready: the user types fresh */ });

  const body = h("div", {},
    h("div", { class: "setting-row" },
      h("div", { class: "setting-text" },
        h("div", { class: "setting-title" }, "HuggingFace token"),
        h("div", { class: "setting-desc" }, "Optional. Public models list without a token; a token adds private repos and higher rate limits.")),
      hfInput),
    h("div", { class: "setting-row" },
      h("div", { class: "setting-text" },
        h("div", { class: "setting-title" }, "ModelScope token"),
        h("div", { class: "setting-desc" }, "Optional. Public models list without a token; a token adds private repos and higher rate limits.")),
      msInput),
    h("div", { class: "row", style: "margin-top:14px" },
      h("button", { class: "btn btn-primary", onclick: async () => {
        try {
          await API.setDownloadKeys(hfInput.value.trim(), msInput.value.trim());
          Toast("Provider keys saved");
          m.close();
          onSaved();
        } catch (e) {
          alert(String(e));
        }
      } }, "Save")),
  );
  const m = Modal("Download settings", body);
  return m;
}

export function DownloadView(): HTMLElement {
  const list = h("div", { class: "model-list" });
  let tab: TabID = "hf";
  let busy = false;

  const render = async () => {
    if (busy) return;
    busy = true;
    list.replaceChildren(h("div", { class: "placeholder" }, "Loading…"));
    let err = "";
    let models: ModelEntry[] = [];
    try {
      models = (await listFor(tab)) ?? [];
    } catch (e) {
      err = String(e);
    }
    busy = false;
    if (err) {
      list.replaceChildren(h("div", { class: "placeholder" },
        `Could not load the ${TABS.find((t) => t.id === tab)?.label} list.`,
        h("div", { class: "muted", style: "font-size:0.75rem;margin-top:4px;word-break:break-all" }, err),
        h("button", { class: "btn", style: "margin-top:8px", onclick: () => void render() }, "Retry"),
      ));
      return;
    }
    if (models.length === 0) {
      list.replaceChildren(h("div", { class: "placeholder" }, "No models found."));
      return;
    }
    list.replaceChildren(
      ...models.map((m) =>
        h("div", { class: "model-row" },
          h("div", { class: "model-main" },
            h("div", { class: "model-name" }, m.id),
            m.sub ? h("div", { class: "model-sub muted" }, m.sub) : null),
          h("div", { class: "model-side muted" },
            [m.downloads > 0 ? `${compact(m.downloads)} downloads` : null, m.size > 0 ? bytes(m.size) : null].filter((x) => x !== null).join(" · ")),
        ),
      ),
    );
  };

  const tabBtns = TABS.map((t) =>
    h("button", { class: "tab", role: "tab", "aria-selected": "false", onclick: () => { if (tab !== t.id) { tab = t.id; setActive(); void render(); } } }, t.label));
  const setActive = () => {
    TABS.forEach((t, i) => {
      const b = tabBtns[i];
      if (!b) return; // parallel arrays: same length
      b.classList.toggle("tab-active", t.id === tab);
      b.setAttribute("aria-selected", String(t.id === tab));
    });
  };

  const root = h(
    "section",
    { class: "view" },
    h(
      "header",
      { class: "view-header" },
      h("h1", {}, "Download"),
      h(
        "div",
        { class: "view-header-right" },
        h("button", { class: "btn", title: "Provider keys", "aria-label": "Settings", onclick: () => { openModal(keysModal(() => void render())); } },
          gearIcon(), "Settings"),
      ),
    ),
    h("div", { class: "tabs", role: "tablist" }, ...tabBtns),
    list,
  );
  setActive();
  void render();
  return root;
}
