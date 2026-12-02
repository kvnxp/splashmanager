import { h } from "../ui";
import { Modal, openModal } from "../components/modal";
import { Toast } from "../components/toast";
import { API } from "../mygo";
import type { DownloadFile, DownloadJob, Folder, ModelEntry, ProviderFile, ProviderList } from "../mygo";
import { bytes, num, pct } from "../format";
import { Badge } from "../components/badge";
import type { ModelInfoCard } from "../mygo";

// compact renders a count for the row's side cell: 159.9M / 12.3K.
function compact(n: number): string {
  if (n >= 1e9) return `${(n / 1e9).toFixed(1)}B`;
  if (n >= 1e6) return `${(n / 1e6).toFixed(1)}M`;
  if (n >= 1e3) return `${(n / 1e3).toFixed(1)}K`;
  return String(n);
}

// JOB_TONE maps a job state onto a badge tone.
const JOB_TONE: Record<string, string> = {
  queued: "neutral",
  downloading: "ok",
  done: "ok",
  failed: "error",
  cancelled: "warn",
};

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
        h("div", { class: "setting-desc" }, "Optional. Public models list without a token; a token adds private repos and higher rate limits. Gated models need the license accepted on huggingface.co.")),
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

// ---- active downloads ----

// dlSpeeds keeps the previous poll's sample per job for the live speed.
const dlSpeeds = new Map<string, { at: number; done: number; rate: number }>();

function jobProgress(j: DownloadJob): { done: number; total: number } {
  let done = 0, total = 0;
  for (const f of j.files) { done += f.done; total += f.size; }
  return { done, total };
}

// speedOf derives tok-style speed from two consecutive polls; idle or
// first-poll reads null.
function speedOf(j: DownloadJob, now: number): number | null {
  const cur = jobProgress(j);
  const prev = dlSpeeds.get(j.id);
  dlSpeeds.set(j.id, { at: now, done: cur.done, rate: prev?.rate ?? 0 });
  if (!prev || cur.done <= prev.done) return null;
  const dt = (now - prev.at) / 1000;
  if (dt < 0.2) return prev.rate || null;
  const rate = (cur.done - prev.done) / dt;
  dlSpeeds.get(j.id)!.rate = rate;
  return rate;
}

function eta(done: number, total: number, rate: number | null): string {
  if (!rate || rate <= 0 || total <= done) return "";
  const s = Math.round((total - done) / rate);
  if (s < 60) return `${s}s left`;
  if (s < 3600) return `${Math.round(s / 60)}m left`;
  return `${Math.round(s / 3600)}h left`;
}

// jobsSection renders the active + recent downloads list; returns null
// when there is nothing to show.
function jobsSection(jobs: DownloadJob[], speeds: Map<string, number | null>): HTMLElement | null {
  if (jobs.length === 0) return null;
  const rows = jobs.map((j) => {
    const { done, total } = jobProgress(j);
    const rate = speeds.get(j.id) ?? null;
    const share = total > 0 ? done / total : 0;
    const bar = h("div", { class: "progress", style: "width:100%", "aria-label": "Download progress" },
      h("div", { class: "progress-bar", style: `width:${Math.min(100, Math.round(share * 100))}%` }));
    const side: (string | null)[] = [];
    if (j.status === "downloading" || j.status === "queued") {
      side.push(`${bytes(done)} / ${total > 0 ? bytes(total) : "…"}`);
      if (rate) side.push(`${bytes(rate)}/s`);
      if (j.status === "downloading") side.push(eta(done, total, rate));
    } else if (j.status === "done") {
      side.push(total > 0 ? bytes(total) : null);
    }
    const actions = h("div", { class: "row", style: "gap:6px" });
    const btn = (label: string, cls: string, fn: () => Promise<void>) =>
      h("button", { class: `btn ${cls}`, onclick: () => { fn().catch((e) => alert(String(e))); } }, label);
    if (j.status === "downloading" || j.status === "queued") {
      actions.append(btn("Cancel", "", async () => { await API.cancelDownload(j.id); }));
    }
    if (j.status === "failed" || j.status === "cancelled") {
      actions.append(btn("Retry", "", async () => { await API.retryDownload(j.id); }));
      actions.append(btn("Clear", "", async () => { await API.clearDownload(j.id); }));
      if (j.status === "failed") {
        const url = j.provider === "modelscope"
          ? `https://modelscope.cn/models/${j.repo}`
          : `https://huggingface.co/${j.repo}`;
        actions.append(h("button", { class: "btn", title: "Open the repo in the browser", onclick: () => { API.openURL(url).catch((e) => alert(String(e))); } }, "Open ↗"));
      }
    }
    if (j.status === "done") {
      actions.append(btn("Delete", "btn-danger", async () => { await API.deleteDownload(j.id, true); Toast("Model deleted"); }));
    }
    const errLine = j.status === "failed" && j.error
      ? h("div", { class: "muted", style: "font-size:0.75rem;word-break:break-all;color:var(--error,#c0392b)" }, j.error)
      : null;
    return h("div", { class: "model-row", style: "align-items:center" },
      h("div", { class: "model-main", style: "min-width:0" },
        h("div", { class: "model-name", style: "display:flex;gap:8px;align-items:center" },
          j.repo, h("span", { class: `badge ${JOB_TONE[j.status] ?? "neutral"}` }, j.status)),
        errLine, 
        (j.status === "downloading" || j.status === "queued") ? bar : null),
      h("div", { class: "model-side muted" }, side.filter((x) => x !== null).join(" · ")),
      actions,
    );
  });
  return h("div", { class: "model-list", style: "margin-bottom:12px" },
    h("h3", { style: "margin:0 0 6px" }, "Downloads"),
    ...rows);
}

