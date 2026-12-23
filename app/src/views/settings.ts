import { h, copyToClipboard } from "../ui";
import { sizeInput, pixelInput } from "./models";
import { Badge } from "../components/badge";
import { Modal, openModal } from "../components/modal";
import { Toast } from "../components/toast";
import { API, EngineKind, InstalledEngine } from "../mygo";
import { engineChangelogURL } from "../engine-changelog";

type ApiCfg = { port: number; has_key: boolean; key: string; disabled: boolean };

export type SettingsSection = "General" | "API" | "Engine";

const SECTIONS: SettingsSection[] = ["General", "API", "Engine"];

// SettingsView renders one submenu section (the sidebar opens it).
export function SettingsView(section: SettingsSection = "General"): HTMLElement {
  const content = h("div", {});
  const root = h(
    "section",
    { class: "view" },
    h(
      "header",
      { class: "view-header" },
      h("h1", {}, "Settings"),
      h("div", { class: "view-header-right" }, ...SECTIONS.map((s) => h("span", { class: `muted ${s === section ? "settings-tab-active" : ""}` }, s))),
    ),
    content,
  );
  void (async () => {
    const body = await (section === "General" ? generalSection() : section === "API" ? apiSection() : engineSection());
    content.replaceChildren(body);
  })();
  return root;
}

// Splash-style setting rows: title+description on the left, control on the
// right, hairline-separated inside a grouped card.
function settingRow(title: string, desc: string, control: Node | Node[], opts: { warn?: string } = {}) {
  const text = h("div", { class: "setting-text" },
    h("div", { class: "setting-title" }, title),
    h("div", { class: "setting-desc" }, desc),
    ...(opts.warn ? [h("div", { class: "setting-desc warn" }, opts.warn)] : []),
  );
  return h("div", { class: "setting-row" }, text, h("div", { class: "setting-control" }, ...(Array.isArray(control) ? control : [control])));
}

function settingsCard(...rows: Node[]) {
  return h("div", { class: "settings-card" }, ...rows);
}

// formatInstalledDate renders an engine install timestamp (unix seconds)
// as a short local date ("Dec 21, 2026"), or "" when unknown.
function formatInstalledDate(unixSeconds: number): string {
  if (!unixSeconds) return "";
  return new Date(unixSeconds * 1000).toLocaleDateString(undefined, {
    month: "short", day: "numeric", year: "numeric",
  });
}

// installProgressRow renders the live progress of an engine install on
// its card: a determinate bar + percent while downloading, an
// indeterminate bar while extracting (the installing phase has no
// percent). `extra` appends card-specific controls (e.g. Cancel) next
// to the bar. Shared by the Splash, MLX-serve and llama.cpp cards.
function installProgressRow(status: string, progress: number, extra: Node[] = []) {
  const downloading = status.startsWith("downloading");
  const label = downloading ? `Downloading… ${progress}%` : "Installing…";
  const bar = downloading
    ? h("progress", { class: "progress-bar", value: progress, max: 100 })
    : h("progress", { class: "progress-bar" });
  return h("div", { class: "setting-row" },
    h("div", { class: "setting-text" }, h("div", { class: "setting-desc" }, label)),
    h("div", { class: "setting-control" }, bar, ...extra));
}

// installStatusRow renders the "Install status" row shared by the three
// engine cards: status badge + live progress while busy. `render`
// re-renders the card after cancelling.
function installStatusRow(status: string, progress: number, render: () => void, kind: EngineKind) {
  const busy = /^(starting|downloading|installing)/.test(status);
  const phase: "ok" | "warn" | "error" = busy ? "warn" : status.startsWith("installed") ? "ok" : "error";
  const controls: Node[] = [
    ...(busy ? [installProgressRow(status, progress, [
      ...(kind === "splash" ? [h("button", { class: "btn btn-danger", onclick: async () => {
        try {
          await API.cancelEngineInstallFor("splash");
          Toast("Install cancelled");
          render();
        } catch (e) { alert(String(e)); }
      } }, "Cancel")] : []),
    ])] : []),
  ];
  return settingRow("Install status", "Progress streams to the Logs view.",
    [Badge(status.replace(/^.*: /, ""), phase), ...controls],
    ...(busy ? [{ warn: "warn" }] : []));
}

async function apiSection() {
  let cfg: ApiCfg | null = null;
  try {
    cfg = await API.apiConfig();
  } catch { /* not ready */ }

  const portInput = h("input", { class: "input", type: "number", min: 1, max: 65535, value: cfg?.port ? String(cfg.port) : "8080" }) as HTMLInputElement;
  const keyInput = h("input", { class: "input input-wide", type: "text", value: cfg?.has_key ? cfg.key : "", placeholder: "(empty = auth off)" }) as HTMLInputElement;
  const disableCheck = h("input", { class: "checkbox", type: "checkbox", checked: cfg?.disabled ?? false }) as HTMLInputElement;

  const apply = async () => {
    try {
      await API.setAPIKey(keyInput.value.trim());
      await API.setAPIKeyDisabled(disableCheck.checked);
      const p = Number(portInput.value) || 8080;
      if (p !== cfg?.port) await API.setAPIPort(p);
      Toast("Settings saved");
    } catch (e) {
      alert(String(e));
    }
  };

  const accessCard = settingsCard(
    settingRow("Port", "The app's API (the router in front of the engine) listens here while the app is open. OpenAI clients: http://127.0.0.1:<port>/v1 — Anthropic clients: http://127.0.0.1:<port>. For network access, add an interface in the API URLs below.", portInput),
    settingRow("API key", "Required as a Bearer token by API clients. Empty turns authentication off (only safe on 127.0.0.1).",
      [keyInput, h("button", { class: "btn", onclick: () => { keyInput.value = crypto.randomUUID().replace(/-/g, "").slice(0, 32); } }, "Generate")]),
    settingRow("Disable auth", "Keep the key stored but don't require it. The API won't check the Bearer token. Port and key changes take effect immediately after saving (sticky Save below).", disableCheck),
  );

  // API URLs: where clients connect to the app's API — the port above
  // plus any added interfaces; read-only panel (copy/remove/add), with
  // the engine's own local URL edited in the Engine section.
  const port = cfg?.port ?? 8080;
  const listeners = h("div", { class: "settings-card" });
  const copyBtn = (text: string) => h("button", { class: "btn btn-ghost", style: "padding:4px 6px", title: `Copy — ${text}`, "aria-label": `Copy ${text}`, onclick: async () => {
    if (await copyToClipboard(text)) Toast(`Copied ${text}`);
    else alert("Copy failed"); } }, "Copy");
  const renderListeners = async () => {
    const added = (await API.addedInterfaces()) ?? [];
    listeners.replaceChildren(
      settingRow(`http://127.0.0.1:${port}`, "Loopback — always listening, only this Mac can connect.", [Badge("listening", "ok"), copyBtn(`http://127.0.0.1:${port}`)]),
      ...added.map((ifc) =>
        settingRow(`http://${ifc.ip}:${port}`, `${ifc.name} — the API is reachable from the network here. Set an API key above first.`,
          [Badge("listening", "ok"),
            copyBtn(ifc.ip),
            h("button", { class: "btn btn-danger", onclick: async () => {
              try {
                await API.removeInterface(ifc.ip);
                Toast(`Removed ${ifc.ip}`);
                void renderListeners();
              } catch (e) { alert(String(e)); }
            } }, "Remove")])),
      settingRow("Add interface", "Serve the API on one of this Mac's network interfaces.",
        h("button", { class: "btn", onclick: () => { void addInterfaceModal(renderListeners).then(openModal); } }, "Browse…")),
    );
  };
  void renderListeners();

  return h("div", {},
    accessCard,
    h("p", { class: "muted" }, "The app's router: clients connect to these URLs (OpenAI: URL/v1, Anthropic: URL). The engine's own URL is local-only and configured in the Engine section."),
    h("div", { class: "sidebar-section", style: "padding-left:0" }, "API URLS"),
    listeners,
    h("div", { class: "settings-foot" },
      h("button", { class: "btn btn-primary", onclick: apply }, "Save")),
  );
}

