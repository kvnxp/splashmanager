import { h } from "../ui";
import { Modal, openModal } from "../components/modal";
import { Toast } from "../components/toast";
import { API } from "../mygo";
import type { DownloadFile, DownloadJob, EngineKind, Folder, ModelEntry, ProviderFile, ProviderList } from "../mygo";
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
  paused: "warn",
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
type DlSamples = Map<string, { at: number; done: number; rate: number }>;
const dlSpeeds: DlSamples = new Map();

export function jobProgress(j: DownloadJob): { done: number; total: number } {
  let done = 0, total = 0;
  for (const f of j.files) { done += f.done; total += f.size; }
  return { done, total };
}

// jobSpeed samples bytes/sec per job across calls (the models list
// calls it once per render while a row download is active).
const rowSpeeds = new Map<string, { at: number; done: number }>();
export function jobSpeed(j: DownloadJob): number {
  const { done } = jobProgress(j);
  const now = Date.now();
  const prev = rowSpeeds.get(j.id);
  rowSpeeds.set(j.id, { at: now, done });
  if (!prev || now <= prev.at) return 0;
  return Math.max(0, (done - prev.done) / ((now - prev.at) / 1000));
}

// speedOf derives tok-style speed from two consecutive polls; idle or
// first-poll reads null.
function speedOf(samples: DlSamples, j: DownloadJob, now: number): number | null {
  const cur = jobProgress(j);
  const prev = samples.get(j.id);
  samples.set(j.id, { at: now, done: cur.done, rate: prev?.rate ?? 0 });
  if (!prev || cur.done <= prev.done) return null;
  const dt = (now - prev.at) / 1000;
  if (dt < 0.2) return prev.rate || null;
  const rate = (cur.done - prev.done) / dt;
  samples.get(j.id)!.rate = rate;
  return rate;
}

// sampleJobSpeeds samples every job into `samples` (pruning jobs that
// vanished) and returns the per-job rates for this poll. Exported so the
// titlebar downloads panel can show live speeds with its own samples map
// instead of fighting the view poll over dlSpeeds.
export function sampleJobSpeeds(samples: DlSamples, jobs: DownloadJob[], now = Date.now()): Map<string, number | null> {
  const seen = new Map<string, number | null>();
  for (const j of jobs) seen.set(j.id, speedOf(samples, j, now));
  for (const id of [...samples.keys()]) if (!seen.has(id)) samples.delete(id);
  return seen;
}

function eta(done: number, total: number, rate: number | null): string {
  if (!rate || rate <= 0 || total <= done) return "";
  const s = Math.round((total - done) / rate);
  if (s < 60) return `${s}s left`;
  if (s < 3600) return `${Math.round(s / 60)}m left`;
  return `${Math.round(s / 3600)}h left`;
}

