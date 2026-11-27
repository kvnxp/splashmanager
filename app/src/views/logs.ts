import { h } from "../ui";
import { events, API, type Line } from "../mygo";

const SOURCES = ["all", "app", "engine", "api"] as const;

export function LogsView(): HTMLElement {
  const pre = h("div", { class: "log-view" });
  let source: (typeof SOURCES)[number] = "all";

  const filters = h(
    "div",
    { class: "row" },
    ...SOURCES.map((s) =>
      h("button", { class: `btn ${s === source ? "btn-primary" : ""}`, onclick: (e) => {
        source = s;
        (e.currentTarget as HTMLElement).parentElement!.replaceChildren(
          ...SOURCES.map((s2) =>
            h("button", { class: `btn ${s2 === source ? "btn-primary" : ""}`, onclick: (e2) => {
              source = s2;
              (e2.currentTarget as HTMLElement).parentElement!.replaceChildren();
              void init();
            } }, s2),
          ),
        );
        void init();
      } }, s),
    ),
    h("div", { style: "flex:1" }),
    h("button", { class: "btn", onclick: () => { pre.replaceChildren(); } }, "Clear view"),
  );

  const lineEl = (l: Line) =>
    h("div", { class: `log-line log-${l.source}` },
      h("span", { class: "log-time muted" }, l.at),
      h("span", { class: "log-src" }, `[${l.source}]`),
      h("span", { class: "log-text" }, l.text),
    );

  const append = (l: Line) => {
    if (source !== "all" && l.source !== source) return;
    pre.append(lineEl(l));
    pre.scrollTop = pre.scrollHeight;
  };

  const init = async () => {
    const recent = (await API.recentLogs(300)) ?? [];
    pre.replaceChildren();
    for (const l of recent) if (source === "all" || l.source === source) pre.append(lineEl(l));
    pre.scrollTop = pre.scrollHeight;
  };

  events.logLine.on(append);
  void init();

  return h(
    "section",
    { class: "view" },
    h("header", { class: "view-header" }, h("h1", {}, "Logs")),
    filters,
    pre,
  );
}