async function engineSection() {
  // Port (common to both engines)
  const base = await (async () => { try { return await API.splashBase(); } catch { return "http://127.0.0.1:8000"; } })();
  let port = 8000;
  try { port = Number(new URL(base).port) || 8000; } catch { /* default */ }
  const portInput = h("input", { class: "input", type: "number", min: 1, max: 65535, value: String(port) }) as HTMLInputElement;
  portInput.onchange = async () => {
    const p = Number(portInput.value);
    if (!Number.isInteger(p) || p < 1 || p > 65535) { Toast("Port must be a number 1–65535"); return; }
    try {
      const u = new URL((await API.splashBase()) || "http://127.0.0.1:8000");
      u.port = String(p);
      await API.setSplashBase(u.toString());
      Toast(`Engine port: ${p}`);
    } catch (e) { alert(String(e)); }
  };
  const testResult = h("span", {});
  const testBtn = h("button", { class: "btn", onclick: async () => {
    try {
      await API.pingSplash((await API.splashBase()) || "http://127.0.0.1:8000");
      testResult.replaceChildren(Badge("reachable", "ok"));
    } catch {
      testResult.replaceChildren(Badge("unreachable", "error"));
    }
  } }, "Test");
  const portRow = settingRow("Port", "The port the engine binds to when a model loads — local only (127.0.0.1); the app polls it and the API relay forwards requests here. If it is in use, the next free port is picked and saved automatically.", [portInput, testBtn, testResult]);
  // the general default engine: loads use it unless the model overrides it
  // (model modal → Engine). Restoring it here — the reorganization into
  // per-kind cards had dropped the selector and a persisted "mlx-serve"
  // default could no longer be switched back.
  const engineDefs = await API.engines().catch(() => []);
  const defaultKind = (await API.defaultEngine().catch(() => "splash")) || "splash";
  const kindSel = h("select", { class: "select" }) as HTMLSelectElement;
  for (const e of engineDefs) {
    kindSel.append(h("option", { value: e.kind, selected: e.kind === defaultKind || undefined }, `${e.label}${e.kind === defaultKind ? " · default" : ""}`));
  }
  kindSel.onchange = async () => {
    try {
      await API.setEngine(kindSel.value);
      Toast(`Default engine: ${kindSel.value}`);
    } catch (e) { alert(String(e)); }
  };
  const kindRow = settingRow("Default engine", "The engine new model loads use unless the model overrides it (model modal → Engine). A failing load falls back to the next installed engine automatically.", kindSel);
  const portCard = h("div", { class: "settings-card", style: "margin-bottom:0.75rem" },
    h("div", { class: "sidebar-section", style: "padding-left:0" }, "COMMON"),
    kindRow,
    portRow
  );

  // Per-engine update controls: automatic notification checks +
  // notifications toggles (launch options, default on, saved
  // immediately) and a manual recheck — the engine mirror of the App
  // updates card in Settings → General. These gate the frontend
  // card/bell checks in app.ts; the Splash backend "Auto-update"
  // startup check (Go) below is separate and untouched.
  const engineUpdateControls = async (kind: string, withHeader: boolean) => {
    const opts = (await API.launchOptions().catch(() => ({}))) as Record<string, string>;
    const checksToggle = h("input", { class: "switch", type: "checkbox", "aria-label": `Check for ${kind} updates automatically` }) as HTMLInputElement;
    checksToggle.checked = opts[`engine_update_checks_${kind}`] !== "off";
    const notifyToggle = h("input", { class: "switch", type: "checkbox", "aria-label": `Show ${kind} update notifications` }) as HTMLInputElement;
    notifyToggle.checked = opts[`engine_update_notifications_${kind}`] !== "off";
    const saveKindOpt = async (key: string, on: boolean, label: string) => {
      try {
        const cur = (await API.launchOptions().catch(() => ({}))) as Record<string, string>;
        await API.saveLaunchOptions({ ...cur, [key]: on ? "on" : "off" });
        window.dispatchEvent(new CustomEvent("splash:engine-update-settings-changed", { detail: { kind } }));
        Toast(`${label} ${on ? "on" : "off"}`);
      } catch (e) { alert(String(e)); }
    };
    checksToggle.onchange = () => { void saveKindOpt(`engine_update_checks_${kind}`, checksToggle.checked, "Automatic update checks"); };
    notifyToggle.onchange = () => { void saveKindOpt(`engine_update_notifications_${kind}`, notifyToggle.checked, "Update notifications"); };

    const recheckDesc = h("div", { class: "setting-desc" }, "Ask the release source for the latest version.");
    const recheckBtn = h("button", {
      class: "btn",
      onclick: async () => {
        recheckBtn.disabled = true;
        recheckDesc.textContent = "Checking…";
        try {
          const latest = kind === "llama-cpp"
            ? await API.latestLlamaCppVersion().catch(() => "")
            : await API.latestEngineVersionFor(kind as EngineKind).catch(() => "");
          const versions = await API.installedEnginesFor(kind as EngineKind).catch(() => [] as InstalledEngine[]);
          const current = versions.find((e) => e.current)?.version ?? "";
          if (!latest) {
            recheckDesc.textContent = "Couldn't reach the release source. Try again later.";
          } else if (current === latest) {
            recheckDesc.textContent = `Up to date (${latest} installed).`;
          } else {
            recheckDesc.textContent = `${latest} available — you're on ${current || "none"}. See the notifications bell 🔔.`;
            window.dispatchEvent(new CustomEvent("splash:recheck-engine-update", { detail: { kind } }));
          }
        } finally {
          recheckBtn.disabled = false;
        }
      },
    }, "Recheck for updates") as HTMLButtonElement;
    const recheckRow = h("div", { class: "setting-row" },
      h("div", { class: "setting-text" },
        h("div", { class: "setting-title" }, "Recheck for updates"),
        recheckDesc));
    recheckRow.append(recheckBtn);

    return [
      ...(withHeader ? [h("div", { class: "sidebar-section", style: "padding-left:0;margin-top:12px" }, "UPDATES")] : []),
      settingRow("Automatic checks", "Check the release source for a new version at startup and every few minutes, and show a notifications card. Recheck below always works, even with this off.", [checksToggle]),
      settingRow("Update notifications", "Show the card in the notifications panel (and count it on the bell 🔔) when a new version is waiting. Off hides the card; a manual recheck still reports here.", [notifyToggle]),
      recheckRow,
    ];
  };

  // --- Splash card (everything: current engine, version selector, updates, installed) ---
  const splashCard = h("div", { class: "settings-card", style: "margin-bottom:0.75rem" });
  const renderSplash = async () => {
    let info: Awaited<ReturnType<typeof API.readEngineInfo>> | null = null;
    try { info = await API.readEngineInfo(); } catch { /* not ready */ }
    const kind = "splash";
    const versions = (await API.installedEnginesFor(kind)).filter((e) => e.kind === kind);
    const latest = await API.latestEngineVersionFor(kind).catch(() => "");
    const releaseError = await API.engineReleaseErrorFor(kind).catch(() => "");
    const offline = !latest;
    const installStatus = await API.engineInstallStatusFor(kind).catch(() => "");
    const busy = /^(starting|downloading|installing)/.test(installStatus);
    const progressSplash = busy ? await API.engineInstallProgressFor(kind).catch(() => 0) : 0;
    const autoUpdateOn = await API.autoUpdateEngine().catch(() => true);
    const autoUpdateToggle = h("input", { class: "switch", type: "checkbox" }) as HTMLInputElement;
    autoUpdateToggle.checked = autoUpdateOn;
    autoUpdateToggle.onchange = async () => {
      const on = autoUpdateToggle.checked;
      try {
        await API.setAutoUpdateEngine(on);
        Toast(on ? "Engine auto-update enabled" : "Engine auto-update disabled");
      } catch (e) { alert(String(e)); }
    };
    const updRows = await engineUpdateControls(kind, false);
    const chipInfo = await API.splashChipInfo().catch(() => null);
    const chipSourceSelect = h("select", { class: "select" }) as HTMLSelectElement;
    chipSourceSelect.append(
      h("option", { value: "auto", selected: !chipInfo?.override || undefined }, `Auto — ${chipInfo?.auto_source ?? "…"}`),
      h("option", { value: "paperniuk", selected: chipInfo?.override === "paperniuk" || undefined }, "paperniuk/splash (M1/M2 port)"),
      h("option", { value: "incoai", selected: chipInfo?.override === "incoai" || undefined }, "incoai/splash (official, M3+)"),
    );
    chipSourceSelect.onchange = async () => {
      const v = chipSourceSelect.value;
      try {
        const info = await API.setSplashEngineSource(v === "auto" ? "" : v);
        Toast(`Splash downloads from ${info.source}`);
        void renderSplash();
      } catch (e) { alert(String(e)); }
    };
    const chipSourceRow = settingRow("Chip & engine source",
      chipInfo
        ? `${chipInfo.brand || "unknown chip"} · downloads from ${chipInfo.source}${chipInfo.override ? " (manual)" : " (auto)"}. Pick the other source to download that chip's engine build instead.`
        : "Detecting this Mac's chip…",
      [chipSourceSelect]);
    const aneInfo = await API.aneCalibrationInfo().catch(() => null);
    const calibrateBtn = h("button", { class: "btn sm", disabled: aneInfo?.pending || undefined, onclick: async () => {
      try {
        await API.calibrateAne();
        Toast("ANE recalibration queued — Splash recalibrates at the next engine load");
        void renderSplash();
      } catch (e) { alert(String(e)); }
    } }, aneInfo?.pending ? "Calibration queued" : "Calibrate ANE");
    const aneCalibRow = settingRow("ANE calibration",
      aneInfo?.pending
        ? "Recalibration queued for the next Splash engine start."
        : aneInfo?.calibrated
          ? `Calibrated · last ${new Date(aneInfo.last_at).toLocaleString()} · ${aneInfo.records} record(s). Recalibrate when this Mac runs busier than usual or the model changed.`
          : "Not calibrated yet: Splash measures the best ANE FFN split share on the first model load.",
      [calibrateBtn]);

    const select = h("select", { class: "select" }) as HTMLSelectElement;
    for (const e of versions) {
      select.append(h("option", { value: e.version, selected: e.current || undefined }, `${e.version}${e.current ? " · current" : ""}`));
    }
    const managedCurrent = versions.some((e) => e.current);
    if (info?.path && !managedCurrent) {
      select.append(h("option", { value: "__custom", selected: true }, `custom: ${info.path}`));
    }
    select.append(h("option", { value: "__browse" }, "Other… (browse)"));
    select.onchange = async () => {
      const v = select.value;
      try {
        if (v === "__browse") {
          const picked = await API.browseEngine();
          if (picked) Toast(`Engine: ${picked}`);
        } else if (v !== "__custom") {
          await API.setEngineVersion(kind, v);
          Toast(`Engine: ${v}`);
        }
        void renderSplash();
      } catch (e) { alert(String(e)); }
    };
    const selectControl = versions.length > 0 ? select : null;
    const change = h("button", { class: "btn", onclick: async () => {
      try {
        const picked = await API.browseEngine();
        if (picked) {
          Toast(`Engine: ${picked}`);
          void renderSplash();
        }
      } catch (e) { alert(String(e)); }
    } }, "Change");

    // downloads/install row
    const haveLatest = versions.some((e) => e.version === latest);
    const downloadBtn = h("button", { class: "btn btn-primary", disabled: busy || haveLatest, onclick: async () => {
      try {
        await API.installEngineWebFor(kind, "");
        Toast("Install started — progress in Logs");
        void renderSplash();
        void pollSplash();
      } catch (e) { alert(String(e)); }
    } }, haveLatest ? "Installed" : "Download & install");
    const browseBtn = h("button", { class: "btn", onclick: async () => {
      try {
        const v = await API.browseEngineArchive(kind);
        if (v) {
          Toast(`Installed ${v}`);
          void renderSplash();
        }
      } catch (e) { alert(String(e)); }
    } }, "Browse…");

    // installed engines list
    const enginesRows = enginesCardRows(versions);

    // no-engine state
    if (!info?.path) {
      const installLatest = h("button", { class: "btn btn-primary", onclick: async () => {
        try {
          await API.installEngineWebFor(kind, "");
          Toast("Install started — progress in Logs");
          void renderSplash();
          void pollSplash();
        } catch (e) { alert(String(e)); }
      } }, "Install latest");
      const cancel = h("button", { class: "btn btn-danger", disabled: !busy, onclick: async () => {
        try {
          await API.cancelEngineInstallFor("splash");
          Toast("Install cancelled");
          void renderSplash();
        } catch (e) { alert(String(e)); }
      } }, "Cancel");
      splashCard.replaceChildren(
        h("div", { class: "sidebar-section", style: "padding-left:0" }, "SPLASH"),
        h("div", { class: "setting-row" },
          h("div", { class: "setting-text" },
            h("div", { class: "setting-title" }, "No engine configured"),
            h("div", { class: "setting-desc" }, "Install the latest Splash runtime from the release source, or point at any Splash runtime: its `splash` launcher, install/launcher.py, the engine binary (engine/splash), the runtime root folder, or Splash.app itself.")),
          h("div", { class: "setting-control" }, busy ? cancel : installLatest, change)),
        chipSourceRow,
        aneCalibRow,
        h("div", { class: "sidebar-section", style: "padding-left:0;margin-top:12px" }, "UPDATES"),
        settingRow("Latest version", offline ? (releaseError || "Could not reach the release source.") : "Latest release on the source.",
          [offline ? Badge("offline", "warn") : Badge(`Splash ${latest}`, "ok"), downloadBtn]),
        settingRow("Install from archive", "Pick a local splash-<version>-arm64-macos26.tar.gz release archive.", browseBtn),
        ...(installStatus ? [installStatusRow(installStatus, progressSplash, () => void renderSplash(), kind)] : []),
        settingRow("Auto-update", "Check for a new Splash engine on startup and install it automatically. You will be notified when a new version is available.", [autoUpdateToggle]),
        ...updRows,
        h("div", { class: "sidebar-section", style: "padding-left:0;margin-top:12px" }, "INSTALLED ENGINES"),
        ...enginesRows,
      );
      return;
    }

    // configured engine: show info + version selector + updates + installed
    const parts = [
      info.size != null ? (info.size / 1048576).toFixed(1) + " MB" : null,
      info.mod_time,
      info.min_os ? `requires macOS ${info.min_os}+` : null,
    ].filter(Boolean) as string[];
    const status = info.version
      ? h("div", { class: "setting-desc", style: "color:var(--ok);font-weight:500" }, `● Splash ${info.version}`)
      : h("div", { class: "setting-desc warn" }, "● release unknown");

    splashCard.replaceChildren(
      h("div", { class: "sidebar-section", style: "padding-left:0" }, "SPLASH"),
      // current engine info + version selector
      h("div", { class: "setting-row", style: "align-items:flex-start" },
        h("div", { class: "setting-text" },
          h("div", { class: "setting-title", style: "word-break:break-all" }, info.path),
          status,
          ...(info.real && info.real !== info.path ? [h("div", { class: "setting-desc" }, `runs ${info.real}`)] : []),
          h("div", { class: "setting-desc" }, parts.join(" · "))),
        selectControl ?? change),
      chipSourceRow,
      aneCalibRow,
      // updates
      h("div", { class: "sidebar-section", style: "padding-left:0;margin-top:12px" }, "UPDATES"),
      settingRow("Latest version", offline ? (releaseError || "Could not reach the release source.") : "Latest release on the source.",
        [offline ? Badge("offline", "warn") : Badge(`Splash ${latest}`, "ok"), downloadBtn]),
      settingRow("Install from archive", "Pick a local splash-<version>-arm64-macos26.tar.gz release archive.", browseBtn),
      settingRow("Auto-update", "Check for a new Splash engine on startup and install it automatically. You will be notified when a new version is available.", [autoUpdateToggle]),
      ...updRows,
      ...(installStatus ? [installStatusRow(installStatus, progressSplash, () => void renderSplash(), kind)] : []),
      // installed engines
      h("div", { class: "sidebar-section", style: "padding-left:0;margin-top:12px" }, "INSTALLED ENGINES"),
      ...enginesRows,
    );
  };

  function enginesCardRows(engines: InstalledEngine[]) {
    if (engines.length === 0) {
      return [
        h("div", { class: "setting-row" },
          h("div", { class: "setting-text" },
            h("div", { class: "setting-desc" }, "No managed Splash engines yet — install one above. The current engine can also point at any runtime via Change.")
          )
        )
      ];
    }
    return engines.map((e) => settingRow(
      e.version,
      `${(e.size / 1048576).toFixed(0)} MB — ~/splashmanager/engines/${e.version}${formatInstalledDate(e.installed_at) ? ` · installed ${formatInstalledDate(e.installed_at)}` : ""}`,
      [
        ...(e.current
          ? [Badge("current", "ok")]
          : [h("button", { class: "btn", onclick: async () => {
              try {
                await API.setEngineVersion("splash", e.version);
                Toast(`Engine: ${e.version}`);
                void renderSplash();
              } catch (err) { alert(String(err)); }
            } }, "Use")]),
        h("button", { class: "btn", onclick: async () => {
          try { await API.openURL(engineChangelogURL("splash", e.version)); }
          catch (err) { alert(String(err)); }
        } }, "View changelog"),
        h("button", { class: "btn btn-danger", onclick: async () => {
          const next = engines.find((x) => x.version !== e.version);
          const msg = e.current
            ? (next
                ? `Remove engine ${e.version}? The app will switch to ${next.version}.`
                : `Remove engine ${e.version}? It is the only one — the app will have no engine until you install or pick one.`)
            : `Remove engine ${e.version}?`;
          if (!confirm(msg)) return;
          try {
            const switched = await API.removeEngineVersion("splash", e.version);
            Toast(switched ? `Removed ${e.version} — engine: ${switched}` : `Removed ${e.version}`);
            void renderSplash();
          } catch (err) { alert(String(err)); }
        } }, "Remove"),
      ],
    ));
  };

  void renderSplash();

  // poll while a splash install runs; auto-refresh when it settles. A fresh
  // loop is also started from every install button, so the page keeps
  // updating in real time no matter when the install was triggered. The
  // busy → idle transition fires one final render so the card flips to
  // "installed" without a page switch; empty-status retries cover the moment
  // the goroutine flips "" → "starting".
  const pollSplash = () => {
    let wasBusy = false;
    let retries = 0;
    const check = async () => {
      const st = await API.engineInstallStatusFor("splash").catch(() => "");
      const busy = /^(starting|downloading|installing)/.test(st);
      if (busy || wasBusy) {
        void renderSplash();
        wasBusy = busy;
        setTimeout(check, 1500);
      } else if (retries < 8) {
        retries++;
        setTimeout(check, 1500);
      }
    };
    check();
  };
  void pollSplash();

  // mlx-serve twin of pollSplash: real-time updates while an install runs,
  // final render on the busy → installed/failed transition.
  const pollMLX = () => {
    let wasBusy = false;
    let retries = 0;
    const check = async () => {
      const st = await API.engineInstallStatusFor("mlx-serve").catch(() => "");
      const busy = /^(starting|downloading|installing)/.test(st);
      if (busy || wasBusy) {
        void renderMLX();
        wasBusy = busy;
        setTimeout(check, 1500);
      } else if (retries < 8) {
        retries++;
        setTimeout(check, 1500);
      }
    };
    check();
  };

  // --- MLX-serve card (engine management: install, versions, status) ---
  const mlxCard = h("div", { class: "settings-card", style: "margin-bottom:0.75rem" });
  const renderMLX = async () => {
    const kind = "mlx-serve";
    const status = await API.engineInstallStatusFor(kind).catch(() => "");
    const busyMlx = /^(starting|downloading|installing)/.test(status);
    const progressMlx = busyMlx ? await API.engineInstallProgressFor(kind).catch(() => 0) : 0;
    const versions = await API.installedEnginesFor(kind).catch(() => [] as InstalledEngine[]);
    const installed = versions.some((e) => e.kind === "mlx-serve");
    const install = h("button", { class: "btn btn-primary", disabled: busyMlx || installed, onclick: async () => {
      try {
        await API.installEngineWebFor("mlx-serve", "");
        Toast("Install started — progress in Logs");
        void renderMLX();
        void pollMLX();
      } catch (e) { alert(String(e)); }
    } }, installed ? "Installed" : "Install latest");
    const cancel = h("button", { class: "btn btn-danger", disabled: !busyMlx, onclick: async () => {
      try {
        await API.cancelEngineInstallFor("mlx-serve");
        Toast("Install cancelled");
        void renderMLX();
      } catch (e) { alert(String(e)); }
    } }, "Cancel");
    const browse = h("button", { class: "btn", onclick: async () => {
      try {
        const v = await API.browseEngineArchive(kind);
        if (v) {
          Toast(`Installed ${v}`);
          void renderMLX();
        }
      } catch (e) { alert(String(e)); }
    } }, "Browse…");
    const updRows = await engineUpdateControls(kind, true);

    mlxCard.replaceChildren(
      h("div", { class: "sidebar-section", style: "padding-left:0" }, "MLX-SERVE"),
      settingRow("Engine", "The standalone native MLX server (engine/mlx-serve): its own OpenAI/Anthropic/Ollama surface on 127.0.0.1:<port>, model dir ~/.mlx-serve/models, subcommands run/pull/list/serve/worker/dist-probe/launch/plugin.", [busyMlx ? cancel : install, browse]),
      ...(versions.length > 0
        ? [
            h("div", { class: "sidebar-section", style: "padding-left:0;margin-top:12px" }, "INSTALLED VERSIONS"),
            ...versions.map((e) => settingRow(
              e.version,
              `${(e.size / 1048576).toFixed(0)} MB${formatInstalledDate(e.installed_at) ? ` · installed ${formatInstalledDate(e.installed_at)}` : ""}`,
              [
                ...(e.current ? [Badge("current", "ok")] : []),
                h("button", { class: "btn", onclick: async () => {
                  try { await API.openURL(engineChangelogURL("mlx-serve", e.version)); }
                  catch (err) { alert(String(err)); }
                } }, "View changelog"),
                h("button", { class: "btn btn-danger", onclick: async () => {
                  if (!confirm(`Remove mlx-serve ${e.version}?`)) return;
                  try {
                    const switched = await API.removeEngineVersion("mlx-serve", e.version);
                    Toast(switched ? `Removed ${e.version} — engine: ${switched}` : `Removed ${e.version}`);
                    void renderMLX();
                  } catch (err) { alert(String(err)); }
                } }, "Remove"),
              ],
            )),
          ]
        : []),
      ...(status ? [installStatusRow(status, progressMlx, () => void renderMLX(), kind)] : []),
      ...updRows,
    );
  };
  void renderMLX();
  void pollMLX();

  // MLX-serve engine options (Settings → Engine → MLX-serve → options):
  // memory/GPU + runtime knobs, auto-saved into one JSON store setting —
  // they merge into the launch options at LoadModel. Empty = engine default
  // (the flag is omitted).
  const mlxOptionsCard = h("div", { class: "settings-card", style: "margin-bottom:0.75rem" });
  const mlxOpts: Record<string, string> = await API.mlxOptions().catch(() => ({}));
  const saveOpt = async (k: string, v: string) => {
    if (v) mlxOpts[k] = v; else delete mlxOpts[k];
    try {
      await API.setMlxOptions({ ...mlxOpts });
      Toast("MLX-serve options saved");
    } catch (e) { alert(String(e)); }
  };
  const numInput = (k: string, opts: { min?: number; max?: number; placeholder: string; width?: string } = { placeholder: "" }) => {
    const inp = h("input", { class: "input", type: "number", min: opts.min ?? undefined, max: opts.max ?? undefined, placeholder: opts.placeholder, value: mlxOpts[k] ?? "", style: `width:${opts.width ?? "110px"}` }) as HTMLInputElement;
    inp.onchange = () => { void saveOpt(k, inp.value.trim()); };
    return inp;
  };
  const textInput = (k: string, placeholder: string) => {
    const inp = h("input", { class: "input", type: "text", placeholder, value: mlxOpts[k] ?? "", style: "width:180px" }) as HTMLInputElement;
    inp.onchange = () => { void saveOpt(k, inp.value.trim()); };
    return inp;
  };
  const selectInput = (k: string, def: string, options: [string, string][]) => {
    const sel = h("select", { class: "select" },
      h("option", { value: "" }, def),
      ...options.map(([v, l]) => h("option", { value: v, selected: mlxOpts[k] === v || undefined }, l)),
    ) as HTMLSelectElement;
    sel.value = mlxOpts[k] ?? "";
    sel.onchange = () => { void saveOpt(k, sel.value); };
    return sel;
  };
  // Size options with sentinels (empty = default, 0 = disabled): the
  // value+unit input's amount box — "" omits the key (engine default),
  // "0" disables, anything else stores the suffixed size ("24G"). A
  // stored "auto" is the default sentinel and reads as an empty amount.
  // The suffixed form is the Splash dialect; the Go launcher translates
  // it to mlx-serve's <n>{KB,MB,GB} grammar at launch.
  const sizeSentinelInput = (k: string) => {
    const stored = mlxOpts[k] ?? "";
    const sized = sizeInput(stored === "auto" ? "" : stored, () => {
      const v = sized.read();
      void saveOpt(k, v === "" ? "" : v === "0" ? "0" : v);
    });
    sized.input.style.flex = "1";
    sized.input.style.minWidth = "180px";
    return sized.input;
  };
  const switchInput = (k: string) => {
    const sw = h("input", { class: "switch", type: "checkbox" }) as HTMLInputElement;
    sw.checked = mlxOpts[k] === "on";
    sw.onchange = () => { void saveOpt(k, sw.checked ? "on" : ""); };
    return sw;
  };
  mlxOptionsCard.replaceChildren(
    h("div", { class: "sidebar-section", style: "padding-left:0" }, "MEMORY & GPU · MLX-serve"),
    settingRow("OS reserve (GiB)", "RAM the engine keeps out of its memory plan for macOS — empty = engine default (1/8 of RAM, 2–8 GB), 0 = no reserve.", numInput("os_reserve_gib", { min: 0, max: 64, placeholder: "auto" })),
    settingRow("Skip memory preflight", "Load without checking free RAM first. A real over-commit can crash the server.", switchInput("skip_mem_preflight")),
    settingRow("Max resident memory (MLX-serve)", "Cap of resident bytes across loaded models — empty = engine default (auto), 0 = disabled, or a size like 24 GB.", sizeSentinelInput("max_resident_mem")),
    settingRow("Wired margin (GiB)", "How far a memory plan may go under the GPU wired limit — empty = engine default (8).", numInput("wired_margin_gib", { min: 2, max: 32, placeholder: "8" })),
    h("div", { class: "sidebar-section", style: "padding-left:0;margin-top:12px" }, "RUNTIME · MLX-serve"),
    settingRow("Warmup", "Compile Metal kernels before a model reports ready (full) or skip the eager warmup (skip). Empty = engine default (eager).", selectInput("warmup", "Eager · Default", [["full", "Full — kernels before ready"], ["skip", "Skip the eager warmup"]])),
    settingRow("Request timeout (s)", "Abort a request after N seconds without a token — empty = engine default (300), 0 = never.", numInput("timeout", { min: 0, placeholder: "300" })),
    settingRow("Default max tokens", "Generation cap when the client omits max_tokens — the engine default is 100 (low). Empty = keep 100.", numInput("max_tokens", { min: 1, placeholder: "100" })),
    settingRow("Log level", "Engine log verbosity.", selectInput("log_level", "info · Default", [["warn", "warn"], ["error", "error"], ["debug", "debug"]])),
    settingRow("Max resident models", "How many models stay loaded in memory at once — empty = engine default (3).", numInput("max_resident_models", { min: 1, placeholder: "3" })),
    settingRow("Prefix cache entries", "LRU capacity of the hot prefix cache (KV reuse across prompts) — empty = engine default (32), 0 = no reuse.", numInput("prefix_cache_entries", { min: 0, placeholder: "32" })),
    settingRow("Prefix cache disk", "SSD tier of the prefix cache — cached prompt prefixes persist across restarts (~/.mlx-serve/kv-cache). Empty = app default (4 GB), 0 = disabled, or a size like 8 GB.", sizeSentinelInput("prefix_cache_disk")),
    settingRow("Shutdown persist (s)", "How long the engine may flush the cache to disk on shutdown — empty = engine default (45).", numInput("shutdown_persist_secs", { min: 0, placeholder: "45" })),
  );

  // Allow downloads
  const saved = await (async () => {
    try { return await API.launchOptions(); } catch { return {}; }
  })();
  const dlRow = h("div", { class: "setting-row" },
    h("div", { class: "setting-text" },
      h("div", { class: "setting-title" }, "Allow downloads"),
      h("div", { class: "setting-desc" }, "Let the first launch fetch the model and its family's DFlash2 draft from Hugging Face. Off = strictly offline (the draft must be cached or picked in the model's Draft section).")),
  );
  const dlToggle = h("input", { class: "switch", type: "checkbox" }) as HTMLInputElement;
  dlToggle.checked = (saved as Record<string, string>).allow_downloads === "on";
  dlToggle.onchange = async () => {
    const on = dlToggle.checked ? "on" : "";
    try {
      await API.saveLaunchOptions({ ...(saved as Record<string, string>), allow_downloads: on });
      Toast(on ? "Downloads allowed — first launch may fetch from the Hub" : "Offline only");
    } catch (e) { alert(String(e)); }
  };
  dlRow.append(dlToggle);

  const openCustomLlamaRunnerModal = (refresh: () => void) => {
    const tagInput = h("input", { class: "input", placeholder: "e.g. prism-b12232" }) as HTMLInputElement;
    const sourceLabel = h("div", { class: "setting-desc", style: "word-break:break-all" }, "No file selected");
    let sourcePath = "";
    const browse = h("button", { class: "btn", onclick: async () => {
      try {
        sourcePath = await API.browseCustomLlamaRunner();
        sourceLabel.textContent = sourcePath || "No file selected";
        updateAdd();
      } catch (e) { alert(String(e)); }
    } }, "Browse…");
    const add = h("button", { class: "btn btn-primary", disabled: true }, "Add runner") as HTMLButtonElement;
    const updateAdd = () => { add.disabled = !sourcePath || tagInput.value.trim() === ""; };
    tagInput.oninput = updateAdd;
    add.onclick = async () => {
      add.disabled = true;
      add.textContent = "Adding…";
      try {
        const runner = await API.addCustomLlamaRunner(tagInput.value.trim(), sourcePath);
        Toast(`Custom llama.cpp runner added: ${runner.tag}`);
        refresh();
        m.close();
      } catch (e) { alert(String(e)); }
      finally {
        add.textContent = "Add runner";
        updateAdd();
      }
    };
    const m = Modal("Add custom llama.cpp runner",
      h("div", {},
        h("div", { class: "setting-desc", style: "margin-bottom:8px" }, "Choose a tar.gz, zip, or llama-server executable."),
        h("div", { class: "row", style: "gap:8px" }, browse, sourceLabel),
        h("div", { class: "setting-desc", style: "margin-top:10px" }, "Tag"),
        tagInput,
        h("div", { class: "row", style:"justify-content:flex-end;margin-top:12px" }, add),
      ),
    );
    openModal(m);
  };

  // --- llama.cpp card (install, versions, status) ---
  const lcppCard = h("div", { class: "settings-card", style: "margin-bottom:0.75rem" });
  const renderLcpp = async () => {
    const kind = "llama-cpp";
    const status = await API.engineInstallStatusFor(kind).catch(() => "");
    const busy = /^(starting|downloading|installing)/.test(status);
    const progress = busy ? await API.engineInstallProgressFor(kind).catch(() => 0) : 0;
    const versions = await API.installedEnginesFor(kind).catch(() => [] as InstalledEngine[]);
    const customRunners = await API.customLlamaRunners().catch(() => []);
    const latest = await API.latestLlamaCppVersion().catch(() => "");
    const llamaReleaseError = await API.engineReleaseErrorFor("llama-cpp").catch(() => "");
    const haveLatest = versions.some((e) => e.version === latest);
    const install = h("button", { class: "btn btn-primary", disabled: busy || haveLatest, onclick: async () => {
      try {
        await API.installEngineWebFor(kind, "");
        Toast("Install started — progress in Logs");
        void renderLcpp();
        void pollLcpp();
      } catch (e) { alert(String(e)); }
    } }, haveLatest ? "Installed" : "Install latest");
    const cancel = h("button", { class: "btn btn-danger", disabled: !busy, onclick: async () => {
      try {
        await API.cancelEngineInstallFor(kind);
        Toast("Install cancelled");
        void renderLcpp();
      } catch (e) { alert(String(e)); }
    } }, "Cancel");
    const browse = h("button", { class: "btn", onclick: async () => {
      try {
        const v = await API.browseEngineArchive(kind);
        if (v) {
          Toast(`Installed ${v}`);
          void renderLcpp();
        }
      } catch (e) { alert(String(e)); }
    } }, "Browse…");
    const updRows = await engineUpdateControls(kind, true);
    lcppCard.replaceChildren(
      h("div", { class: "sidebar-section", style: "padding-left:0" }, "LLAMA.CPP"),
      settingRow("Engine", "llama-server (llama.cpp): loads GGUF models at startup with its own OpenAI surface. Reads the context from the model's native window (gpt-oss: 131072).", [busy ? cancel : install, browse]),
      h("div", { class: "sidebar-section", style: "padding-left:0;margin-top:12px" },
        "CUSTOM RUNNERS",
        h("button", { class: "btn", style: "margin-left:8px", onclick: () => openCustomLlamaRunnerModal(() => void renderLcpp()) }, "+ Add")),
      ...(customRunners.length > 0
          ? customRunners.map((r) => settingRow(
            r.tag,
            `${r.version || "version unknown"} · ${(r.size / 1048576).toFixed(0)} MB${formatInstalledDate(r.created_at) ? ` · added ${formatInstalledDate(r.created_at)}` : ""} · ${r.source_name}`,
            [
              ...(r.current ? [Badge("current", "ok")] : [
                h("button", { class: "btn", onclick: async () => {
                  try {
                    await API.setCustomLlamaRunner(r.id);
                    Toast(`${r.tag} is the default llama.cpp runner`);
                    void renderLcpp();
                  } catch (e) { alert(String(e)); }
                } }, "Set default"),
              ]),
              h("button", { class: "btn btn-danger", onclick: async () => {
                if (!confirm(`Remove custom llama.cpp runner ${r.tag}?`)) return;
                try {
                  await API.removeCustomLlamaRunner(r.id);
                  Toast(`Removed ${r.tag}`);
                  void renderLcpp();
                } catch (e) { alert(String(e)); }
              } }, "Remove"),
            ],
          ))
        : [h("div", { class: "setting-desc", style:"padding:6px 0" }, "No custom llama.cpp runners added.")]),
      ...(versions.length > 0
        ? [
            h("div", { class: "sidebar-section", style: "padding-left:0;margin-top:12px" }, "INSTALLED VERSIONS"),
            ...versions.map((e) => settingRow(
              e.version,
              `${(e.size / 1048576).toFixed(0)} MB${formatInstalledDate(e.installed_at) ? ` · installed ${formatInstalledDate(e.installed_at)}` : ""}`,
              [
                ...(e.current ? [Badge("current", "ok")] : []),
                h("button", { class: "btn", onclick: async () => {
                  try { await API.openURL(engineChangelogURL("llama-cpp", e.version)); }
                  catch (err) { alert(String(err)); }
                } }, "View changelog"),
                h("button", { class: "btn btn-danger", onclick: async () => {
                  if (!confirm(`Remove llama.cpp ${e.version}?`)) return;
                  try {
                    const switched = await API.removeEngineVersion(kind, e.version);
                    Toast(switched ? `Removed ${e.version} — engine: ${switched}` : `Removed ${e.version}`);
                    void renderLcpp();
                  } catch (err) { alert(String(err)); }
                } }, "Remove"),
              ],
            )),
          ]
        : []),
      ...(status ? [installStatusRow(status, progress, () => void renderLcpp(), kind)] : []),
      ...updRows,
    );
    if (busy) setTimeout(() => { void renderLcpp(); }, 1500);
  };
  void renderLcpp();

  // poll while a llama.cpp install runs; auto-refresh when it settles.
  // Twin of pollSplash/pollMLX: the busy → idle transition fires one
  // final render so the card flips to "installed" without a page switch.
  const pollLcpp = () => {
    let wasBusy = false;
    let retries = 0;
    const check = async () => {
      const st = await API.engineInstallStatusFor("llama-cpp").catch(() => "");
      const busy = /^(starting|downloading|installing)/.test(st);
      if (busy || wasBusy) {
        void renderLcpp();
        wasBusy = busy;
        setTimeout(check, 1500);
      } else if (retries < 8) {
        retries++;
        setTimeout(check, 1500);
      }
    };
    check();
  };
  void pollLcpp();

  // --- llama.cpp engine options (Settings → Engine → llama.cpp tab) ---
  // toggles default to llama.cpp's own defaults; an explicit off writes
  // the negated key (llama_no_*) so the engine default still applies when
  // the map stays empty
  const lcppOpts = h("div", { class: "settings-card", style: "margin-bottom:0.75rem" });
  const renderLcppOpts = async () => {
    const o = (await API.llamaOptions().catch(() => ({}))) as Record<string, string>;
    const save = async (k: string, v: string) => {
      try {
        await API.setLlamaOptions({ ...o, [k]: v });
        o[k] = v;
      } catch (e) { alert(String(e)); }
    };
    const sw = (key: string, on: boolean, title: string, desc: string) => {
      const t = h("input", { class: "switch", type: "checkbox" }) as HTMLInputElement;
      t.checked = on;
      t.onchange = () => void save(key, t.checked ? "on" : "");
      return settingRow(title, desc, t);
    };
    const neg = (key: string, inverted: boolean) => o[key] === "on" ? !inverted : inverted;
    const num = (key: string, title: string, desc: string) => {
      const i = h("input", { class: "input", type: "number", style: "width:5.5rem", value: o[key] ?? "" }) as HTMLInputElement;
      i.onchange = () => void save(key, i.value.trim());
      return settingRow(title, desc, i);
    };
    const tpl = h("input", { class: "input input-wide", type: "text", placeholder: "e.g. llama-3", value: o.llama_chat_template ?? "" }) as HTMLInputElement;
    tpl.onchange = () => void save("llama_chat_template", tpl.value.trim());
    const verb = h("select", { class: "select", style: "width:auto" },
      ...["", "0", "1", "2", "3", "4", "5"].map((v) =>
        h("option", { value: v }, v === "" ? "Default (3)" : v)),
    ) as HTMLSelectElement;
    verb.value = o.llama_log_verbosity ?? "";
    verb.onchange = () => void save("llama_log_verbosity", verb.value);
    lcppOpts.replaceChildren(
      h("div", { class: "sidebar-section", style: "padding-left:0" }, "ENGINE OPTIONS"),
      (() => {
        const t = h("input", { class: "switch", type: "checkbox" }) as HTMLInputElement;
        t.checked = o.llama_slots_save !== "off";
        t.onchange = () => void save("llama_slots_save", t.checked ? "on" : "off");
        return settingRow("Slot save/restore", "Default on: serves --slots --slot-save-path and persists per-slot KV state under the app data dir, so sessions and prompt prefixes survive engine restarts. Off disables it.", t);
      })(),
      sw("llama_no_cont_batching", neg("llama_no_cont_batching", true), "Continuous batching",
        "Decode multiple requests together (the llama.cpp default). Off serializes requests — lower memory per request, worse throughput."),
      sw("llama_context_shift", o.llama_context_shift === "on", "Context shift",
        "Shift the context window instead of rejecting past it — endless generation without truncation (off by default)."),
      sw("llama_no_warmup", neg("llama_no_warmup", true), "Warmup",
        "Empty warmup run at model load (the default) — off skips it for a faster load but a slower first request."),
      settingRow("Jinja templates", "Serve with --jinja: use the GGUF's embedded Jinja chat template instead of the built-in fallback.", (() => {
        const t = h("input", { class: "switch", type: "checkbox" }) as HTMLInputElement;
        t.checked = o.llama_jinja === "on";
        t.onchange = () => void save("llama_jinja", t.checked ? "on" : "");
        return t;
      })()),
      settingRow("Chat template override", "Force a specific chat template name (--chat-template). Empty = model default (needs Jinja enabled for GGUF templates).", tpl),
      num("llama_threads_http", "HTTP threads", "Server-side HTTP worker threads (--threads-http). Empty = CPU threads."),
      settingRow("Log verbosity", "Engine log detail in the Logs view (--log-verbosity 0–5).", verb),
      (() => {
        const i = h("input", { class: "input input-wide", type: "password", placeholder: "empty = no auth", value: o.llama_api_key ?? "" }) as HTMLInputElement;
        i.onchange = () => void save("llama_api_key", i.value.trim());
        return settingRow("API key", "Serve with --api-key: every request needs this bearer token. The app's own poller and relay send it automatically; restart the engine load to apply. External clients must send it too.", i);
      })(),
      sw("llama_no_cache_idle_slots", o.llama_no_cache_idle_slots === "on", "Save idle slots to prompt cache",
        "Idle slots snapshot into the prompt cache on new tasks (the llama.cpp default, needs Cache RAM in the model's options). Off keeps slots resident."),
    );
  };
  void renderLcppOpts();

  // the Engine section splits into tabs: General (common knobs),
  // Splash (its card trio) and MLX-serve (install + engine options)
  const dlCard = h("div", { class: "settings-card", style: "margin-bottom:0.75rem" }, dlRow);
  const splashNote = h("p", { class: "muted", style: "font-size:0.75rem;margin:0 0 0.5rem" },
    "The Splash runtime used to load models (`splash serve --model-dir … --draft-model …`). Accepts the `splash` launcher, install/launcher.py, the engine binary, the runtime root, or Splash.app — the runtime's launcher prepares the model and spawns the engine.");
  const tabs = h("div", { class: "row", style: "gap:6px;margin-bottom:0.75rem" });
  const tabBody = h("div", {});
  type EngineTab = "general" | "splash" | "mlx-serve" | "llama-cpp";
  let tab: EngineTab = "general";
  const TABS: { id: EngineTab; label: string }[] = [
    { id: "general", label: "General" },
    { id: "splash", label: "Splash" },
    { id: "mlx-serve", label: "MLX-serve" },
    { id: "llama-cpp", label: "llama.cpp" },
  ];
  const renderTabBody = () => {
    if (tab === "general") tabBody.replaceChildren(portCard, dlCard);
    else if (tab === "splash") tabBody.replaceChildren(splashCard, splashNote);
    else if (tab === "mlx-serve") tabBody.replaceChildren(mlxCard, mlxOptionsCard);
    else tabBody.replaceChildren(lcppCard, lcppOpts);
  };
  const renderTabs = () => {
    tabs.replaceChildren(...TABS.map((t) =>
      h("button", {
        class: `tab${t.id === tab ? " tab-active" : ""}`,
        role: "tab",
        "aria-selected": t.id === tab ? "true" : "false",
        onclick: () => { tab = t.id; renderTabs(); renderTabBody(); },
      }, t.label)));
  };
  renderTabs();
  renderTabBody();

  return h("div", {}, tabs, tabBody);
}

