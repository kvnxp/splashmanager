import { h, copyToClipboard } from "../ui";
import { state, onStateChange, refreshStateNow, type SplashState } from "../state";
import { Badge, type BadgeTone } from "../components/badge";
import { Modal, openModal } from "../components/modal";
import { Toast } from "../components/toast";
import { editorModal } from "./profiles";
import { jobProgress, jobSpeed, openRepoDetail } from "./downloads";
import type { Profile } from "../mygo";
import { bytes, stageLabel, parseSizeValue, formatSizeValue, SIZE_UNITS, SIZE_UNIT_LABELS, TOKEN_UNITS, DURATION_UNITS, PIXEL_UNITS, tokenUnitTokens, durationUnitSeconds, sizeUnitBytes, pixelUnitPixels, parseTokenValue, parseDurationValue, parsePixelValue } from "../format";
import type { DownloadJob, EngineKind, Model, ModelCapsEntry, ModelInfo, MemoryMeta, ModelUpdate, ModelUpdateInfo, ProviderFile } from "../mygo";
import { API } from "../mygo";

// isDraft marks a DFlash2 draft (the same pattern the detail modal uses
// for draft candidates).
function isDraft(m: Model): boolean {
  return /dflash2|dflash|dspark|draft/i.test(m.id + " " + m.path);
}

// DraftKind is the speculative method a draft is for; mirrors draftKind in
// app/splash/engine_launch.go.
type DraftKind = "dflash2" | "dflash" | "dspark" | "other";
const DRAFT_KIND_LABELS: Record<DraftKind, string> = { dflash2: "DFlash2", dflash: "DFlash", dspark: "DSpark", other: "Other" };
function draftKindOf(pathOrID: string): DraftKind {
  const lower = pathOrID.toLowerCase();
  if (lower.includes("dflash2")) return "dflash2";
  if (lower.includes("dspark")) return "dspark";
  if (lower.includes("dflash")) return "dflash";
  return "other";
}

// capability icons: eye = vision, bolt = draft (speculative speed),
// layers = MTP draft. Shared by the list rows and the modal badges.
const CAP_ICONS: Record<string, string> = {
  eye: '<path d="M2.2 8s2.3-4 5.8-4 5.8 4 5.8 4-2.3 4-5.8 4S2.2 8 2.2 8Z"/><circle cx="8" cy="8" r="1.6"/>',
  bolt: '<path d="M8.9 1.7 3.2 9h3.3l-.7 5.3 6.1-7.6H8.4Z"/>',
  layers: '<path d="M8 2.2 14 5.4 8 8.6 2 5.4Z"/><path d="M2 8.6 8 11.8 14 8.6"/><path d="M2 11.8 8 15 14 11.8"/>',
};

// capIcon renders one bare icon chip (muted, tooltip = what it means).
function capIcon(name: string, title: string): HTMLElement {
  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  svg.setAttribute("viewBox", "0 0 16 16");
  svg.setAttribute("class", "cap-svg");
  svg.innerHTML = CAP_ICONS[name] ?? "";
  const w = h("span", { class: "muted", title, style: "display:inline-flex;align-items:center" }, svg);
  return w;
}

// formatBadge: the model kind at a glance — DFlash2 draft, MLX or GGUF.
function formatBadge(m: Model) {
  if (isDraft(m)) return Badge("draft", "neutral");
  if (m.format === "mlx") return Badge("MLX", "neutral");
  if (m.format === "gguf") return Badge("GGUF", "neutral");
  return null;
}

const ENGINE_LABELS: Record<string, string> = {
  "splash": "Splash",
  "mlx-serve": "MLX-serve",
  "llama-cpp": "llama.cpp",
};

function engineBadge(m: Model, preferred: Record<string, string>) {
  // While loading, show the actual attempt (including a fallback), not only
  // the configured preference. Otherwise the badge can describe the wrong
  // engine during a fallback.
  const kind = state.procModel === m.id && state.engineKind
    ? state.engineKind
    : preferred[m.id];
  const label = kind ? ENGINE_LABELS[kind] : undefined;
  return label ? Badge(label, "neutral") : null;
}

function servedBadge(m: Model) {
  // the managed process owns this model: trust it — the engine's /v1/models
  // id may not match the registry id, which would show a lying "not loaded"
  if (state.procModel === m.id) {
    if (state.procStatus === "ready") return Badge("loaded", "ok");
    return null; // starting/failed: the starting/failed badge covers it
  }
  // Splash offline: the served flag in SQLite is stale — hide the badge
  // instead of showing a wrong/stale "loaded" or an uninformative "unknown".
  if (!state.online) return null;
  const apiServed = state.models?.find((x: ModelInfo) => x.id === m.id)?.served ?? m.served;
  if (apiServed) return Badge("loaded", "ok");
  return Badge("not loaded", "neutral");
}

// serving includes the process's target model: while the engine is starting
// it is offline, so state.model (the engine's served state) is empty.
function servingOrLoading(m: Model): boolean {
  return state.model === m.id || state.procModel === m.id;
}

function procBadge(m: Model) {
  const serving = servingOrLoading(m);
  if (!serving) return null;
  switch (state.procStatus) {
    case "starting": return Badge("starting", "warn");
    case "failed": return Badge("failed", "error");
    default: return null;
  }
}

// errorModal shows a load failure as a modal (title, error detail, hint).
function errorModal(title: string, detail: string, hint?: string) {
  const body = h("div", {},
    h("pre", { class: "error-detail", style: "white-space:pre-wrap;font-size:0.78rem;margin:0 0 10px" }, detail),
    hint ? h("p", { class: "muted", style: "margin:0;font-size:0.75rem" }, hint) : null,
  );
  void Promise.resolve(Modal(title, body)).then(openModal);
}

// EngineChoice picks one engine (and llama.cpp runner) for a single load.
type EngineChoice = { kind: EngineKind; runner?: string; version?: string };

// confirmMissingFiles warns before a load skips configured files that are
// not on disk. Resolves true only when the user chooses to load without them.
function confirmMissingFiles(m: Model, missing: string[]): Promise<boolean> {
  return new Promise((resolve) => {
    const dlg = Modal(`Missing files — ${displayName(m)}`, h("div", {},
      h("p", { style: "margin:0 0 8px" }, "These configured files are not on disk. The load will skip them:"),
      h("pre", { class: "error-detail", style: "white-space:pre-wrap;font-size:0.78rem;margin:0 0 10px" }, missing.join("\n")),
      h("div", { class: "row", style: "justify-content:flex-end" },
        h("button", { class: "btn", onclick: () => { dlg.close(); resolve(false); } }, "Cancel"),
        h("button", { class: "btn btn-primary", onclick: () => { dlg.close(); resolve(true); } }, "Load without them"))));
    openModal(dlg);
  });
}

async function doLoad(m: Model, choice?: EngineChoice) {
  try {
    const missing = await API.missingLoadPaths(m.id).catch(() => [] as string[]);
    if (missing.length > 0 && !(await confirmMissingFiles(m, missing))) return;
    if (choice) await API.loadModelWith(m.id, choice.kind, choice.runner ?? "");
    else await API.loadModel(m.id);
    void refreshStateNow(); // don't wait up to 2 s for the next poll tick
    Toast(`Loading ${displayName(m)}…`);
    // watch the process directly: the poll events can miss a short-lived
    // "failed" state, and a launch or load error must always surface as a
    // modal. No time cap — big models load for minutes; the loop ends on
    // ready/failed/stopped.
    for (;;) {
      await new Promise((r) => setTimeout(r, 500));
      const st = await API.processStatus();
      const serving = await API.processServing();
      if (serving && serving !== m.id) return;
      if (st === "ready") return; // up and serving
      if (st === "failed") {
        const tail = (await API.processError()).trim() || "(no engine output)";
        errorModal(`Loading failed — ${displayName(m)}`, tail, "Full engine output is in Logs.");
        return;
      }
      if (st === "stopped") {
        // a failed attempt hands off through a brief stopped window; if an
        // error was recorded, this stop is that failure — not an unload
        const tail = (await API.processError()).trim();
        if (tail && serving === m.id) {
          errorModal(`Loading failed — ${displayName(m)}`, tail, "Full engine output is in Logs.");
        }
        return;
      }
    }
  } catch (e) {
    errorModal(`Load failed — ${displayName(m)}`, String(e), "Full engine output is in Logs.");
  }
}

async function doUnload(m?: Model) {
  try {
    if (m && state.engineKind === "mlx-serve") {
      const opts = await API.launchOptions().catch(() => ({}) as Record<string, string>);
      const limit = parseInt(opts.resident_models ?? "1", 10) || 1;
      if (limit > 1) {
        await API.unloadResidentModel(m.id);
      } else {
        await API.unloadModel();
      }
    } else {
      await API.unloadModel();
    }
    void refreshStateNow(); // don't wait up to 2 s for the next poll tick
    Toast("Unloaded");
  } catch (e) {
    Toast(`Unload failed: ${e}`);
  }
}


// models with provider updates
const modelUpdates = new Map<string, ModelUpdate>();

// updateCounts buckets modelUpdates by kind tab (recomputed in
// syncModelUpdates); the sidebar badge listens to the total.
const updateCounts = new Map<string, number>();
let updateCountListener: ((total: number) => void) | null = null;
export function setModelUpdateCountListener(cb: ((total: number) => void) | null): void {
  updateCountListener = cb;
  if (cb) cb(modelUpdates.size);
}
function notifyUpdateCount(): void {
  updateCountListener?.(modelUpdates.size);
}
// applyModelCheckResults replaces the map from a check response
// (the Check button and the app startup check share this).
export function applyModelCheckResults(updates: ModelUpdate[]): void {
  modelUpdates.clear();
  for (const u of updates) if (u.available) modelUpdates.set(u.id, u);
  notifyUpdateCount();
}

// rowJobs is the latest downloads snapshot, fetched by the list
// render itself (rows must not depend on another view's poll)
let rowJobs: DownloadJob[] = [];

// jobForModel finds the download job writing a model's folder (the
// backend matches finished jobs to models by downloadDir() = the
// library folder + repo, which is exactly the model path here)
function jobForModel(m: Model): DownloadJob | undefined {
  const jobs = rowJobs.length > 0 ? rowJobs : (state.downloads ?? []);
  const dest = (j: DownloadJob) => `${j.dest_folder.replace(/\/+$/, "")}/${j.repo}`;
  const repo = repoOf(m);
  return jobs.find((j) => dest(j) === m.path) ?? (repo ? jobs.find((j) => j.repo === repo) : undefined);
}

// syncModelUpdates reconciles the in-memory update map with the
// registry: seed entries from persisted update_available flags (so
// the badge survives restarts), and drop entries whose download has
// finished at the checked revision (the backend already stamped the
// new revision and cleared the flag on completion)
function syncModelUpdates(models: Model[]) {
  for (const m of models) {
    if (m.update_available && !modelUpdates.has(m.id)) {
      const repo = repoOf(m);
      if (repo) {
        modelUpdates.set(m.id, {
          id: m.id,
          provider: m.provider === "modelscope" ? "modelscope" : "huggingface",
          repo,
          revision: "",
          current_revision: m.revision ?? "",
          available: true,
        });
      }
    }
  }
  for (const [id, u] of [...modelUpdates]) {
    const m = models.find((x) => x.id === id);
    if (!m) continue;
    // completion stamps a fresh revision in the registry — that is
    // the ground truth (a done job at the checked revision also
    // counts, covering stamp lag)
    const restamped = !!m.revision && m.revision !== u.current_revision && (!u.revision || m.revision === u.revision);
    const j = jobForModel(m);
    const jobDone = !!j && j.status === "done" && (!u.revision || !j.revision || u.revision === j.revision);
    if (restamped || jobDone) {
      modelUpdates.delete(id);
    }
  }
  updateCounts.clear();
  for (const id of modelUpdates.keys()) {
    const m = models.find((x) => x.id === id);
    if (!m) continue;
    const k = kindOf(m);
    updateCounts.set(k, (updateCounts.get(k) ?? 0) + 1);
    if (k === "mlx" || k === "gguf") updateCounts.set("mlxgguf", (updateCounts.get("mlxgguf") ?? 0) + 1);
    updateCounts.set("all", (updateCounts.get("all") ?? 0) + 1);
  }
  notifyUpdateCount();
}

function quantToken(m: Model): string {
  const quant = (m.quant || "").toUpperCase();
  const quantMatch = quant.match(/IQ[0-9]+_[A-Z0-9]+|Q[0-9]+(?:_[A-Z0-9]+)+|BF16|F16|F32|Q[0-9]+/);
  if (quantMatch?.[0]) return quantMatch[0];
  const name = `${m.id} ${m.path}`.toUpperCase();
  const match = name.match(/(?:^|[-_.])(IQ[0-9]+_[A-Z0-9]+|Q[0-9]+(?:_[A-Z0-9]+)+|BF16|F16|F32|Q[0-9]+)(?:$|[-_.])/);
  return match?.[1] ?? "";
}

function updateWeightPaths(m: Model, files: ProviderFile[]): string[] {
  if (m.format === "gguf") {
    const quant = quantToken(m);
    const selected = quant
      ? files.filter((f) => /\.(gguf)$/i.test(f.Path) &&
          f.Path.toUpperCase().includes(quant))
      : [];
    const aux = files.filter((f) => !/\.(gguf)$/i.test(f.Path));
    return [...selected.map((f) => f.Path), ...aux.map((f) => f.Path)];
  }
  // MLX/safetensors: keep the repo family and quant family, exclude sibling
  // quant packs. Without a token, select auxiliary files and the first pack.
  const quant = quantToken(m);
  if (quant) {
    const selected = files.filter((f) => /\.(safetensors)$/i.test(f.Path) &&
      f.Path.toUpperCase().includes(quant));
    if (selected.length > 0) {
      const aux = files.filter((f) => !/\.(safetensors)$/i.test(f.Path));
      return [...selected.map((f) => f.Path), ...aux.map((f) => f.Path)];
    }
  }
  const aux = files.filter((f) => !/\.(safetensors)$/i.test(f.Path));
  return aux.map((f) => f.Path);
}

async function updateModel(m: Model, btn?: HTMLButtonElement) {
  const u = modelUpdates.get(m.id);
  if (!u) return;
  if (btn) {
    btn.disabled = true;
    btn.textContent = "Loading…";
  }
  try {
    if (!u.repo) throw new Error("provider repo unavailable");
    const info = await API.modelUpdateInfo(m.id).catch(() => null);
    if (info && info.repo) {
      openUpdateModal(m, info);
      return;
    }
    openRepoDetail(u.provider === "modelscope" ? "modelscope" : "hf", u.repo, u.revision || "main", quantToken(m));
  } catch (e) {
    Toast(`Update failed: ${e}`);
  } finally {
    if (btn) {
      btn.disabled = false;
      btn.textContent = "Update";
    }
  }
}

