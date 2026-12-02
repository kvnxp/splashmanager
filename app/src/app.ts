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
import { events } from "./mygo";
import { state, onStateChange } from "./state";
import { StatusDot } from "./components/status-dot";
import { DashboardView } from "./views/dashboard";
import { ModelsView } from "./views/models";
import { DownloadView } from "./views/downloads";
import { ProfilesView } from "./views/profiles";
import { SessionsView } from "./views/sessions";
import { LogsView } from "./views/logs";
import { IntegrationsView } from "./views/integrations";
import { SettingsView, type SettingsSection } from "./views/settings";
import { Toast } from "./components/toast";
import { API } from "./mygo";

const ICONS: Record<string, string> = {
  dashboard: '<circle cx="8" cy="8" r="6.2"/><path d="M8 4.8v3.2l2 1.6"/>',
  models: '<path d="M8 1.8 13.8 5v6L8 14.2 2.2 11V5Z"/><path d="M2.2 5 8 8.2 13.8 5M8 8.2v6"/>',
  downloads: '<path d="M8 2.2v7"/><path d="M5.2 6.6 8 9.4l2.8-2.8"/><path d="M3.2 13.6h9.6"/>',
  sessions: '<path d="M4.7 2.2h6.6c.6 0 1 .4 1 1v10.4l-4.3-2.4-4.3 2.4V3.2c0-.6.4-1 1-1Z"/><path d="M6.2 5.2h3.6"/>',
  profiles: '<path d="M2.5 5h7M12.5 5h1M2.5 11h1M6.5 11h7"/><circle cx="10.7" cy="5" r="1.7"/><circle cx="4.7" cy="11" r="1.7"/>',
  logs: '<rect x="2.5" y="2.5" width="11" height="11" rx="2"/><path d="M5 6h6M5 8.5h6M5 11h3.5"/>',
  integrations: '<path d="M6.5 9.5 3 6.5a2.2 2.2 0 0 1 3-3l3 3.2M9.5 6.5 13 9.5a2.2 2.2 0 0 1-3 3l-3-3.2"/>',
  settings: '<circle cx="8" cy="8" r="2.2"/><path d="M8 1.8v2M8 12.2v2M1.8 8h2M12.2 8h2M3.6 3.6 5 5M11 11l1.4 1.4M12.4 3.6 11 5M5 11l-1.4 1.4"/>',
};

const GROUPS: { label: string; items: { id: string; label: string; view: () => HTMLElement }[] }[] = [
  { label: "Server", items: [{ id: "dashboard", label: "Dashboard", view: () => DashboardView() }] },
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
  const content = h("main", { class: "content" });

  let active: NavId | "settings" = "dashboard";
  let settingsSection: SettingsSection = "General";

  const SETTINGS_CHILDREN: { id: SettingsSection; label: string }[] = [
    { id: "General", label: "General" },
    { id: "API", label: "API" },
    { id: "Engine", label: "Engine" },
    { id: "Network", label: "Network" },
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
    );

  // downloads-center poll: badge count in the sidebar, toast when a job
  // finishes (seen map makes the toast fire once per job)
  const dlSeen = new Map<string, string>();
  const pollDownloads = () => {
    void API.downloads().then((js) => {
      let active = 0;
      const now = new Map<string, string>();
      for (const j of js ?? []) {
        now.set(j.id, j.status);
        if (j.status === "downloading" || j.status === "queued") active++;
        const prev = dlSeen.get(j.id);
        if (prev && prev !== "done" && j.status === "done") {
          Toast(`${j.repo} downloaded — available in Models`);
        }
      }
      dlSeen.clear();
      for (const [k, v] of now) dlSeen.set(k, v);
      if (dlBadge) {
        dlBadge.textContent = active > 0 ? String(active) : "";
        dlBadge.style.display = active > 0 ? "" : "none";
      }
    }).catch(() => { /* backend busy */ });
  };
  window.setInterval(() => {
    if (!document.body.isConnected) return;
    pollDownloads();
  }, 2500);
  pollDownloads();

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
    );
  };

  const renderStatus = () => {
    statusLabel.textContent = state.online ? `${state.model || "online"}` : "offline";
  };
  onStateChange(renderStatus);

  root.classList.add("app-shell");
  root.append(
    sidebar,
    h("div", { class: "titlebar" }, h("div", { class: "spacer" }), h("div", { class: "titlebar-status" }, statusLabel, StatusDot(state.online))),
    content,
  );

  // The dashboard view registers its own in-place onStateChange listener
  // (dashboard.ts) and updates live; rebuild it here and a new listener is
  // added on every tick without ever being removed, so the set grows until
  // setState runs a synchronous chain that starves the main thread.

  // tray menu items ask the page to switch views
  events.navigate.on((view: string) => {
    if (view !== "settings" && !GROUPS.some((g) => g.items.some((n) => n.id === view))) return;
    active = view;
    renderNav();
    show();
  });

  renderNav();
  show();
  renderStatus();
}