// ---- General launch options (Settings → General) ----
// (The API URLs panel that used to be its own Network section now lives
// inside apiSection above.)
// All machine-wide launch flags from app-ui.md that the engine's serve-native
// accepts, grouped in Server / Engine performance / Memory & cache cards.
type RowKind = "text" | "number" | "select" | "toggle" | "choice";
type RowSpec = { key: string; label: string; desc: string; kind: RowKind; options?: string[]; choices?: { value: string; label: string }[]; defaultLabel?: string; placeholder?: string; warn?: string; size?: boolean; pixels?: boolean };

const GENERAL_CARDS: { title: string; rows: RowSpec[] }[] = [
  {
    title: "Resident models",
    rows: [
      { key: "resident_models", label: "Resident models", desc: "Maximum models kept resident for API switching. Splash/llama.cpp keep 1 model; mlx-serve can keep 1–10.", kind: "select", choices: ["1","2","3","4","5","6","7","8","9","10"].map((v) => ({ value: v, label: v })), defaultLabel: "1 · Default" },
    ],
  },
  {
    title: "Server · Splash only",
    rows: [
      { key: "max_memory", label: "Memory limit (Splash)", desc: "Memory budget for the server process (--max-memory). Auto uses the engine's default; presets are exact bytes and Custom takes a value + unit (e.g. 27 GB).", kind: "choice", size: true, placeholder: "27", choices: [
        { value: "8589934592", label: "8 GB" },
        { value: "12884901888", label: "12 GB" },
        { value: "17179869184", label: "16 GB" },
        { value: "25769803776", label: "24 GB" },
        { value: "34359738368", label: "32 GB" },
      ], defaultLabel: "Auto · Default" },
      { key: "idle_sleep", label: "Idle sleep (Splash)", desc: "Prevent or allow the system sleep from being triggered by engine idleness.", kind: "select", choices: [{ value: "prevent", label: "Prevent" }, { value: "allow", label: "Allow" }], defaultLabel: "Prevent · Default" },
    ],
  },
  {
    title: "Engine performance · Splash only",
    rows: [
      { key: "verify_rows", label: "Verify rows", desc: "Verify which rows the engine computes: auto picks the fastest per cycle, all repeats outputs exactly.", kind: "select", choices: [{ value: "auto", label: "Auto" }, { value: "all", label: "All" }], defaultLabel: "Auto · Default" },
      { key: "prefill_mode", label: "Prefill commands", desc: "Bounded aborts a stalling prefill (halves the bound, floor 500); full takes the whole prompt.", kind: "select", choices: [{ value: "bounded", label: "Bounded" }, { value: "full", label: "Full" }], defaultLabel: "Bounded · Default" },
      { key: "prefill_bound_ms", label: "Prefill bound", desc: "Max wall-clock per prefill step in bounded mode (display stalls halve the bound, floor 500).", kind: "select", choices: ["500", "1000", "2000", "4000", "8000"].map((v) => ({ value: v, label: `${v} ms` })), defaultLabel: "Default · 2000 ms" },
      { key: "prefill_bound_scope", label: "Prefill bound holds", desc: "Applies the bound to each buffer or to the whole command.", kind: "select", choices: [{ value: "buffer", label: "Each Buffer" }, { value: "command", label: "Each Command" }], defaultLabel: "Each Buffer · Default" },
      { key: "contended_prefill_rows", label: "Prefill rows while answering", desc: "Rows reserved per request while prefill is contended (power-of-2, 64–2048).", kind: "select", choices: ["64", "128", "256", "512", "1024", "2048"].map((v) => ({ value: v, label: v })), defaultLabel: "Default · 256 on M1/M2, 512 otherwise" },
      { key: "decode_share", label: "Decode share", desc: "Decode time owed per unit of prefill time while other requests generate (0 alternates one command each).", kind: "choice", placeholder: "0–1 (e.g. 0.3)", choices: [
        { value: "0", label: "0 · alternate" },
        { value: "0.25", label: "0.25" },
        { value: "0.75", label: "0.75" },
        { value: "1", label: "1" },
      ], defaultLabel: "0.5 · Default" },
      { key: "max_image_patches", label: "Max image pixels", desc: "Largest resized pixels per image (the vision scratch grows with them). Custom takes a value + unit (e.g. 8 M).", kind: "choice", pixels: true, placeholder: "8", choices: [
        { value: "8388608", label: "8 MP (8388608)" },
        { value: "16777216", label: "16 MP (16777216)" },
        { value: "33554432", label: "32 MP (33554432)" },
      ], defaultLabel: "4 MP · Default (4194304)" },
    ],
  },
  {
    title: "Memory & cache · Splash only",
    rows: [
      { key: "max_cache_disk", label: "Max cache disk", desc: "SSD quota for cached KV pages and states. Auto follows the volume (about a quarter of its free space, at most 32 GB); 0 turns the cache off. Custom takes a value + unit (e.g. 20 GB).", kind: "choice", size: true, placeholder: "20", choices: [
        { value: "8589934592", label: "8 GB" },
        { value: "17179869184", label: "16 GB" },
        { value: "34359738368", label: "32 GB" },
        { value: "0", label: "Off (0)" },
      ], defaultLabel: "Auto · Default" },
      { key: "max_cache_disk_writes", label: "Cache disk writes", desc: "Most the SSD cache writes a day. Custom takes a value + unit (e.g. 100 GB).", kind: "choice", size: true, placeholder: "100", choices: [
        { value: "53687091200", label: "50 GB" },
        { value: "107374182400", label: "100 GB" },
        { value: "214748364800", label: "200 GB" },
      ], defaultLabel: "No limit · Default (0)" },
      { key: "persistent_cache", label: "Persistent cache", desc: "Keep the SSD prefix cache across restarts, under the app data dir. On by default — off moves the cache to the system temp dir, where the engine has no flag to relocate it.", kind: "select", choices: [{ value: "on", label: "On" }, { value: "off", label: "Off (system temp)" }], defaultLabel: "On · App default" },
      { key: "cache_dir", label: "Cache dir", desc: "Root of the SSD prefix cache — a subfolder per model is created inside it (applies with Persistent cache on; with it off the engine uses its system temp). Empty = ~/splashmanager/cache (the app data dir, next to the database).", kind: "text", placeholder: "/path/to/cache" },
    ],
  },
];