// ---- provider browsing ----

const TABS = [
  { id: "hf", label: "HuggingFace" },
  { id: "modelscope", label: "ModelScope" },
] as const;
type TabID = (typeof TABS)[number]["id"];

// listPage fetches one page for the active tab; the page/cursor carry the
// provider's pagination state.
async function listPage(tab: TabID, search: string, sort: string, page: string): Promise<ProviderList> {
  if (tab === "hf") return API.listHFModels(search, sort, page);
  const n = parseInt(page, 10) || 1;
  return API.listModelScopeModels(search, "", n);
}

// DownloadView: search + sort + pagination over the provider lists, repo
// detail with file selection, and the live downloads panel above it.
export function DownloadView(): HTMLElement {
  const jobsBox = h("div");
  const list = h("div", { class: "model-list" });
  const moreBox = h("div", { style: "margin-top:8px" });
  let tab: TabID = "hf";
  let search = "";
  let sort = "";
  // page state: HF cursor or MS page number (as string)
  let page = "";
  let pages: ModelEntry[] = [];
  let next = "";
  let total = 0;
  let listBusy = false;

  const searchInput = h("input", {
    class: "input input-wide", type: "search",
    placeholder: "Search models…", value: search, style: "max-width:320px",
  }) as HTMLInputElement;
  let debounce = 0;
  searchInput.oninput = () => {
    window.clearTimeout(debounce);
    debounce = window.setTimeout(() => {
      if (searchInput.value.trim() === search) return;
      search = searchInput.value.trim();
      page = "";
      pages = [];
      void render();
    }, 400);
  };

  const sortSel = h("select", { class: "select", style: "width:auto" },
    h("option", { value: "" }, "Most downloads"),
    h("option", { value: "likes" }, "Most likes"),
    h("option", { value: "lastModified" }, "Recently updated"),
  ) as HTMLSelectElement;
  sortSel.onchange = () => {
    sort = sortSel.value;
    page = "";
    pages = [];
    void render();
  };

  const render = async (more = false) => {
    if (listBusy) return;
    listBusy = true;
    if (!more) list.replaceChildren(h("div", { class: "placeholder" }, "Loading…"));
    try {
      const l = await listPage(tab, search, sort, page);
      pages = more ? pages.concat(l.models) : l.models;
      next = l.next;
      total = l.total;
      renderList();
    } catch (e) {
      list.replaceChildren(h("div", { class: "placeholder" },
        `Could not load the ${TABS.find((t) => t.id === tab)?.label} list.`,
        h("div", { class: "muted", style: "font-size:0.75rem;margin-top:4px;word-break:break-all" }, String(e)),
        h("button", { class: "btn", style: "margin-top:8px", onclick: () => void render() }, "Retry"),
      ));
      moreBox.replaceChildren();
    }
    listBusy = false;
  };

  const renderList = () => {
    moreBox.replaceChildren();
    if (pages.length === 0) {
      list.replaceChildren(h("div", { class: "placeholder" }, search ? `No models found for “${search}”.` : "No models found."));
      return;
    }
    list.replaceChildren(
      ...pages.map((m) =>
        h("div", { class: "model-row", role: "button", tabindex: "0", onclick: () => { openRepoDetail(tab, m.id).then((mm) => { if (mm) openModal(mm); }).catch((e) => alert(`Could not open ${m.id}: ${e}`)); } },
          h("div", { class: "model-main" },
            h("div", { class: "model-name" }, m.id),
            m.sub ? h("div", { class: "model-sub muted" }, m.sub) : null),
          h("div", { class: "model-side muted" },
            [m.downloads > 0 ? `${compact(m.downloads)} downloads` : null, m.size > 0 ? bytes(m.size) : null].filter((x) => x !== null).join(" · ")),
          (() => {
            const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
            svg.setAttribute("viewBox", "0 0 16 16");
            svg.setAttribute("class", "btn-svg");
            svg.innerHTML = '<path d="M8 2.2v7"/><path d="M5.2 6.6 8 9.4l2.8-2.8"/><path d="M3.2 13.6h9.6"/>';
            const b = h("button", { class: "btn btn-ghost", style: "padding:4px 6px", title: "Download", "aria-label": `Download ${m.id}`, onclick: (ev: Event) => {
              ev.stopPropagation();
              openRepoDetail(tab, m.id).then((mm) => { if (mm) openModal(mm); }).catch((e) => alert(`Could not open ${m.id}: ${e}`));
            } }, svg);
            return b;
          })(),
        ),
      ),
    );
    // pagination: HF cursor / MS page number, with a total when known
    const canMore = tab === "hf" ? next !== "" : pages.length < total;
    if (canMore) {
      moreBox.append(h("button", { class: "btn", onclick: () => {
        page = tab === "hf" ? next : String((parseInt(page, 10) || 1) + 1);
        void render(true);
      } }, `Load more${total > pages.length ? ` (${pages.length}/${total})` : ""}`));
    } else if (pages.length > 0) {
      moreBox.append(h("div", { class: "muted", style: "font-size:0.75rem;text-align:center;margin:4px" }, "End of results"));
    }
  };

  const tabBtns = TABS.map((t) =>
    h("button", { class: "tab", role: "tab", "aria-selected": "false", onclick: () => { if (tab !== t.id) { tab = t.id; search = ""; searchInput.value = ""; sort = ""; sortSel.value = ""; page = ""; pages = []; setActive(); void render(); } } }, t.label));
  const setActive = () => {
    TABS.forEach((t, i) => {
      const b = tabBtns[i];
      if (!b) return; // parallel arrays: same length
      b.classList.toggle("tab-active", t.id === tab);
      b.setAttribute("aria-selected", String(t.id === tab));
    });
    sortSel.style.display = tab === "hf" ? "" : "none";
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
    jobsBox,
    h("div", { class: "row", style: "gap:8px;margin-bottom:8px" }, searchInput, sortSel),
    h("div", { class: "tabs", role: "tablist" }, ...tabBtns),
    list,
    moreBox,
  );
  setActive();

  // live downloads panel: polled while the view is mounted — the interval
  // self-clears once the view is detached from the document
  let lastJobs: DownloadJob[] = [];
  const speeds = new Map<string, number | null>();
  const pollJobs = () => {
    void API.downloads().then((js) => {
      const now = Date.now();
      lastJobs = js ?? [];
      const seen = new Map<string, number | null>();
      for (const j of lastJobs) seen.set(j.id, speedOf(j, now));
      for (const id of [...dlSpeeds.keys()]) if (!seen.has(id)) dlSpeeds.delete(id);
      speeds.clear();
      for (const [k, v] of seen) speeds.set(k, v);
      const sec = jobsSection(lastJobs, speeds);
      jobsBox.replaceChildren(sec ?? document.createDocumentFragment());
    }).catch(() => {
      if (lastJobs.length) { lastJobs = []; jobsBox.replaceChildren(); }
    });
  };
  const timer = window.setInterval(() => {
    if (!root.isConnected) {
      window.clearInterval(timer);
      return;
    }
    pollJobs();
  }, 1000);
  pollJobs();

  void render();
  return root;
}

