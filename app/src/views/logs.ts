import { h } from "../ui";
import { Toast } from "../components/toast";
import { Modal, openModal } from "../components/modal";
import { events, API, type Line, type RequestRecord } from "../mygo";

const SOURCES = ["all", "app", "engine", "downloads"] as const;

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
  if (path === "/v1/models" || path === "/models") return "models";
  if (path === "/status" || path === "/metrics" || path === "/tokenize" ||
      path === "/apply-template" || path === "/ready") return "utility";
  if (path === "/rpc" || path === "/events" || path === "/auth") return "rpc";
  if (path === "/" || path === "/shim.js" || path.startsWith("/assets/")) return "web";
  return "other";
};

const fmtClock = (ms: number) => new Date(ms).toLocaleTimeString([], { hour12: false });

// One subscription for the app's lifetime, delegating to whichever LogsView
// is mounted last — re-mounting the view must not stack listeners (duplicated
// lines) or leak closures of detached views.
let activeAppend: ((l: Line) => void) | null = null;
events.logLine.on((l) => {
  if (activeAppend) activeAppend(l);
});

const REQ_POLL_MS = 3000;

export function LogsView(): HTMLElement {
  const pre = h("div", { class: "log-view" });
  let source: Source = "all";
  let shown: Line[] = []; // the log lines currently displayed — Copy takes these
  let loadGeneration = 0;

  // request-log state: the router's ring, polled while this view is mounted
  let reqOn = false;
  let reqBodies = false;
  let endpoint: Endpoint = "all";
  let statusF: StatusF = "all";
  let reqs: RequestRecord[] = [];
  let seenSeq = 0;

  const lineEl = (l: Line) =>
    h("div", { class: `log-line log-${l.source}` },
      h("span", { class: "log-time muted" }, l.at),
      h("span", { class: "log-src" }, `[${l.source}]`),
      h("span", { class: "log-text" }, l.text),
    );

  const match = (l: Line) => source !== "requests" && (source === "all" || l.source === source);

  const reqText = (r: RequestRecord) =>
    r.status === 0
      ? `${r.method} ${r.path} → … in flight${r.model ? ` · ${r.model}` : ""}${r.effort ? ` · thinking: ${r.effort}` : ""}`
      : `${r.method} ${r.path} → ${r.status} · ${(r.dur_ms / 1000).toFixed(2)}s${r.model ? ` · ${r.model}` : ""}${r.effort ? ` · thinking: ${r.effort}` : ""}`;

  const reqLine = (r: RequestRecord) =>
    h("div", {
      class: `log-line log-requests${r.status >= 400 ? " log-err" : ""}`,
      title: "Click for details",
      onclick: () => openReqDetail(r),
    },
      h("span", { class: "log-time muted" }, fmtClock(r.at)),
      h("span", { class: "log-src" }, "[requests]"),
      h("span", { class: "log-text" }, reqText(r)),
    );

  const filteredReqs = () =>
    reqs.filter((r) =>
      (endpoint === "all" || endpointOf(r.path) === endpoint) &&
      (statusF === "all" ||
        (statusF === "2xx" && r.status < 300) ||
        (statusF === "4xx" && r.status >= 400 && r.status < 500) ||
        (statusF === "5xx" && r.status >= 500)));

  const renderReqs = () => {
    // newest first
    const list = filteredReqs().reverse();
    pre.replaceChildren(...list.map(reqLine));
    if (list.length === 0) {
      pre.append(lineEl({
        source: "requests",
        at: fmtClock(Date.now()),
        text: reqs.length
          ? "(no requests match the filters)"
          : "(no requests yet — they appear here as they hit the router)",
      }));
    }
  };

  const bodyPre = (text: string) =>
    h("pre", {
      style:
        "margin:0 0 8px;max-height:10rem;overflow:auto;background:var(--sidebar);padding:8px;border-radius:6px;white-space:pre-wrap;word-break:break-all;font:inherit",
    }, text);

  // openReqDetail shows one request: timing, status and — when captured —
  // the truncated bodies.
  const openReqDetail = (r: RequestRecord) => {
    const kv = (k: string, v: string) =>
      h("div", { style: "display:flex;gap:8px;margin-bottom:4px" },
        h("span", { class: "muted", style: "flex:none;min-width:5.5rem" }, k),
        h("span", { style: "word-break:break-all" }, v));
    const body = h("div", {},
      kv("Time", new Date(r.at).toLocaleString()),
      kv("Request", `${r.method} ${r.path}`),
      ...(r.model ? [kv("Model", r.model)] : []),
      kv("Status", String(r.status)),
      kv("Duration", `${(r.dur_ms / 1000).toFixed(2)}s`),
      kv("Bytes", `request ${r.req_bytes} · response ${r.res_bytes}`),
      h("div", { style: "margin-top:10px" },
        r.req_body || r.res_body
          ? h("div", {},
              ...(r.req_body ? [
                h("div", { class: "muted", style: "margin-bottom:4px" }, "Request body"),
                bodyPre(r.req_body),
              ] : []),
              ...(r.res_body ? [
                h("div", { class: "muted", style: "margin-bottom:4px" }, "Response body"),
                bodyPre(r.res_body),
              ] : []))
          : h("p", { class: "muted", style: "margin:8px 0 0" },
              'Request/response bodies were not captured — enable "Include request & response bodies" in log settings (only future requests are affected).')),
    );
    const dlg = Modal(`${r.method} ${r.path}`, body, { wide: true });
    openModal(dlg);
  };

  // pollRequests pulls the router's ring while this view is mounted: only
  // new records are appended (seq-based); a gap or an empty ring (rotation
  // or Clear elsewhere) replaces the list.
  const pollRequests = async () => {
    if (!reqOn || !pre.isConnected) return; // unmounted: stop polling
    try {
      const all = (await API.apiRequests()) ?? [];
      if (all.length === 0) {
        if (reqs.length) { reqs = []; seenSeq = 0; }
      } else {
        const first = all[0];
        const last = all[all.length - 1];
        if (!first || !last) return;
        const fresh = all.filter((x) => x.seq > seenSeq);
        if (fresh.length && first.seq > seenSeq + 1) {
          reqs = all;
        } else if (fresh.length) {
          reqs = reqs.concat(fresh);
          if (reqs.length > 2000) reqs = reqs.slice(-2000);
        }
        seenSeq = last.seq;
      }
      if (source === "requests") renderReqs();
    } catch { /* router unreachable — keep what we have */ }
  };
  window.setInterval(() => { void pollRequests(); }, REQ_POLL_MS);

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
        "Include request & response bodies",
        "Keep truncated (16 KB) bodies for the last 2000 requests in the router's memory. Bodies can contain prompts — off by default; only future requests are affected.",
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
      h("button", {
        class: "btn",
        title: "Log settings",
        "aria-label": "Log settings",
        onclick: openLogSettings,
      }, gearIcon()),
      h("button", { class: "btn", onclick: () => { void copyLogs(); } }, "Copy"),
      h("button", { class: "btn", onclick: clearLogs }, "Clear logs"),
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

  const clearLogs = () => {
    if (source === "requests") {
      void API.clearAPIRequests().catch(() => { /* router unreachable */ });
      reqs = [];
      seenSeq = 0;
      renderReqs();
      return;
    }
    loadGeneration++;
    shown = [];
    pre.replaceChildren();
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
      pre.append(lineEl(placeholder));
    }
  };

  const append = (l: Line) => {
    if (!match(l)) return;
    shown.push(l);
    // newest first: prepend instead of appending at the bottom
    pre.prepend(lineEl(l));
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