function rowControl(spec: RowSpec, initial: string): { input: HTMLElement; read: () => string } {
  if (spec.kind === "choice") {
    // select + "Custom…" revealing a free-text input (the model-modal pattern)
    const sel = h("select", { class: "select" },
      h("option", { value: "" }, spec.defaultLabel ?? "Default"),
      ...(spec.choices ?? []).map((c) => h("option", { value: c.value }, c.label)),
      h("option", { value: "__custom" }, "Custom…")) as HTMLSelectElement;
    const custom = h("input", { class: "input", type: "text", style: "margin-top:4px", placeholder: spec.placeholder ?? "", value: !spec.choices?.some((c) => c.value === initial) && initial ? initial : "" }) as HTMLInputElement;
    // Byte-size / pixel rows: Custom is a value+unit input storing exact counts.
    const initialCustom = !spec.choices?.some((c) => c.value === initial) ? initial : "";
    const sizeCustom = spec.size
      ? sizeInput(initialCustom, undefined, true)
      : spec.pixels
        ? pixelInput(initialCustom)
        : null;
    const customEl = sizeCustom ? sizeCustom.input : custom;
    if (spec.choices?.some((c) => c.value === initial)) sel.value = initial;
    else if (initial) sel.value = "__custom";
    else sel.value = "";
    // Value+unit rows carry inline display:flex, which beats [hidden].
    const paintCustom = () => {
      customEl.style.display = sel.value === "__custom" ? (sizeCustom ? "flex" : "") : "none";
    };
    paintCustom();
    sel.onchange = () => { paintCustom(); };
    return { input: h("div", { class: "choice-field" }, sel, customEl), read: () => (sel.value === "__custom" ? (sizeCustom ? sizeCustom.read() : custom.value.trim()) : sel.value) };
  }
  if (spec.kind === "select") {
    const sel = h("select", { class: "select" },
      h("option", { value: "" }, spec.defaultLabel ?? "Default"),
      ...(spec.choices ?? (spec.options ?? []).map((o) => ({ value: o, label: o }))).map((c) => h("option", { value: c.value }, c.label))) as HTMLSelectElement;
    sel.value = initial || "";
    return { input: sel, read: () => sel.value };
  }
  if (spec.kind === "toggle") {
    const sw = h("input", { class: "switch", type: "checkbox" }) as HTMLInputElement;
    sw.checked = initial === "on";
    return { input: sw, read: () => (sw.checked ? "on" : "off") };
  }
  const input = h("input", {
    class: "input",
    type: spec.kind === "number" ? "number" : "text",
    placeholder: spec.placeholder ?? "",
    value: initial,
  }) as HTMLInputElement;
  return { input, read: () => input.value.trim() };
}