// ---- repo detail + download dialog ----

// WEIGHT_RE matches weight files (gguf, safetensors); everything else is
// auxiliary (configs, tokenizers, README…).
const WEIGHT_RE = /\.(gguf|safetensors)$/i;
// SHARD_RE strips llama.cpp / safetensors shard suffixes for grouping.
const SHARD_RE = /-(\d{5}-of-\d{5}|\d+-of-\d+)\.(gguf|safetensors)$/i;
// QUANT_RES finds the quant marker in a gguf name, preferred first.
const QUANT_RES: RegExp[] = [/q4_k_m/i, /q6_k/i, /q5_k_m/i, /q4_0/i, /q8_0/i];

// weightGroups splits repo files into auxiliary files and weight groups
// (same base name across shards/quant variants download together).
function weightGroups(files: ProviderFile[]): { aux: ProviderFile[]; groups: { key: string; label: string; files: ProviderFile[] }[] } {
  const aux: ProviderFile[] = [];
  const byKey = new Map<string, ProviderFile[]>();
  for (const f of files) {
    if (!WEIGHT_RE.test(f.Path)) { aux.push(f); continue; }
    const base = f.Path.split("/").pop() ?? f.Path;
    let key = base.replace(SHARD_RE, "").replace(/\.(gguf|safetensors)$/i, "");
    key = key.replace(/[-_.]?q\d(_[a-z0-9_]+)?/gi, ""); // quant variants share a family
    if (!byKey.has(key)) byKey.set(key, []);
    byKey.get(key)!.push(f);
  }
  const groups = [...byKey.entries()].map(([key, fs]) => ({
    key,
    label: (fs[0]?.Path.split("/").pop() ?? key).replace(SHARD_RE, "").replace(/\.(gguf|safetensors)$/i, ""),
    files: fs,
  }));
  return { aux, groups };
}

