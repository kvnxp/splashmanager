import { h } from "./ui";

// uncaught frontend errors surface as a toast — silent failures ("click
// does nothing") are otherwise invisible
window.addEventListener("unhandledrejection", (e) => {
  const r = (e as PromiseRejectionEvent).reason;
  Toast("error: " + (r?.message ?? String(r)));
});
window.addEventListener("error", (e) => {
  Toast("error: " + ((e as ErrorEvent).message ?? "unknown"));
});
import { events, type DownloadJob, type EngineKind } from "./mygo";
import { state, onStateChange } from "./state";
import { StatusDot } from "./components/status-dot";
import { DashboardView } from "./views/dashboard";
import { ModelsView, applyModelCheckResults, openModelSettings, setModelUpdateCountListener } from "./views/models";
import { DownloadView, engineInstallsSection, jobsSection, sampleJobSpeeds, type EngineInstallView } from "./views/downloads";
import { ProfilesView } from "./views/profiles";
import { SessionsView } from "./views/sessions";
import { BenchmarkView } from "./views/benchmark";
import { LogsView } from "./views/logs";
import { IntegrationsView } from "./views/integrations";
import { SettingsView, type SettingsSection } from "./views/settings";
import { Toast } from "./components/toast";
import { Modal, openModal } from "./components/modal";
import { API } from "./mygo";
import { engineChangelogURL } from "./engine-changelog";

interface Window {
  __splashEngineUpdates?: {
    count: () => number;
    toggle: () => void;
  };
}

const ICONS: Record<string, string> = {
  dashboard: '<circle cx="8" cy="8" r="6.2"/><path d="M8 4.8v3.2l2 1.6"/>',
  models: '<path d="M8 1.8 13.8 5v6L8 14.2 2.2 11V5Z"/><path d="M2.2 5 8 8.2 13.8 5M8 8.2v6"/>',
  downloads: '<path d="M8 2.2v7"/><path d="M5.2 6.6 8 9.4l2.8-2.8"/><path d="M3.2 13.6h9.6"/>',
  sessions: '<path d="M4.7 2.2h6.6c.6 0 1 .4 1 1v10.4l-4.3-2.4-4.3 2.4V3.2c0-.6.4-1 1-1Z"/><path d="M6.2 5.2h3.6"/>',
  profiles: '<path d="M2.5 5h7M12.5 5h1M2.5 11h1M6.5 11h7"/><circle cx="10.7" cy="5" r="1.7"/><circle cx="4.7" cy="11" r="1.7"/>',
  logs: '<rect x="2.5" y="2.5" width="11" height="11" rx="2"/><path d="M5 6h6M5 8.5h6M5 11h3.5"/>',
  integrations: '<path d="M6.5 9.5 3 6.5a2.2 2.2 0 0 1 3-3l3 3.2M9.5 6.5 13 9.5a2.2 2.2 0 0 1-3 3l-3-3.2"/>',
  settings: '<circle cx="8" cy="8" r="2.2"/><path d="M8 1.8v2M8 12.2v2M1.8 8h2M12.2 8h2M3.6 3.6 5 5M11 11l1.4 1.4M12.4 3.6 11 5M5 11l-1.4-1.4"/>',
  benchmark: '<path d="M8 1.5 13 4v4c0 3.5-2.5 6.5-5 8.5-2.5-2-5-5-5-8.5V4Z"/><path d="M8 6v5"/>',
  exit: '<path d="M9 2.5H3.5v11H9"/><path d="M10 5.5 12.5 8 10 10.5"/><path d="M12.5 8H6"/>',
};

const GROUPS: { label: string; items: { id: string; label: string; view: () => HTMLElement }[] }[] = [
  { label: "Server", items: [{ id: "dashboard", label: "Dashboard", view: () => DashboardView() }, { id: "benchmark", label: "Benchmark", view: () => BenchmarkView() }] },
  { label: "Models", items: [{ id: "models", label: "Models", view: () => ModelsView() }, { id: "downloads", label: "Download", view: () => DownloadView() }, { id: "sessions", label: "Sessions", view: () => SessionsView() }, { id: "profiles", label: "Profiles", view: () => ProfilesView() }] },
  {
    label: "App",
    items: [
      { id: "logs", label: "Logs", view: () => LogsView() },
      { id: "integrations", label: "Integrations", view: () => IntegrationsView() },
    ],
  },
];