async function generalSection() {
  let saved: Record<string, string> = {};
  try {
    saved = (await API.launchOptions()) ?? {};
  } catch { /* not ready */ }

  // machine RAM becomes an extra Memory-limit preset (e.g. "26 GB")
  const mem = await API.machineMemory().catch(() => 0);

  const readControls: { key: string; kind: RowKind; read: () => string }[] = [];

  const cards: HTMLElement[] = GENERAL_CARDS.map((cardSpec) => {
    const rows: HTMLElement[] = [];
    for (const spec of cardSpec.rows) {
      const specFull = spec.key === "max_memory" && mem > 0 && !(spec.choices ?? []).some((c) => c.value === String(mem))
        ? { ...spec, choices: [...(spec.choices ?? []), { value: String(mem), label: `${Math.round(mem / 2 ** 30)} GB` }] }
        : spec;
      const { input, read } = rowControl(specFull, saved[spec.key] ?? "");
      readControls.push({ key: spec.key, kind: spec.kind, read });
      rows.push(settingRow(spec.label, spec.desc, input, spec.warn ? { warn: spec.warn } : {}));
    }
    return h("div", { class: "settings-group" },
      h("div", { class: "sidebar-section", style: "padding-left:0" }, cardSpec.title.toUpperCase()),
      h("div", { class: "settings-card" }, ...rows),
    );
  });

  // --- App updates card (self-update checks + notifications + recheck) ---
  // Both toggles default on (anything but a persisted "off") and save
  // immediately, like the engine Allow-downloads switch.
  const updateChecksToggle = h("input", { class: "switch", type: "checkbox", "aria-label": "Check for app updates automatically" }) as HTMLInputElement;
  updateChecksToggle.checked = saved.app_update_checks !== "off";
  const updateNotifyToggle = h("input", { class: "switch", type: "checkbox", "aria-label": "Show app update notifications" }) as HTMLInputElement;
  updateNotifyToggle.checked = saved.app_update_notifications !== "off";
  const saveUpdateOpt = async (key: string, on: boolean, label: string) => {
    saved[key] = on ? "on" : "off";
    try {
      await API.saveLaunchOptions({ ...saved });
      window.dispatchEvent(new CustomEvent("splash:app-update-settings-changed"));
      Toast(`${label} ${on ? "on" : "off"}`);
    } catch (e) { alert(String(e)); }
  };
  updateChecksToggle.onchange = () => { void saveUpdateOpt("app_update_checks", updateChecksToggle.checked, "Automatic update checks"); };
  updateNotifyToggle.onchange = () => { void saveUpdateOpt("app_update_notifications", updateNotifyToggle.checked, "Update notifications"); };
  // The section Save below replaces the whole options map — register
  // both toggles so a form save preserves them instead of wiping the keys.
  readControls.push(
    { key: "app_update_checks", kind: "toggle", read: () => (updateChecksToggle.checked ? "on" : "off") },
    { key: "app_update_notifications", kind: "toggle", read: () => (updateNotifyToggle.checked ? "on" : "off") },
  );

  const recheckDesc = h("div", { class: "setting-desc" }, "Ask GitHub for the latest SplashManager release.");
  const recheckBtn = h("button", {
    class: "btn",
    onclick: async () => {
      recheckBtn.disabled = true;
      recheckDesc.textContent = "Checking GitHub…";
      try {
        const info = await API.appUpdateInfo();
        const current = info.current || "unknown";
        if (info.latest) {
          recheckDesc.textContent = `SplashManager ${info.latest} is available — you're on ${current}. See the notifications bell 🔔.`;
          window.dispatchEvent(new CustomEvent("splash:recheck-app-update"));
        } else {
          recheckDesc.textContent = `You're up to date (SplashManager ${current}).`;
        }
      } catch {
        recheckDesc.textContent = "Couldn't check for updates (offline?). Try again later.";
      } finally {
        recheckBtn.disabled = false;
      }
    },
  }, "Recheck for updates") as HTMLButtonElement;
  void API.appVersion().then((v) => {
    if (v) recheckDesc.textContent = `Current version: ${v}. Ask GitHub for the latest release.`;
  }).catch(() => { /* keep the generic hint */ });

  const updateRow = (title: string, desc: string | HTMLElement, control: HTMLElement) => {
    const row = h("div", { class: "setting-row" },
      h("div", { class: "setting-text" },
        h("div", { class: "setting-title" }, title),
        typeof desc === "string" ? h("div", { class: "setting-desc" }, desc) : desc));
    row.append(control);
    return row;
  };
  const updatesCard = h("div", { class: "settings-group" },
    h("div", { class: "sidebar-section", style: "padding-left:0" }, "APP UPDATES"),
    h("div", { class: "settings-card" },
      updateRow("Automatic checks", "Check GitHub for a newer SplashManager at startup and every few minutes. Recheck below always works, even with this off.", updateChecksToggle),
      updateRow("Update notifications", "Show the update card in the notifications panel (and count it on the bell 🔔) when a new version is waiting. Off hides the card; a manual recheck still reports here.", updateNotifyToggle),
      updateRow("Recheck for updates", recheckDesc, recheckBtn),
    ),
  );

  const save = h("button", { class: "btn btn-primary", onclick: async () => {
    const out: Record<string, string> = {};
    for (const c of readControls) {
      const v = c.read();
      if (v) out[c.key] = v;
    }
    try {
      await API.saveLaunchOptions(out);
      Toast("Launch options saved");
    } catch (e) { alert(String(e)); }
  } }, "Save");

  const restore = h("button", { class: "btn", onclick: async () => {
    try {
      await API.saveLaunchOptions({});
      Toast("Launch options reset to defaults");
      const body = document.querySelector(".settings-section");
      if (body) void generalSection().then((s) => body.replaceWith(s));
    } catch (e) { alert(String(e)); }
  } }, "Restore defaults");

  return h("div", { class: "settings-section" },
    h("p", { class: "muted" }, "Machine-wide launch flags applied to the Splash server when a model loads. Per-model flags live in the model modal."),
    ...cards,
    updatesCard,
    h("div", { class: "settings-foot" }, restore, save),
  );
}