// preferredGroup picks the "recommended" weight group: the first whose
// first file matches the preferred quant ladder, else the smallest total.
function preferredGroup(groups: { key: string; label: string; files: ProviderFile[] }[]): string {
  for (const re of QUANT_RES) {
    for (const g of groups) {
      if (g.files.some((f) => re.test(f.Path))) return g.key;
    }
  }
  let best = "";
  let bestSize = Infinity;
  for (const g of groups) {
    const size = g.files.reduce((a, f) => a + f.Size, 0);
    if (size < bestSize) { bestSize = size; best = g.key; }
  }
  return best;
}

// openRepoDetail shows the repo's file tree with a smart preselection and
// starts the download through the manager.
async function openRepoDetail(tab: TabID, repo: string, revision = "") {
  const provider = tab === "hf" ? "huggingface" : "modelscope";
  if (!revision) revision = tab === "hf" ? "main" : "master";
  let files: ProviderFile[];
  let folders: Folder[];
  let card: ModelInfoCard | null = null;
  try {
    [files, folders, card] = await Promise.all([
      API.listProviderFiles(provider, repo, revision),
      API.folders().then((fs) => fs ?? []),
      API.modelInfoCard(provider, repo, revision).catch(() => null),
    ]);
  } catch (e) {
    alert(`Could not list ${repo}: ${e}`);
    return;
  }
  if (files.length === 0) {
    alert(`${repo}: the provider lists no files.`);
    return;
  }
  const { aux, groups } = weightGroups(files);
  const chosen = new Set<string>();
  const addFiles = (fs: ProviderFile[], on: boolean) => {
    for (const f of fs) {
      if (on) chosen.add(f.Path); else chosen.delete(f.Path);
    }
  };
  // smart preselect: auxiliary files + the recommended weight group
  addFiles(aux, true);
  const reco = preferredGroup(groups);
  for (const g of groups) addFiles(g.files, g.key === reco);

  const totalBox = h("div", { class: "muted", style: "font-size:0.8rem;margin-top:6px" });
  let free = 0;
  let onDisk = { bytes: 0, files: 0 };
  let refreshTotal = () => {
    let n = 0;
    for (const f of files) if (chosen.has(f.Path)) n += f.Size;
    totalBox.textContent = `${chosen.size} file${chosen.size === 1 ? "" : "s"} selected · ${bytes(n)}`
      + (free > 0 ? ` · free ${bytes(free)}` : "")
      + (onDisk.files > 0 ? ` · already on disk: ${onDisk.files} file${onDisk.files === 1 ? "" : "s"} (${bytes(onDisk.bytes)})` : "");
  };

  const rows: HTMLElement[] = [];
  const checkRow = (f: ProviderFile) => {
    const cb = h("input", { type: "checkbox" }) as HTMLInputElement;
    cb.checked = chosen.has(f.Path);
    cb.onchange = () => { addFiles([f], cb.checked); refreshTotal(); };
    return h("label", { class: "model-row", style: "padding:4px 8px" },
      cb,
      h("div", { class: "model-main", style: "min-width:0" },
        h("div", { class: "model-name", style: "font-size:0.85rem;word-break:break-all" }, f.Path)),
      h("div", { class: "model-side muted" }, bytes(f.Size)));
  };
  for (const g of groups) {
    const size = g.files.reduce((a, f) => a + f.Size, 0);
    const gcb = h("input", { type: "checkbox" }) as HTMLInputElement;
    gcb.checked = g.files.every((f) => chosen.has(f.Path));
    gcb.onchange = () => { addFiles(g.files, gcb.checked); syncChecks(); refreshTotal(); };
    rows.push(h("div", { class: "model-row", style: "background:color-mix(in srgb, var(--fg) 5%, transparent);padding:6px 8px" },
      gcb,
      h("div", { class: "model-main" },
        h("div", { class: "model-name" }, g.label),
        h("div", { class: "model-sub muted" }, `${g.files.length} file${g.files.length === 1 ? "" : "s"}`)),
      h("div", { class: "model-side muted" }, bytes(size))));
    for (const f of g.files) {
      const row = checkRow(f);
      (row as HTMLElement & { _file?: string })._file = f.Path;
      rows.push(row);
    }
  }
  for (const f of aux) rows.push(checkRow(f));
  const syncChecks = () => {
    for (const r of rows) {
      const path = (r as HTMLElement & { _file?: string })._file;
      if (path == null) continue;
      const cb = r.querySelector("input[type=checkbox]") as HTMLInputElement | null;
      if (cb) cb.checked = chosen.has(path);
    }
    for (const g of groups) {
      // group headers precede their file rows: reflect "all selected"
      const idx = rows.findIndex((r) => (r as HTMLElement & { _file?: string })._file === g.files[0]?.Path);
      if (idx <= 0) continue;
      const cb = rows[idx - 1]?.querySelector("input[type=checkbox]") as HTMLInputElement | null;
      if (cb) cb.checked = g.files.every((f) => chosen.has(f.Path));
    }
  };

  const revInput = h("input", { class: "input", type: "text", style: "width:auto;min-width:10rem", value: revision }) as HTMLInputElement;
  revInput.onchange = () => {
    const next = revInput.value.trim() || (tab === "hf" ? "main" : "master");
    if (next !== revision) {
      m.close();
      void openRepoDetail(tab, repo, next);
    }
  };
  const destSel = h("select", { class: "select" },
    ...folders.map((f) => h("option", { value: f.path }, f.path)),
  ) as HTMLSelectElement;
  const def = folders.find((f) => f.default) ?? folders[0];
  if (def) destSel.value = def.path;
  const refreshDisk = async () => {
    if (!destSel.value) return;
    try {
      [free, onDisk] = await Promise.all([
        API.diskFree(destSel.value).catch(() => 0),
        API.modelOnDisk(provider, repo, destSel.value).catch(() => ({ bytes: 0, files: 0 })),
      ]);
      refreshTotal();
    } catch { /* keep the selection line as-is */ }
  };
  void refreshDisk();
  destSel.onchange = () => { void refreshDisk(); };
  if (folders.length === 0) {
    destSel.disabled = true;
  }

  const startBtn = h("button", {
    class: "btn btn-primary", disabled: folders.length === 0,
    onclick: async () => {
      const paths = [...chosen];
      if (paths.length === 0) { Toast("Select at least one file"); return; }
      try {
        await API.downloadFiles(provider, repo, destSel.value, revInput.value.trim(), paths);
        Toast(`Downloading ${repo} — see the panel above`);
        m.close();
      } catch (e) {
        alert(String(e));
      }
    },
  }) as HTMLButtonElement;

  // ---- modal: subtitle badges + Info/Files tabs + footer ----
  const subtitle = h("div", { class: "row", style: "gap:4px;flex-wrap:wrap;margin-bottom:10px" });
  const badge = (label: string, title = "") => {
    const b = Badge(label, "neutral");
    b.style.whiteSpace = "nowrap";
    if (title) b.title = title;
    return b;
  };
  const repoSize = files.reduce((a, f) => a + f.Size, 0);
  if (card && card.params) subtitle.append(badge(card.params, "parameters"));
  subtitle.append(badge(bytes(repoSize), "full repo at this revision"));
  if (card && card.pipeline) subtitle.append(badge(card.pipeline, "task"));
  for (const t of (card?.tags ?? []).slice(0, 5)) subtitle.append(badge(t));
  for (const f of card?.features ?? []) {
    const fb = Badge(f, "ok");
    fb.style.whiteSpace = "nowrap";
    subtitle.append(fb);
  }
  const infoTab = h("div", { style: "display:none" },
    card && card.readme
      ? h("pre", { style: "white-space:pre-wrap;font-size:0.75rem;max-height:40vh;overflow-y:auto;margin:0;font-family:inherit" }, card.readme)
      : h("div", { class: "placeholder" }, card ? "This model has no README." : "Model page info unavailable."),
    card ? h("p", { class: "muted", style: "font-size:0.7rem;margin:8px 0 0" },
      `${num(card.downloads)} downloads · ${num(card.likes)} likes${card.last_modified ? " · updated " + card.last_modified.slice(0, 10) : ""}`) : null);
  const filesTab = h("div", {},
    h("div", { class: "model-list", style: "max-height:40vh;overflow-y:auto;border:1px solid color-mix(in srgb, var(--fg) 12%, transparent);border-radius:8px" }, ...rows),
    totalBox,
    h("div", { class: "setting-row", style: "margin-top:12px" },
      h("div", { class: "setting-text" },
        h("div", { class: "setting-title" }, "Revision"),
        h("div", { class: "setting-desc" }, (tab === "hf"
          ? "Branch, tag, commit, or refs/pr/N on huggingface.co (default main)."
          : "ModelScope revision (default master).") + " Changing it re-lists the files.")),
      revInput),
    h("div", { class: "setting-row" },
      h("div", { class: "setting-text" },
        h("div", { class: "setting-title" }, "Destination folder"),
        h("div", { class: "setting-desc" }, folders.length === 0
          ? "No model folders configured — add one in Models first."
          : "Files land in <folder>/<org>/<repo>; the library rescans when the download finishes.")),
      destSel),
  );
  const tabsRow = h("div", { class: "tabs", role: "tablist", style: "margin-bottom:10px" });
  const mkTab = (label: string, showEl: HTMLElement, hideEl: HTMLElement) =>
    h("button", { class: "tab", role: "tab", onclick: (ev: Event) => {
      for (const b of tabsRow.children) (b as HTMLElement).classList.remove("tab-active");
      (ev.currentTarget as HTMLElement).classList.add("tab-active");
      showEl.style.display = "";
      hideEl.style.display = "none";
    } }, label);
  tabsRow.append(mkTab("Files", filesTab, infoTab), mkTab("Info", infoTab, filesTab));
  (tabsRow.children[0] as HTMLElement).classList.add("tab-active");

  const body = h("div", {}, subtitle, tabsRow, filesTab, infoTab);
  refreshTotal();
  refreshTotal = (() => {
    const orig = refreshTotal;
    return () => {
      orig();
      let n = 0;
      for (const f of files) if (chosen.has(f.Path)) n += f.Size;
      startBtn.textContent = n > 0 ? `Download · ${bytes(n)}` : "Download";
    };
  })();
  refreshTotal();
  const m = Modal(repo, body, { full: true });
  m.el.append(h("div", { class: "modal-foot" },
    h("a", { href: card?.page_url ?? "#", target: "_blank", rel: "noopener", class: "muted", style: "font-size:0.75rem;margin-right:auto" },
      "Model page ↗"),
    h("button", { class: "btn", onclick: () => m.close() }, "Cancel"),
    startBtn,
  ));
  return m;
}