// openUpdateModal confirms a pending update with the full picture: the
// current and new revision OIDs, what will change on disk, and the
// commits between them (Changelog tab). Confirming continues into the
// repo file picker at the new revision, as before.
function openUpdateModal(m: Model, info: ModelUpdateInfo) {
  const u = modelUpdates.get(m.id);
  const fmtDay = (ms: number) =>
    new Date(ms).toLocaleDateString(undefined, { month: "short", day: "numeric", year: "numeric" });
  const shortOID = (s?: string) => (s ? `${s.slice(0, 12)}…` : "not recorded");
  const oidCell = (s?: string) => {
    const el = h("span", {}, shortOID(s));
    if (s) el.title = s;
    return el;
  };
  const sameRev = !!info.current_revision && info.current_revision === info.new_revision;
  if (sameRev) {
    modelUpdates.delete(m.id);
    void API.clearModelUpdate(m.id).catch(() => {});
  }
  const counts = { added: 0, modified: 0, removed: 0 };
  for (const f of info.files ?? []) {
    if (f.change === "added") counts.added++;
    else if (f.change === "modified") counts.modified++;
    else if (f.change === "removed") counts.removed++;
  }
  const rows: HTMLElement[] = [
    h("dt", {}, "Repo"), h("dd", {}, info.repo),
    h("dt", {}, "Current OID"), h("dd", {}, oidCell(info.current_revision)),
  ];
  if (info.downloaded_ms) rows.push(h("dt", {}, "Downloaded"), h("dd", {}, fmtDay(info.downloaded_ms)));
  const servedNow = state.online && (state.models?.find((x: ModelInfo) => x.id === m.id)?.served ?? m.served);
  if (servedNow && !sameRev) {
    rows.push(h("dt", {}, "Loaded"), h("dd", {}, "Restart the model after updating to apply the new files"));
  }
  rows.push(h("dt", {}, "New OID"), h("dd", {}, oidCell(info.new_revision)));
  if (info.new_date_ms) rows.push(h("dt", {}, "Revision date"), h("dd", {}, fmtDay(info.new_date_ms)));
  if (sameRev) {
    rows.push(h("dt", {}, "Status"), h("dd", {}, "Already at the latest revision"));
  } else if (info.diff_available) {
    const parts = [
      counts.added ? `${counts.added} added` : "",
      counts.modified ? `${counts.modified} modified` : "",
      counts.removed ? `${counts.removed} removed` : "",
    ].filter(Boolean);
    rows.push(
      h("dt", {}, "Will update"),
      h("dd", {}, `${parts.join(" · ") || "no file changes"} — ${bytes(info.download_bytes)} to download`),
    );
  } else {
    rows.push(h("dt", {}, "New revision"), h("dd", {}, `${info.new_files} files · ${bytes(info.new_bytes)}`));
  }
  const gridEl = h("div", { class: "detail-grid" }, ...rows);
  const removeBox = h("input", { type: "checkbox" }) as HTMLInputElement;
  const detailsEl = h("div", {},
    gridEl,
    info.diff_available && info.files?.length
      ? h("div", { class: "mono", style: "font-size:0.78rem;max-height:180px;overflow:auto;margin-top:10px" },
          ...(info.files ?? []).map((f) =>
            h("div", { class: f.change === "removed" ? "muted" : undefined },
              f.change === "added" ? `+ ${f.path} (${bytes(f.size ?? 0)})`
                : f.change === "removed" ? `− ${f.path} (${bytes(f.old_size ?? 0)})`
                : `~ ${f.path} (${bytes(f.old_size ?? 0)} → ${bytes(f.size ?? 0)})`)))
      : null,
    counts.removed > 0
      ? h("label", { class: "row", style: "margin-top:10px;gap:8px;align-items:center" },
          removeBox,
          `Also remove ${counts.removed} obsolete file${counts.removed === 1 ? "" : "s"} after updating`)
      : null,
    !info.diff_available && !sameRev
      ? h("p", { class: "muted", style: "margin-top:10px" }, "Current revision not recorded, so the exact file diff is unavailable — the file picker will show the new revision's files.")
      : null,
  );
  const commits = info.commits ?? [];
  const changelogEl = h("div", {},
    h("p", { class: "muted" }, info.bounded
      ? `Commits since ${shortOID(info.current_revision)}`
      : "Recent commits"),
    commits.length
      ? h("div", { style: "display:grid;gap:4px;margin-top:8px" },
          ...commits.map((c) => h("div", {},
            h("span", { class: "muted" }, c.date_ms ? `${fmtDay(c.date_ms)} · ` : ""),
            c.title || "(no title)",
            h("span", { class: "muted" }, ` (${shortOID(c.oid)})`))))
      : h("p", { class: "muted" }, "No commit history available for this update."),
  );
  let tab: "details" | "changelog" = "details";
  const detailsBtn = h("button", { class: "tab", role: "tab", "aria-selected": "true", onclick: () => { tab = "details"; paint(); } }, "Details");
  const changelogBtn = h("button", { class: "tab", role: "tab", "aria-selected": "false", onclick: () => { tab = "changelog"; paint(); } },
    commits.length ? `Changelog (${commits.length})` : "Changelog");
  function paint() {
    detailsBtn.setAttribute("aria-selected", String(tab === "details"));
    changelogBtn.setAttribute("aria-selected", String(tab === "changelog"));
    detailsEl.style.display = tab === "details" ? "" : "none";
    changelogEl.style.display = tab === "changelog" ? "" : "none";
  }
  const updateBtn = sameRev ? null : h("button", { class: "btn btn-primary", onclick: () => {
    dlg.close();
    const rp = removeBox.checked ? (info.files ?? []).filter((f) => f.change === "removed").map((f) => f.path) : undefined;
    openRepoDetail(u?.provider === "modelscope" ? "modelscope" : "hf", u?.repo ?? info.repo, u?.revision || info.new_revision || "main", quantToken(m), { removePaths: rp });
  } }, "Update") as HTMLButtonElement;
  const unloadBtn = servedNow && !sameRev ? h("button", { class: "btn", onclick: async (e: MouseEvent) => {
    const b = e.currentTarget as HTMLButtonElement;
    b.disabled = true;
    await doUnload(m);
    b.disabled = false;
  } }, "Unload first") : null;
  const dlg = Modal(`Update — ${displayName(m)}`, h("div", { class: "modal-col" },
    h("div", { class: "tabs", role: "tablist" }, detailsBtn, changelogBtn),
    detailsEl,
    changelogEl,
    h("div", { class: "row", style: "justify-content:flex-end;margin-top:14px" },
      unloadBtn,
      h("button", { class: "btn", onclick: () => dlg.close() }, "Cancel"),
      updateBtn)));
  openModal(dlg);
  // free-disk guard: the fetch lands after open; too little space
  // for this update blocks the Update button
  void API.freeSpace(m.path).then((free) => {
    if (!gridEl.isConnected) return;
    const need = info.download_bytes ?? 0;
    const low = need > 0 && free < need;
    gridEl.append(
      h("dt", {}, "Free disk"),
      h("dd", low ? { style: "color:var(--error)" } : {}, low ? `${bytes(free)} — not enough (${bytes(need)} needed)` : bytes(free)));
    if (low && updateBtn) {
      updateBtn.disabled = true;
      updateBtn.title = "Not enough free disk space";
    }
  }).catch(() => {});
}

// Load/Unload action for the row — sits next to the served badge.
function trashIcon() {
  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  svg.setAttribute("viewBox", "0 0 16 16");
  svg.setAttribute("class", "btn-svg");
  svg.innerHTML = '<path d="M3 4.5h10M6.5 4.5V3h3v1.5M4.5 4.5l.5 8a1 1 0 0 0 1 .9h4a1 1 0 0 0 1-.9l.5-8"/><path d="M6.8 7v3.5M9.2 7v3.5"/>';
  return svg;
}

// engineWizard asks for an engine kind (the ones this model's format can
// run), then lists the installed builds of that kind. allowAuto adds an
// "Auto · default" choice (null) for the model's saved engine.
async function engineWizard(m: Model, allowAuto: boolean, title: string, onPick: (c: EngineChoice | null) => void) {
  const kinds: EngineKind[] = m.format === "gguf" ? ["llama-cpp", "splash", "mlx-serve"] : ["splash", "mlx-serve"];
  const body = h("div", {});
  const modal: { close: () => void } = { close: () => {} };
  const pick = (c: EngineChoice | null) => {
    modal.close();
    onPick(c);
  };
  const back = () => showKinds();
  const showKinds = () => {
    const rows: HTMLElement[] = kinds.map((k) =>
      h("div", { class: "model-row" },
        h("div", { class: "model-main" }, h("div", { class: "model-name" }, ENGINE_LABELS[k] ?? k)),
        h("button", { class: "btn btn-primary", onclick: () => { void showInstalled(k); } }, "Choose")));
    if (allowAuto) {
      rows.push(h("div", { class: "model-row" },
        h("div", { class: "model-main" }, h("div", { class: "model-name" }, "Auto · default")),
        h("button", { class: "btn", onclick: () => pick(null) }, "Use default")));
    }
    body.replaceChildren(h("p", { class: "muted", style: "margin:0 0 8px" }, "Which engine?"), ...rows);
  };
  const showInstalled = async (k: EngineKind) => {
    const [installed, custom] = await Promise.all([
      API.installedEnginesFor(k).catch(() => []),
      k === "llama-cpp" ? API.customLlamaRunners().catch(() => []) : Promise.resolve([]),
    ]);
    // the default row pins nothing: the model follows the app's default build
    // (and its updates); only other llama.cpp builds are pinned to a version
    const current = (installed ?? []).find((e) => e.current);
    const rows: HTMLElement[] = [];
    if (current) {
      rows.push(h("div", { class: "model-row" },
        h("div", { class: "model-main" }, h("div", { class: "model-name" }, `Default (${current.version})`)),
        h("button", { class: "btn btn-primary", onclick: () => pick({ kind: k, version: current.version }) }, "Use default")));
    }
    if (k === "llama-cpp") {
      for (const e of installed ?? []) {
        if (e.current) continue;
        rows.push(h("div", { class: "model-row" },
          h("div", { class: "model-main" }, h("div", { class: "model-name" }, e.version)),
          h("button", { class: "btn btn-primary", onclick: () => pick({ kind: k, runner: `official:${e.version}`, version: e.version }) }, "Use")));
      }
    }
    if (k === "llama-cpp") {
      for (const r of custom) {
        rows.push(h("div", { class: "model-row" },
          h("div", { class: "model-main" }, h("div", { class: "model-name" }, `${r.tag} · custom`)),
          h("button", { class: "btn btn-primary", onclick: () => pick({ kind: k, runner: r.id }) }, "Use")));
      }
    }
    if (rows.length === 0) rows.push(h("div", { class: "muted", style: "padding:6px 0" }, `No ${ENGINE_LABELS[k] ?? k} installed — install it in Settings → Engine.`));
    body.replaceChildren(
      h("button", { class: "btn", style: "margin-bottom:8px", onclick: back }, "‹ Back"),
      h("div", { class: "settings-card" }, ...rows));
  };
  const built = Modal(title, body, { wide: true });
  modal.close = built.close;
  showKinds();
  return built;
}

function rowActions(m: Model, refresh: () => void): HTMLElement {
  const served = state.online && (state.models?.find((x: ModelInfo) => x.id === m.id)?.served ?? m.served);
  const serving = servingOrLoading(m);
  const actions = h("div", { class: "model-actions" });
  // a download writing this model shows its progress in the row
  // (Load/Update/Delete pause until it settles)
  const job = jobForModel(m);
  if (job && (job.status === "downloading" || job.status === "queued" || job.status === "paused")) {
    const { done, total } = jobProgress(job);
    const pctv = total > 0 ? Math.min(100, Math.round((done / total) * 100)) : null;
    const label = job.status === "paused" ? "Paused" : job.status === "queued" ? "Queued" : modelUpdates.has(m.id) ? "Updating" : "Downloading";
    const speed = jobSpeed(job);
    const detail = total > 0 ? `${bytes(done)} / ${bytes(total)}${pctv !== null ? ` · ${pctv}%` : ""}` : "";
    actions.append(h("span", { class: `pulse-dot${job.status === "paused" ? " paused" : ""}`, "aria-hidden": "true" }));
    actions.append(h("span", { class: "muted", style: "font-size:0.75rem;white-space:nowrap" },
      `${label}${detail ? ` · ${detail}` : ""}${speed > 0 ? ` · ${bytes(speed)}/s` : ""}`));
    if (job.status === "downloading") {
      actions.append(h("button", { class: "btn", onclick: async (e: MouseEvent) => { e.stopPropagation(); await API.pauseDownload(job.id).catch(() => {}); refresh(); } }, "Pause"));
    }
    if (job.status === "paused") {
      actions.append(h("button", { class: "btn", onclick: async (e: MouseEvent) => { e.stopPropagation(); await API.resumeDownload(job.id).catch(() => {}); refresh(); } }, "Resume"));
    }
    actions.append(h("button", { class: "btn btn-danger", onclick: async (e: MouseEvent) => { e.stopPropagation(); await API.cancelDownload(job.id).catch(() => {}); refresh(); } }, "Cancel"));
    return actions;
  }
  // Disabling and failures: keep the button clickable so the user can retry.
  const starting = serving && state.procStatus === "starting";
  if (starting) {
    // live progress from the engine's own log lines
    const p = state.loadProgress;
    const pct = p && p.steps > 0 ? Math.round((p.step / p.steps) * 100) : null;
    const bar = h("div", { class: "progress", style: "width:120px", "aria-label": "Load progress" },
      h("div", { class: `progress-bar${pct === null ? " indeterminate" : ""}`, style: pct !== null ? `width:${pct}%` : undefined }));
    const pctLabel = pct !== null ? ` ${pct}%` : "";
    actions.append(h("span", { class: "muted", style: "font-size:0.75rem" }, `${stageLabel(p?.stage ?? "starting")}…${pctLabel}`));
    actions.append(bar);
    actions.append(h("button", { class: "btn btn-danger", "aria-label": "Cancel load", onclick: (e: MouseEvent) => { e.stopPropagation(); void doUnload(m); } }, "Cancel"));
    return actions;
  }
  // Unload while the managed process serves it too: the engine's served
  // flag in /v1/models may not match the registry id.
  if (served || (serving && state.procStatus === "ready")) {
    actions.append(h("button", { class: "btn btn-danger", "aria-label": `Unload ${m.id}`, onclick: (e: MouseEvent) => { e.stopPropagation(); void doUnload(m); } }, "Unload"));
    return actions;
  }
  const failed = serving && state.procStatus === "failed";
  actions.append(h("button", { class: "btn btn-primary", "aria-label": `Load ${m.id}`, onclick: (e: MouseEvent) => { e.stopPropagation(); void doLoad(m); } }, failed ? "Retry" : "Load"));
  if (modelUpdates.has(m.id)) {
    actions.append(h("button", { class: "btn", "aria-label": `Update ${m.id}`, onclick: (e: MouseEvent) => { e.stopPropagation(); void updateModel(m, e.currentTarget as HTMLButtonElement); } }, "Update"));
  }
  actions.append(h("button", { class: "btn", title: `Delete ${m.id}`, "aria-label": `Delete ${m.id}`, onclick: (e: MouseEvent) => { e.stopPropagation(); void confirmDelete(m, refresh); } }, trashIcon()));
  return actions;
}

// confirmDelete shows the delete confirmation; on confirm it calls the API
// and refreshes the list (the registry refresh drops the row once deleted).
async function confirmDelete(m: Model, refresh: () => void) {
  const body = h("div", {},
    h("p", { style: "margin:0 0 8px" }, `Delete "${displayName(m)}" permanently?`),
    h("p", { class: "muted", style: "margin:0 0 10px" }, `Files: ${m.path} · ${bytes(m.size)}`),
    h("div", { class: "row", style: "justify-content:flex-end" },
      h("button", { class: "btn", onclick: () => { void m2.close(); } }, "Cancel"),
      h("button", { class: "btn btn-danger", onclick: async () => {
        try {
          await API.deleteModel(m.id);
          Toast("Deleted");
          m2.close();
          refresh();
        } catch (e) { alert(String(e)); }
      } }, "Delete"),
    ),
  );
  const m2 = Modal(`Delete ${displayName(m)}`, body);
  void openModal(m2);
}

const KINDS = [
  { id: "all", label: "All" },
  { id: "mlxgguf", label: "MLX/GGUF" },
  { id: "mlx", label: "MLX" },
  { id: "gguf", label: "GGUF" },
  { id: "draft", label: "DRAFT" },
] as const;
type KindID = (typeof KINDS)[number]["id"];

// kindOf buckets a model for the filter chips; a draft is its own category
// (a draft is usually also MLX, but the MLX chip should exclude it).
function kindOf(m: Model): KindID {
  if (isDraft(m)) return "draft";
  if (m.format === "gguf") return "gguf";
  if (m.format === "mlx") return "mlx";
  return "all";
}

