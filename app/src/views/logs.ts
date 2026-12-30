import { h } from "../ui";
import { Toast } from "../components/toast";
import { Modal, openModal } from "../components/modal";
import { reassembleSSE, formatJSON } from "../sse";
import { bytes } from "../format";
import { events, API, type Line, type RequestRecord, type LogFilterRules } from "../mygo";

const SOURCES = ["all", "app", "engine", "downloads"] as const;

// true byte length (UTF-8) of a captured text — the detail modal shows
// each section's weight next to its title
const encoder = new TextEncoder();
const byteLen = (s: string): number => encoder.encode(s).length;

// "requests" is the unified request list — the router's ring, which records
// every method and path (the relay's text access lines keep showing under
// "all"). Its source button only exists while the "Requests" toggle is on.
type Source = (typeof SOURCES)[number] | "requests";

// endpoint filter buttons for the request log — shown only while the toggle
// is on and the requests source is selected
const ENDPOINTS = ["all", "chat", "completions", "messages", "models", "utility", "web", "rpc", "other"] as const;
type Endpoint = (typeof ENDPOINTS)[number];
const STATUSES = ["all", "2xx", "4xx", "5xx"] as const;
type StatusF = (typeof STATUSES)[number];

const endpointOf = (path: string): Endpoint => {
  if (path === "/v1/chat/completions") return "chat";
  if (path === "/v1/completions") return "completions";
  if (path === "/v1/messages") return "messages";
  if (path === "/v1/models" || path.startsWith("/v1/models/") || path === "/models") return "models";
  if (path === "/status" || path === "/metrics" || path === "/tokenize" ||
      path === "/apply-template" || path === "/ready") return "utility";
  if (path === "/rpc" || path === "/events" || path === "/auth") return "rpc";
  if (path === "/" || path === "/shim.js" || path.startsWith("/assets/")) return "web";
  return "other";
};

const fmtClock = (ms: number) => new Date(ms).toLocaleTimeString([], { hour12: false });

// matchPat matches a request path against one filter pattern: exact, or
// * as a wildcard ("/assets/*", "/v1/*").
const matchPat = (path: string, pat: string): boolean => {
  if (pat === path) return true;
  if (!pat.includes("*")) return false;
  const esc = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  return new RegExp("^" + pat.split("*").map(esc).join("[\\s\\S]*") + "$").test(path);
};
const matchesAny = (path: string, pats: string[]) => pats.some((p) => matchPat(path, p));

// The default rules when the setting is unset — /rpc is the app's own bridge
// traffic (event polling, auth) and would otherwise flood the list.
const DEFAULT_FILTERS: LogFilterRules = { include: [], exclude: ["/rpc"] };

// ---- right-click context menu (filter rules) ----

let ctxMenu: { el: HTMLElement; off: () => void } | null = null;

const closeCtxMenu = () => {
  if (!ctxMenu) return;
  ctxMenu.off();
  ctxMenu.el.remove();
  ctxMenu = null;
};

// showCtxMenu opens a minimal context menu at the cursor; it closes on the
// next click outside, on Esc, or when an entry is picked.
const showCtxMenu = (x: number, y: number, entries: { label: string; fn: () => void }[]) => {
  closeCtxMenu();
  const menu = h("div", {
    style:
      "position:fixed;z-index:999;background:var(--card);border:1px solid var(--border);border-radius:8px;padding:4px;box-shadow:0 6px 20px rgba(0,0,0,.35);min-width:13rem",
  });
  for (const e of entries) {
    const item = h("div", {
      style: "padding:6px 10px;border-radius:5px;cursor:pointer;white-space:nowrap",
      onclick: () => { closeCtxMenu(); e.fn(); },
      onmouseenter: () => { item.style.background = "var(--sidebar)"; },
      onmouseleave: () => { item.style.background = ""; },
    }, e.label);
    menu.append(item);
  }
  document.body.append(menu);
  const r = menu.getBoundingClientRect();
  menu.style.left = `${Math.max(4, Math.min(x, window.innerWidth - r.width - 4))}px`;
  menu.style.top = `${Math.max(4, Math.min(y, window.innerHeight - r.height - 4))}px`;
  const away = (ev: MouseEvent) => { if (!menu.contains(ev.target as Node)) closeCtxMenu(); };
  const key = (ev: KeyboardEvent) => { if (ev.key === "Escape") closeCtxMenu(); };
  document.addEventListener("mousedown", away);
  document.addEventListener("keydown", key);
  ctxMenu = {
    el: menu,
    off: () => {
      document.removeEventListener("mousedown", away);
      document.removeEventListener("keydown", key);
    },
  };
};

