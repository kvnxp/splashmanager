import { h } from "../ui";
import { events, API, type Line } from "../mygo";

const SOURCES = ["all", "app", "engine", "api"] as const;

type Source = (typeof SOURCES)[number];

// One subscription for the app's lifetime, delegating to whichever LogsView
// is mounted last — re-mounting the view must not stack listeners (duplicated
// lines) or leak closures of detached views.
let activeAppend: ((l: Line) => void) | null = null;
events.logLine.on((l) => {
  if (activeAppend) activeAppend(l);
});

export function LogsView(): HTMLElement {
  const pre = h("div", { class: "log-view" });
  let source: Source = "all";
  let cleared = false; // Clear view: stay empty; new lines only, no history reload

  const lineEl = (l: Line) =>
    h("div", { class: `log-line log-${l.source}` },
      h("span", { class: "log-time muted" }, l.at),
      h("span", { class: "log-src" }, `[${l.source}]`),
      h("span", { class: "log-text" }, l.text),
    );

  const match = (l: Line) => source === "all" || l.source === source;

  const init = async () => {
    let recent: Line[] = [];
    try {
      recent = (await API.recentLogs(300)) ?? [];
    } catch (e) {
      recent = [{ source: "app", at: "--:--:--", text: "(failed to load recent logs: " + String(e) + ")" }];
    }
    if (cleared) return; // the view was cleared while loading
    pre.replaceChildren(...recent.filter(match).map(lineEl));
    if (recent.length === 0) {
      pre.append(lineEl({ source: "app", at: "--:--:--", text: "(no log lines yet — engine/app/api lines appear here as they happen)" }));
    }
    pre.scrollTop = pre.scrollHeight;
  };

  const append = (l: Line) => {
    if (!match(l)) return;
    pre.append(lineEl(l));
    pre.scrollTop = pre.scrollHeight;
  };

  const row = h("div", { class: "row" });

  const renderFilters = () => {
    row.replaceChildren(
      ...SOURCES.map((s) =>
        h("button", {
          class: `btn ${s === source ? "btn-primary" : ""}`,
          onclick: () => {
            source = s;
            cleared = false; // an explicit filter change reloads history
            renderFilters();
            void init();
          },
        }, s),
      ),
      h("div", { style: "flex:1" }),
      h("button", { class: "btn", onclick: () => {
        cleared = true;
        pre.replaceChildren();
      } }, "Clear view"),
    );
  };

  activeAppend = append;
  renderFilters();
  void init();

  return h(
    "section",
    { class: "view" },
    h("header", { class: "view-header" }, h("h1", {}, "Logs")),
    row,
    pre,
  );
}
