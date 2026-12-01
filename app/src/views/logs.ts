import { h } from "../ui";
import { Toast } from "../components/toast";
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
  let shown: Line[] = []; // the lines currently displayed — Copy takes these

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
    shown = recent.filter(match);
    pre.replaceChildren(...shown.map(lineEl));
    if (shown.length === 0) {
      const placeholder = { source: "app" as const, at: "--:--:--", text: "(no log lines yet — engine/app/api lines appear here as they happen)" };
      shown = [placeholder];
      pre.append(lineEl(placeholder));
    }
    pre.scrollTop = pre.scrollHeight;
  };

  const append = (l: Line) => {
    if (!match(l)) return;
    shown.push(l);
    pre.append(lineEl(l));
    pre.scrollTop = pre.scrollHeight;
  };

  const copyLogs = async () => {
    const text = shown
      .map((l) => `${l.at} [${l.source}] ${l.text}`)
      .join("\n");
    if (!text) {
      Toast("Nothing to copy — the view is empty");
      return;
    }
    try {
      await navigator.clipboard.writeText(text);
      Toast(`Copied ${shown.length} log lines`);
    } catch {
      // the webview may deny the async clipboard API — fall back to a
      // transient textarea + execCommand under this user gesture
      const ta = h("textarea", { style: "position:fixed;left:-9999px" }) as HTMLTextAreaElement;
      ta.value = text;
      document.body.append(ta);
      ta.select();
      const ok = document.execCommand("copy");
      ta.remove();
      if (ok) Toast(`Copied ${shown.length} log lines`);
      else alert("Copy failed — select the text manually");
    }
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
      h("button", { class: "btn", onclick: () => { void copyLogs(); } }, "Copy"),
      h("button", { class: "btn", onclick: () => {
        cleared = true;
        shown = [];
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