// One subscription for the app's lifetime, delegating to whichever LogsView
// is mounted last — re-mounting the view must not stack listeners (duplicated
// lines) or leak closures of detached views.
let activeAppend: ((l: Line) => void) | null = null;
events.logLine.on((l) => {
  if (activeAppend) activeAppend(l);
});

// Same delegation for the request-ring poll: one app-lifetime interval
// calling the mounted view's pollRequests. A per-instance interval leaked
// a timer (retaining its detached DOM) on every Logs visit, since the
// view factory re-runs on each navigation.
let activePoll: (() => void) | null = null;
let pollTimerOn = false;

const REQ_POLL_MS = 3000;
const LOG_CAP = 2000; // mirrors the Go logbuf ring — the text list is capped too

export function LogsView(): HTMLElement {
  const pre = h("div", { class: "log-view" });
  let source: Source = "all";
  let shown: Line[] = []; // the log lines currently displayed — Copy takes these
  let placeholderEl: HTMLElement | null = null; // the "(no log lines yet…)" row, dropped on first real line
  let loadGeneration = 0;

  // request-log state: the router's ring, polled while this view is mounted
  let reqOn = false;
  let reqBodies = false;
  let endpoint: Endpoint = "all";
  let statusF: StatusF = "all";
  let reqs: RequestRecord[] = [];
  let reqGeneration = 0; // bumped by Clear — a poll started before it must not resurrect the wiped list
  let pollInFlight = false;

  // filter rules (persisted): exclude patterns hide matching requests; any
  // include pattern restricts the list to matching requests (exclude wins)
  let filters: LogFilterRules = { include: [], exclude: [] };
  const ruleCount = () => filters.include.length + filters.exclude.length;

  const saveFilters = () => {
    void API.setLogFilters(filters).catch(() => { /* store not ready */ });
    renderFilters();
    if (source === "requests") renderReqs();
  };

  const lineEl = (l: Line) =>
    h("div", { class: `log-line log-${l.source}` },
      h("span", { class: "log-time muted" }, l.at),
      h("span", { class: "log-src" }, `[${l.source}]`),
      h("span", { class: "log-text" }, l.text),
    );

  const match = (l: Line) => source !== "requests" && (source === "all" || l.source === source);

  // one grid cell of a request row (or of the header row) — path and
  // model ellipsize when narrow, full text stays in the title
  const cell = (text: string, cls = "", title?: string) =>
    h("span", { class: cls ? `cell ${cls}` : "cell", ...(title ? { title } : {}) }, text);

  // method cell with a verb-colored badge (POST blue, GET green, …)
  const methodBadgeClass = (m: string) =>
    m === "POST" ? "m-post"
    : m === "GET" ? "m-get"
    : m === "PUT" || m === "PATCH" ? "m-put"
    : m === "DELETE" ? "m-delete" : "m-other";
  const cellWithBadge = (method: string) =>
    h("span", { class: "cell" },
      h("span", { class: `badge-method ${methodBadgeClass(method)}` }, method));

  // plain-text form of a request line — the Copy button's clipboard
  // format (the list itself renders grid cells)
  const reqText = (r: RequestRecord) =>
    r.status === 0
      ? `${r.method} ${r.path} → … in flight · total ${bytes(r.req_bytes + r.res_bytes)}${r.model ? ` · ${r.model}` : ""}${r.effort ? ` · thinking: ${r.effort}` : ""}`
      : `${r.method} ${r.path} → ${r.status} · ${(r.dur_ms / 1000).toFixed(2)}s · total ${bytes(r.req_bytes + r.res_bytes)}${r.model ? ` · ${r.model}` : ""}${r.effort ? ` · thinking: ${r.effort}` : ""}`;

  const reqHead = () =>
    h("div", { class: "log-line log-requests log-head" },
      h("span", {}), h("span", {}),
      cell("Method"), cell("Path"), cell("Status"),
      cell("Time", "cell-num"), cell("Total", "cell-num"),
      cell("Model"), cell("Thinking"));

  const reqLine = (r: RequestRecord) =>
    h("div", {
      class: `log-line log-requests${r.status >= 400 ? " log-err" : ""}`,
      title: "Click for details · right-click for filter options",
      onclick: () => void openReqDetail(r),
      oncontextmenu: (ev: MouseEvent) => {
        ev.preventDefault();
        const excluded = filters.exclude.includes(r.path);
        const onlyThis = filters.include.length === 1 && filters.include[0] === r.path;
        showCtxMenu(ev.clientX, ev.clientY, [
          {
            label: excluded ? `Show ${r.path}` : `Exclude ${r.path}`,
            fn: () => {
              filters.exclude = excluded
                ? filters.exclude.filter((p) => p !== r.path)
                : [...filters.exclude, r.path];
              saveFilters();
            },
          },
          {
            label: onlyThis ? "Show all paths" : `Show only ${r.path}`,
            fn: () => {
              filters.include = onlyThis ? [] : [r.path];
              if (!onlyThis) filters.exclude = filters.exclude.filter((p) => p !== r.path);
              saveFilters();
            },
          },
          { label: "Manage filters…", fn: openFilterModal },
        ]);
      },
    },
      h("span", { class: "log-time muted" }, fmtClock(r.at)),
      h("span", { class: "log-src" }, "[requests]"),
      cellWithBadge(r.method),
      cell(r.path, "", r.path),
      cell(r.status === 0 ? "⏰" : String(r.status), "cell-status", r.status === 0 ? "in flight" : undefined),
      cell(r.status === 0 ? "in flight" : `${(r.dur_ms / 1000).toFixed(2)}s`, "cell-num"),
      cell(bytes(r.req_bytes + r.res_bytes), "cell-num"),
      cell(r.model ?? "", "", r.model || undefined),
      cell(r.effort ? `thinking: ${r.effort}` : ""),
    );

  const filteredReqs = () =>
    reqs.filter((r) =>
      (!filters.include.length || matchesAny(r.path, filters.include)) &&
      !matchesAny(r.path, filters.exclude) &&
      (endpoint === "all" || endpointOf(r.path) === endpoint) &&
      (statusF === "all" ||
        (statusF === "2xx" && r.status > 0 && r.status < 300) ||
        (statusF === "4xx" && r.status >= 400 && r.status < 500) ||
        (statusF === "5xx" && r.status >= 500)));

  const renderReqs = () => {
    // newest first, under a sticky column header
    const list = filteredReqs().reverse();
    pre.replaceChildren(...(list.length ? [reqHead()] : []), ...list.map(reqLine));
    if (list.length === 0) {
      pre.append(lineEl({
        source: "requests",
        at: fmtClock(Date.now()),
        text: reqs.length
          ? `(no requests match the filters${ruleCount() ? " or filter rules" : ""})`
          : "(no requests yet — they appear here as they hit the router)",
      }));
    }
  };

  const bodyPre = (text: string) =>
    h("pre", {
      style:
        "margin:0 0 8px;max-height:45vh;overflow:auto;background:var(--sidebar);padding:8px;border-radius:6px;white-space:pre-wrap;word-break:break-all;font:inherit",
    }, text);

  // openReqDetail shows one request in tabs: Overview (timing and status),
  // Request (headers in + body in) and Response (headers out + body out).
  // Headers and bodies are only there when capture is on.
  const openReqDetail = async (r: RequestRecord) => {
    // the polled list is metadata-only (bodies would make every poll a
    // multi-MB payload); fetch this one record whole for the modal. If
    // it was evicted meanwhile, fall back to the list record.
    let fetchFailed = false;
    try {
      r = await API.apiRequest(r.seq);
    } catch {
      fetchFailed = true; // keep the list record
    }
    const kv = (k: string, v: string) =>
      h("div", { style: "display:flex;gap:8px;margin-bottom:4px" },
        h("span", { class: "muted", style: "flex:none;min-width:5.5rem" }, k),
        h("span", { style: "word-break:break-all" }, v));
    const section = (title: string, text: string) =>
      h("div", { style: "margin-bottom:12px" },
        h("div", { class: "muted", style: "margin-bottom:4px" }, `${title} · ${bytes(byteLen(text))}`),
        bodyPre(text));
    const notCaptured = () =>
      h("p", { class: "muted", style: "margin:8px 0 0" },
        r.status === 0
          ? "⏰ Still in flight — the response isn't complete yet; reopen in a moment."
          : fetchFailed
            ? "Couldn't load this record's details from the router — it may have been evicted from the ring, or capture was off for it."
            : 'Headers and bodies were not captured — enable "Include request & response details" in log settings (only future requests are affected).');
    // bodySection renders a body formatted (pretty JSON, or one merged
    // JSON for event streams); when that differs from the raw capture a
    // "Raw" checkbox flips between the two.
    const bodySection = (title: string, raw: string, shown: string) => {
      const pre = bodyPre(shown);
      const parts: HTMLElement[] = [
        h("div", { class: "muted", style: "margin-bottom:4px" }, `${title} · ${bytes(byteLen(raw))}`),
      ];
      if (shown !== raw) {
        let rawOn = false;
        parts.push(h("label", { style: "display:block;margin-bottom:4px;font-size:0.85em" },
          h("input", {
            type: "checkbox",
            style: "margin:0 4px 0 0",
            onclick: () => {
              rawOn = !rawOn;
              pre.textContent = rawOn ? raw : shown;
            },
          }),
          "Raw"));
      }
      parts.push(pre);
      return h("div", { style: "margin-bottom:12px" }, ...parts);
    };

    const tabs: { id: string; label: string; render: () => HTMLElement }[] = [
      {
        id: "overview",
        label: "Overview",
        render: () =>
          h("div", {},
            kv("Time", new Date(r.at).toLocaleString()),
            kv("Request", `${r.method} ${r.path}`),
            ...(r.model ? [kv("Model", r.model)] : []),
            kv("Status", r.status === 0 ? "⏰ in flight" : String(r.status)),
            kv("Duration", `${(r.dur_ms / 1000).toFixed(2)}s`),
            kv("Bytes", `request ${bytes(r.req_bytes)} · response ${bytes(r.res_bytes)}`)),
      },
      {
        id: "request",
        label: "Request",
        render: () => {
          const parts: HTMLElement[] = [];
          if (r.req_headers) parts.push(section("Headers in", r.req_headers));
          if (r.req_body) parts.push(bodySection("Body in", r.req_body, formatJSON(r.req_body)));
          return parts.length ? h("div", {}, ...parts) : notCaptured();
        },
      },
      {
        id: "response",
        label: "Response",
        render: () => {
          const parts: HTMLElement[] = [];
          if (r.res_headers) parts.push(section("Headers out", r.res_headers));
          if (r.res_body) {
            // event streams reassemble into one clean JSON; plain bodies
            // pretty-print. The Raw checkbox flips back to the capture.
            const merged = reassembleSSE(r.res_body);
            parts.push(bodySection(
              merged !== null ? "Body out (stream reassembled)" : "Body out",
              r.res_body,
              merged ?? formatJSON(r.res_body),
            ));
          }
          return parts.length ? h("div", {}, ...parts) : notCaptured();
        },
      },
    ];
    let tab = tabs[0]?.id ?? "overview";
    const tabBar = h("div", { style: "display:flex;gap:8px;margin-bottom:12px" });
    const tabContent = h("div", {});
    const redraw = () => {
      tabBar.replaceChildren(...tabs.map((t) =>
        h("button", {
          class: `btn ${t.id === tab ? "btn-primary" : ""}`,
          onclick: () => { tab = t.id; redraw(); },
        }, t.label)));
      const cur = tabs.find((t) => t.id === tab);
      tabContent.replaceChildren(cur ? cur.render() : document.createTextNode(""));
    };
    redraw();
    const dlg = Modal(`${r.method} ${r.path}`, h("div", {}, tabBar, tabContent), { full: true });
    openModal(dlg);
  };

  // openFilterModal manages the filter rules: remove existing ones, add new
  // patterns as include/exclude, or clear everything. Patterns match request
  // paths exactly or with * as a wildcard.
  const openFilterModal = () => {
    const body = h("div", {});
    const dlg = Modal("Request filters", body, { wide: true });

    const ruleList = (title: string, kind: "include" | "exclude", empty: string) => {
      const pats = filters[kind];
      return h("div", { style: "margin-bottom:12px" },
        h("div", { class: "muted", style: "margin-bottom:4px" }, title),
        pats.length
          ? h("div", {}, ...pats.map((p) =>
              h("div", { style: "display:flex;align-items:center;gap:8px;margin-bottom:4px" },
                h("code", { style: "flex:1;word-break:break-all" }, p),
                h("button", {
                  class: "btn",
                  title: "Remove rule",
                  onclick: () => {
                    filters[kind] = filters[kind].filter((x) => x !== p);
                    apply();
                  },
                }, "✕"),
              ),
            ))
          : h("div", { class: "muted" }, empty),
      );
    };

    const input = h("input", {
      type: "text",
      placeholder: "pattern, e.g. /assets/*",
      style: "flex:1;padding:6px 8px;border-radius:6px;border:1px solid var(--border);background:var(--sidebar);color:inherit;font:inherit",
    }) as HTMLInputElement;
    const sel = h("select", {
      style: "padding:6px;border-radius:6px;border:1px solid var(--border);background:var(--sidebar);color:inherit;font:inherit",
    }) as HTMLSelectElement;
    sel.append(
      h("option", { value: "exclude" }, "Exclude"),
      h("option", { value: "include" }, "Include only"),
    );
    const addBtn = h("button", {
      class: "btn btn-primary",
      onclick: () => {
        const pat = input.value.trim();
        if (!pat) return;
        const kind = sel.value === "include" ? "include" : "exclude";
        if (!filters[kind].includes(pat)) filters[kind] = [...filters[kind], pat];
        input.value = "";
        apply();
      },
    }, "Add");
    input.onkeydown = (ev: KeyboardEvent) => {
      if (ev.key === "Enter") addBtn.click();
    };

    const redraw = () => {
      body.replaceChildren(
        h("p", { class: "muted", style: "margin-top:0" },
          "Exclude patterns hide matching requests. When any include pattern exists, only matching requests show. Exclude wins over include. * is a wildcard."),
        ruleList("Excluded", "exclude", "(none — everything shows)"),
        ruleList("Included only", "include", "(none — no include restriction)"),
        h("div", { style: "display:flex;gap:8px;margin-top:8px" }, input, sel, addBtn),
        h("div", { style: "margin-top:12px;display:flex;justify-content:flex-end" },
          ruleCount()
            ? h("button", {
                class: "btn",
                onclick: () => {
                  filters = { include: [], exclude: [] };
                  apply();
                },
              }, "Clear all")
            : null),
      );
    };
    const apply = () => {
      saveFilters();
      redraw();
    };

    redraw();
    openModal(dlg);
  };

  // pollRequests pulls the router's ring while this view is mounted. The
  // ring is authoritative and bounded (<=2000 metadata records), so each
  // poll adopts it wholesale: records first seen in flight get their final
  // status/duration/sizes when they finish (an append-only merge froze
  // them at ⏰ forever), and a daemon restart (seq reset) just works.
  const pollRequests = async () => {
    if (!reqOn || !pre.isConnected || pollInFlight) return; // unmounted: stop polling
    pollInFlight = true;
    const gen = reqGeneration;
    try {
      const fresh = (await API.apiRequests()) ?? [];
      if (gen !== reqGeneration) return; // cleared while this poll was in flight — its snapshot predates the clear
      reqs = fresh;
      if (source === "requests") renderReqs();
    } catch { /* router unreachable — keep what we have */ }
    finally { pollInFlight = false; }
  };
  activePoll = () => { void pollRequests(); };
  if (!pollTimerOn) {
    pollTimerOn = true;
    window.setInterval(() => activePoll?.(), REQ_POLL_MS);
  }

  const gearIcon = () => {
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("viewBox", "0 0 16 16");
    svg.setAttribute("width", "14");
    svg.setAttribute("height", "14");
    svg.setAttribute("style", "fill:none;stroke:currentColor;stroke-width:1.3;vertical-align:-2px");
    svg.innerHTML = '<circle cx="8" cy="8" r="2.2"/><path d="M8 1.8v2M8 12.2v2M1.8 8h2M12.2 8h2M3.6 3.6 5 5M11 11l1.4 1.4M12.4 3.6 11 5M5 11l-1.4-1.4"/>';
    return svg;
  };

  const switchRow = (label: string, desc: string, input: HTMLInputElement) =>
    h("div", { style: "display:flex;align-items:flex-start;gap:10px;margin-bottom:12px" },
      h("div", { style: "flex:1" },
        h("div", {}, label),
        h("div", { class: "muted", style: "font-size:0.85em" }, desc)),
      input);

  // openLogSettings is the gear button's modal: the two checkboxes that
  // gate the request log. Turning the master off removes the requests
  // source and its filters; the bodies toggle syncs the router.
  const openLogSettings = () => {
    const master = h("input", { class: "switch", type: "checkbox" }) as HTMLInputElement;
    master.checked = reqOn;
    const bodies = h("input", { class: "switch", type: "checkbox" }) as HTMLInputElement;
    bodies.checked = reqBodies;
    bodies.disabled = !reqOn;
    master.onchange = () => {
      reqOn = master.checked;
      bodies.disabled = !reqOn;
      void API.setLogRequests(reqOn)
        .then(() => Toast(reqOn ? "Request log enabled" : "Request log disabled"))
        .catch((e: unknown) => Toast(`Failed: ${String(e)}`));
      if (!reqOn && source === "requests") {
        source = "all";
        void init();
      }
      renderFilters();
    };
    bodies.onchange = () => {
      const on = bodies.checked;
      void API.setLogRequestBodies(on)
        .then(() => Toast(on ? "Body capture enabled — future requests only" : "Body capture disabled"))
        .catch((e: unknown) => Toast(`Failed: ${String(e)}`));
    };
    const dlg = Modal("Log settings", h("div", {},
      switchRow(
        "Requests",
        "Show every request hitting the router — all methods, all paths, refused calls included — with endpoint and status filters — in this log.",
        master,
      ),
      switchRow(
        "Include request & response details",
        "Keep headers and full bodies for the last 2000 requests in the router's memory (under a 256 MB budget — oldest bodies give way first). They can contain prompts and auth headers — off by default; only future requests are affected.",
        bodies,
      ),
    ));
    openModal(dlg);
  };

  const row = h("div", { class: "row" });
  const filterRow = h("div", { class: "row", style: "display:none;flex-wrap:wrap" });

  const renderFilters = () => {
    const sources: Source[] = reqOn ? [...SOURCES, "requests"] : [...SOURCES];
    row.replaceChildren(
      ...sources.map((s) =>
        h("button", {
          class: `btn ${s === source ? "btn-primary" : ""}`,
          onclick: () => {
            source = s;
            renderFilters();
            if (s === "requests") {
              void pollRequests();
              renderReqs();
            } else {
              void init();
            }
          },
        }, s),
      ),
      h("div", { style: "flex:1" }),
      ...(reqOn ? [h("button", {
        class: "btn",
        title: "Request filter rules",
        onclick: openFilterModal,
      }, ruleCount() ? `Filters (${ruleCount()})` : "Filters")] : []),
      h("button", {
        class: "btn",
        title: "Log settings",
        "aria-label": "Log settings",
        onclick: openLogSettings,
      }, gearIcon()),
      h("button", { class: "btn", onclick: () => { void copyLogs(); } }, "Copy"),
      h("button", { class: "btn", onclick: () => { void clearLogs(); } }, "Clear logs"),
    );
    // the request filters only exist while the toggle is on and the
    // requests source is selected
    const showFilters = reqOn && source === "requests";
    filterRow.style.display = showFilters ? "" : "none";
    filterRow.replaceChildren(
      ...(showFilters ? [
        ...ENDPOINTS.map((e) =>
          h("button", {
            class: `btn ${e === endpoint ? "btn-primary" : ""}`,
            onclick: () => { endpoint = e; renderFilters(); renderReqs(); },
          }, e),
        ),
        h("div", { style: "flex:none;width:1rem" }),
        ...STATUSES.map((s) =>
          h("button", {
            class: `btn ${s === statusF ? "btn-primary" : ""}`,
            onclick: () => { statusF = s; renderFilters(); renderReqs(); },
          }, s),
        ),
      ] : []),
    );
  };

  // Clear empties what this source shows — really empties it: both clears
  // go to their owner (the router ring / the app log buffer) and are
  // awaited. A failed clear keeps the list and says so — wiping locally
  // and letting the next poll/RecentLogs resurrect everything read as
  // "Clear doesn't work".
  const clearLogs = async () => {
    const fail = (e: unknown) =>
      Toast(`Clear failed: ${e instanceof Error ? e.message : String(e)}`);
    if (source === "requests") {
      try {
        await API.clearAPIRequests();
      } catch (e) {
        fail(e);
        return;
      }
      reqGeneration++; // in-flight polls now discard their pre-clear snapshot
      reqs = [];
      renderReqs();
      void pollRequests(); // sync post-clear traffic only
      return;
    }
    try {
      await API.clearLogs();
    } catch (e) {
      fail(e);
      return;
    }
    loadGeneration++;
    shown = [];
    const placeholder = { source: "app" as const, at: "--:--:--", text: "(no log lines yet — engine/app/api lines appear here as they happen)" };
    placeholderEl = lineEl(placeholder);
    pre.replaceChildren(placeholderEl);
  };

  const copyLogs = async () => {
    const lines = source === "requests"
      ? filteredReqs().map((r) => `${fmtClock(r.at)} [requests] ${reqText(r)}`)
      : shown.map((l) => `${l.at} [${l.source}] ${l.text}`);
    const text = lines.join("\n");
    if (!text) {
      Toast("Nothing to copy — the view is empty");
      return;
    }
    try {
      await navigator.clipboard.writeText(text);
      Toast(`Copied ${lines.length} log lines`);
    } catch {
      // the webview may deny the async clipboard API — fall back to a
      // transient textarea + execCommand under this user gesture
      const ta = h("textarea", { style: "position:fixed;left:-9999px" }) as HTMLTextAreaElement;
      ta.value = text;
      document.body.append(ta);
      ta.select();
      const ok = document.execCommand("copy");
      ta.remove();
      if (ok) Toast(`Copied ${lines.length} log lines`);
      else alert("Copy failed — select the text manually");
    }
  };

  const init = async () => {
    const generation = ++loadGeneration;
    try {
      reqOn = await API.logRequests();
      reqBodies = await API.logRequestBodies();
      const f = await API.logFilters();
      filters = f && Array.isArray(f.include) && Array.isArray(f.exclude)
        ? { include: [...f.include], exclude: [...f.exclude] }
        : { include: [], exclude: [...DEFAULT_FILTERS.exclude] };
    } catch { /* store not ready — treat as off */ }
    if (generation !== loadGeneration) return;
    renderFilters();
    if (source === "requests") {
      await pollRequests();
      if (generation === loadGeneration) renderReqs();
      return;
    }
    let recent: Line[] = [];
    try {
      recent = (await API.recentLogs(300)) ?? [];
    } catch (e) {
      recent = [{ source: "app", at: "--:--:--", text: "(failed to load recent logs: " + String(e) + ")" }];
    }
    if (generation !== loadGeneration) return;
    shown = recent.filter(match);
    // newest first
    pre.replaceChildren(...[...shown].reverse().map(lineEl));
    if (shown.length === 0) {
      const placeholder = { source: "app" as const, at: "--:--:--", text: "(no log lines yet — engine/app/api lines appear here as they happen)" };
      placeholderEl = lineEl(placeholder);
      pre.append(placeholderEl);
    }
  };

  const append = (l: Line) => {
    if (!match(l)) return;
    shown.push(l);
    if (shown.length > LOG_CAP) shown.splice(0, shown.length - LOG_CAP);
    if (placeholderEl) { placeholderEl.remove(); placeholderEl = null; }
    // newest first: prepend instead of appending at the bottom; trim the
    // DOM tail to the same cap — an unbounded list janks over time
    pre.prepend(lineEl(l));
    while (pre.children.length > LOG_CAP) pre.removeChild(pre.lastElementChild!);
  };

  activeAppend = append;
  renderFilters();
  void init();

  return h(
    "section",
    { class: "view" },
    h("header", { class: "view-header" }, h("h1", {}, "Logs")),
    row,
    filterRow,
    pre,
  );
}