// addInterface modal: the machine's interfaces as <ip> <interface>; picking
// one adds it to the listeners. `onChange` re-renders the list.
async function addInterfaceModal(onChange: () => Promise<void>) {
  const list = h("div", { class: "folder-list" });
  let ifaces: Awaited<ReturnType<typeof API.listInterfaces>> = [];
  let added: Awaited<ReturnType<typeof API.addedInterfaces>> = [];
  try {
    ifaces = (await API.listInterfaces()) ?? [];
    added = (await API.addedInterfaces()) ?? [];
  } catch { /* ignore */ }
  const addedIPs = new Set(added.map((f) => f.ip));

  for (const ifc of ifaces) {
    if (addedIPs.has(ifc.ip)) continue; // already listening — not offered again
    list.append(h(
      "div",
      { class: "model-row", onclick: async () => {
        try {
          await API.addInterface(ifc.ip, ifc.name);
          Toast(`Added ${ifc.ip} (${ifc.name})`);
          await onChange();
          m.close();
        } catch (e) { alert(String(e)); }
      } },
      h("div", { class: "model-main" },
        h("div", { class: "model-name" }, ifc.ip),
        h("div", { class: "model-sub muted" }, ifc.name),
      ),
      h("button", { class: "btn btn-primary" }, "Add"),
    ));
  }
  if (list.children.length === 0) {
    list.append(h("div", { class: "muted", style: "padding:8px 0" }, "No more interfaces available — every one is already listening (or none found)."));
  }

  const body = h("div", {},
    h("p", { class: "muted" }, "Interfaces of this Mac. Picking one serves the API on it immediately."),
    list,
  );
  const m = Modal("Add interface", body, { wide: true });
  return m;
}