export function ModelsView(): HTMLElement {
  const list = h("div", { class: "model-list" });
  let kind: KindID = "mlxgguf";

  const search = h("input", { class: "input", type: "search", placeholder: "Search models…", "aria-label": "Search models" }) as HTMLInputElement;
  const kindBtns = KINDS.map((k) =>
    h("button", { class: "tab", role: "tab", "aria-selected": "false", onclick: () => { kind = k.id; setKinds(); void render(); } }, k.label));
  const setKinds = () => {
    KINDS.forEach((k, i) => {
      const b = kindBtns[i];
      if (!b) return; // parallel arrays: same length
      b.classList.toggle("tab-active", k.id === kind);
      b.setAttribute("aria-selected", String(k.id === kind));
    });
  };
  // kind-tab labels carry their update count: "DRAFT (1)" so an
  // update hiding in another bucket is findable at a glance
  const paintKindLabels = () => {
    KINDS.forEach((k, i) => {
      const b = kindBtns[i];
      if (!b) return;
      const n = updateCounts.get(k.id) ?? 0;
      b.textContent = n > 0 ? `${k.label} (${n})` : k.label;
    });
  };

  const matches = (m: Model) => {
    if (kind === "mlxgguf") {
      if (isDraft(m)) return false; // MLX/GGUF = the real models; drafts excluded
    } else if (kind !== "all" && kindOf(m) !== kind) {
      return false;
    }
    const q = search.value.trim().toLowerCase();
    if (!q) return true;
    return `${m.id} ${m.family ?? ""} ${m.quant ?? ""}`.toLowerCase().includes(q);
  };

  const checkBtn = h("button", { class: "btn", onclick: async () => {
    checkBtn.disabled = true;
    checkBtn.textContent = "Checking for updates…";
    try {
      const updates = await API.checkModelUpdates();
      applyModelCheckResults(updates);
      Toast(updates.length ? `${modelUpdates.size} update(s) available` : "No provider-backed models found");
      render();
    } catch (e) {
      Toast(`Update check failed: ${e}`);
    } finally {
      checkBtn.disabled = false;
      checkBtn.textContent = "Check for updates";
    }
  } }, "Check for updates") as HTMLButtonElement;

  const root = h(
    "section",
    { class: "view" },
    h(
      "header",
      { class: "view-header" },
      h("h1", {}, "Models"),
      h(
        "div",
        { class: "view-header-right" },
        h("button", { class: "btn", onclick: async () => { await API.scanAll(); render(); } }, "Rescan"),
        checkBtn,
        h("button", { class: "btn", title: "Model folders", "aria-label": "Model folders", onclick: () => openModal(foldersModal(refresh)) },
          (() => {
            const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
            svg.setAttribute("viewBox", "0 0 16 16");
            svg.setAttribute("class", "btn-svg");
            svg.innerHTML = '<path d="M2 4.5v7A1.5 1.5 0 0 0 3.5 13h9A1.5 1.5 0 0 0 14 11.5v-7A1.5 1.5 0 0 0 12.5 3h-6L5.8 4.6H3.5A1.5 1.5 0 0 0 2 6Z" fill="none" stroke="currentColor" stroke-width="1.2"/><circle cx="8" cy="8.2" r="2" fill="none" stroke="currentColor" stroke-width="1.2"/>';
            return svg;
          })(),
        ),
      ),
    ),
    h("div", { class: "model-toolbar" },
      search,
      h("div", { class: "tabs", role: "tablist" }, ...kindBtns),
    ),
    list,
  );

  const render = async () => {
    const [all, capsMap, engineKinds, jobs] = await Promise.all([
      API.knownModels(),
      API.modelCapsBatch().catch(() => ({}) as Record<string, ModelCapsEntry>),
      API.modelEngines().catch(() => ({} as Record<string, string>)),
      API.downloads().catch(() => [] as DownloadJob[]),
    ]);
    rowJobs = jobs ?? [];
    syncModelUpdates(all ?? []);
    paintKindLabels();
    if ((all ?? []).length === 0) {
      list.replaceChildren(h("div", { class: "placeholder" }, "No models. Click the folder button (top right) to add a folder of models, then Rescan."));
      return;
    }
    const models = (all ?? []).filter(matches);
    if (models.length === 0) {
      list.replaceChildren(h("div", { class: "placeholder" }, "No models match the current filter or search."));
      return;
    }
    list.replaceChildren(
      ...models.map((m) => {
        const job = jobForModel(m);
        const active = job && (job.status === "downloading" || job.status === "queued" || job.status === "paused") ? job : undefined;
        const prog = active ? jobProgress(active) : { done: 0, total: 0 };
        const pct = active && prog.total > 0 ? Math.min(100, Math.round((prog.done / prog.total) * 100)) : null;
        return h(
          "div",
          {
            class: `model-row${active ? " model-row-job" : ""}`, role: "button", tabIndex: 0,
            onclick: () => { void detailModal(m).then(openModal); },
            onkeydown: (e: KeyboardEvent) => {
              if (e.key === "Enter" || e.key === " ") { e.preventDefault(); void detailModal(m).then(openModal); }
            },
          },
          h("div", { class: "model-main" },
            (() => {
              const c = capsMap?.[m.id];
              // display name: <provider>/<modelname> derived from the path,
              // falling back to the registry id when no parent folder exists
              const displayName = repoOf(m) ?? m.id;
              const icons = h("div", { class: "model-name", style: "display:flex;align-items:center;gap:4px;min-width:0" },
                h("span", { style: "overflow:hidden;text-overflow:ellipsis;white-space:nowrap" }, displayName));
              if (c?.vision) icons.append(capIcon("eye", "vision"));
              // a model that IS a draft never drafts — no bolt for itself
              if (c?.draft && !isDraft(m)) {
                icons.append(capIcon(/dflash2|mtp/i.test(c.draft) ? "layers" : "bolt", `draft: ${c.draft.split("/").pop()}`));
              }
              if (modelUpdates.has(m.id)) {
                icons.append(h("span", { class: "badge badge-warn", title: "Update available" }, "update"));
              }
              return icons;
            })(),
            h("div", { class: "model-sub muted" }, `${m.family || "unknown family"} · ${m.quant || "—"}`)),
          formatBadge(m),
            engineBadge(m, engineKinds),
          h("div", { class: "model-side muted" }, bytes(m.size)),
          servedBadge(m),
          procBadge(m),
          rowActions(m, refresh),
          active
            ? h("div", { class: "row-progress", role: "progressbar", "aria-label": "Download progress", "aria-valuemin": "0", "aria-valuemax": "100", "aria-valuenow": pct ?? undefined },
                h("div", { class: `row-progress-bar${pct === null ? " indeterminate" : ""}${active.status === "paused" ? " paused" : ""}`, style: pct !== null ? `width:${pct}%` : undefined }))
            : null,
        );
      }),
    );
  };

  const refresh = () => { void render(); };
  search.oninput = refresh;
  setKinds();
  onStateChange(refresh);
  void render();
  return root;
}

// ---- folders modal (subtask 5) ----

function foldersModal(onChange?: () => void) {
  const list = h("div", { class: "folder-list" });
  const input = h("input", { class: "input", placeholder: "/path/to/models", type: "text" }) as HTMLInputElement;

  const render = async () => {
    const fs = (await API.folders()) ?? [];
    list.replaceChildren(
      ...(fs.length === 0 ? [h("div", { class: "muted", style: "padding:8px 0" }, "No folders yet.")] : fs.map((f) =>
        h(
          "div",
          { class: "model-row" },
          h("div", { class: "model-main" }, h("div", { class: "model-name" }, f.path), f.default ? h("div", { class: "model-sub muted" }, "default") : null),
          !f.default ? h("button", { class: "btn", onclick: async () => { await API.setDefaultFolder(f.id); render(); } }, "Make default") : null,
          h("button", { class: "btn btn-danger", onclick: async () => {
            try { await API.removeFolder(f.id); } catch (e) { alert(String(e)); }
            render();
            onChange?.();
          } }, "Remove"),
        ),
      )),
    );
  };

  const body = h(
    "div",
    {},
    h("div", { class: "row" }, input, h("button", { class: "btn", onclick: async () => {
      const p = input.value.trim();
      if (!p) return;
      try {
        Toast(await API.addFolder(p));
        input.value = "";
        render();
        onChange?.();
      } catch (e) {
        alert(String(e));
      }
    } }, "Add"), h("button", { class: "btn", onclick: async () => {
      try {
        const p = await API.pickFolder();
        if (!p) return;
        Toast(await API.addFolder(p));
        render();
        onChange?.();
      } catch (e) { alert(String(e)); }
    } }, "Browse…")),
    list,
    h("p", { class: "muted", style: "margin-top:10px" }, "Each folder is scanned for MLX models (config.json) and GGUF files, including HF split shards."),
  );

  void render();
  return Modal("Model folders", body, { wide: true });
}

// detail modal (subtask 6): details + per-model serve overrides.

type Choice = { label: string; value: string };

// Value+unit size input for Custom sizes (27 + GB → "27G"): an amount box
// and a unit select (labels B/KB/MB/GB/TB; values stay B/K/M/G/T). toBytes
// emits exact bytes instead (Settings launch options store byte counts);
// unit B always emits bytes.
export function sizeInput(saved: string, onchange?: () => void, toBytes = false): { input: HTMLElement; read: () => string } {
  const { amount, unit } = parseSizeValue(saved);
  const amountInput = h("input", { class: "input", type: "text", inputmode: "decimal", style: "flex:1;min-width:0", placeholder: "27", value: amount }) as HTMLInputElement;
  const unitSel = h("select", { class: "select", style: "width:auto" },
    ...SIZE_UNITS.map((u) => h("option", { value: u }, SIZE_UNIT_LABELS[u]))) as HTMLSelectElement;
  unitSel.value = unit;
  amountInput.onchange = () => onchange?.();
  unitSel.onchange = () => onchange?.();
  const row = h("div", { class: "scaled-row" }, amountInput, unitSel);
  return { input: row, read: () => formatSizeValue(amountInput.value.trim(), unitSel.value, toBytes) };
}

// Same value+unit pattern for the other Custom kinds: token counts
// ("" / K / M, stored exact) and durations (s / m / h, stored seconds).
// `factor` converts an amount in the selected unit into the stored unit
// (1 token, 1 second, or 1 MiB), so one builder serves all three kinds.
function scaledInput(
  saved: string,
  units: readonly string[],
  parse: (v: string) => { amount: string; unit: string },
  factor: (unit: string) => number,
  onchange?: () => void,
  labels?: Record<string, string>,
): { input: HTMLElement; read: () => string } {
  const { amount, unit } = parse(saved);
  const amountInput = h("input", { class: "input", type: "text", inputmode: "decimal", style: "flex:1;min-width:0", placeholder: "128", value: amount }) as HTMLInputElement;
  const unitSel = h("select", { class: "select", style: "width:auto" },
    ...units.map((u) => h("option", { value: u }, labels?.[u] ?? (u === "" ? "tokens" : u)))) as HTMLSelectElement;
  unitSel.value = unit;
  amountInput.onchange = () => onchange?.();
  unitSel.onchange = () => onchange?.();
  const row = h("div", { class: "scaled-row" }, amountInput, unitSel);
  return {
    input: row,
    read: () => {
      const n = Number(amountInput.value.trim());
      if (!Number.isFinite(n) || n <= 0) return "";
      return String(Math.round(n * factor(unitSel.value)));
    },
  };
}

function tokenInput(saved: string, onchange?: () => void): { input: HTMLElement; read: () => string } {
  return scaledInput(saved, TOKEN_UNITS, (v) => parseTokenValue(v), (u) => tokenUnitTokens(u), onchange);
}

function durationInput(saved: string, onchange?: () => void): { input: HTMLElement; read: () => string } {
  return scaledInput(saved, DURATION_UNITS, (v) => parseDurationValue(v), (u) => durationUnitSeconds(u), onchange);
}

export function pixelInput(saved: string, onchange?: () => void): { input: HTMLElement; read: () => string } {
  return scaledInput(saved, PIXEL_UNITS, (v) => parsePixelValue(v), (u) => pixelUnitPixels(u), onchange);
}

// MiB counts (--cache-ram, --fit-target): value+unit storing MiB. The
// stored value is already in MiB, so parse it as a plain count in unit B
// (4096 opens as 4096 MiB) and B converts ×1; KB/MB/GB/TB are byte units
// (4 GB → 4096 MiB). Labels spell out the unit meaning per the tooltip.
function mibInput(saved: string, onchange?: () => void): { input: HTMLElement; read: () => string } {
  return scaledInput(saved, SIZE_UNITS, (v) => {
    const n = Number(String(v ?? "").trim());
    return Number.isFinite(n) && n > 0 ? { amount: String(v).trim(), unit: "B" } : { amount: "", unit: "B" };
  }, (u) => (u === "B" ? 1 : sizeUnitBytes(u) / 1048576), onchange, SIZE_UNIT_LABELS);
}

// paintChoiceCustom enables the custom controls only while
// "Custom…" is selected — columns 2-3 of the choice row stay
// visible (dimmed) under a preset instead of appearing/disappearing.
export function paintChoiceCustom(sel: HTMLSelectElement, customEl: HTMLElement, focus = false): void {
  const on = sel.value === "__custom";
  const fields = customEl instanceof HTMLInputElement || customEl instanceof HTMLSelectElement
    ? [customEl]
    : [...customEl.querySelectorAll("input, select")];
  for (const f of fields) (f as HTMLInputElement).disabled = !on;
  customEl.classList.toggle("choice-custom-off", !on);
  if (on && focus) (customEl instanceof HTMLInputElement ? customEl : customEl.querySelector("input"))?.focus();
}

// Dropdown with standard presets plus a "Custom…" option that reveals a
// free-text input — the official choice pattern (app-ui.md). defaultLabel
// names the engine default in the first (omit-flag) option, e.g.
// "After 10 minutes · Default". onchange fires on both the select and the
// custom input (change event, so typing does not save per keystroke) — the
// model modal uses it for auto-save. opts.size swaps the free-text custom
// for a value+unit size input (opts.sizeBytes stores exact bytes);
// opts.tokens / opts.duration / opts.mib swap in the matching value+unit
// input storing exact tokens / seconds / MiB.
function choiceField(saved: unknown, choices: Choice[], placeholder: string, allowDefault: boolean, defaultLabel?: string, onchange?: () => void, opts: { size?: boolean; sizeBytes?: boolean; tokens?: boolean; duration?: boolean; mib?: boolean } = {}): { input: HTMLElement; read: () => string } {
  const savedStr = saved != null ? String(saved) : "";
  const isPreset = choices.some((c) => c.value === savedStr);
  const sel = h("select", { class: "select" },
    ...(allowDefault ? [h("option", { value: "" }, defaultLabel ?? "Default")] : []),
    ...choices.map((c) => h("option", { value: c.value }, c.label)),
    h("option", { value: "__custom" }, "Custom…"),
  ) as HTMLSelectElement;

  const custom = h("input", { class: "input", type: "text", placeholder, value: !isPreset && savedStr ? savedStr : "" }) as HTMLInputElement;
  const initialCustom = !isPreset ? savedStr : "";
  const sizeCustom = opts.size
    ? sizeInput(initialCustom, onchange, opts.sizeBytes)
    : opts.tokens
      ? tokenInput(initialCustom, onchange)
      : opts.duration
        ? durationInput(initialCustom, onchange)
        : opts.mib
          ? mibInput(initialCustom, onchange)
          : null;

  const customEl = sizeCustom ? sizeCustom.input : custom;
  if (isPreset) sel.value = savedStr;
  else if (savedStr) sel.value = "__custom";
  else if (allowDefault) sel.value = "";
  else sel.value = choices[0]?.value ?? "";
  paintChoiceCustom(sel, customEl);
  sel.onchange = () => {
    paintChoiceCustom(sel, customEl, true);
    onchange?.();
  };
  custom.onchange = () => onchange?.();

  const read = () => {
    if (sel.value !== "__custom") return sel.value;
    return sizeCustom ? sizeCustom.read() : custom.value.trim();
  };
  return { input: h("div", { class: "choice-row" }, sel, customEl), read };
}

// Small (i) icon with a CSS tooltip — hover or keyboard focus shows the
// description. Descriptions follow docs/model-parameters.md.
function infoTip(label: string, desc: string) {
  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  svg.setAttribute("viewBox", "0 0 16 16");
  svg.setAttribute("class", "info-svg");
  svg.innerHTML = '<circle cx="8" cy="8" r="6.4" fill="none" stroke="currentColor" stroke-width="1.3"/><path d="M8 7.1v3.3" stroke="currentColor" stroke-width="1.3" stroke-linecap="round"/><circle cx="8" cy="4.7" r="0.85" fill="currentColor"/>';
  return h("button", {
    class: "info-tip", type: "button",
    "data-tip": desc,
    "aria-label": `${label}: ${desc}`,
  }, svg);
}