// jobsSection renders the active + recent downloads list, newest first;
// returns null when there is nothing to show. `showTitle=false` drops the
// "Downloads" heading for hosts that provide their own (the titlebar
// floating panel in app.ts).
export function jobsSection(jobs: DownloadJob[], speeds: Map<string, number | null>, showTitle = true): HTMLElement | null {
  if (jobs.length === 0) return null;
  const sorted = [...jobs].sort((a, b) => (Date.parse(b.created_at) || 0) - (Date.parse(a.created_at) || 0));
  const rows = sorted.map((j) => {
    const { done, total } = jobProgress(j);
    const rate = speeds.get(j.id) ?? null;
    const share = total > 0 ? done / total : 0;
    const pct = Math.min(100, Math.round(share * 100));
    const active = j.status === "downloading" || j.status === "queued" || j.status === "paused";
    // Native <progress>: determinate from the byte share, pinned at
    // 100% when done, indeterminate only while queued with no total.
    const bar = j.status === "done" || active
      ? h("progress", {
          class: "dl-progress",
          "aria-label": "Download progress",
          ...(total > 0 || j.status === "done" ? { value: j.status === "done" ? 100 : pct, max: 100 } : {}),
        })
      : null;
    const metaParts: string[] = [];
    if (active) {
      metaParts.push(`${bytes(done)} / ${total > 0 ? bytes(total) : "…"}`);
      if (rate) metaParts.push(`${bytes(rate)}/s`);
      if (j.status === "downloading") {
        const e = eta(done, total, rate);
        if (e) metaParts.push(e);
      }
      const filesDone = j.files.filter((f) => f.size > 0 && f.done >= f.size).length;
      metaParts.push(`${filesDone}/${j.files.length} files`);
    } else if (j.status === "done") {
      if (total > 0) metaParts.push(bytes(total));
      metaParts.push(`${j.files.length} files`);
    }
    const meta = metaParts.join(" · ");
    const curFile = active ? j.files.find((f) => f.done < f.size) : undefined;
    const actions = h("div", { class: "dl-actions" });
    const btn = (label: string, cls: string, fn: () => Promise<void>) =>
      h("button", { class: `btn ${cls}`, onclick: () => { fn().catch((e) => alert(String(e))); } }, label);
    if (j.status === "downloading" || j.status === "queued") {
      actions.append(btn("Pause", "", async () => { await API.pauseDownload(j.id); }));
      actions.append(btn("Cancel", "", async () => { await API.cancelDownload(j.id); }));
    }
    if (j.status === "paused") {
      actions.append(btn("Resume", "", async () => { await API.resumeDownload(j.id); }));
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
      actions.append(btn("Clear", "", async () => { await API.clearDownload(j.id); Toast("Download cleared"); }));
    }
    const errLine = j.status === "failed" && j.error
      ? h("div", { class: "dl-error" }, j.error)
      : null;
    return h("div", { class: "dl-row" },
      h("div", { class: "dl-row-head" },
        h("span", { class: "dl-name", title: j.repo }, j.repo),
        h("span", { class: `badge ${JOB_TONE[j.status] ?? "neutral"}` }, j.status),
        active && total > 0 ? h("span", { class: "dl-pct" }, `${pct}%`) : null),
      bar,
      meta ? h("div", { class: "dl-meta", title: meta }, meta) : null,
      curFile ? h("div", { class: "dl-meta dl-file", title: curFile.path }, curFile.path) : null,
      errLine,
      actions.childNodes.length ? actions : null,
    );
  });
  const doneCount = jobs.filter((j) => j.status === "done").length;
  const header = h("div", { class: "row", style: "align-items:center;gap:8px;margin-bottom:6px" },
    showTitle ? h("h3", { style: "margin:0" }, "Downloads") : h("span"),
    doneCount > 0
      ? h("button", {
          class: "btn",
          style: "margin-left:auto",
          title: "Remove completed downloads from the list (the files stay on disk)",
          onclick: () => {
            API.clearCompletedDownloads()
              .then((n) => Toast(n > 0 ? `Cleared ${n} completed download${n === 1 ? "" : "s"}` : "No completed downloads"))
              .catch((e) => alert(String(e)));
          },
        }, "Clear completed")
      : null);
  return h("div", { class: "dl-list" },
    header,
    ...rows);
}

export interface EngineInstallView {
  kind: EngineKind;
  label: string;
  status: string;
  progress: number;
}

const ENGINE_BUSY = /^(starting|downloading|installing)/;