type NavId = string;

export function App(root: HTMLElement) {
  const sidebar = h("nav", { class: "sidebar" });
  const statusLabel = h("span", { class: "connection-label muted" }, "—");
  const updateBadge = h("span", { class: "badge ok", style: "display:none;min-width:1rem;text-align:center" }, "");
  // The bell is always visible next to the downloads button: dimmed with
  // no badge at zero pending (renderUpdateBadge restores full opacity
  // when updates appear), and inert to clicks while nothing is pending.
  const updateBell = h("button", {
    class: "btn btn-ghost",
    style: "padding:4px 6px;opacity:0.45",
    title: "No engine updates pending",
    "aria-label": "Engine updates (none pending)",
    onclick: () => {
      const pending = (window as any).__splashEngineUpdates?.count?.() ?? 0;
      if (pending > 0) window.dispatchEvent(new CustomEvent("splash:toggle-engine-updates"));
    },
  });
  updateBell.append("🔔", updateBadge);
  const content = h("main", { class: "content" });

  let active: NavId | "settings" = "dashboard";
  let settingsSection: SettingsSection = "General";

  const SETTINGS_CHILDREN: { id: SettingsSection; label: string }[] = [
    { id: "General", label: "General" },
    { id: "API", label: "API" },
    { id: "Engine", label: "Engine" },
  ];

  const view = () => {
    if (active === "settings") return SettingsView(settingsSection);
    const item = GROUPS.flatMap((g) => g.items).find((n) => n.id === active)!;
    return item.view();
  };

  const show = () => content.replaceChildren(view());

  const icon = (id: string) => {
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("viewBox", "0 0 16 16");
    svg.setAttribute("class", "sidebar-svg");
    svg.innerHTML = ICONS[id] ?? "";
    return svg;
  };

  // the Download item carries the global downloads-center badge: the count
  // of active downloads, visible from any view (updated by the poll below)
  let dlBadge: HTMLElement | null = null;
  let modelsBadge: HTMLElement | null = null;
  let modelsUpdateTotal = 0;
  const navButton = (id: NavId | "settings", label: string, sub = false) =>
    h("button", {
      class: `sidebar-item ${sub ? "sidebar-sub" : ""} ${id === active ? "active" : ""}`,
      onclick: () => {
        active = id;
        renderNav();
        show();
      },
    },
      ...(sub ? [] : [h("span", { class: "sidebar-icon" }, icon(id))]),
      label,
      ...(id === "downloads"
        ? [(dlBadge = h("span", { class: "badge ok nav-badge", style: "display:none" }, ""))]
        : []),
      ...(id === "models"
        ? [(modelsBadge = h("span", { class: "badge warn nav-badge", style: modelsUpdateTotal > 0 ? "" : "display:none" }, modelsUpdateTotal > 0 ? String(modelsUpdateTotal) : ""))]
        : []),
    );

  // Titlebar downloads panel: a floating, non-modal list (newest first,
  // jobsSection sorts) reachable from any view via the download button
  // next to the bell. No backdrop and no focus trap — the app stays
  // usable while it is open; it closes from the button, its ×, or Esc.
  let downloadsPanel: HTMLElement | null = null;
  let downloadsPanelBody: HTMLElement | null = null;
  let downloadsOpen = false;
  let dlLastJobs: DownloadJob[] = [];
  let dlLastInstalls: EngineInstallView[] = [];
  const DOWNLOAD_KINDS: [EngineKind, string][] = [["splash", "Splash"], ["mlx-serve", "mlx-serve"], ["llama-cpp", "llama.cpp"]];
  const ENGINE_BUSY = /^(starting|downloading|installing)/;
  const dlPanelSamples = new Map<string, { at: number; done: number; rate: number }>();
  const downloadBadge = h("span", { class: "badge ok", style: "display:none;min-width:1rem;text-align:center" }, "");
  const downloadBtn = h("button", {
    class: "btn btn-ghost",
    style: "padding:4px 6px",
    title: "Downloads",
    "aria-label": "Downloads",
    "aria-expanded": "false",
    onclick: () => toggleDownloadsPanel(),
  });
  {
    const svg = icon("downloads");
    svg.style.width = "16px";
    svg.style.height = "16px";
    downloadBtn.append(svg, downloadBadge);
  }
  function renderDownloadsPanel() {
    if (!downloadsPanelBody) return;
    const speeds = sampleJobSpeeds(dlPanelSamples, dlLastJobs);
    const parts = [
      engineInstallsSection(dlLastInstalls),
      jobsSection(dlLastJobs, speeds, false),
    ].filter((x): x is HTMLElement => x !== null);
    downloadsPanelBody.replaceChildren(...(parts.length ? parts : [h("div", { class: "muted", style: "padding:8px 2px" }, "No downloads yet")]));
  }
  function ensureDownloadsPanel(): HTMLElement {
    if (downloadsPanel) return downloadsPanel;
    const el = document.createElement("div");
    el.style.cssText = "position:fixed;top:40px;right:16px;width:min(430px,94vw);max-height:min(72vh,640px);overflow-y:auto;background:var(--card,#fff);color:var(--fg,#111);border:1px solid var(--hairline);border-radius:12px;box-shadow:0 12px 32px rgba(0,0,0,.18);z-index:50;padding:10px 12px";
    const closeBtn = h("button", { class: "btn btn-ghost", style: "padding:2px 8px", title: "Close", "aria-label": "Close downloads", onclick: () => closeDownloadsPanel() }, "×");
    downloadsPanelBody = h("div", {});
    el.append(
      h("div", { style: "display:flex;align-items:center;justify-content:space-between;margin-bottom:2px" },
        h("h3", { style: "margin:0" }, "Downloads"),
        closeBtn),
      downloadsPanelBody,
    );
    document.body.append(el);
    downloadsPanel = el;
    return el;
  }
  function toggleDownloadsPanel() {
    downloadsOpen = !downloadsOpen;
    const el = ensureDownloadsPanel();
    el.hidden = !downloadsOpen;
    downloadBtn.setAttribute("aria-expanded", String(downloadsOpen));
    if (downloadsOpen) renderDownloadsPanel();
  }
  function closeDownloadsPanel() {
    if (!downloadsOpen) return;
    downloadsOpen = false;
    if (downloadsPanel) downloadsPanel.hidden = true;
    downloadBtn.setAttribute("aria-expanded", "false");
    downloadBtn.focus();
  }
  window.addEventListener("keydown", (e) => {
    if (e.key === "Escape") closeDownloadsPanel();
  });

  // downloads-center poll: badge count in the sidebar, toast when a job
  // finishes (seen map makes the toast fire once per job)
  const dlSeen = new Map<string, string>();
  const pollDownloads = () => {
    void (async () => {
      const [js, installs] = await Promise.all([
        API.downloads().catch(() => null),
        Promise.all(DOWNLOAD_KINDS.map(async ([kind, label]): Promise<EngineInstallView> => ({
          kind,
          label,
          status: await API.engineInstallStatusFor(kind).catch(() => ""),
          progress: await API.engineInstallProgressFor(kind).catch(() => 0),
        }))),
      ]);
      if (!js) return; // backend busy — keep the last known state
      let active = 0;
      const now = new Map<string, string>();
      for (const j of js) {
        now.set(j.id, j.status);
        if (j.status === "downloading" || j.status === "queued") active++;
        const prev = dlSeen.get(j.id);
        if (prev && prev !== "done" && j.status === "done") {
          Toast(`${j.repo} downloaded — available in Models`);
        }
      }
      dlSeen.clear();
      for (const [k, v] of now) dlSeen.set(k, v);
      dlLastJobs = js;
      state.downloads = js;
      dlLastInstalls = installs;
      // the badge counts every active transfer: model downloads plus
      // busy engine installs
      const totalActive = active + installs.filter((i) => ENGINE_BUSY.test(i.status)).length;
      if (dlBadge) {
        dlBadge.textContent = totalActive > 0 ? String(totalActive) : "";
        dlBadge.style.display = totalActive > 0 ? "" : "none";
      }
      downloadBadge.textContent = totalActive > 0 ? String(totalActive) : "";
      downloadBadge.style.display = totalActive > 0 ? "" : "none";
      downloadBtn.setAttribute("aria-label", totalActive > 0 ? `Downloads (${totalActive} active)` : "Downloads");
      if (downloadsOpen) renderDownloadsPanel();
    })().catch(() => { /* backend busy */ });
  };
  window.setInterval(() => {
    if (!document.body.isConnected) return;
    pollDownloads();
  }, 2500);
  pollDownloads();

  // Exit offers both close modes: front keeps the engine serving in the
  // background; complete unloads the model first. Both run the real quit
  // sequence on the Go side (the router stops when no engine runs).
  const runExit = (complete: boolean) => {
    void API.exitApp(complete).catch((e: unknown) => {
      Toast(`Exit failed: ${e instanceof Error ? e.message : String(e)}`);
    });
  };
  const openExitDialog = () => {
    const body = h("div", {},
      h("p", { style: "margin:0 0 4px" }, "Exit SplashManager"),
      h("p", { class: "muted", style: "margin:0 0 12px" }, state.model ? `Model loaded: ${state.model}` : "No model loaded"),
      h("div", { class: "row", style: "justify-content:flex-end;gap:8px" },
        h("button", { class: "btn btn-primary", onclick: () => { dlg.close(); runExit(false); } }, "Exit front"),
        h("button", { class: "btn", onclick: () => { dlg.close(); runExit(true); } }, "Exit complete"),
      ),
    );
    const dlg = Modal("Exit", body);
    openModal(dlg);
  };

  const renderNav = () => {
    const settingsOpen = active === "settings";
    sidebar.replaceChildren(
      h("div", { class: "sidebar-brand" }, "SplashManager"),
      ...GROUPS.flatMap((g) => [
        h("div", { class: "sidebar-section" }, g.label),
        ...g.items.map((n) => navButton(n.id, n.label)),
      ]),
      h("div", { class: "sidebar-section" }, "Settings"),
      navButton("settings", "Settings"),
      ...(settingsOpen ? SETTINGS_CHILDREN.map((c) =>
        h("button", {
          class: `sidebar-item sidebar-sub ${settingsSection === c.id ? "active" : ""}`,
          onclick: () => {
            settingsSection = c.id;
            show();
            renderNav();
          },
        }, c.label),
      ) : []),
      h("button", {
        class: "sidebar-item sidebar-exit",
        title: "Exit",
        "aria-label": "Exit",
        onclick: openExitDialog,
      }, h("span", { class: "sidebar-icon" }, icon("exit")), "Exit"),
    );
  };

  const renderStatus = () => {
    statusLabel.textContent = state.online ? `${state.model || "online"}` : "offline";
  };
  onStateChange(renderStatus);
  const renderUpdateBadge = () => {
    const updateCtrl = (window as any).__splashEngineUpdates;
    const pending = typeof updateCtrl?.count === "function" ? updateCtrl.count() : 0;
    updateBadge.textContent = pending > 0 ? String(pending) : "";
    updateBadge.style.display = pending > 0 ? "" : "none";
    // always visible: dimmed at zero pending, full opacity with badge above
    updateBell.style.opacity = pending > 0 ? "" : "0.45";
    updateBell.title = pending > 0 ? "Engine updates" : "No engine updates pending";
    updateBell.setAttribute("aria-label", pending > 0 ? `Engine updates (${pending})` : "Engine updates (none pending)");
  };
  window.addEventListener("splash:engine-updates-changed", renderUpdateBadge);

  root.classList.add("app-shell");
  root.append(
    sidebar,
    h("div", { class: "titlebar" }, h("div", { class: "spacer" }),
      h("div", { class: "titlebar-status" }, downloadBtn, updateBell, statusLabel, StatusDot(state.online))),
    content,
  );

  // The dashboard view registers its own in-place onStateChange listener
  // (dashboard.ts) and updates live; rebuild it here and a new listener is
  // added on every tick without ever being removed, so the set grows until
  // setState runs a synchronous chain that starves the main thread.

  // tray menu items ask the page to switch views; "model:<id>" opens that
  // model's settings on the Models view
  events.navigate.on((view: string) => {
    if (view.startsWith("model:")) {
      active = "models";
      renderNav();
      show();
      void openModelSettings(view.slice("model:".length));
      return;
    }
    if (view !== "settings" && !GROUPS.some((g) => g.items.some((n) => n.id === view))) return;
    active = view;
    renderNav();
    show();
  });

  // --- Engine update notifications ---
  // When a managed engine has a release newer than the installed one, a
  // floating notice is shown once per session (dismissals persist in
  // localStorage). Checked at startup and every few minutes while the app
  // is open, and never interrupting an install in progress.
  const ENGINE_KINDS: EngineKind[] = ["splash", "mlx-serve", "llama-cpp"];
  const shownUpdates = new Set<string>();
  const updateDismissedKey = (kind: EngineKind, version: string) =>
    `splashmanager:engine-update-dismissed:${kind}:${version}`;
  const isUpdateDismissed = (kind: EngineKind, version: string) => {
    try { return localStorage.getItem(updateDismissedKey(kind, version)) === "1"; }
    catch { return false; }
  };
  const markUpdateDismissed = (kind: EngineKind, version: string) => {
    try { localStorage.setItem(updateDismissedKey(kind, version), "1"); }
    catch { /* no storage: shown again once per session */ }
  };
  const engineLabel = (kind: EngineKind) =>
    kind === "splash" ? "Splash" : kind === "mlx-serve" ? "MLX-serve" : "llama.cpp";
  const latestVersionFor = async (kind: EngineKind): Promise<string> => {
    try {
      if (kind === "llama-cpp") return await API.latestLlamaCppVersion().catch(() => "");
      return await API.latestEngineVersionFor(kind).catch(() => "");
    } catch { return ""; }
  };
  const currentVersionFor = async (kind: EngineKind): Promise<string | null> => {
    const versions = await API.installedEnginesFor(kind).catch(() => []);
    const cur = versions.find((e) => e.current);
    return cur ? cur.version : null;
  };

  // Engine update notice panel: floating list in the bottom-right corner,
  // newest at the bottom. It does not block the app; the Dashboard bell
  // toggles its visibility and shows the pending count.
  const updateContainerStyle =
    "position:fixed;bottom:24px;right:24px;width:min(360px,94vw);max-height:70vh;" +
    "overflow-y:auto;display:flex;flex-direction:column;gap:8px;" +
    "background:transparent;color:inherit;" +
    "z-index:10000;padding:0;font-size:0.85rem;line-height:1.35;pointer-events:auto";
  let updateContainer: HTMLElement | null = null;
  let updatesVisible = true;
  // One pending card per engine kind: a newer release replaces the older
  // pending card for that engine instead of stacking another one.
  const pendingByKey = new Map<EngineKind, { kind: EngineKind; current: string | null; latest: string }>();

  // App self-update: a pending card when a newer GitHub release exists
  // (SplashManager itself, not an engine). The × button hides it for
  // this session; Dismiss persists per version, like engine notices.
  let appUpdate: { current: string; latest: string; htmlUrl: string; writable: boolean } | null = null;
  let shownAppUpdateVersion = "";
  const appUpdateDismissedKey = (version: string) => `splashmanager:app-update-dismissed:${version}`;
  const isAppUpdateDismissed = (version: string) => {
    try { return localStorage.getItem(appUpdateDismissedKey(version)) === "1"; }
    catch { return false; }
  };
  const markAppUpdateDismissed = (version: string) => {
    try { localStorage.setItem(appUpdateDismissedKey(version), "1"); }
    catch { /* no storage: shown again once per session */ }
  };

  const ensureUpdateContainer = () => {
    if (updateContainer) return updateContainer;
    const el = document.createElement("div");
    el.style.cssText = updateContainerStyle;
    el.hidden = !updatesVisible;
    document.body.append(el);
    updateContainer = el;
    return el;
  };

  const renderUpdateList = () => {
    if (!updateContainer) return;
    updateContainer.replaceChildren();
    let hasAny = false;
    for (const item of pendingByKey.values()) {
      hasAny = true;
      const { kind, current, latest } = item;
      const accent = `var(--engine-${kind})`;
      const card = document.createElement("div");
      card.dataset.engine = kind;
      card.style.cssText =
        "border:1px solid var(--hairline,#cbd5e1);border-left:4px solid " + accent + ";background:var(--card,#ffffff);" +
        "color:var(--fg,#0f172a);border-radius:8px;box-shadow:0 6px 16px rgba(0,0,0,0.08);" +
        "padding:10px 12px;display:flex;flex-direction:column;gap:6px;font-size:0.85rem;" +
        "line-height:1.35;pointer-events:auto";
      card.innerHTML = `
        <div style="display:flex;align-items:flex-start;justify-content:space-between;gap:8px">
          <div style="min-width:0">
            <div style="font-weight:600;color:${accent}">Update available for ${engineLabel(kind)}</div>
            <div style="opacity:0.75;font-size:0.8rem">Current ${current ?? "unknown"} → ${latest}</div>
            <div style="margin-top:6px;font-size:0.78rem;opacity:0.8">Downloads and applies automatically.</div>
          </div>
          <button aria-label="Close" style="background:none;border:none;font-size:1.2rem;line-height:1;padding:2px 6px;cursor:pointer;opacity:0.5">&times;</button>
        </div>
        <div style="display:flex;gap:6px;margin-top:8px">
          <button class="btn btn-ghost" style="flex:1">Dismiss</button>
          <button class="btn btn-ghost btn-changelog" style="flex:1">View changelog</button>
          <button class="btn btn-primary" style="flex:1">Install now</button>
        </div>
      `;
      const closeBtn = card.querySelector("button[aria-label='Close']") as HTMLButtonElement | null;
      const dismissBtn = card.querySelector("button.btn-ghost:not(.btn-changelog)") as HTMLButtonElement | null;
      const changelogBtn = card.querySelector("button.btn-changelog") as HTMLButtonElement | null;
      const installBtn = card.querySelector("button.btn-primary") as HTMLButtonElement | null;

      const removeNotice = () => {
        if (pendingByKey.get(kind)?.latest === latest) pendingByKey.delete(kind);
        if (updateContainer && card.parentElement === updateContainer) updateContainer.removeChild(card);
        if (pendingByKey.size === 0 && updateContainer) {
          updateContainer.hidden = true;
          updateContainer.replaceChildren();
        }
        window.dispatchEvent(new CustomEvent("splash:engine-updates-changed"));
      };
      const dismissUpdate = () => {
        markUpdateDismissed(kind, latest);
        shownUpdates.add(`${kind}:${latest}`);
        removeNotice();
      };
      closeBtn?.addEventListener("click", removeNotice);
      dismissBtn?.addEventListener("click", dismissUpdate);
      changelogBtn?.addEventListener("click", async () => {
        try { await API.openURL(engineChangelogURL(kind, latest)); }
        catch (e) { alert(String(e)); }
      });
      installBtn?.addEventListener("click", async () => {
        removeNotice();
        try {
          await API.installEngineWebFor(kind, latest);
          Toast(`Update for ${engineLabel(kind)} started — check Logs`);
        } catch (e) { alert(String(e)); }
      });
      card.addEventListener("click", (e) => { if (e.target === card) removeNotice(); });
      updateContainer.append(card);
    }
    if (appUpdate) {
      hasAny = true;
      const { current, latest, htmlUrl, writable } = appUpdate;
      const accent = "var(--accent)";
      const card = document.createElement("div");
      card.dataset.appUpdate = latest;
      card.style.cssText =
        "border:1px solid var(--hairline,#cbd5e1);border-left:4px solid " + accent + ";background:var(--card,#ffffff);" +
        "color:var(--fg,#0f172a);border-radius:8px;box-shadow:0 6px 16px rgba(0,0,0,0.08);" +
        "padding:10px 12px;display:flex;flex-direction:column;gap:6px;font-size:0.85rem;" +
        "line-height:1.35;pointer-events:auto";
      card.innerHTML = `
        <div style="display:flex;align-items:flex-start;justify-content:space-between;gap:8px">
          <div style="min-width:0">
            <div style="font-weight:600;color:${accent}">Update available for SplashManager</div>
            <div style="opacity:0.75;font-size:0.8rem">Current ${current || "unknown"} → ${latest}</div>
            <div style="margin-top:6px;font-size:0.78rem;opacity:0.8">${writable ? "Downloads and installs, then the app reopens updated." : "This copy can't update itself — download it from the release page."}</div>
          </div>
          <button aria-label="Close" style="background:none;border:none;font-size:1.2rem;line-height:1;padding:2px 6px;cursor:pointer;opacity:0.5">&times;</button>
        </div>
        <div style="display:flex;gap:6px;margin-top:8px">
          <button class="btn btn-ghost" style="flex:1">Dismiss</button>
          <button class="btn btn-ghost btn-changelog" style="flex:1">Release notes</button>
          <button class="btn btn-primary" style="flex:1">${writable ? "Update" : "Download"}</button>
        </div>
      `;
      const closeBtn = card.querySelector("button[aria-label='Close']") as HTMLButtonElement | null;
      const dismissBtn = card.querySelector("button.btn-ghost:not(.btn-changelog)") as HTMLButtonElement | null;
      const notesBtn = card.querySelector("button.btn-changelog") as HTMLButtonElement | null;
      const updateBtn = card.querySelector("button.btn-primary") as HTMLButtonElement | null;
      const hideCard = () => { appUpdate = null; renderUpdateList(); };
      const dismissAppUpdate = () => { markAppUpdateDismissed(latest); hideCard(); };
      closeBtn?.addEventListener("click", hideCard);
      dismissBtn?.addEventListener("click", dismissAppUpdate);
      notesBtn?.addEventListener("click", async () => {
        try { await API.openURL(htmlUrl); }
        catch (e) { alert(String(e)); }
      });
      updateBtn?.addEventListener("click", () => {
        const actionBtn = h("button", {
          class: "btn btn-primary",
          onclick: async () => {
            dlg.close();
            if (!writable) {
              try { await API.openURL(htmlUrl); }
              catch (e) { alert(String(e)); }
              return;
            }
            try {
              await API.installAppUpdate();
            } catch (e) {
              Toast(`App update failed to start: ${e instanceof Error ? e.message : String(e)}`);
              return;
            }
            hideCard();
            Toast("Updating SplashManager — the app will close and reopen");
          },
        }, writable ? "Update now" : "Open release page");
        const body = h("div", {},
          h("p", { style: "margin:0 0 12px" },
            writable
              ? `SplashManager ${latest} will be downloaded and installed. The app will close and reopen updated — your models and settings stay untouched.`
              : `This copy of SplashManager can't replace itself because it isn't running from a writable location. Open the GitHub release page to download version ${latest} manually.`),
          h("div", { class: "row", style: "justify-content:flex-end;gap:8px" },
            h("button", { class: "btn", onclick: () => { dlg.close(); } }, "Cancel"),
            actionBtn,
          ),
        );
        const dlg = Modal(writable ? "Update SplashManager" : "Download SplashManager", body);
        openModal(dlg);
      });
      card.addEventListener("click", (e) => { if (e.target === card) hideCard(); });
      updateContainer.append(card);
    }
    updateContainer.hidden = !hasAny || !updatesVisible;
    window.dispatchEvent(new CustomEvent("splash:engine-updates-changed"));
  };

  const toggleUpdates = () => {
    updatesVisible = !updatesVisible;
    if (updateContainer) updateContainer.hidden = !updatesVisible || (pendingByKey.size === 0 && !appUpdate);
  };

  // Bell count: pending engine cards + the app card when one is showing.
  (window as any).__splashEngineUpdates = {
    count: () => pendingByKey.size + (appUpdate ? 1 : 0),
    toggle: toggleUpdates,
  };
  renderUpdateBadge();

  window.addEventListener("splash:toggle-engine-updates", toggleUpdates);

  // Per-kind engine update check. Automatic runs honor the per-engine
  // Settings toggles (launch options engine_update_checks_<kind> /
  // engine_update_notifications_<kind>, default on); a manual recheck
  // (force) bypasses both and the shown-once guard, but still respects
  // a persisted Dismiss. Returns true when the pending set changed.
  const checkEngineKind = async (kind: EngineKind, force = false): Promise<boolean> => {
    const opts = (await API.launchOptions().catch(() => ({}))) as Record<string, string>;
    if (!force && opts[`engine_update_checks_${kind}`] === "off") return false;
    const status = await API.engineInstallStatusFor(kind).catch(() => "");
    if (/^(starting|downloading|installing)/.test(status)) return false; // never interrupt an install in progress
    const latest = await latestVersionFor(kind);
    if (!latest) return false;
    const current = await currentVersionFor(kind);
    if (current === latest) {
      // installed version caught up (e.g. via Settings): drop the stale card
      return pendingByKey.delete(kind);
    }
    if (isUpdateDismissed(kind, latest)) return false;
    if (!force) {
      if (opts[`engine_update_notifications_${kind}`] === "off") return false;
      if (shownUpdates.has(`${kind}:${latest}`)) return false;
    }
    shownUpdates.add(`${kind}:${latest}`);
    // One card per engine: the newest release replaces any older pending
    // card for this engine (delete + set also moves it to the bottom).
    pendingByKey.delete(kind);
    pendingByKey.set(kind, { kind, current, latest });
    return true;
  };

  const checkEngineUpdates = async () => {
    const el = ensureUpdateContainer();
    let changed = false;
    for (const kind of ENGINE_KINDS) {
      if (await checkEngineKind(kind)) changed = true;
    }
    if (changed) updatesVisible = true;
    if (changed || el.children.length === 0) renderUpdateList();
  };

  window.addEventListener("splash:recheck-engine-update", (e) => {
    void (async () => {
      const kind = (e as CustomEvent<{ kind?: string }>).detail?.kind as EngineKind | undefined;
      if (!kind || !ENGINE_KINDS.includes(kind)) return;
      ensureUpdateContainer();
      if (await checkEngineKind(kind, true)) {
        updatesVisible = true;
        renderUpdateList();
      }
    })();
  });
  window.addEventListener("splash:engine-update-settings-changed", (e) => {
    void (async () => {
      const kind = (e as CustomEvent<{ kind?: string }>).detail?.kind as EngineKind | undefined;
      if (!kind || !ENGINE_KINDS.includes(kind)) return;
      const opts = (await API.launchOptions().catch(() => ({}))) as Record<string, string>;
      if (opts[`engine_update_notifications_${kind}`] === "off") {
        const had = pendingByKey.get(kind);
        if (had) {
          pendingByKey.delete(kind);
          // clear the shown guard so re-enabling notifications reshows
          // (the automatic path stays gated off while they are off)
          shownUpdates.delete(`${kind}:${had.latest}`);
          renderUpdateList();
        }
        return;
      }
      ensureUpdateContainer();
      if (await checkEngineKind(kind)) {
        updatesVisible = true;
        renderUpdateList();
      }
    })();
  });

  // App self-update check on the same cadence as the engine checks:
  // shows the card once per version (dismissals persist, × hides for
  // the session) and drops it once the running version catches up.
  // Automatic runs honor the Settings → General toggles (launch
  // options app_update_checks / app_update_notifications, default on);
  // a manual recheck (force) bypasses both but still respects a
  // persisted Dismiss.
  const checkAppUpdate = async (force = false) => {
    const opts = (await API.launchOptions().catch(() => ({}))) as Record<string, string>;
    if (!force && opts.app_update_checks === "off") return;
    const info = await API.appUpdateInfo().catch(() => null);
    if (!info) return;
    if (!info.latest) {
      if (appUpdate && info.current === appUpdate.latest) {
        appUpdate = null;
        renderUpdateList();
      }
      return;
    }
    if (isAppUpdateDismissed(info.latest)) return;
    if (!force) {
      if (opts.app_update_notifications === "off") return;
      if (info.latest === shownAppUpdateVersion) return;
    }
    shownAppUpdateVersion = info.latest;
    appUpdate = { current: info.current, latest: info.latest, htmlUrl: info.html_url, writable: info.writable };
    updatesVisible = true;
    ensureUpdateContainer();
    renderUpdateList();
  };
  window.addEventListener("splash:recheck-app-update", () => { void checkAppUpdate(true); });
  window.addEventListener("splash:app-update-settings-changed", () => {
    void (async () => {
      const opts = (await API.launchOptions().catch(() => ({}))) as Record<string, string>;
      if (opts.app_update_notifications === "off" && appUpdate) {
        // hide now; clearing the shown guard lets re-enabling reshow it
        // (the automatic path stays gated off while notifications are off)
        appUpdate = null;
        shownAppUpdateVersion = "";
        renderUpdateList();
        return;
      }
      void checkAppUpdate(false);
    })();
  });

  void checkEngineUpdates();
  void checkAppUpdate();
  // sidebar Models badge mirrors the update-map total (startup
  // check + every list sync notify it)
  setModelUpdateCountListener((total) => {
    modelsUpdateTotal = total;
    if (!modelsBadge) return;
    modelsBadge.textContent = total > 0 ? String(total) : "";
    modelsBadge.style.display = total > 0 ? "" : "none";
  });
  // once per launch: stamp model update badges so the list shows them
  // without a manual check (the list seeds from the persisted flags)
  void API.checkModelUpdates().then((us) => {
    applyModelCheckResults(us ?? []);
    const n = (us ?? []).filter((x) => x.available).length;
    if (n > 0) Toast(`${n} model update${n === 1 ? "" : "s"} available — see Models`);
  }).catch(() => {});
  const updateTimer = window.setInterval(() => { void checkEngineUpdates(); void checkAppUpdate(); }, 5 * 60 * 1000);
  const recheckOnVisibility = () => {
    if (document.visibilityState === "visible") { void checkEngineUpdates(); void checkAppUpdate(); }
  };
  document.addEventListener("visibilitychange", recheckOnVisibility);

  renderNav();
  show();
  renderStatus();
}