// profileCard: profile assignment + inline New/Edit profile buttons. The
// editor modal is the same one Profiles view uses; on close the dropdown
// refreshes in place.
async function profileCard(m: Model, profiles: Awaited<ReturnType<typeof API.profiles>>, currentAssign: string): Promise<HTMLElement> {
  const sel = h("select", { class: "select" },
    h("option", { value: "" }, "General default"),
    h("option", { value: "__none" }, "None"),
    ...profiles.map((pr) => h("option", { value: pr.id }, pr.name)),
  ) as HTMLSelectElement;
  sel.value = currentAssign;
  sel.onchange = async () => {
    try {
      await API.setModelProfile(m.id, sel.value === "__none" ? "__none" : sel.value);
      Toast(sel.value === "__none" ? "Profile set to None" : sel.value ? "Profile assigned" : "Profile reset to general default");
    } catch (e) { alert(String(e)); }
  };

  const refresh = async () => {
    const fresh = await API.profiles().catch(() => []);
    sel.replaceChildren(
      h("option", { value: "" }, "General default"),
      h("option", { value: "__none" }, "None"),
      ...fresh.map((pr) => h("option", { value: pr.id }, pr.name)),
    );
    sel.value = (await API.modelProfiles().then((a) => a?.[m.id] ?? "").catch(() => "")) || "";
  };

  // runEditor opens the profile editor modally and refreshes on close.
  const runEditor = async (p?: Profile) => {
    const ed = await editorModal(p);
    openModal(ed);
    await new Promise<void>((res) => ed.el.addEventListener("close", () => res()));
    await refresh();
  };
  const newBtn = h("button", { class: "btn", onclick: () => void runEditor() }, "New…");
  const editBtn = h("button", { class: "btn", onclick: async () => {
    const id = sel.value;
    if (!id || id === "__none") return;
    const prof = (await API.profiles().catch(() => [])).find((pr) => pr.id === id);
    if (!prof) return;
    void runEditor(prof);
  } }, "Edit…");

  return h("div", { class: "settings-card", style: "margin-bottom:0.75rem" },
    h("div", { class: "setting-row" },
      h("div", { class: "setting-text" },
        h("div", { class: "setting-title" }, "Generation profile"),
        h("div", { class: "setting-desc" }, "Generation parameters the relay injects into API requests for this model when clients omit them.")),
      h("div", { class: "setting-control" }, sel, newBtn, editBtn)),
  );
}

// openModelSettings opens the model's settings modal (tray → Model settings).
export async function openModelSettings(id: string) {
  const all = (await API.knownModels().catch(() => [])) ?? [];
  const m = all.find((x) => x.id === id);
  if (m) openModal(await detailModal(m));
}

// repoOf is the provider repo id of a model: its registry id when that is a
// repo id, else the publisher/model folder pair of a local model's path.
function repoOf(m: Model): string | null {
  if (m.id.includes("/")) return m.id;
  const parts = m.path.split("/").filter(Boolean);
  return parts.length >= 2 ? `${parts[parts.length - 2]}/${parts[parts.length - 1]}` : null;
}

// copyToClipboard (shared, in ui.ts) + Toast wiring for model views: the
// model settings modal's copy button shows the copied string on success.
async function copyModelName(text: string) {
  if (await copyToClipboard(text)) Toast(`Copied ${text}`);
  else alert("Copy failed — copy the model name from the modal");
}

// displayName returns the model's display name in <provider>/<modelname>
// format: repoOf derives it from the path's parent folder, falling back to
// the registry id when no parent exists.
function displayName(m: Model): string {
  return repoOf(m) ?? m.id;
}

// modelPageURL is the model's page on the provider it came from: ModelScope
// when a ModelScope download of that repo exists, HuggingFace otherwise.
async function modelPageURL(m: Model): Promise<string | null> {
  const repo = repoOf(m);
  if (!repo) return null;
  const jobs = (await API.downloads().catch(() => [])) ?? [];
  const fromModelScope = jobs.some((j) => j.repo === repo && j.provider === "modelscope");
  return fromModelScope ? `https://modelscope.cn/models/${repo}` : `https://huggingface.co/${repo}`;
}