// engineInstallsSection renders in-flight (or failed) engine installs
// in the same card style as model downloads, so the titlebar panel is
// the single place for every transfer the app performs. Returns null
// when no install is running or failed.
export function engineInstallsSection(installs: EngineInstallView[]): HTMLElement | null {
  const shown = installs.filter((i) => ENGINE_BUSY.test(i.status) || i.status.startsWith("failed"));
  if (!shown.length) return null;
  const rows = shown.map((i) => {
    const downloading = i.status.startsWith("downloading");
    const failed = i.status.startsWith("failed");
    const phase = downloading ? "downloading" : failed ? "failed" : i.status.trim() || "installing";
    const pct = Math.max(0, Math.min(100, i.progress || 0));
    const bar = failed ? null
      : h("progress", {
          class: "dl-progress",
          "aria-label": "Install progress",
          ...(downloading ? { value: pct, max: 100 } : {}),
        });
    const err = failed ? i.status.replace(/^failed:?\s*/, "") : "";
    const meta = downloading ? `${pct}% of the archive` : failed ? "" : "Extracting and installing…";
    const actions = h("div", { class: "dl-actions" });
    if (!failed) {
      actions.append(h("button", {
        class: "btn",
        onclick: async () => {
          try {
            await API.cancelEngineInstallFor(i.kind);
            Toast("Install cancelled");
          } catch (e) {
            Toast(`Cancel failed: ${e}`);
          }
        },
      }, "Cancel"));
    }
    return h("div", { class: "dl-row" },
      h("div", { class: "dl-row-head" },
        h("span", { class: "dl-name", title: `Engine · ${i.label}` }, `Engine · ${i.label}`),
        h("span", { class: `badge ${failed ? "badge-error" : "badge-warn"}` }, phase),
        downloading ? h("span", { class: "dl-pct" }, `${pct}%`) : null),
      bar,
      meta ? h("div", { class: "dl-meta", title: meta }, meta) : null,
      err ? h("div", { class: "dl-error" }, err) : null,
      actions.childNodes.length ? actions : null);
  });
  return h("div", { class: "dl-list" },
    h("div", { class: "dl-section-title" }, "Engine installs"),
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
async function listPage(tab: TabID, search: string, sort: string, format: string, page: string): Promise<ProviderList> {
  if (tab === "hf") return API.listHFModels(search, sort, format, page);
  const n = parseInt(page, 10) || 1;
  return API.listModelScopeModels(search, "", format, n);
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
  let formatFilter = ""; // "" = all, "gguf", "mlx"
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
    h("option", { value: "trendingScore" }, "Trending"),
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
      const l = await listPage(tab, search, sort, formatFilter, page);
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

  // size-class filter by parameter count, client-side over the loaded pages
  // (like the format chips); models without a reported count drop out
  const SIZE_CLASSES: [string, number, number][] = [
    ["Any size", 0, 0],
    ["under 3B", 0, 3e9],
    ["3B – 10B", 3e9, 10e9],
    ["10B – 30B", 10e9, 30e9],
    ["over 30B", 30e9, Infinity],
  ];
  let sizeFilter = 0;
  const sizeSel = h("select", { class: "select", style: "width:auto" },
    ...SIZE_CLASSES.map(([label], i) => h("option", { value: String(i) }, label))) as HTMLSelectElement;
  sizeSel.onchange = () => { sizeFilter = Number(sizeSel.value); renderList(); };
  const inSizeClass = (params: number) => {
    const cls = SIZE_CLASSES[sizeFilter];
    if (!cls || sizeFilter === 0) return true;
    return params > 0 && params >= cls[1] && params < cls[2];
  };

  const renderList = () => {
    const visible = (formatFilter ? pages.filter((m) => m.format === formatFilter) : pages)
      .filter((m) => inSizeClass(m.params ?? 0));
    moreBox.replaceChildren();
    if (visible.length === 0) {
      list.replaceChildren(h("div", { class: "placeholder" }, search
        ? `No ${formatFilter || ""} models found for “${search}”.`
        : `No ${formatFilter} models on this page — load more.`));
      return;
    }
    list.replaceChildren(
      ...visible.map((m) =>
        h("div", { class: "model-row", role: "button", tabindex: "0", onclick: () => openRepoDetail(tab, m.id) },
          h("div", { class: "model-main" },
            h("div", { class: "model-name" }, m.id),
            m.sub ? h("div", { class: "model-sub muted" }, m.sub) : null),
          h("div", { class: "model-side muted" },
            [m.downloads > 0 ? `${compact(m.downloads)} downloads` : null, m.params > 0 ? `${compact(m.params)} params` : null, m.size > 0 ? bytes(m.size) : null].filter((x) => x !== null).join(" · ")),
          (() => {
            const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
            svg.setAttribute("viewBox", "0 0 16 16");
            svg.setAttribute("class", "btn-svg");
            svg.innerHTML = '<path d="M8 2.2v7"/><path d="M5.2 6.6 8 9.4l2.8-2.8"/><path d="M3.2 13.6h9.6"/>';
            const b = h("button", { class: "btn btn-ghost", style: "padding:4px 6px", title: "Download", "aria-label": `Download ${m.id}`, onclick: (ev: Event) => {
              ev.stopPropagation();
              openRepoDetail(tab, m.id);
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
      } }, `Load more${total > visible.length ? ` (${visible.length}/${total})` : ""}`));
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
    sizeSel.style.display = tab === "hf" ? "" : "none";
  };

  // format chips: the provider reports gguf/mlx from its libraries/tags —
  // client-side filter over the loaded pages (pagination keeps working)
  const chips = h("div", { class: "row", style: "gap:6px" });
  const chipDefs: [string, string][] = [["All", ""], ["GGUF", "gguf"], ["MLX", "mlx"]];
  const setChips = () => {
    chips.replaceChildren(...chipDefs.map(([label, val]) =>
      h("button", {
        class: `btn ${formatFilter === val ? "btn-primary" : ""}`,
        style: "padding:2px 10px",
        onclick: () => { formatFilter = val; setChips(); renderList(); },
      }, label)));
  };
  setChips();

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
    h("div", { class: "row", style: "gap:8px;margin-bottom:8px" }, searchInput, sortSel, sizeSel, chips),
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
      const seen = sampleJobSpeeds(dlSpeeds, lastJobs, now);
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
// QUANT_NAME_RE finds the quantization name in a weight file's name.
const QUANT_NAME_RE = /(IQ\d_[A-Z0-9]+|Q\d(?:_[A-Z0-9]+)*|BF16|F16|F32|FP8|MXFP4|INT\d+)/i;

// quantOf names a weight group by its quantization (Q4_K_M, IQ4_XS, BF16…),
// falling back to the group's base name.
function quantOf(label: string): string {
  const m = label.match(QUANT_NAME_RE);
  return m?.[1] ? m[1].toUpperCase() : label;
}

// weightGroups splits repo files into auxiliary files and weight groups
// (same base name across shards/quant variants download together).
function weightGroups(files: ProviderFile[]): { aux: ProviderFile[]; optional: ProviderFile[]; groups: { key: string; label: string; files: ProviderFile[] }[] } {
  const aux: ProviderFile[] = [];
  const optional: ProviderFile[] = [];
  const byKey = new Map<string, ProviderFile[]>();
  for (const f of files) {
    if (!WEIGHT_RE.test(f.Path)) { aux.push(f); continue; }
    const lower = f.Path.toLowerCase();
    if (lower.includes("engram") || lower.includes("ngram") ||
        lower.includes("dflash") || lower.includes("dspark") ||
        lower.includes("mmproj") || lower.includes("imatrix")) {
      optional.push(f);
      continue;
    }
    const base = f.Path.split("/").pop() ?? f.Path;
    let key = base.replace(SHARD_RE, "").replace(/\.(gguf|safetensors)$/i, "");
    // the key keeps the quant: each quantization is its own group (shards of one quant stay together)
    if (!byKey.has(key)) byKey.set(key, []);
    byKey.get(key)!.push(f);
  }
  const groups = [...byKey.entries()].map(([key, fs]) => ({
    key,
    label: (fs[0]?.Path.split("/").pop() ?? key).replace(SHARD_RE, "").replace(/\.(gguf|safetensors)$/i, ""),
    files: fs,
  }));
  return { aux, optional, groups };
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
// openRepoDetail opens the repo modal immediately (loading placeholders
// everywhere), fills the file list when it lands, and fetches the model
// page card lazily on the first Info view. Errors surface inline + toast.
function readmeArticle(text: string): HTMLElement {
  const article = h("article", { class: "download-readme" });
  const lines = text.replace(/\r/g, "").split("\n");
  let paragraph: string[] = [];
  let list: string[] | null = null;
  let code: string[] | null = null;

  const flushParagraph = () => {
    if (!paragraph.length) return;
    const p = h("p", {}, paragraph.join(" ").trim());
    article.append(p);
    paragraph = [];
  };
  const flushList = () => {
    if (!list?.length) return;
    article.append(h("ul", {}, ...list.map((item) =>
      h("li", {}, item.replace(/^[-*]\s*/, "").replace(/`([^`]+)`/g, "$1")))));
    list = null;
  };
  const flushCode = () => {
    if (!code) return;
    article.append(h("pre", {}, code.join("\n")));
    code = null;
  };

  for (const line of lines) {
    if (line.startsWith("```")) {
      flushParagraph();
      flushList();
      if (code) flushCode();
      else code = [];
      continue;
    }
    if (code) {
      code.push(line);
      continue;
    }
    if (/^#{1,3}\s/.test(line)) {
      flushParagraph();
      flushList();
      const level = line.match(/^#+/)?.[0].length ?? 1;
      const tag = level <= 2 ? "h3" : "h4";
      article.append(h(tag, {}, line.replace(/^#{1,3}\s*/, "")));
    } else if (/^[-*]\s/.test(line)) {
      flushParagraph();
      if (!list) list = [];
      list.push(line);
    } else if (line.trim() === "") {
      flushParagraph();
      flushList();
    } else {
      flushList();
      paragraph.push(line.trim());
    }
  }
  flushParagraph();
  flushList();
  flushCode();
  return article;
}

export function openRepoDetail(tab: TabID, repo: string, revisionArg = "", quantArg = "", opts?: { removePaths?: string[] }): void {
  const provider = tab === "hf" ? "huggingface" : "modelscope";
  let revision = revisionArg || (tab === "hf" ? "main" : "master");
  const pageURL = tab === "hf"
    ? `https://huggingface.co/${repo}`
    : `https://modelscope.cn/models/${repo}`;

  // ---- skeletons ----
  const subtitle = h("div", { class: "row", style: "gap:4px;flex-wrap:wrap;margin-bottom:10px" },
    Badge("loading…", "neutral"));
  const infoBox = h("div", { class: "download-info-panel placeholder" }, "Loading model info…");
  const filesBox = h("div", { class: "placeholder" }, "Loading files…");
  const totalBox = h("div", { class: "download-selection-summary" });
  const destSel = h("select", { class: "select" }) as HTMLSelectElement;
  const startBtn = h("button", { class: "btn btn-primary", disabled: true }) as HTMLButtonElement;
  startBtn.textContent = "Download";

  const infoTab = h("div", { class: "download-tab-panel" }, infoBox);
  const filesTab = h("div", {},
    h("div", { class: "download-files-list" }, filesBox),
  );
  filesTab.classList.add("download-tab-panel");
  filesTab.id = "download-files-panel";
  infoTab.id = "download-info-panel";
  filesTab.setAttribute("role", "tabpanel");
  infoTab.setAttribute("role", "tabpanel");
  filesTab.setAttribute("aria-labelledby", "download-files-tab");
  infoTab.setAttribute("aria-labelledby", "download-info-tab");
  infoTab.setAttribute("hidden", "until-found");
  const tabsRow = h("div", { class: "tabs download-tabs" });
  tabsRow.setAttribute("role", "tablist");
  tabsRow.setAttribute("aria-label", "Model information");
  const selectTab = (tabEl: HTMLElement, showEl: HTMLElement, hideEl: HTMLElement, onSelect?: () => void) => {
    for (const b of tabsRow.children) (b as HTMLElement).classList.remove("tab-active");
    tabEl.classList.add("tab-active");
    for (const b of tabsRow.children) {
      const active = b === tabEl;
      b.setAttribute("aria-selected", String(active));
      if (!active) b.setAttribute("tabindex", "-1");
      else b.setAttribute("tabindex", "0");
    }
    showEl.removeAttribute("hidden");
    hideEl.setAttribute("hidden", "until-found");
    onSelect?.();
  };
  const mkTab = (label: string, id: string, showEl: HTMLElement, hideEl: HTMLElement, onclick?: () => void) =>
    h("button", {
      class: "tab",
      type: "button",
      id,
      onclick: (ev: Event) => selectTab(ev.currentTarget as HTMLElement, showEl, hideEl, onclick),
      onkeydown: (ev: Event) => {
        const key = (ev as KeyboardEvent).key;
        if (key !== "ArrowLeft" && key !== "ArrowRight") return;
        ev.preventDefault();
        const buttons = [...tabsRow.querySelectorAll("button")] as HTMLButtonElement[];
        const current = ev.currentTarget as HTMLButtonElement;
        const next = buttons[(buttons.indexOf(current) + (key === "ArrowRight" ? 1 : buttons.length - 1)) % buttons.length];
        next?.click();
        next?.focus();
      },
    }, label);
  tabsRow.append(
    mkTab("Files", "download-files-tab", filesTab, infoTab),
    mkTab("Info", "download-info-tab", infoTab, filesTab, () => { void loadCard(); }),
  );
  for (const tab of tabsRow.children) tab.setAttribute("role", "tab");
  (tabsRow.children[0] as HTMLElement).classList.add("tab-active");
  (tabsRow.children[0] as HTMLElement).setAttribute("aria-selected", "true");
  (tabsRow.children[1] as HTMLElement).setAttribute("aria-selected", "false");
  (tabsRow.children[0] as HTMLElement).setAttribute("tabindex", "0");
  (tabsRow.children[1] as HTMLElement).setAttribute("tabindex", "-1");
  infoTab.setAttribute("tabindex", "0");

  const body = h("div", { class: "download-modal-body" }, subtitle, tabsRow, filesTab, infoTab);
  const m = Modal(repo, body, { className: "download-modal" });
  m.el.append(h("div", { class: "modal-foot" },
    h("a", { href: pageURL, target: "_blank", rel: "noopener", class: "download-page-link" }, "Model page ↗"),
    totalBox,
    h("button", { class: "btn", onclick: () => m.close() }, "Cancel"),
    startBtn,
  ));
  openModal(m);

  let files: ProviderFile[] | null = null;
  let folders: Folder[] = [];
  let card: ModelInfoCard | null = null;
  let cardFetched = false;
  let free = 0;
  let onDisk = { bytes: 0, files: 0 };
  const chosen = new Set<string>();

  const badge = (label: string, title = "", tone: "neutral" | "ok" = "neutral") => {
    const b = Badge(label, tone);
    b.style.whiteSpace = "nowrap";
    if (title) b.title = title;
    return b;
  };

  const refreshTotal = () => {
    let n = 0;
    if (files) for (const f of files) if (chosen.has(f.Path)) n += f.Size;
    totalBox.textContent = files
      ? `${chosen.size} file${chosen.size === 1 ? "" : "s"} selected · ${bytes(n)}`
        + (free > 0 ? ` · free ${bytes(free)}` : "")
        + (onDisk.files > 0 ? ` · already on disk: ${onDisk.files} file${onDisk.files === 1 ? "" : "s"} (${bytes(onDisk.bytes)})` : "")
      : "";
    const canDownload = !!(files && destSel.value);
    startBtn.disabled = !canDownload || chosen.size === 0;
    startBtn.textContent = files && n > 0
      ? `${quantArg ? "Update" : "Download"} · ${bytes(n)}`
      : (quantArg ? "Update" : "Download");
  };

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

  // weight groups: same base name across shards/quant variants
  const weightGroups = (fs: ProviderFile[]) => {
    const aux: ProviderFile[] = [];
    const optional: ProviderFile[] = [];
    const byKey = new Map<string, ProviderFile[]>();
    for (const f of fs) {
      if (!/\.(gguf|safetensors)$/i.test(f.Path)) { aux.push(f); continue; }
      const lower = f.Path.toLowerCase();
      if (lower.includes("engram") || lower.includes("ngram") ||
          lower.includes("dflash") || lower.includes("dspark") ||
          lower.includes("mmproj") || lower.includes("imatrix")) {
        optional.push(f);
        continue;
      }
      const base = f.Path.split("/").pop() ?? f.Path;
      let key = base.replace(/-(\d{5}-of-\d{5}|\d+-of-\d+)\.(gguf|safetensors)$/i, "").replace(/\.(gguf|safetensors)$/i, "");
      // the key keeps the quant: each quantization is its own group
      if (!byKey.has(key)) byKey.set(key, []);
      byKey.get(key)!.push(f);
    }
    const groups = [...byKey.entries()].map(([key, fs2]) => ({
      key,
      label: (fs2[0]?.Path.split("/").pop() ?? key).replace(/-(\d{5}-of-\d{5}|\d+-of-\d+)\.(gguf|safetensors)$/i, "").replace(/\.(gguf|safetensors)$/i, ""),
      files: fs2,
    }));
    return { aux, optional, groups };
  };
  const preferredGroup = (groups: { key: string; files: ProviderFile[] }[]) => {
    for (const re of [/q4_k_m/i, /q6_k/i, /q5_k_m/i, /q4_0/i, /q8_0/i]) {
      for (const g of groups) if (g.files.some((f) => re.test(f.Path))) return g.key;
    }
    let best = "";
    let bestSize = Infinity;
    for (const g of groups) {
      const size = g.files.reduce((a, f) => a + f.Size, 0);
      if (size < bestSize) { bestSize = size; best = g.key; }
    }
    return best;
  };

  // the recommended quant is preselected once; later re-renders keep the
  // user's choice
  let defaultsApplied = false;
  const fillFiles = () => {
    if (!files) return;
    filesBox.className = "download-files-content";
    // subtitle: size badge (+params/task/tags/features when the card is in)
    subtitle.replaceChildren();
    if (card && card.params) subtitle.append(badge(card.params, "parameters"));
    if (!quantArg) subtitle.append(badge(bytes(files.reduce((a, f) => a + f.Size, 0)), "full repo at this revision"));
    if (card && card.pipeline) subtitle.append(badge(card.pipeline, "task"));
    for (const t of (card?.tags ?? []).slice(0, 5)) subtitle.append(badge(t));
    for (const f of card?.features ?? []) subtitle.append(badge(f, "", "ok"));

    const { aux, optional, groups } = weightGroups(files);
    const addFiles = (fs: ProviderFile[], on: boolean) => {
      for (const f of fs) { if (on) chosen.add(f.Path); else chosen.delete(f.Path); }
    };
    const quantNorm = quantArg.toUpperCase();
    const requested = quantNorm
      ? groups.find((g) => g.files.some((f) => f.Path.toUpperCase().includes(quantNorm)))
      : null;
    const recommendedKey = requested?.key ?? preferredGroup(groups);
    const recommended = groups.find((g) => g.key === recommendedKey);
    if (!defaultsApplied) {
      defaultsApplied = true;
      addFiles(files!, false);
      addFiles(aux, true);
      if (recommended) addFiles(recommended.files, true);
    }

    const recommendedPaths = new Set(recommended?.files.map((f) => f.Path) ?? []);
    const fileRows = files.map((f) => {
      const isAux = aux.some((item) => item.Path === f.Path);
      const isOptional = optional.some((item) => item.Path === f.Path);
      const selected = chosen.has(f.Path);
      const status = h("span", {
        class: `download-file-status${isAux ? " included" : ""}`,
      }, isAux ? "Required" : isOptional ? "Optional" : selected ? "Selected" : "");
      const row = h("label", { class: `download-file-row${selected ? " selected" : ""}` },
        h("input", {
          type: "checkbox",
          checked: selected,
          onchange: (ev: Event) => {
            const checked = (ev.currentTarget as HTMLInputElement).checked;
            addFiles([f], checked);
            row.classList.toggle("selected", checked);
            status.textContent = checked ? (isAux ? "Required" : "Selected") : (isAux ? "Optional" : "");
            refreshTotal();
          },
        }),
        h("span", { class: "download-file-main" },
          h("span", { class: "download-file-name", title: f.Path }, f.Path.split("/").pop() || f.Path),
        ),
        status,
        h("span", { class: "download-file-size" }, bytes(f.Size)),
      );
      if (recommendedPaths.has(f.Path)) row.classList.add("recommended");
      return row;
    });

    // quantization picker: a select over the weight groups (size shown); a
    // pick selects that quant and deselects the other weights
    const quantSel = groups.length > 1
      ? h("select", { class: "select", style: "width:auto;max-width:100%", "aria-label": "Quantization",
          onchange: (ev: Event) => {
            const pick = groups.find((g) => g.key === (ev.currentTarget as HTMLSelectElement).value);
            if (!pick) return;
            for (const f of files!) {
              if (!aux.some((a) => a.Path === f.Path)) chosen.delete(f.Path);
            }
            addFiles(pick.files, true);
            fillFiles();
          } },
          ...groups.map((g) => {
            const size = g.files.reduce((a, f) => a + f.Size, 0);
            return h("option", { value: g.key },
              `${quantOf(g.label)} · ${bytes(size)}${g.key === recommendedKey ? " ★ recommended" : ""}`);
          }))
      : null;
    if (quantSel) {
      const onGroup = groups.find((g) => g.files.every((f) => chosen.has(f.Path)));
      (quantSel as HTMLSelectElement).value = onGroup?.key ?? recommendedKey;
    }
    const quantBar = quantSel
      ? h("div", { class: "row", style: "gap:8px;align-items:center;margin-bottom:8px" },
          h("span", { class: "muted", style: "font-size:0.8rem" }, "Quantization"), quantSel)
      : null;
    filesBox.replaceChildren(...(quantBar ? [quantBar] : []), ...fileRows);
    destSel.replaceChildren(...(folders.length
      ? folders.map((f) => h("option", { value: f.path }, f.path))
      : [h("option", { value: "" }, "no folders configured")]));
    const def = folders.find((f) => f.default) ?? folders[0];
    if (def) destSel.value = def.path;
    startBtn.disabled = chosen.size === 0 || folders.length === 0;
    const downloadPaths = async (paths: string[]) => {
      if (paths.length === 0) { Toast("Select at least one file"); return; }
      try {
        await API.downloadFiles(provider, repo, destSel.value, revision, paths, opts?.removePaths ?? []);
        Toast(`Downloading ${repo} — see the panel above`);
        m.close();
      } catch (e) { alert(String(e)); }
    };
    startBtn.onclick = () => {
      const paths = [...chosen];
      void downloadPaths(paths);
    };
    void refreshDisk();
    refreshTotal();
  };

  const fillCard = (c: ModelInfoCard) => {
    card = c;
    cardFetched = true;
    infoBox.className = "download-info-panel";
    const stats = h("div", { class: "download-info-stats" },
      c.params ? h("div", { class: "download-info-stat" }, h("span", { class: "setting-desc" }, "Parameters"), h("strong", {}, c.params)) : null,
      c.pipeline ? h("div", { class: "download-info-stat" }, h("span", { class: "setting-desc" }, "Task"), h("strong", {}, c.pipeline)) : null,
      h("div", { class: "download-info-stat" }, h("span", { class: "setting-desc" }, "Downloads"), h("strong", {}, num(c.downloads))),
      h("div", { class: "download-info-stat" }, h("span", { class: "setting-desc" }, "Likes"), h("strong", {}, num(c.likes))),
      c.last_modified ? h("div", { class: "download-info-stat" }, h("span", { class: "setting-desc" }, "Updated"), h("strong", {}, c.last_modified.slice(0, 10))) : null,
    );
    const tags = [...(c.features ?? []), ...(c.tags ?? [])].slice(0, 12);
    const tagRow = tags.length
      ? h("div", { class: "download-info-tags" }, ...tags.map((t) => Badge(t, c.features?.includes(t) ? "ok" : "neutral")))
      : null;
    infoBox.replaceChildren(
      h("div", { class: "download-info-summary" }, stats, tagRow),
      c.readme
        ? readmeArticle(c.readme)
        : h("div", { class: "placeholder" }, "This model has no README."),
    );
    if (files) fillFiles(); // add the params/task/tags badges now
  };

  const loadCard = async () => {
    if (cardFetched) return;
    cardFetched = true;
    try {
      fillCard(await API.modelInfoCard(provider, repo, revision));
    } catch {
      infoBox.className = "download-info-panel";
      infoBox.replaceChildren(h("div", { class: "placeholder" }, "Model page info unavailable."));
    }
  };

  const load = async () => {
    try {
      const [fs, fd] = await Promise.all([
        API.listProviderFiles(provider, repo, revision),
        API.folders().then((f) => f ?? []),
      ]);
      files = fs ?? [];
      folders = fd;
      if (files.length === 0) {
        filesBox.className = "placeholder";
        filesBox.replaceChildren(h("div", { class: "placeholder" }, "The provider lists no files at this revision."));
        return;
      }
      fillFiles();
      if (filesTab.style.display !== "none") void loadCard();
    } catch (e) {
      filesBox.className = "placeholder";
      filesBox.replaceChildren(
        h("div", { class: "placeholder" }, `Could not list ${repo}.`),
        h("div", { class: "muted", style: "font-size:0.75rem;word-break:break-all" }, String(e)),
        h("button", { class: "btn", style: "margin-top:8px", onclick: () => void load() }, "Retry"),
      );
      Toast(`Could not list ${repo}: ${e}`);
    }
  };

  void load();
}