async function detailModal(m: Model) {
  const ovr = await API.getOverride(m.id);
  let flags = (ovr.flags ?? {}) as Record<string, unknown>;
  const [profiles, assigns, all] = await Promise.all([
    API.profiles().catch(() => [] as Awaited<ReturnType<typeof API.profiles>>),
    API.modelProfiles().catch(() => ({} as Record<string, string>)),
    API.knownModels().catch(() => []),
  ]);
  // DFlash2 drafts may sit inside the models folders or elsewhere; registry
  // entries whose id/path mentions dflash2 or draft are the candidates.
  const drafts = all.filter((d) => /dflash2|dflash|dspark|draft/i.test(d.id + " " + d.path));
  const currentAssign = assigns?.[m.id] ?? "";
  // Presets per app-ui.md; Custom… reveals a free-text field.
  const ctx = choiceField(flags.max_context, [
    { value: "auto", label: "Auto · Default" },
    { value: "16384", label: "16K" },
    { value: "32768", label: "32K" },
    { value: "65536", label: "64K" },
    { value: "131072", label: "128K" },
    { value: "262144", label: "256K" },
    { value: "1000000", label: "1M" },
  ], "e.g. 128", false, undefined, undefined, { tokens: true });
  const idleRelease = choiceField(flags.idle_release, [
    { value: "600", label: "After 10 minutes" },
    { value: "1800", label: "After 30 minutes" },
    { value: "3600", label: "After 1 hour" },
    { value: "off", label: "Never" },
  ], "e.g. 5", true, "After 10 minutes · Default", undefined, { duration: true });
  // Splash has exactly two user choices: leave the flag omitted (engine
  // default = int8/8-bit) or force bf16. "int8" remains readable for legacy
  // saved overrides, but is normalized by the backend and not offered again.
  const kvFormat = choiceField(
    flags.kv_format === "int8" ? "" : flags.kv_format,
    [{ value: "bf16", label: "bf16" }],
    "",
    true,
    "8-bit · Default (int8)",
  );
  // ANE controls are per-model. Splash and mlx-serve have different flags,
  // and neither engine uses llama.cpp ANE options.
  const splashAne = choiceField(flags.ane, [
    { value: "on", label: "On" },
    { value: "off", label: "Off" },
  ], "", true, "On · Default");
  const recalibrateAne = choiceField(flags.recalibrate_ane, [
    { value: "on", label: "Calibrate on load" },
  ], "", true, "Off · Default");
  const aneFfnShare = choiceField(flags.ane_ffn_share, [], "e.g. 0.25", true, "Calibrated · Default");
  const aneFfnMinimumRows = choiceField(flags.ane_ffn_minimum_rows, [], "e.g. 512", true, "Engine default");
  const mlxAne = choiceField(flags.ane_mlx, [
    { value: "on", label: "On" },
    { value: "off", label: "Off" },
  ], "", true, "Engine default");
  const mlxAnePrefill = choiceField(flags.ane_prefill, [
    { value: "on", label: "On" },
    { value: "off", label: "Off" },
  ], "", true, "Off · Default");
  const mlxAneSlots = choiceField(flags.ane_slots, [
    { value: "1", label: "1" },
    { value: "2", label: "2" },
    { value: "3", label: "3" },
    { value: "4", label: "4" },
  ], "", true, "1 · Default");
  const mlxAneImage = choiceField(flags.ane_image, [{ value: "on", label: "On" }, { value: "off", label: "Off" }], "", true, "Off · Default");
  const mlxAneVideo = choiceField(flags.ane_video, [{ value: "on", label: "On" }, { value: "off", label: "Off" }], "", true, "Off · Default");
  const mlxAneAudio = choiceField(flags.ane_audio, [{ value: "on", label: "On" }, { value: "off", label: "Off" }], "", true, "Off · Default");
  const mlxAneSplit = choiceField(flags.ane_split, [], "fraction e.g. 0.5", true, "Engine default");
  const stateFormat = choiceField(flags.state_format, [{ value: "fp32", label: "32-bit" }, { value: "bf16", label: "bf16" }], "", true, "32-bit · Default");
  // Splash precision knobs: omitting the flag keeps the engine default.
  // Legacy saved int8/auto values normalize to the default (omitted) choice,
  // exactly like kv_format above.
  const cachedStates = choiceField(
    flags.cached_states === "int8" ? "" : flags.cached_states,
    [{ value: "exact", label: "Exact" }],
    "",
    true,
    "Int8 codes · Default",
  );
  const activations = choiceField(
    flags.activations === "auto" ? "" : flags.activations,
    [{ value: "bf16", label: "bf16" }],
    "",
    true,
    "Auto · Default",
  );
  const maxConcurrent = choiceField(flags.max_concurrent_requests, [
    { value: "1", label: "1" },
    { value: "2", label: "2" },
    { value: "4", label: "4" },
    { value: "8", label: "8" },
  ], "1–8", true, "4 · Default");
  const verifyRows = choiceField(
    flags.verify_rows === "auto" ? "" : flags.verify_rows,
    [{ value: "all", label: "All" }],
    "",
    true,
    "Auto · Default",
  );
  // --expert-memory/--ple-memory/--sparse-kv-memory: size (value+unit,
  // e.g. 16 + G), auto (the default, omitted here) or off (load the whole
  // table/every expert).
  const expert = choiceField(flags.expert_memory, [{ value: "off", label: "Off · load all experts" }], "e.g. 16", true, "Auto · Default", undefined, { size: true });
  const ple = choiceField(flags.ple_memory, [{ value: "off", label: "Off · load whole table" }], "e.g. 2", true, "Auto · Default", undefined, { size: true });
  const sparseKv = choiceField(flags.sparse_kv_memory, [], "e.g. 1200", true, "Auto · Default", undefined, { size: true });
  // Engine options follow the model's format: Splash serves MLX models,
  // MLX-serve serves MLX and GGUF, llama.cpp serves GGUF only. A stored
  // engine outside the format's list stays visible (correctable). The
  // effective engine (what the load will actually use) resolves Auto to
  // the format's default.
  const engineVal = await API.getEngineOverride(m.id).catch(() => "");
  const ENGINE_LABELS: Record<string, string> = { "splash": "Splash", "mlx-serve": "MLX-serve", "llama-cpp": "llama.cpp" };
  const llamaRunnerVal = await API.getLlamaRunnerOverride(m.id).catch(() => "");
  const defaultVersionOf = async (k: string) =>
    ((await API.installedEnginesFor(k as EngineKind).catch(() => [])) ?? []).find((e) => e.current)?.version ?? "";
  const engineVersion = engineVal ? await defaultVersionOf(engineVal) : "";
  const engineState = { kind: engineVal, runner: llamaRunnerVal, version: engineVersion };
  const engineLabel = h("span", { class: "muted", style: "font-size:0.8125rem" });
  const paintEngine = () => {
    if (!engineState.kind) {
      engineLabel.textContent = "Auto · default";
      return;
    }
    const kindName = ENGINE_LABELS[engineState.kind] ?? engineState.kind;
    const build = engineState.kind === "llama-cpp" && engineState.runner
      ? ` · ${engineState.runner}`
      : ` · Default${engineState.version ? ` (${engineState.version})` : ""}`;
    engineLabel.textContent = `${kindName}${build}`;
  };
  const engine = {
    input: h("div", { class: "row", style: "gap:8px;align-items:center" }, engineLabel,
      h("button", { class: "btn", "aria-label": "Change engine", onclick: () => {
        void engineWizard(m, true, `Engine for ${displayName(m)}`, (c) => {
          engineState.kind = c?.kind ?? "";
          engineState.runner = c?.runner ?? "";
          engineState.version = c?.version ?? "";
          const runnerSel = llamaRunner.input.querySelector("select") as HTMLSelectElement | null;
          if (runnerSel) runnerSel.value = engineState.kind === "llama-cpp" ? engineState.runner : "";
          paintEngine();
          onFieldChange("engine");
        }).then(openModal);
      } }, "Change…")),
    read: () => engineState.kind,
  };
  paintEngine();
  const customRunners = m.format === "gguf"
    ? await API.customLlamaRunners().catch(() => [])
    : [];
  const llamaVersions = m.format === "gguf"
    ? await API.installedEnginesFor("llama-cpp").catch(() => [])
    : [];
  const llamaRunner = choiceField(
    llamaRunnerVal,
    [
      ...llamaVersions.map((r) => ({ value: `official:${r.version}`, label: `${r.version} · official` })),
      ...customRunners.map((r) => ({ value: r.id, label: `${r.tag} · custom` })),
    ],
    "runner tag",
    true,
    "Default llama.cpp runner",
  );
  // what Auto resolves to: the GGUF default is llama.cpp (the priority
  // engine for GGUF, splash/mlx-serve behind it in the auto chain),
  // everything else falls to the general default (splash)
  const effEngine = () => engine.read() || (m.format === "gguf" ? "llama-cpp" : "splash");
  const typeVal = (await API.getModelType(m.id).catch(() => ""));
  const mtype = choiceField(typeVal, [
    { value: "llm", label: "LLM" },
    { value: "vlm", label: "VLM" },
    { value: "embeddings", label: "Embeddings" },
  ], "model type", true, "Auto");
  // engine-dependent fields (docs/mlx-serve.md): mlx-serve speaks KV
  // quantization {off,4,8} where splash speaks {int8,bf16}, and adds the
  // GGUF engine selector and the embeddings token ceiling
  const kvQuant = choiceField(flags.kv_quant, [
    { value: "4", label: "4-bit" },
    { value: "8", label: "8-bit" },
  ], "", true, "Off · Default");
  const kvAttnMode = choiceField(flags.kv_attn_mode, [
    { value: "dense", label: "Dense" },
    { value: "fused", label: "Fused" },
  ], "", true, "Auto · Default");
  const embeddingMaxLength = choiceField(flags.embedding_max_length, [], "e.g. 512", true, "Auto · Default");
  const ggufEngine = choiceField(flags.gguf_engine, [
    { value: "ds4", label: "ds4" },
    { value: "llama", label: "llama.cpp" },
  ], "", true, "Auto · Default");
  const mlxGGUF = choiceField(flags.mlx_gguf, [
    { value: "on", label: "Yes" },
    { value: "off", label: "No" },
  ], "", true, "No · Default");
  const prefillChunk = choiceField(flags.prefill_chunk, [], "e.g. 2048", true, "Engine default");
  const pleGpu = choiceField(flags.ple_gpu, [
    { value: "on", label: "On" },
    { value: "off", label: "Off" },
  ], "", true, "Engine default");
  // llama.cpp parallel sequences — the KV is allocated per sequence, so
  // this is the big memory lever for GGUF models on llama.cpp
  const llamaParallel = choiceField(flags.llama_parallel, [
    { value: "1", label: "1 (lowest memory)" },
    { value: "2", label: "2" },
    { value: "4", label: "4" },
    { value: "8", label: "8" },
  ], "e.g. 4", true, "1 · Default");
  // llama.cpp launch levers (flag names verified against llama-b12902);
  // Default removes the key so llama.cpp's own default applies
  const llamaFlashAttn = choiceField(flags.llama_flash_attn, [
    { value: "on", label: "On" },
    { value: "off", label: "Off" },
  ], "", true, "Auto · Default");
  const llamaSwaFull = choiceField(flags.llama_swa_full, [
    { value: "on", label: "Full size" },
    { value: "off", label: "Off" },
  ], "", true, "Windowed · Default");
  const llamaGpuLayers = choiceField(flags.llama_gpu_layers, [
    { value: "all", label: "All" },
    { value: "auto", label: "Auto" },
  ], "e.g. 20", true, "Auto · Default");
  const llamaCpuMoe = choiceField(flags.llama_cpu_moe, [
    { value: "on", label: "On" },
    { value: "off", label: "Off" },
  ], "", true, "Off · Default");
  const llamaNCpuMoe = choiceField(flags.llama_n_cpu_moe, [], "e.g. 8", true, "Auto · Default");
  const llamaBatchSize = choiceField(flags.llama_batch_size, [], "e.g. 1024", true, "2048 · Default");
  const llamaUbatchSize = choiceField(flags.llama_ubatch_size, [], "e.g. 512", true, "512 · Default");
  const llamaKvUnified = choiceField(flags.llama_kv_unified, [
    { value: "on", label: "Unified" },
    { value: "off", label: "Per sequence" },
  ], "", true, "Auto · Default");
  const llamaKvUnifiedPerSlot = choiceField(flags.llama_kv_unified_per_slot, [], "e.g. 8", true, "Auto · Default", undefined, { tokens: true });
  const llamaCacheRam = choiceField(flags.llama_cache_ram, [], "e.g. 4", true, "8192 · Default", undefined, { mib: true });
  const llamaLoadMode = choiceField(flags.llama_load_mode, [
    { value: "mmap", label: "mmap" },
    { value: "mlock", label: "mlock" },
    { value: "mmap+mlock", label: "mmap+mlock" },
    { value: "none", label: "None" },
    { value: "dio", label: "DirectIO" },
  ], "", true, "Auto · Default");
  const llamaThreads = choiceField(flags.llama_threads, [], "e.g. 8", true, "Auto · Default");
  const llamaKeep = choiceField(flags.llama_keep, [], "e.g. 16", true, "0 · Default");
  const llamaSpecNMax = choiceField(flags.llama_spec_n_max, [], "e.g. 7", true, "Auto · DFlash2 7");
  const llamaSpecType = choiceField(flags.llama_spec_type, [
    { value: "mtp", label: "MTP" },
    { value: "dspark", label: "DSpark" },
    { value: "dflash", label: "DFlash" },
    { value: "dflash2", label: "DFlash2" },
    { value: "ngram", label: "Ngram" },
    { value: "mtp-ngram", label: "MTP+Ngram" },
  ], "", true, "Auto · Default");
  const llamaSplitMode = choiceField(flags.llama_split_mode, [
    { value: "row", label: "Row parallel" },
    { value: "tensor", label: "Tensor parallel" },
  ], "", true, "Default split mode");
  const llamaReasoningBudget = choiceField(flags.llama_reasoning_budget, [
    { value: "-1", label: "Unlimited" },
    { value: "0", label: "Off" },
  ], "e.g. 32", true, "Auto · Default", undefined, { tokens: true });
  const llamaSpecNgramMatch = choiceField(flags.llama_spec_ngram_match, [], "e.g. 24", true, "24 · Default");
  const llamaSpecNgramMin = choiceField(flags.llama_spec_ngram_min, [], "e.g. 48", true, "48 · Default");
  const llamaSpecNgramMax = choiceField(flags.llama_spec_ngram_max, [], "e.g. 64", true, "64 · Default");
  const llamaFit = choiceField(flags.llama_fit, [
    { value: "on", label: "On" },
    { value: "off", label: "Off" },
  ], "", true, "Auto · Default");
  const llamaFitTarget = choiceField(flags.llama_fit_target, [], "e.g. 2005", true, "1024 · Default", undefined, { mib: true });
  const llamaReasoning = choiceField(flags.llama_reasoning, [
    { value: "on", label: "On" },
    { value: "off", label: "Off" },
  ], "", true, "Auto · Default");
  const llamaReasoningPreserve = choiceField(flags.llama_reasoning_preserve, [
    { value: "on", label: "On" },
    { value: "off", label: "Off" },
  ], "", true, "Auto · Default");
  const llamaPle = choiceField(flags.llama_ple, [], "path to an engram .gguf file", true, "Embedded · Default");
  const llamaMmproj = choiceField(flags.llama_mmproj, [], "path to the .mmproj file", true, "Auto · Default");
  const llamaNoMmproj = choiceField(flags.llama_no_mmproj, [
    { value: "on", label: "Disabled (--no-mmproj)" },
    { value: "off", label: "Enabled" },
  ], "", true, "Auto · Default");
  const llamaKvOffload = choiceField(flags.llama_kv_offload, [
    { value: "on", label: "On" },
    { value: "off", label: "Off (CPU)" },
  ], "", true, "On · Default");
  const llamaThreadsBatch = choiceField(flags.llama_threads_batch, [], "e.g. 8", true, "Auto · Default");
  const llamaSwaCheckpoints = choiceField(flags.llama_swa_checkpoints, [], "e.g. 16", true, "40 · Default");
  const llamaDefragThold = choiceField(flags.llama_defrag_thold, [], "e.g. 0.3", true, "0.1 · Default");
  const llamaCacheReuse = choiceField(flags.llama_cache_reuse, [], "e.g. 128", true, "64 · Default");
  const llamaCtxCheckpoints = choiceField(flags.llama_ctx_checkpoints, [], "e.g. 8", true, "32 · Default");
  const llamaLora = choiceField(flags.llama_lora, [], "/loras/writer.gguf=0.8, /loras/coder.gguf", true, "None · Default");
  const llamaControlVector = choiceField(flags.llama_control_vector, [], "/vec/ctrl.gguf, /vec/other.gguf", true, "None · Default");
  const llamaOverrideTensor = choiceField(flags.llama_override_tensor, [], "exps=CPU, attn_v=CPU", true, "None · Default");
  let draftPath = typeof flags.draft_path === "string" ? flags.draft_path : "";
  const draftLabel = () => draftPath || "Family default — the released draft from the Hugging Face cache.";
  let draftSelect: HTMLSelectElement | null = null;
  let draftFilter: DraftKind | "all" = "all";
  const draftFilterSel = h("select", { class: "select", style: "width:auto", "aria-label": "Draft type" },
    h("option", { value: "all" }, "All types"),
    ...(Object.keys(DRAFT_KIND_LABELS) as DraftKind[]).map((k) => h("option", { value: k }, DRAFT_KIND_LABELS[k])),
  ) as HTMLSelectElement;
  draftFilterSel.onchange = () => { draftFilter = draftFilterSel.value as DraftKind | "all"; refreshDraftOptions(); };
  const draftNote = h("div", { class: "muted", style: "font-size:0.6875rem;max-width:22rem;text-align:right" });
  const refreshDraftOptions = () => {
    if (!draftSelect) return;
    const compatibleDrafts = (effEngine() === "llama-cpp"
      ? drafts.filter((d) => d.format === "gguf" && d.path !== m.path)
      : drafts.filter((d) => d.path !== m.path))
      .filter((d) => draftFilter === "all" || draftKindOf(d.id + " " + d.path) === draftFilter);
    draftSelect.replaceChildren(
      h("option", { value: "" }, compatibleDrafts.length ? "From scanned folders…" : "No compatible drafts found"),
      ...compatibleDrafts.map((d) => h("option", { value: d.path }, `${d.id} · ${d.path}`)),
    );
    if (draftPath && !compatibleDrafts.some((d) => d.path === draftPath)) {
      draftSelect.append(h("option", {
        value: draftPath,
        disabled: effEngine() === "llama-cpp" || undefined,
      }, effEngine() === "llama-cpp" ? `Incompatible draft (not GGUF): ${draftPath}` : draftPath));
    }
    draftSelect.value = draftPath;
    // DSpark runs on llama.cpp only; other engines ignore the draft
    const picked = draftKindOf(draftPath);
    draftNote.textContent = picked === "dspark" && effEngine() !== "llama-cpp"
      ? "DSpark drafts run on llama.cpp only — this engine ignores the draft."
      : "";
  };

  // auto-save: every control writes its own change through — no Save button.
  // collectFlags overlays the field reads onto the stored override (unknown
  // keys survive); a field back at Default removes its key (engine default).
  const collectFlags = (): Record<string, unknown> => {
    const next: Record<string, unknown> = { ...flags };
    const set = (k: string, v: string) => {
      if (v) next[k] = v; else delete next[k];
    };
    set("max_context", ctx.read());
    set("idle_release", idleRelease.read());
    set("kv_format", kvFormat.read());
    set("ane", splashAne.read());
    set("recalibrate_ane", recalibrateAne.read());
    set("ane_ffn_share", aneFfnShare.read());
    set("ane_ffn_minimum_rows", aneFfnMinimumRows.read());
    set("ane_mlx", mlxAne.read());
    set("ane_prefill", mlxAnePrefill.read());
    set("ane_slots", mlxAneSlots.read());
    set("ane_image", mlxAneImage.read());
    set("ane_video", mlxAneVideo.read());
    set("ane_audio", mlxAneAudio.read());
    set("ane_split", mlxAneSplit.read());
    set("state_format", stateFormat.read());
    set("expert_memory", expert.read());
    set("ple_memory", ple.read());
    set("cached_states", cachedStates.read());
    set("activations", activations.read());
    set("max_concurrent_requests", maxConcurrent.read());
    set("sparse_kv_memory", sparseKv.read());
    set("verify_rows", verifyRows.read());
    set("kv_quant", kvQuant.read());
    set("kv_attn_mode", kvAttnMode.read());
    set("embedding_max_length", embeddingMaxLength.read());
    set("gguf_engine", ggufEngine.read());
    set("mlx_gguf", mlxGGUF.read());
    set("prefill_chunk", prefillChunk.read());
    set("ple_gpu", pleGpu.read());
    set("llama_parallel", llamaParallel.read());
    set("llama_flash_attn", llamaFlashAttn.read());
    set("llama_swa_full", llamaSwaFull.read());
    set("llama_gpu_layers", llamaGpuLayers.read());
    set("llama_cpu_moe", llamaCpuMoe.read());
    set("llama_n_cpu_moe", llamaNCpuMoe.read());
    set("llama_batch_size", llamaBatchSize.read());
    set("llama_ubatch_size", llamaUbatchSize.read());
    set("llama_kv_unified", llamaKvUnified.read());
    set("llama_kv_unified_per_slot", llamaKvUnifiedPerSlot.read());
    set("llama_cache_ram", llamaCacheRam.read());
    set("llama_load_mode", llamaLoadMode.read());
    set("llama_threads", llamaThreads.read());
    set("llama_keep", llamaKeep.read());
    set("llama_spec_n_max", llamaSpecNMax.read());
    set("llama_spec_type", llamaSpecType.read());
    set("llama_spec_ngram_match", llamaSpecNgramMatch.read());
    set("llama_spec_ngram_min", llamaSpecNgramMin.read());
    set("llama_spec_ngram_max", llamaSpecNgramMax.read());
    set("llama_split_mode", llamaSplitMode.read());
    set("llama_reasoning_budget", llamaReasoningBudget.read());
    set("llama_fit", llamaFit.read());
    set("llama_fit_target", llamaFitTarget.read());
    set("llama_reasoning", llamaReasoning.read());
    set("llama_reasoning_preserve", llamaReasoningPreserve.read());
    set("llama_ple", llamaPle.read());
    set("llama_mmproj", llamaMmproj.read());
    set("llama_no_mmproj", llamaNoMmproj.read());
    set("llama_kv_offload", llamaKvOffload.read());
    set("llama_threads_batch", llamaThreadsBatch.read());
    set("llama_swa_checkpoints", llamaSwaCheckpoints.read());
    set("llama_defrag_thold", llamaDefragThold.read());
    set("llama_cache_reuse", llamaCacheReuse.read());
    set("llama_ctx_checkpoints", llamaCtxCheckpoints.read());
    set("llama_lora", llamaLora.read());
    set("llama_control_vector", llamaControlVector.read());
    set("llama_override_tensor", llamaOverrideTensor.read());
    set("draft_path", draftPath);
    set("engine", engine.read());
    set("llama_runner", llamaRunner.read());
    set("model_type", mtype.read());
    return next;
  };
  const autoSave = async () => {
    const next = collectFlags();
    try {
      await API.setOverride(m.id, next);
      flags = next;
      Toast("Options saved");
    } catch (e) { alert(String(e)); }
  };

  // Restart-required flow: serve options are load-time parameters — while
  // the model is loaded, changes accumulate with a yellow "!" flag per
  // field and a sticky footer Save button; saving opens the restart
  // dialog (restart now, or save and apply on the next load). Unloaded,
  // changes auto-save silently as before.
  const SERVE_FIELDS: [string, { input: HTMLElement; read: () => string }][] = [
    ["max_context", ctx], ["idle_release", idleRelease], ["kv_format", kvFormat],
    ["ane", splashAne], ["recalibrate_ane", recalibrateAne],
    ["ane_ffn_share", aneFfnShare], ["ane_ffn_minimum_rows", aneFfnMinimumRows],
    ["ane_mlx", mlxAne], ["ane_prefill", mlxAnePrefill],
    ["ane_slots", mlxAneSlots], ["ane_image", mlxAneImage],
    ["ane_video", mlxAneVideo], ["ane_audio", mlxAneAudio],
    ["ane_split", mlxAneSplit],
    ["state_format", stateFormat], ["expert_memory", expert], ["ple_memory", ple],
    ["cached_states", cachedStates], ["activations", activations],
    ["max_concurrent_requests", maxConcurrent], ["sparse_kv_memory", sparseKv],
    ["verify_rows", verifyRows],
    ["kv_quant", kvQuant], ["kv_attn_mode", kvAttnMode],
    ["embedding_max_length", embeddingMaxLength], ["gguf_engine", ggufEngine],
    ["mlx_gguf", mlxGGUF],
    ["prefill_chunk", prefillChunk], ["ple_gpu", pleGpu],
    ["llama_parallel", llamaParallel],
    ["llama_flash_attn", llamaFlashAttn],
    ["llama_swa_full", llamaSwaFull],
    ["llama_gpu_layers", llamaGpuLayers],
    ["llama_cpu_moe", llamaCpuMoe],
    ["llama_n_cpu_moe", llamaNCpuMoe],
    ["llama_batch_size", llamaBatchSize],
    ["llama_ubatch_size", llamaUbatchSize],
    ["llama_kv_unified", llamaKvUnified],
    ["llama_kv_unified_per_slot", llamaKvUnifiedPerSlot],
    ["llama_cache_ram", llamaCacheRam],
    ["llama_load_mode", llamaLoadMode],
    ["llama_threads", llamaThreads],
    ["llama_keep", llamaKeep],
    ["llama_spec_n_max", llamaSpecNMax],
    ["llama_spec_type", llamaSpecType],
    ["llama_spec_ngram_match", llamaSpecNgramMatch],
    ["llama_spec_ngram_min", llamaSpecNgramMin],
    ["llama_spec_ngram_max", llamaSpecNgramMax],
    ["llama_split_mode", llamaSplitMode],
    ["llama_reasoning_budget", llamaReasoningBudget],
    ["llama_fit", llamaFit],
    ["llama_fit_target", llamaFitTarget],
    ["llama_reasoning", llamaReasoning],
    ["llama_reasoning_preserve", llamaReasoningPreserve],
    ["llama_ple", llamaPle],
    ["llama_mmproj", llamaMmproj],
    ["llama_no_mmproj", llamaNoMmproj],
    ["llama_kv_offload", llamaKvOffload],
    ["llama_threads_batch", llamaThreadsBatch],
    ["llama_swa_checkpoints", llamaSwaCheckpoints],
    ["llama_defrag_thold", llamaDefragThold],
    ["llama_cache_reuse", llamaCacheReuse],
    ["llama_ctx_checkpoints", llamaCtxCheckpoints],
    ["llama_lora", llamaLora],
    ["llama_control_vector", llamaControlVector],
    ["llama_override_tensor", llamaOverrideTensor],
    ["engine", engine], ["model_type", mtype],
  ];
  const baseline = new Map<string, string>(SERVE_FIELDS.map(([k, f]) => [k, f.read()]));
  baseline.set("draft_path", draftPath);
  let draftControl: HTMLElement | null = null;
  const dirty = new Set<string>();
  const servingNow = () => state.procModel === m.id && (state.procStatus === "starting" || state.procStatus === "ready");

  const flagEl = () => {
    const el = Badge("!", "warn");
    el.classList.add("restart-flag");
    el.style.marginLeft = "6px";
    return el;
  };
  const setFlag = (k: string, on: boolean) => {
    const target = k === "draft_path" ? draftControl : SERVE_FIELDS.find(([fk]) => fk === k)?.[1].input;
    if (!target) return;
    const existing = target.querySelector(".restart-flag");
    if (on && !existing) target.append(flagEl());
    else if (!on && existing) existing.remove();
  };
  const footer = h("div", {
    style: "position:sticky;bottom:-1rem;display:none;gap:8px;align-items:center;justify-content:flex-end;padding:10px 0 0;margin-top:10px;border-top:1px solid var(--hairline);background:var(--card)",
  },
    h("span", { class: "muted", style: "font-size:0.75rem" }, "Changes apply after a model restart"),
    h("button", { class: "btn btn-primary", onclick: () => { void saveFlow(); } }, "Save"));
  const renderDirty = () => {
    for (const k of [...baseline.keys()]) setFlag(k, dirty.has(k));
    footer.style.display = servingNow() && dirty.size > 0 ? "flex" : "none";
    paintTabDirty();
  };
  const markChange = (k: string) => {
    const cur = k === "draft_path" ? draftPath : SERVE_FIELDS.find(([fk]) => fk === k)?.[1].read();
    if (cur !== baseline.get(k)) dirty.add(k); else dirty.delete(k);
    renderDirty();
  };
  const resetDirty = () => {
    for (const [k, f] of SERVE_FIELDS) baseline.set(k, f.read());
    baseline.set("draft_path", draftPath);
    dirty.clear();
    renderDirty();
  };
  const saveFlow = async () => {
    if (!servingNow()) {
      await autoSave();
      resetDirty();
      return;
    }
    const dlg = Modal("Restart required", h("div", {},
      h("p", { style: "margin:0 0 12px" }, `Saving these options while ${m.id} is loaded requires restarting the model to apply them.`),
      h("div", { class: "row", style: "justify-content:flex-end" },
        h("button", { class: "btn", onclick: async () => {
          await autoSave();
          resetDirty();
          dlg.close();
          Toast("Saved — restart the model to apply");
        } }, "Save only"),
        h("button", { class: "btn btn-primary", onclick: async () => {
          await autoSave();
          resetDirty();
          dlg.close();
          await API.unloadModel();
          await doLoad(m);
        } }, "Save & restart"),
      )));
    void Promise.resolve(dlg).then(openModal);
  };

  // wire the change flow to every control (defined above): the select keeps
  // its own change handler (custom-visibility toggle) — chain after it; the
  // custom text input fires on change (blur). Loaded → mark dirty, unloaded
  // → auto-save. Visibility re-evaluates on the fields that gate it.
  let onVisibilityChange: () => void = () => {};
  let paintTabDirty: () => void = () => {};
  const refreshMemoryMeta = () => {
    void API.modelMemoryMeta(m.id, effEngine(), draftPath).then((mm) => {
      memMeta = mm;
      renderEstimate();
    }).catch(() => {
      memMeta = { weights_bytes: 0, draft_bytes: 0, draft_kind: "", mmproj_bytes: 0, ple_bytes: 0, kv_offload: true, gpu_layers: "", parallel: 0, layers: 0, heads: 0, kv_heads: 0, key_len: 0, value_len: 0, native_ctx: 0, ram_bytes: 0, usable_bytes: 0 };
      renderEstimate();
    });
  };
  const onFieldChange = (k: string) => {
    if (servingNow()) markChange(k);
    else void autoSave();
    onVisibilityChange();
    if (k === "engine" || k === "draft_path") refreshMemoryMeta();
    renderEstimate();
  };

  // RAM estimator: model weights + KV cache at the chosen context vs the
  // Mac's physical RAM. Geometry (layers/kv_heads/key_len) comes from the
  // scan (GGUF header or MLX config.json); KV bytes/token = 2 (K+V) ×
  // kv_heads × key_len × bytes/elem from the quantization the modal has
  // selected; sequences: mlx-serve serves GGUF over 4 llama.cpp sequences,
  // everything else starts at 1.
  let memMeta: MemoryMeta | null = null;
  const estimateLine = h("div", { class: "muted", style: "font-size:0.6875rem;margin-top:2px;line-height:1.35" }, "Estimating memory…");
  const GB = (n: number) => `${(n / 1073741824).toFixed(1)} GB`;
  const kvBytesPerElem = () => {
    if (effEngine() === "splash") {
      const format = kvFormat.read();
      if (format === "bf16") return 2;
      return 1.0625; // "" = engine default int8; legacy "int8" too
    }
    // mlx-serve and llama.cpp share the KV quant field
    const q = kvQuant.read();
    if (q === "8") return 1.0625; // 8-bit block: 34 B per 32 elems
    if (q === "4") return 0.5625; // 4-bit block: 0.5625 B per elem
    return 2; // native bf16/f16 (conservative)
  };
  const renderEstimate = () => {
    const meta = memMeta;
    if (!meta || !meta.layers || !meta.kv_heads || !meta.key_len) {
      estimateLine.textContent = memMeta === null
        ? "Estimating memory…"
        : "Estimate unavailable: missing architecture data";
      estimateLine.style.color = "";
      return;
    }
    const ctxStr = ctx.read();
    const nativeCtx = meta.native_ctx > 0 ? meta.native_ctx : 4096;
    const ctxTokens = /^\d+$/.test(ctxStr) ? parseInt(ctxStr, 10) : nativeCtx;
    const seqs = effEngine() === "llama-cpp"
      ? Math.max(1, meta.parallel > 0 ? meta.parallel : parseInt(llamaParallel.read(), 10) || 1)
      : effEngine() === "mlx-serve" && m.format === "gguf" ? 4 : 1;
    // per layer: 2 (K+V) × kv_heads × key_len × bytes/elem — scaled by
    // layers, context tokens and sequences (conservative: models with
    // sliding-window layers overestimate, which is the safe side)
    // per layer: (K + V) × kv_heads × bytes/elem — scaled by layers,
    // context tokens and sequences (conservative: sliding-window layers
    // overestimate, which is the safe side)
    const vlen = meta.value_len > 0 ? meta.value_len : meta.key_len;
    const kv = meta.layers * meta.kv_heads * (meta.key_len + vlen) * kvBytesPerElem() * ctxTokens * seqs;
    // the comparison baseline is the GPU wired limit read from the system
    // (iogpu.wired_limit_mb when set, else 7/8 of RAM — the engines' default)
    const ceiling = meta.usable_bytes > 0 ? meta.usable_bytes : meta.ram_bytes * 0.875;
    const seqNote = seqs > 1 ? ` (${seqs} seq)` : "";
    const draftBytes = meta.draft_bytes > 0 ? meta.draft_bytes : 0;
    const extraWeights = draftBytes + meta.mmproj_bytes + meta.ple_bytes;
    const gpuWeights = meta.weights_bytes + extraWeights;
    const total = gpuWeights + kv;
    const draftNote = draftBytes > 0 ? ` + ${GB(draftBytes)} draft` : "";
    let color = "";
    const kvOnCPU = effEngine() === "llama-cpp" && (meta.parallel >= 0 ? !meta.kv_offload : llamaKvOffload.read() === "off");
    if (kvOnCPU) {
      // -nkvo: the KV lives in system RAM — weights face the GPU limit,
      // the KV faces RAM, and the line says so
      color =
        (gpuWeights > ceiling * 0.9 || kv > meta.ram_bytes * 0.9) ? "var(--error)"
        : (gpuWeights > ceiling * 0.8 || kv > meta.ram_bytes * 0.8) ? "var(--warn)" : "";
      const extraNote = meta.mmproj_bytes > 0 ? ` + ${GB(meta.mmproj_bytes)} mmproj` : "";
      const pleNote = meta.ple_bytes > 0 ? ` + ${GB(meta.ple_bytes)} PLE` : "";
      estimateLine.textContent = `≈ ${GB(meta.weights_bytes)} modelo${draftNote}${extraNote}${pleNote} + ${GB(kv)} KV${seqNote} en CPU = ${GB(total)} de ${GB(ceiling)} GPU + ${GB(meta.ram_bytes)} RAM`;
    } else {
      color =
        ceiling > 0 && total > ceiling * 0.9 ? "var(--error)"
        : ceiling > 0 && total > ceiling * 0.8 ? "var(--warn)" : "";
      const extraNote = meta.mmproj_bytes > 0 ? ` + ${GB(meta.mmproj_bytes)} mmproj` : "";
      const pleNote = meta.ple_bytes > 0 ? ` + ${GB(meta.ple_bytes)} PLE` : "";
      estimateLine.textContent = `≈ ${GB(meta.weights_bytes)} modelo${draftNote}${extraNote}${pleNote} + ${GB(kv)} KV${seqNote} = ${GB(total)} / ${GB(ceiling)} GPU (${GB(meta.ram_bytes)} RAM)`;
    }
    // llama.cpp ignores a KV quant when Flash Attention is explicitly off
    // (Auto lets the engine decide) — informational, no color change
    if (effEngine() === "llama-cpp" && (kvQuant.read() === "4" || kvQuant.read() === "8") && llamaFlashAttn.read() === "off") {
      estimateLine.textContent += " · con FA Off la quant de KV se ignora";
    }
    estimateLine.style.color = color;
  };
  refreshMemoryMeta();

  // capability badges: vision support, draft state, MTP draft — refreshed
  // when the draft changes too (renderCaps runs after the body exists)
  // capBadge renders one badge with a leading icon sized to the badge text.
  const capBadge = (icon: string, label: string, tone: string) => {
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("viewBox", "0 0 16 16");
    svg.setAttribute("style", "width:0.72rem;height:0.72rem;flex:none;stroke:currentColor;fill:none;stroke-width:1.3;stroke-linecap:round;stroke-linejoin:round");
    svg.innerHTML = CAP_ICONS[icon] ?? "";
    const b = Badge(label, tone as BadgeTone);
    (b as HTMLElement).style.display = "inline-flex";
    (b as HTMLElement).style.alignItems = "center";
    (b as HTMLElement).style.gap = "3px";
    b.prepend(svg);
    return b;
  };

  for (const [k, f] of SERVE_FIELDS) {
    const selEl = f.input.querySelector("select") as HTMLSelectElement | null;
    if (selEl) {
      const prev = selEl.onchange;
      selEl.onchange = (ev) => { prev?.call(selEl, ev); onFieldChange(k); };
    }
    const customEl = f.input.querySelector("input") as HTMLInputElement | null;
    if (customEl) customEl.onchange = () => { onFieldChange(k); };
  }

  // the RAM estimate lives under the Max context control — the field the
  // user tunes against memory
  ctx.input.append(estimateLine);

  // General tab content: the former left column (identity metadata +
  // capability badges, Engine, Profile, Draft) stacked above the General
  // field grid — the modal is a single tabbed column now
  // download provenance (repo · OID · dates) fills in when its probe lands
  const downloadInfoEl = h("span", { class: "muted", style: "font-size:0.8rem" });
  const generalHead: HTMLElement[] = [
    // compact identity: one metadata line + capability badges + a
    // reveal-in-Finder button (badges fill in when the caps probe lands)
    h("div", { class: "row", style: "gap:8px;align-items:center;flex-wrap:wrap" },
      h("span", { class: "muted", style: "font-size:0.8rem" },
        [m.format, m.family, m.quant, bytes(m.size)].filter(Boolean).join(" · ")),
      downloadInfoEl,
      h("span", { class: "row", style: "gap:4px", id: "caps-badges" }),
      (() => {
        const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
        svg.setAttribute("viewBox", "0 0 16 16");
        svg.setAttribute("class", "btn-svg");
        svg.innerHTML = '<path d="M2.2 5.4c0-.9.7-1.6 1.6-1.6h2.8l1.6 1.6h4.6c.9 0 1.6.7 1.6 1.6v5.4c0 .9-.7 1.6-1.6 1.6H3.8c-.9 0-1.6-.7-1.6-1.6Z"/>';
        return h("button", { class: "btn btn-ghost", style: "padding:4px 6px", title: `Reveal in Finder — ${m.path}`, "aria-label": "Reveal in Finder", onclick: () => { API.revealPath(m.path).catch((e) => alert(String(e))); } }, svg);
      })(),
      (() => {
        if (!repoOf(m)) return null;
        const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
        svg.setAttribute("viewBox", "0 0 16 16");
        svg.setAttribute("class", "btn-svg");
        svg.innerHTML = '<circle cx="8" cy="8" r="5.8" fill="none" stroke="currentColor" stroke-width="1.2"/><path d="M2.2 8h11.6M8 2.2c-1.9 2-1.9 9.6 0 11.6M8 2.2c1.9 2 1.9 9.6 0 11.6" fill="none" stroke="currentColor" stroke-width="1.2"/>';
        return h("button", { class: "btn btn-ghost", style: "padding:4px 6px", title: "Open the model page", "aria-label": "Open the model page", onclick: () => {
          void modelPageURL(m).then((url) => { if (url) return API.openURL(url); }).catch((e) => alert(String(e)));
        } }, svg);
      })(),
      // copy button: <provider>/<modelname> — the provider is the model's
      // parent folder (registry ids often lack it); repoOf derives it, and
      // the registry id itself is the fallback when no parent exists.
      (() => {
        const copyName = repoOf(m) ?? m.id;
        const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
        svg.setAttribute("viewBox", "0 0 16 16");
        svg.setAttribute("class", "btn-svg");
        svg.innerHTML = '<rect x="5.5" y="5.5" width="8" height="8" rx="1.5" fill="none" stroke="currentColor" stroke-width="1.2"/><path d="M3.5 10.5v-7a2 2 0 0 1 2-2h7" fill="none" stroke="currentColor" stroke-width="1.2"/>';
        return h("button", { class: "btn btn-ghost", style: "padding:4px 6px", title: `Copy model name — ${copyName}`, "aria-label": "Copy model name", onclick: () => { void copyModelName(copyName); } }, svg);
      })(),
    ),
    // Engine | Draft in two columns (see .general-cards); Profile stays
    // full-width below the row.
    h("div", { class: "general-cards" },
    h("div", { class: "settings-card", style: "margin-bottom:0.75rem" },
      h("div", { class: "setting-row", style: "align-items:flex-start" },
        h("div", { class: "setting-text" },
          h("div", { class: "setting-title" }, "Engine"),
          h("div", { class: "setting-desc" }, "Engines follow the model format: Splash serves MLX and GGUF, MLX-serve serves MLX and GGUF, llama.cpp serves GGUF. Auto = the format's default engine first (llama.cpp for GGUF), falling back to the next installed engine when one fails; picking a specific engine pins it (a pinned failure fails the load).")),
        h("div", { class: "setting-control" }, engine.input),
      ),
    ),
    (() => {
      const pathLabel = h("div", { class: "model-sub muted", style: "margin-top:2px" }, draftLabel());
      // the draft saves immediately: reopening the modal must show what was
      // picked — Save options only owns the serve-option fields
      const setDraft = async (p: string) => {
        draftPath = p;
        pathLabel.textContent = draftLabel();
        refreshMemoryMeta();
        void API.modelCapabilities(m.id).then(renderCaps).catch(() => renderCaps(null));
        if (draftSelect) draftSelect.value = p;
        if (servingNow()) {
          // loaded: the draft loads with the model — mark pending restart
          markChange("draft_path");
          return;
        }
        const next: Record<string, unknown> = { ...flags };
        if (p) next.draft_path = p; else delete next.draft_path;
        flags = next;
        try {
          await API.setOverride(m.id, next);
          Toast(p ? "Draft set" : "Draft cleared — family default");
        } catch (e) { alert(String(e)); }
      };
      return h("div", { class: "settings-card", style: "margin-bottom:0.75rem" },
        h("div", { class: "setting-row", style: "align-items:flex-start" },
          h("div", { class: "setting-text" },
            h("div", { class: "setting-title" }, "Draft model"),
            pathLabel,
            h("div", { class: "setting-desc" }, "Splash/MLX-serve decode with a DFlash2 draft; with llama.cpp the draft GGUF feeds speculative decoding (--model-draft — pick the directory holding the draft .gguf; the draft's weights also load — add them to the RAM budget).")),
          h("div", { class: "setting-control draft-control", style: "flex-direction:column;align-items:flex-end;gap:6px" },
            draftFilterSel,
            draftNote,
            (() => {
              draftSelect = h("select", { class: "select" }) as HTMLSelectElement;
              refreshDraftOptions();
              draftSelect.onchange = () => { void setDraft(draftSelect!.value); };
              return draftSelect;
            })(),
            h("div", { style: "display:flex;gap:6px" },
              h("button", { class: "btn", onclick: async () => {
                try { const p = await API.pickFolder(); if (p) void setDraft(p); } catch { /* canceled */ }
              } }, "Browse…"),
              h("button", { class: "btn", onclick: () => { void setDraft(""); } }, "Clear"),
            ),
          ),
      ),
      );
    })(),
    ),
    h("h3", { style: "margin:16px 0 6px" }, "Profile"),
    await profileCard(m, profiles, currentAssign),
  ];
  // Serve options: one tab per category (General / Memory / Performance /
  // Cache / Speculative / ANE / Advanced). Each panel keeps the same
  // detail-grid rows and data-field gating as the old single grid; tabs
  // left with no visible row are hidden, and a dirty field raises its "!"
  // flag on its tab.
  const OPT_TABS: { id: string; label: string; keys: string[]; panel: HTMLElement; btn: HTMLElement }[] = [];
  const tabBar = h("div", { class: "tabs", role: "tablist", style: "flex-wrap:wrap" });
  const panelsBox = h("div", {});
  let optTab = "general";
  const addTab = (id: string, label: string, keys: string[], ...rows: HTMLElement[]) => {
    const panel = h("div", { style: "display:none" }, h("div", { class: "detail-grid" }, ...rows));
    const btn = h("button", { class: "tab", role: "tab", "aria-selected": "false", onclick: () => { optTab = id; paintTabs(); } }, label);
    tabBar.append(btn);
    panelsBox.append(panel);
    OPT_TABS.push({ id, label, keys, panel, btn });
    return panel;
  };
  const generalPanel = addTab("general", "General",
    ["max_context", "idle_release", "kv_format", "kv_quant", "kv_attn_mode", "embedding_max_length", "activations", "max_concurrent_requests"],
    h("dt", {}, "Max context", infoTip("Max context", "Maximum tokens the server loads for the model. Up to 1,010,000 (K/M suffixes); YaRN beyond the native window. The engine refuses unservable values. Auto = engine default.")), h("dd", {}, ctx.input),
    h("dt", {}, "Free memory when idle", infoTip("Free memory when idle", "How long the server holds weights while idle, then releases them. Off keeps the weights resident.")), h("dd", {}, idleRelease.input),
    h("dt", { "data-field": "kv_format" }, "KV cache", infoTip("KV cache (Splash)", "KV cache precision — 8-bit halves the memory of bf16. Splash-only: MLX-serve quantizes with Off/4-bit/8-bit instead.")), h("dd", { "data-field": "kv_format" }, kvFormat.input),
    h("dt", { "data-field": "kv_quant" }, "KV cache", infoTip("KV cache (MLX-serve)", "KV cache quantization — 4-bit and 8-bit shrink the cache. MLX-serve-only: Splash quantizes with 8-bit/bf16 instead. For GGUF models it maps to the embedded llama.cpp KV quant.")), h("dd", { "data-field": "kv_quant" }, kvQuant.input),
    h("dt", { "data-field": "kv_attn_mode" }, "KV attention path", infoTip("KV attention path", "Read path for quantized KV — Dense reads it dense, Fused fuses the projections. Only applies with 4-bit/8-bit quantization.")), h("dd", { "data-field": "kv_attn_mode" }, kvAttnMode.input),
    h("dt", { "data-field": "embedding_max_length" }, "Embedding max length", infoTip("Embedding max length", "Per-input token ceiling for /v1/embeddings — inputs over it answer 400, no truncation. Embeddings-type models only.")), h("dd", { "data-field": "embedding_max_length" }, embeddingMaxLength.input),
    h("dt", { "data-field": "activations" }, "Activations", infoTip("Activations (Splash)", "Activation precision — Auto rounds to int8 where the GPU multiplies it faster (M5+); bf16 keeps every activation bf16 for evaluations and parity. Splash-only.")), h("dd", { "data-field": "activations" }, activations.input),
    h("dt", { "data-field": "max_concurrent_requests" }, "Concurrent requests", infoTip("Concurrent requests (Splash)", "Requests the engine runs at once (its lanes, 1–8). Each lane holds a request from start to end and takes memory for its states and arenas. Splash-only.")), h("dd", { "data-field": "max_concurrent_requests" }, maxConcurrent.input),
  );
  generalPanel.prepend(...generalHead);
  addTab("memory", "Memory",
    ["state_format", "cached_states", "expert_memory", "ple_memory", "sparse_kv_memory", "verify_rows", "llama_parallel", "llama_gpu_layers", "llama_cpu_moe", "llama_n_cpu_moe", "llama_kv_offload", "llama_load_mode", "llama_fit", "llama_fit_target", "llama_kv_unified", "llama_kv_unified_per_slot"],
    h("dt", { "data-field": "state_format" }, "State format", infoTip("State format", "Engine state precision between requests — 32-bit is the default, bf16 is smaller. Splash-only.")), h("dd", { "data-field": "state_format" }, stateFormat.input),
    h("dt", { "data-field": "expert_memory" }, "Expert memory", infoTip("Expert memory", "MoE routed-expert streaming store — RAM reserved for streaming experts. Default = engine default; Custom takes a value + unit (e.g. 16 GB). Splash-only.")), h("dd", { "data-field": "expert_memory" }, expert.input),
    h("dt", { "data-field": "ple_memory" }, "PLe memory", infoTip("PLe memory", "PLE n-gram table RAM (Qwen3.8-Flash-Next). Default = engine default; Custom takes a value + unit (e.g. 16 GB). Splash-only.")), h("dd", { "data-field": "ple_memory" }, ple.input),
    h("dt", { "data-field": "cached_states" }, "Cached states", infoTip("Cached states (Splash)", "Recurrent-state cache storage — Int8 codes are the default and hold ~3.25x as many states; Exact keeps the running state's format bit-for-bit. Splash-only.")), h("dd", { "data-field": "cached_states" }, cachedStates.input),
    h("dt", { "data-field": "sparse_kv_memory" }, "Sparse KV memory", infoTip("Sparse KV memory (Splash)", "RAM cache for KV blocks read back from the SSD (Qwen3.8-Flash-Next), e.g. 1200 MB. Default = engine default (auto, never below its floor); Custom takes a value + unit (e.g. 1200 MB). Splash-only.")), h("dd", { "data-field": "sparse_kv_memory" }, sparseKv.input),
    h("dt", { "data-field": "verify_rows" }, "Verify rows", infoTip("Verify rows (Splash)", "Rows decode cycles verify — Auto picks the fastest step per cycle by measured cost; All verifies every draft row so greedy and seeded outputs repeat. Splash-only.")), h("dd", { "data-field": "verify_rows" }, verifyRows.input),
    h("dt", { "data-field": "llama_parallel" }, "Parallel sequences", infoTip("Parallel sequences", "llama.cpp decodes up to N requests together — each holds a FULL context of KV from load. 1 = lowest memory (the default); raising it multiplies the KV cost. llama.cpp only.")), h("dd", { "data-field": "llama_parallel" }, llamaParallel.input),
    h("dt", { "data-field": "llama_gpu_layers" }, "GPU layers", infoTip("GPU layers", "Max layers kept on the GPU (-ngl): All, Auto, or an exact count. Fewer layers offload work to the CPU — slower but lighter. llama.cpp only.")), h("dd", { "data-field": "llama_gpu_layers" }, llamaGpuLayers.input),
    h("dt", { "data-field": "llama_cpu_moe" }, "MoE experts on CPU", infoTip("MoE experts on CPU", "Keep all Mixture-of-Experts routed-expert weights on the CPU (--cpu-moe) — big memory lever for MoE models, moderate speed cost. llama.cpp only.")), h("dd", { "data-field": "llama_cpu_moe" }, llamaCpuMoe.input),
    h("dt", { "data-field": "llama_n_cpu_moe" }, "MoE CPU layers", infoTip("MoE CPU layers", "Keep only the first N layers' MoE expert weights on the CPU (--n-cpu-moe N). Set this or the toggle above, not both. llama.cpp only.")), h("dd", { "data-field": "llama_n_cpu_moe" }, llamaNCpuMoe.input),
    h("dt", { "data-field": "llama_kv_offload" }, "KV offload", infoTip("KV offload", "Keep the KV cache on the GPU (the default). Off moves it to CPU (-nkvo) — slower decoding but far less GPU memory. llama.cpp only.")), h("dd", { "data-field": "llama_kv_offload" }, llamaKvOffload.input),
    h("dt", { "data-field": "llama_load_mode" }, "Load mode", infoTip("Load mode", "How the model stays in RAM (-lm): mmap, mlock (pinned, no swap), both, plain read, or DirectIO. llama.cpp only.")), h("dd", { "data-field": "llama_load_mode" }, llamaLoadMode.input),
    h("dt", { "data-field": "llama_fit" }, "Fit memory", infoTip("Fit memory", "Lets llama.cpp adjust unset arguments to fit GPU memory (--fit). llama.cpp only.")), h("dd", { "data-field": "llama_fit" }, llamaFit.input),
    h("dt", { "data-field": "llama_fit_target" }, "Fit target", infoTip("Fit target", "Reserved MiB margin per GPU used by llama.cpp memory fitting (--fit-target). llama.cpp only.")), h("dd", { "data-field": "llama_fit_target" }, llamaFitTarget.input),
    h("dt", { "data-field": "llama_kv_unified" }, "Unified KV", infoTip("Unified KV", "Single KV pool shared across all sequences (-kvu / --no-kvu) instead of a full per-sequence cache. Auto follows the engine's slot rule. llama.cpp only.")), h("dd", { "data-field": "llama_kv_unified" }, llamaKvUnified.input),
    h("dt", { "data-field": "llama_kv_unified_per_slot" }, "Context per slot", infoTip("Context per slot", "Per-slot context limit for the unified KV pool (--kv-unified-per-slot): the shared pool is sized slots × N. llama.cpp only.")), h("dd", { "data-field": "llama_kv_unified_per_slot" }, llamaKvUnifiedPerSlot.input),
  );
  addTab("performance", "Performance",
    ["llama_flash_attn", "llama_batch_size", "llama_ubatch_size", "llama_threads", "llama_threads_batch", "prefill_chunk", "ple_gpu", "llama_keep", "llama_split_mode"],
    h("dt", { "data-field": "llama_flash_attn" }, "Flash Attention", infoTip("Flash Attention", "llama.cpp Flash Attention (-fa). Auto lets the engine decide; several models require On to quantize the KV cache. llama.cpp only.")), h("dd", { "data-field": "llama_flash_attn" }, llamaFlashAttn.input),
    h("dt", { "data-field": "llama_batch_size" }, "Batch size", infoTip("Batch size", "Logical maximum batch size (-b, default 2048) — prefill speed vs RAM. llama.cpp only.")), h("dd", { "data-field": "llama_batch_size" }, llamaBatchSize.input),
    h("dt", { "data-field": "llama_ubatch_size" }, "Physical batch", infoTip("Physical batch", "Physical maximum batch size (-ub, default 512) — compute buffer size. llama.cpp only.")), h("dd", { "data-field": "llama_ubatch_size" }, llamaUbatchSize.input),
    h("dt", { "data-field": "llama_threads" }, "CPU threads", infoTip("CPU threads", "Threads used during generation (-t; default auto). Mostly matters when layers run on the CPU. llama.cpp only.")), h("dd", { "data-field": "llama_threads" }, llamaThreads.input),
    h("dt", { "data-field": "llama_threads_batch" }, "Prefill threads", infoTip("Prefill threads", "CPU threads during batch/prompt processing (--threads-batch; default = generation threads). llama.cpp only.")), h("dd", { "data-field": "llama_threads_batch" }, llamaThreadsBatch.input),
    h("dt", { "data-field": "prefill_chunk" }, "Prefill chunk", infoTip("Prefill chunk", "Maximum tokens processed in each prefill batch for this model (--prefill-chunk). Smaller values reduce temporary compute memory.")), h("dd", { "data-field": "prefill_chunk" }, prefillChunk.input),
    h("dt", { "data-field": "ple_gpu" }, "PLE on GPU", infoTip("PLE on GPU", "Run this model's PLE path on the GPU (--ple-gpu). Engine default is used when this field is empty.")), h("dd", { "data-field": "ple_gpu" }, pleGpu.input),
    h("dt", { "data-field": "llama_keep" }, "Keep tokens", infoTip("Keep tokens", "Tokens from the start of the prompt never evicted (--keep; default 0, -1 all). llama.cpp only.")), h("dd", { "data-field": "llama_keep" }, llamaKeep.input),
    h("dt", { "data-field": "llama_split_mode" }, "Tensor parallelism", infoTip("Tensor parallelism", "Row parallelizes weights by rows and Tensor parallelizes weights and KV across GPUs (experimental). Requires a multi-GPU setup. llama.cpp only.")), h("dd", { "data-field": "llama_split_mode" }, llamaSplitMode.input),
  );
  addTab("cache", "Cache",
    ["llama_cache_ram", "llama_cache_reuse", "llama_swa_full", "llama_swa_checkpoints", "llama_ctx_checkpoints", "llama_defrag_thold"],
    h("dt", { "data-field": "llama_cache_ram" }, "Cache RAM cap", infoTip("Cache RAM cap", "Maximum prompt-cache size in MiB (--cache-ram, default 8192; 0 disables). llama.cpp only.")), h("dd", { "data-field": "llama_cache_ram" }, llamaCacheRam.input),
    h("dt", { "data-field": "llama_cache_reuse" }, "Cache reuse", infoTip("Cache reuse", "Minimum prompt-cache chunk reused via context shift between requests (--cache-reuse; default 64 tokens). Lower reuses more, higher wastes less. llama.cpp only.")), h("dd", { "data-field": "llama_cache_reuse" }, llamaCacheReuse.input),
    h("dt", { "data-field": "llama_swa_full" }, "SWA cache size", infoTip("SWA cache size", "Full-size sliding-window attention cache instead of the windowed default — better quality at long context but multiplies KV memory on SWA models (e.g. gpt-oss). llama.cpp only.")), h("dd", { "data-field": "llama_swa_full" }, llamaSwaFull.input),
    h("dt", { "data-field": "llama_swa_checkpoints" }, "SWA checkpoints", infoTip("SWA checkpoints", "Full SWA cache states kept for revisiting context outside the sliding window (--swa-checkpoints; default 40). Each checkpoint costs memory — the main RAM lever on SWA models like gpt-oss, 0 = context size. llama.cpp only.")), h("dd", { "data-field": "llama_swa_checkpoints" }, llamaSwaCheckpoints.input),
    h("dt", { "data-field": "llama_ctx_checkpoints" }, "Ctx checkpoints", infoTip("Ctx checkpoints", "Per-slot context checkpoints for the slot save/restore actions (--ctx-checkpoints; default 32) — pairs with the engine's Slot save/restore option. llama.cpp only.")), h("dd", { "data-field": "llama_ctx_checkpoints" }, llamaCtxCheckpoints.input),
    h("dt", { "data-field": "llama_defrag_thold" }, "Defrag threshold", infoTip("Defrag threshold", "KV fragmentation level that triggers cache defragmentation (--defrag-thold 0.0–1.0; default 0.1). Higher = less CPU on defrag, more wasted memory. llama.cpp only.")), h("dd", { "data-field": "llama_defrag_thold" }, llamaDefragThold.input),
  );
  addTab("speculative", "Speculative",
    ["llama_spec_n_max", "llama_spec_type", "llama_spec_ngram_match", "llama_spec_ngram_min", "llama_spec_ngram_max"],
    h("dt", { "data-field": "llama_spec_n_max" }, "Draft tokens", infoTip("Draft tokens", "Tokens the draft proposes per step (--spec-draft-n-max). DFlash2 drafts with block size 8 default to 7 here; other llama.cpp setups use the engine default. llama.cpp only.")), h("dd", { "data-field": "llama_spec_n_max" }, llamaSpecNMax.input),
    h("dt", { "data-field": "llama_spec_type" }, "Speculative decoding", infoTip("Speculative decoding", "MTP uses Qwen4's built-in prediction head. DSpark and DFlash use external draft heads. Ngram uses prompt history. MTP+Ngram combines both strategies. Auto lets llama.cpp detect the draft. llama.cpp only.")), h("dd", { "data-field": "llama_spec_type" }, llamaSpecType.input),
    h("dt", { "data-field": "llama_spec_ngram_match" }, "Ngram match", infoTip("Ngram match", "Lookup length for Ngram speculative decoding (--spec-ngram-mod-n-match). llama.cpp only.")), h("dd", { "data-field": "llama_spec_ngram_match" }, llamaSpecNgramMatch.input),
    h("dt", { "data-field": "llama_spec_ngram_min" }, "Ngram draft min", infoTip("Ngram draft minimum", "Minimum Ngram draft tokens (--spec-ngram-mod-n-min). llama.cpp only.")), h("dd", { "data-field": "llama_spec_ngram_min" }, llamaSpecNgramMin.input),
    h("dt", { "data-field": "llama_spec_ngram_max" }, "Ngram draft max", infoTip("Ngram draft maximum", "Maximum Ngram draft tokens (--spec-ngram-mod-n-max). llama.cpp only.")), h("dd", { "data-field": "llama_spec_ngram_max" }, llamaSpecNgramMax.input),
  );
  addTab("ane", "ANE",
    ["ane", "recalibrate_ane", "ane_ffn_share", "ane_ffn_minimum_rows", "ane_mlx", "ane_prefill", "ane_slots", "ane_image", "ane_video", "ane_audio", "ane_split"],
    h("dt", { "data-field": "ane" }, "ANE", infoTip("ANE (Splash)", "Use the Apple Neural Engine for supported prefill. Off runs prefill on the GPU alone. Splash-only.")), h("dd", { "data-field": "ane" }, splashAne.input),
    h("dt", { "data-field": "recalibrate_ane" }, "Recalibrate ANE", infoTip("Recalibrate ANE", "Recalibrate the ANE FFN share when the model loads. Splash-only.")), h("dd", { "data-field": "recalibrate_ane" }, recalibrateAne.input),
    h("dt", { "data-field": "ane_ffn_share" }, "ANE FFN share", infoTip("ANE FFN share", "Fixed Neural Engine share of dense FFN prefill. Splash-only.")), h("dd", { "data-field": "ane_ffn_share" }, aneFfnShare.input),
    h("dt", { "data-field": "ane_ffn_minimum_rows" }, "ANE minimum rows", infoTip("ANE minimum rows", "Least prefill rows that may use the ANE. Splash-only.")), h("dd", { "data-field": "ane_ffn_minimum_rows" }, aneFfnMinimumRows.input),
    h("dt", { "data-field": "ane_mlx" }, "ANE", infoTip("ANE (MLX-serve)", "Serve supported MLX dense packages on the ANE instead of the GPU.")), h("dd", { "data-field": "ane_mlx" }, mlxAne.input),
    h("dt", { "data-field": "ane_prefill" }, "ANE prefill", infoTip("ANE prefill", "Offload supported dense MLP prefill rows to the ANE.")), h("dd", { "data-field": "ane_prefill" }, mlxAnePrefill.input),
    h("dt", { "data-field": "ane_slots" }, "ANE slots", infoTip("ANE slots", "Concurrent requests using the ANE, from 1 to 4.")), h("dd", { "data-field": "ane_slots" }, mlxAneSlots.input),
    h("dt", { "data-field": "ane_image" }, "ANE image", infoTip("ANE image", "Use ANE for supported image/DiT blocks.")), h("dd", { "data-field": "ane_image" }, mlxAneImage.input),
    h("dt", { "data-field": "ane_video" }, "ANE video", infoTip("ANE video", "Use ANE for supported video/DiT blocks.")), h("dd", { "data-field": "ane_video" }, mlxAneVideo.input),
    h("dt", { "data-field": "ane_audio" }, "ANE audio", infoTip("ANE audio", "Use ANE for supported audio/DiT/ACE-Step blocks.")), h("dd", { "data-field": "ane_audio" }, mlxAneAudio.input),
    h("dt", { "data-field": "ane_split" }, "ANE split", infoTip("ANE split", "Fraction of media work sent to the ANE.")), h("dd", { "data-field": "ane_split" }, mlxAneSplit.input),
  );
  addTab("advanced", "Advanced",
    ["model_type", "llama_runner", "gguf_engine", "mlx_gguf", "llama_reasoning", "llama_reasoning_budget", "llama_reasoning_preserve", "llama_ple", "llama_mmproj", "llama_no_mmproj", "llama_lora", "llama_control_vector", "llama_override_tensor"],
    h("dt", { "data-field": "model_type" }, "Type", infoTip("Type", "What this model is — a pure-text LLM runs on MLX-serve without the vision encoder (--no-vision, saves memory), a VLM keeps vision enabled, embeddings are served for /v1/embeddings. MLX-serve-only: Splash ignores it.")), h("dd", { "data-field": "model_type" }, mtype.input),
    h("dt", { "data-field": "llama_runner" }, "llama.cpp runner", infoTip("llama.cpp runner", "Choose a custom imported llama.cpp build by tag. Default uses the general llama.cpp runner setting.")), h("dd", { "data-field": "llama_runner" }, llamaRunner.input),
    h("dt", { "data-field": "gguf_engine" }, "GGUF engine", infoTip("GGUF engine", "Which mlx-serve backend runs GGUF: ds4, llama.cpp or Auto. Independent from MLX GGUF.")), h("dd", { "data-field": "gguf_engine" }, ggufEngine.input),
    h("dt", { "data-field": "mlx_gguf" }, "MLX GGUF", infoTip("MLX GGUF", "Serve GGUF files on the MLX path with --mlx-gguf instead of llama.cpp/DS4. Experimental; No keeps mlx-serve's normal GGUF routing.")), h("dd", { "data-field": "mlx_gguf" }, mlxGGUF.input),
    h("dt", { "data-field": "llama_reasoning" }, "Reasoning", infoTip("Reasoning", "Enables or disables thinking/reasoning mode (--reasoning). llama.cpp only.")), h("dd", { "data-field": "llama_reasoning" }, llamaReasoning.input),
    h("dt", { "data-field": "llama_reasoning_budget" }, "Reasoning budget", infoTip("Reasoning budget", "Maximum tokens used for thinking (--reasoning-budget). 0 stops thinking immediately; -1 is unrestricted; a positive value limits it. llama.cpp only.")), h("dd", { "data-field": "llama_reasoning_budget" }, llamaReasoningBudget.input),
    h("dt", { "data-field": "llama_reasoning_preserve" }, "Preserve reasoning", infoTip("Preserve reasoning", "Keeps the reasoning trace across conversation turns (--reasoning-preserve). llama.cpp only.")), h("dd", { "data-field": "llama_reasoning_preserve" }, llamaReasoningPreserve.input),
    h("dt", { "data-field": "llama_ple" }, "Engram table", infoTip("Engram table", "Replaces Qwen4's bundled Engram table with a separate downloaded GGUF file (--ple). Choose BF16, Q8_0, Q5_1, or IQ4_NL from the Engram folder. Empty keeps the table embedded in the quant. llama.cpp only.")), h("dd", { "data-field": "llama_ple" }, llamaPle.input),
    h("dt", { "data-field": "llama_mmproj" }, "Vision projector", infoTip("Vision projector", "Path to the model's .mmproj file for multimodal GGUFs (--mmproj). llama.cpp auto-detects the projector in the model dir; Splash does not — on Splash a GGUF serves text-only unless the splash_mmproj override names the file. llama.cpp field.")), h("dd", { "data-field": "llama_mmproj" }, llamaMmproj.input),
    h("dt", { "data-field": "llama_no_mmproj" }, "Vision", infoTip("Vision", "On loads the multimodal projector when present; Off forbids it (--no-mmproj — saves memory on text-only use). llama.cpp only.")), h("dd", { "data-field": "llama_no_mmproj" }, llamaNoMmproj.input),
    h("dt", { "data-field": "llama_lora" }, "LoRA adapters", infoTip("LoRA adapters", "Comma-separated adapters: \"path=0.8\" scales (--lora-scaled), a bare path applies at scale 1 (--lora). Must match the base model's architecture. llama.cpp only.")), h("dd", { "data-field": "llama_lora" }, llamaLora.input),
    h("dt", { "data-field": "llama_control_vector" }, "Control vectors", infoTip("Control vectors", "Comma-separated .gguf control-vector files (--control-vector) steering generation style. Must match the base architecture. llama.cpp only.")), h("dd", { "data-field": "llama_control_vector" }, llamaControlVector.input),
    h("dt", { "data-field": "llama_override_tensor" }, "Tensor overrides", infoTip("Tensor overrides", "Advanced: regex=buffer rules (--override-tensor), e.g. exps=CPU keeps only expert tensors on the CPU — finer-grained than the MoE toggles. llama.cpp only.")), h("dd", { "data-field": "llama_override_tensor" }, llamaOverrideTensor.input),
  );
  const paintTabs = () => {
    for (const t of OPT_TABS) {
      const active = t.id === optTab;
      t.btn.classList.toggle("tab-active", active);
      t.btn.setAttribute("aria-selected", active ? "true" : "false");
      t.panel.style.display = active ? "" : "none";
    }
  };
  // tabs whose rows are all gated away by the engine disappear; the active
  // tab moves to the first visible one when it disappears
  const refreshTabs = () => {
    let fallback = "";
    for (const t of OPT_TABS) {
      const visible = Array.from(t.panel.querySelectorAll("dt")).some((dt) => (dt as HTMLElement).style.display !== "none");
      t.btn.style.display = visible ? "" : "none";
      if (visible && !fallback) fallback = t.id;
    }
    const cur = OPT_TABS.find((t) => t.id === optTab);
    if (cur && cur.btn.style.display === "none") optTab = fallback;
    paintTabs();
  };
  paintTabDirty = () => {
    for (const t of OPT_TABS) {
      const flag = t.btn.querySelector(".restart-flag");
      const on = t.keys.some((k) => dirty.has(k));
      if (on && !flag) t.btn.append(flagEl());
      else if (!on && flag) flag.remove();
    }
  };

  const body = h("div", { class: "modal-col" }, tabBar, panelsBox);
  const capsLine = body.querySelector("#caps-badges") as HTMLElement | null;
  const renderCaps = (caps: { vision: boolean; mmproj: string } | null) => {
    if (!capsLine) return;
    const badges: HTMLElement[] = [];
    if (caps && caps.vision) badges.push(capBadge("eye", "vision", "ok"));
    if (draftPath) {
      badges.push(capBadge("bolt", "draft · on", "ok"));
      if (/dflash2|mtp/i.test(draftPath)) badges.push(capBadge("layers", "mtp", "ok"));
    } else if (effEngine() !== "llama-cpp") {
      badges.push(capBadge("bolt", "draft · auto", "neutral"));
    }
    capsLine.replaceChildren(...badges);
  };
  void API.modelCapabilities(m.id).then(renderCaps).catch(() => renderCaps(null));
  const fmtDay = (ms: number) =>
    new Date(ms).toLocaleDateString(undefined, { month: "short", day: "numeric", year: "numeric" });
  const paintDownloadInfo = (info: Awaited<ReturnType<typeof API.modelDownloadInfo>>) => {
    const parts: string[] = [];
    if (info.repo) parts.push(info.repo);
    if (info.revision) {
      parts.push(`OID ${info.revision.slice(0, 12)}…`);
      downloadInfoEl.title = info.revision;
    } else if (info.repo) {
      parts.push("OID not recorded");
    }
    if (info.revision_date_ms) parts.push(`revision ${fmtDay(info.revision_date_ms)}`);
    if (info.downloaded_ms) parts.push(`downloaded ${fmtDay(info.downloaded_ms)}`);
    downloadInfoEl.textContent = parts.join(" · ");
  };
  void API.modelDownloadInfo(m.id).then(paintDownloadInfo).catch(() => {});
  // the sticky Save footer lives at the scroll bottom (modal-body is the
  // scroll container; the body's 1rem bottom padding is offset out)
  draftControl = body.querySelector(".draft-control");
  body.append(footer);
  // modal footer bar: Load/Unload live outside the scroll (always at hand)
  const foot = h("div", { class: "modal-foot" },
    h("span", { class: "muted", style: "margin-right:auto;font-size:0.7rem" },
      "Load restarts the engine with this model and options; unload stops it (soft weight release first)."),
    h("button", { class: "btn btn-primary", onclick: async () => {
      // the same watched flow as the row's Load: progress and errors
      // surface on the model row / error modal, not a silent close
      m2.close();
      await doLoad(m);
    } }, "Load"),
    h("button", { class: "btn btn-danger", onclick: async () => {
      try { await doUnload(m); m2.close(); } catch (e) { alert(String(e)); }
    } }, "Unload"),
  );

  // engine-dependent field visibility: splash-only fields hide on
  // mlx-serve and vice versa; the conditional mlx-serve fields follow
  // their gate (kv_attn_mode needs a quant mode, embedding_max_length
  // needs the embeddings type, gguf_engine needs a gguf model)
  const updateVisibility = () => {
    const mlx = effEngine() === "mlx-serve";
    const lcpp = effEngine() === "llama-cpp";
    const show = (k: string, on: boolean) => {
      body.querySelectorAll(`[data-field="${k}"]`).forEach((el) => { (el as HTMLElement).style.display = on ? "" : "none"; });
    };
    show("kv_format", !mlx && !lcpp);
    show("ane", !mlx && !lcpp);
    show("recalibrate_ane", !mlx && !lcpp);
    show("ane_ffn_share", !mlx && !lcpp);
    show("ane_ffn_minimum_rows", !mlx && !lcpp);
    show("ane_mlx", mlx);
    show("ane_prefill", mlx);
    show("ane_slots", mlx);
    show("ane_image", mlx);
    show("ane_video", mlx);
    show("ane_audio", mlx);
    show("ane_split", mlx);
    show("state_format", !mlx && !lcpp);
    show("expert_memory", !mlx && !lcpp);
    show("ple_memory", !mlx && !lcpp);
    show("cached_states", !mlx && !lcpp);
    show("sparse_kv_memory", !mlx && !lcpp);
    show("verify_rows", !mlx && !lcpp);
    show("activations", !mlx && !lcpp);
    show("max_concurrent_requests", !mlx && !lcpp);
    show("kv_quant", mlx || lcpp);
    show("kv_attn_mode", mlx && (kvQuant.read() === "4" || kvQuant.read() === "8"));
    show("llama_parallel", lcpp);
    for (const k of ["llama_flash_attn", "llama_swa_full", "llama_gpu_layers", "llama_cpu_moe", "llama_n_cpu_moe", "llama_batch_size", "llama_ubatch_size", "llama_kv_unified", "llama_kv_unified_per_slot", "llama_cache_ram", "llama_load_mode", "llama_threads", "llama_keep", "llama_spec_n_max", "llama_spec_type", "llama_spec_ngram_match", "llama_spec_ngram_min", "llama_spec_ngram_max", "llama_split_mode", "llama_reasoning_budget", "llama_fit", "llama_fit_target", "llama_reasoning", "llama_reasoning_preserve", "llama_ple", "llama_mmproj", "llama_no_mmproj", "llama_kv_offload", "llama_threads_batch", "llama_swa_checkpoints", "llama_defrag_thold", "llama_cache_reuse", "llama_ctx_checkpoints", "llama_lora", "llama_control_vector", "llama_override_tensor"]) show(k, lcpp);
    show("model_type", mlx);
    show("embedding_max_length", mlx && mtype.read() === "embeddings");
    show("gguf_engine", mlx && m.format === "gguf");
    show("mlx_gguf", mlx && m.format === "gguf");
    show("prefill_chunk", mlx);
    show("ple_gpu", mlx);
    show("llama_runner", lcpp);
    refreshDraftOptions();
    refreshTabs();
  };
  onVisibilityChange = updateVisibility;
  updateVisibility();
  renderDirty();
  const m2 = Modal(displayName(m), body, { full: true });
  m2.el.append(foot);
  return m2;
}
