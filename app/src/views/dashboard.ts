import { h } from "../ui";
import { Modal, openModal } from "../components/modal";
import { Toast } from "../components/toast";
import { state, onStateChange, refreshStateNow, type SplashState } from "../state";
import type { ActiveRequest, CacheStats, EngineMetrics, GapCause, LoadProgress, LlamaMetrics, LlamaRequest, Session, SlotState } from "../mygo";
import { API } from "../mygo";
import { Card } from "../components/card";
import { Badge, type BadgeTone } from "../components/badge";
import { StatusDot } from "../components/status-dot";
import { bytes, num, ms, pct, uptime, stageLabel } from "../format";

type DashState = SplashState & { procStatus?: string; procModel?: string; loadProgress?: LoadProgress };

function header(s: DashState) {
  const right = h("div", { class: "view-header-right" },
    (s.model || (s.procModel && s.procStatus === "ready")) ? h("button", {
      class: "btn btn-danger",
      title: "Stop the running engine and release the model",
      onclick: async () => {
        try {
          await API.unloadModel();
          await refreshStateNow();
          Toast("Model unloaded");
        } catch (e) {
          Toast(`Unload failed: ${e}`);
        }
      },
    }, "Unload model") : null,
    s.online ? h("span", { class: "updated-at muted" }, `updated ${new Date().toTimeString().slice(0, 8)}`) : null,
    StatusDot(s.online), s.online ? Badge("online", "ok") : Badge("offline", "error"));
  if (s.error) right.append(h("span", { class: "muted", title: s.error }, "⚠"));
  return h("header", { class: "view-header" }, h("h1", {}, "Dashboard"), right);
}

const p50 = (d: { p50?: number | null } | undefined | null): number | null => d?.p50 ?? null;
const p95 = (d: { p95?: number | null } | undefined | null): number | null => d?.p95 ?? null;
const tok = (n: number | undefined | null) => (n != null ? `${n.toFixed(1)} tok/s` : "—");

const PHASE_TONE: Record<string, BadgeTone> = { decode: "ok", prefill: "neutral" };

// Per-request decode throughput, from consecutive /status samples (the
// poll is the "second to second" clock): Δ generated tokens / Δ request
// age, EMA-smoothed — the engine flushes token counts in bursts, so the
// raw per-poll Δ oscillates between ~0 and 2× the true rate. Prefill
// does NOT use this: prompt_processed advances in whole 2048-token
// chunks (~13 s each), so Δ/Δage aliases to chunk/poll spikes
// (2048/2 s = 1024 tok/s) — prefill rows use the engine's per-batch rate.
const lastSample = new Map<number, { done: number; ageMs: number; rate: number }>();

function requestRate(r: ActiveRequest, done: number): number | null {
  const prev = lastSample.get(r.id);
  if (!prev) {
    lastSample.set(r.id, { done, ageMs: r.age_ms, rate: 0 });
    return null;
  }
  const dt = (r.age_ms - prev.ageMs) / 1000;
  if (dt <= 0.05) {
    prev.done = done;
    prev.ageMs = r.age_ms;
    return prev.rate || null;
  }
  const inst = (done - prev.done) / dt;
  // a poll gap (hidden tab, long stall): reseed from this interval alone
  // instead of dragging the stale EMA through it
  const rate = dt > 5 ? Math.max(0, inst)
    : inst > 0 ? (prev.rate > 0 ? prev.rate + 0.4 * (inst - prev.rate) : inst)
    : prev.rate;
  lastSample.set(r.id, { done, ageMs: r.age_ms, rate });
  return rate || null;
}

// Prefill fallback when the engine reports no current batch: average
// since the request was first seen (Δdone/Δage) — excludes queue wait
// before the row appeared and reads sanely between chunk updates,
// unlike done/age over the whole request age.
const prefillSeen = new Map<number, { done: number; ageMs: number }>();

function prefillFallbackRate(r: ActiveRequest, done: number): number | null {
  const s = prefillSeen.get(r.id);
  if (!s) {
    prefillSeen.set(r.id, { done, ageMs: r.age_ms });
    return null;
  }
  const dt = (r.age_ms - s.ageMs) / 1000;
  return dt > 0.05 && done > s.done ? (done - s.done) / dt : null;
}

// llama.cpp decode before the first n_gen log line (tg_3s starts after
// 100 tokens): estimate from Δ slot n_tokens between dashboard polls.
let slotSample: { key: string; tokens: number; at: number; rate: number } | null = null;

function slotDecodeRate(slots: SlotState[], task: string): number | null {
  const slot = slots.find((s) => s.processing);
  if (!slot) {
    slotSample = null;
    return null;
  }
  const key = `${slot.id}/${task}`;
  const now = Date.now();
  const prev = slotSample && slotSample.key === key ? slotSample : null;
  if (!prev || slot.tokens < prev.tokens) {
    slotSample = { key, tokens: slot.tokens, at: now, rate: 0 };
    return null;
  }
  const dt = (now - prev.at) / 1000;
  if (slot.tokens === prev.tokens || dt <= 0.2) return prev.rate || null;
  const inst = (slot.tokens - prev.tokens) / dt;
  const rate = prev.rate > 0 ? prev.rate + 0.4 * (inst - prev.rate) : inst;
  slotSample = { key, tokens: slot.tokens, at: now, rate };
  return rate;
}

// Reasoning indicator for a live row, rendered as a badge inside the
// stats line right after the elapsed seconds — only when the request
// is reasoning (empty effort renders nothing)
function thinkingBadge(effort: string | null | undefined) {
  return effort ? Badge(`thinking: ${effort}`, "neutral") : null;
}

function requestRow(r: ActiveRequest, prefillRate: number | null = null, effort = "", maxCtx = 0, decodeBatchRate: number | null = null) {
  let done: number, total: number | null;
  if (r.phase === "prefill") { done = r.prompt_processed; total = r.prompt_tokens; }
  else if (r.phase === "decode") { done = r.generated_tokens; total = r.max_new_tokens ?? null; }
  else { done = 0; total = null; }
  // decode window: prompt (known from prefill) + generated, against the
  // engine's max context — the bar tracks window occupancy then
  const winNow = r.phase === "decode" && r.prompt_tokens > 0 ? r.prompt_tokens + r.generated_tokens : 0;
  const pctV = r.phase === "decode" && winNow > 0 && maxCtx > 0
    ? Math.min(100, Math.round((winNow / maxCtx) * 100))
    : total && total > 0 ? Math.min(100, Math.round((done / total) * 100)) : null;
  const bar = h("div", { class: "progress live-progress", "aria-label": `${r.phase} progress` },
    h("div", { class: `progress-bar${pctV === null ? " indeterminate" : ""}`, style: pctV !== null ? `width:${pctV}%` : undefined }));
  // prefill: the engine's live per-batch rate (renewed every chunk),
  // else the since-first-seen average; decode: EMA-smoothed sampled Δ,
  // with the engine's current decode batch rate on the first sample.
  const rate = r.phase === "prefill"
    ? (prefillRate ?? prefillFallbackRate(r, done))
    : r.phase === "decode" ? (requestRate(r, done) ?? (decodeBatchRate && decodeBatchRate > 0 ? decodeBatchRate : null)) : null;
  // decode shows gen / ctx current / ctx max when the prompt total
  // is known; otherwise the generated/max_new readout
  const decodeSeg = r.phase === "decode" && winNow > 0
    ? maxCtx > 0 ? `gen ${num(done)} · ctx ${num(winNow)} / ${num(maxCtx)} tok` : `gen ${num(done)} · ctx ${num(winNow)} tok`
    : "";
  const stats = [
    rate != null ? `${rate.toFixed(1)} tok/s` : "",
    decodeSeg || (total !== null ? `${num(done)} / ${num(total)} tok · ${num(total - done)} left` : `${num(done)} tok`),
    `${(r.age_ms / 1000).toFixed(1)} s`,
  ].filter(Boolean);
  return h("div", { class: "live-row" },
    Badge(`${r.phase} #${r.id}`, PHASE_TONE[r.phase] ?? "warn"),
    bar,
    h("span", { class: "live-stats", title: decodeSeg ? "generated tokens · current context window / max context window" : undefined }, stats.join(" · "), thinkingBadge(effort)));
}

// Full-width banner: the model (served, or the one loading) and what the
// engine is doing with it right now (load progress, then one row per
// active request, stacked). Splash reads its /status rows; mlx-serve and
// llama.cpp have no per-request status API, so the banner shows what they
// do report: running/prefilling gauges and the log-parsed prefill.
function liveBanner(s: DashState, mlx: EngineMetrics | null, lcppReq: LlamaRequest | null, llamaSessions: Session[] = [], llamaSlots: SlotState[] = [], efforts: string[] = []) {
  const st = s.status;
  // single-request engines (llama.cpp/mlx-serve rows are aggregates of
  // one row): the badge is unambiguous only with one request in flight
  const soloEffort = efforts.length === 1 ? efforts[0] : "";
  const loading = s.procStatus === "starting" && !!s.procModel;
  const model = loading ? s.procModel! : s.model || st?.instance?.model?.replace(/^local\//, "") || "—";
  const rows: HTMLElement[] = [];
  if (loading) {
    const p = s.loadProgress;
    const pctV = p && p.steps > 0 ? Math.min(100, Math.round((p.step / p.steps) * 100)) : null;
    rows.push(h("div", { class: "live-row" },
      Badge("loading", "warn"),
      h("div", { class: "progress live-progress", "aria-label": "load progress" },
        h("div", { class: `progress-bar${pctV === null ? " indeterminate" : ""}`, style: pctV !== null ? `width:${pctV}%` : undefined })),
      h("span", { class: "live-stats" }, `${stageLabel(p?.stage ?? "starting")}${pctV !== null ? ` · ${pctV}%` : ""}`)));
  } else if (state.engineKind === "llama-cpp") {
    // llama.cpp runs prefill and decode in one request — the banner shows
    // both bars stacked (tight): prefill with its real %, decode with the
    // live token rate
    const req = lcppReq;
    if (req && req.phase === "prefill") {
      const pctV = Math.min(100, Math.round(req.progress * 100));
      rows.push(h("div", { class: "live-row" },
        Badge(`prefill${req.task ? ` #${req.task}` : ""}`, "neutral"),
        h("div", { class: "progress live-progress", "aria-label": "prefill progress" },
          h("div", { class: "progress-bar", style: `width:${pctV}%` })),
        h("span", { class: "live-stats" },
          `${num(req.tok_s)} tok/s · ${num(req.tokens)} tok · ${pctV}%`, thinkingBadge(soloEffort))));
    }
    if (req && req.phase === "decode") {
      // live decode from the engine's n_gen/tg_3s log lines — the
      // /metrics predict counters only move when the request finishes;
      // the prompt total comes from the prefill progress lines, the
      // max window is the processing slot's n_ctx
      const slot = llamaSlots.find((s) => s.processing);
      const winNow = req.prompt_tokens > 0 ? req.prompt_tokens + req.tokens : 0;
      const winPct = winNow > 0 && slot && slot.context > 0 ? Math.min(100, Math.round((winNow / slot.context) * 100)) : null;
      const seg = winNow > 0
        ? slot && slot.context > 0 ? `gen ${num(req.tokens)} · ctx ${num(winNow)} / ${num(slot.context)} tok` : `gen ${num(req.tokens)} · ctx ${num(winNow)} tok`
        : `${num(req.tokens)} tok generated`;
      // before the first n_gen line there is no tg_3s yet: fall back to
      // the slot Δ estimate, else an honest "—" (never a fake 0.0)
      const liveRate = req.tok_s > 0 ? req.tok_s : slotDecodeRate(llamaSlots, req.task);
      rows.push(h("div", { class: "live-row" },
        Badge(`decode${req.task ? ` #${req.task}` : ""}`, "ok"),
        h("div", { class: "progress live-progress", "aria-label": "decode progress" },
          h("div", { class: `progress-bar${winPct === null ? " indeterminate" : ""}`, style: winPct !== null ? `width:${winPct}%` : undefined })),
        h("span", { class: "live-stats", title: winNow > 0 ? "generated tokens · current context window / max context window" : undefined },
          `${tok(liveRate)} · ${seg}`, thinkingBadge(soloEffort))));
    }
    if (rows.length === 0) rows.push(h("div", { class: "live-row muted" }, "no active requests"));
    // session quick-restore: with saved sessions and an idle slot, one row
    // restores the context without leaving the dashboard
    if (llamaSessions.length > 0) {
      const sel = h("select", { class: "select", style: "width:auto;max-width:16rem" },
        ...llamaSessions.map((se) => h("option", { value: se.name }, se.name))) as HTMLSelectElement;
      const idle = llamaSlots.find((sl) => !sl.processing);
      const btn = h("button", { class: "btn", disabled: !idle, title: idle ? `Restore into slot ${idle.id}` : "All slots busy" }, "Restore");
      btn.onclick = async () => {
        if (!idle) return;
        try {
          await API.restoreSlot(idle.id, sel.value);
          Toast(`${sel.value} restored into slot ${idle.id}`);
        } catch (e) { alert(String(e)); }
      };
      rows.push(h("div", { class: "live-row" },
        Badge("session", "neutral"), sel, btn,
        h("span", { class: "live-stats" }, idle ? `→ slot ${idle.id}` : "no idle slot")));
    }
  } else if (state.engineKind === "mlx-serve") {
    const g = mlx?.gauges;
    if (g && (g.requests_running > 0 || g.requests_prefilling > 0)) {
      rows.push(h("div", { class: "live-row" },
        Badge(g.requests_prefilling > 0 ? "prefill" : "decode", g.requests_prefilling > 0 ? "neutral" : "ok"),
        h("div", { class: "progress live-progress", "aria-label": "engine activity" },
          h("div", { class: "progress-bar indeterminate" })),
        h("span", { class: "live-stats" },
          `${num(g.requests_running)} running · ${num(g.requests_prefilling)} prefilling`, thinkingBadge(soloEffort))));
    } else {
      rows.push(h("div", { class: "live-row muted" }, "no active requests"));
    }
  } else {
    for (const id of [...lastSample.keys()])
      if (!(st?.active_requests ?? []).some((r) => r.id === id)) lastSample.delete(id);
    for (const id of [...prefillSeen.keys()])
      if (!(st?.active_requests ?? []).some((r) => r.id === id)) prefillSeen.delete(id);
    const cp = st?.metrics?.current_prefill_batch;
    const prefillRate = cp && cp.tokens_per_second > 0 ? cp.tokens_per_second : null;
    // reasoning level per row: the server --reasoning-effort default
    // (when the engine was launched with one) forces every request;
    // otherwise the effort the router observed is paired with the
    // active requests by arrival order (both lists are arrival-ordered;
    // requests sent straight to the engine port have no router record)
    const serverEffort = st?.reasoning_effort ?? null;
    const rowEffort = (i: number) =>
      serverEffort != null ? (serverEffort === "none" ? "" : serverEffort) : (efforts[i] ?? "");
    rows.push(...(st?.active_requests ?? []).map((r, i) => requestRow(r, prefillRate, rowEffort(i), st?.capabilities?.max_context_tokens ?? 0, st?.metrics?.current_decode_batch?.tokens_per_second ?? null)));
    if (rows.length === 0) rows.push(h("div", { class: "live-row muted" }, st ? "no active requests" : "waiting for /status…"));
  }
  const title = h("div", { class: "live-model", style: "display:flex;justify-content:space-between;align-items:center" },
    h("span", {}, model),
    h("span", { class: "badge neutral", title: "running engine" }, ENGINE_BADGE[state.engineKind ?? "splash"] ?? "engine"));
  return h("div", { class: "live-banner" }, title, ...rows);
}

// Panel header icons (16x16, same style as the sidebar set).
const PANEL_ICONS: Record<string, string> = {
  bolt: '<path d="M8.9 1.7 3.2 9h3.3l-.7 5.3 6.1-7.6H8.4Z"/>',
  list: '<path d="M5.5 4.25h8M5.5 8h8M5.5 11.75h8M2.6 4.25h.01M2.6 8h.01M2.6 11.75h.01"/>',
  diamond: '<path d="M8 2.2 13.8 8 8 13.8 2.2 8Z"/>',
  chip: '<rect x="3.75" y="3.75" width="8.5" height="8.5" rx="1.5"/><rect x="6.25" y="6.25" width="3.5" height="3.5"/><path d="M6 1.8v2M10 1.8v2M6 12.2v2M10 12.2v2M1.8 6h2M1.8 10h2M12.2 6h2M12.2 10h2"/>',
  monitor: '<rect x="2" y="3" width="12" height="8.5" rx="1.5"/><path d="M8 11.5v2.3M5.5 13.8h5"/>',
  layers: '<path d="M8 2.2 14 5.4 8 8.6 2 5.4Z"/><path d="M2 8.6 8 11.8 14 8.6"/><path d="M2 11.8 8 15 14 11.8"/>',
};

function panelIcon(id: string) {
  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  svg.setAttribute("viewBox", "0 0 16 16");
  svg.setAttribute("class", "panel-svg");
  svg.setAttribute("aria-hidden", "true");
  svg.innerHTML = PANEL_ICONS[id] ?? "";
  return svg;
}

const right = (text: string) => h("span", { class: "section-title-right muted" }, text);

// ENGINE_BADGE is the banner's title-row label for the running engine kind.
const ENGINE_BADGE: Record<string, string> = {
  "splash": "Splash",
  "mlx-serve": "MLX-serve",
  "llama-cpp": "llama.cpp",
};

function Section(title: string, cards: (HTMLElement | null)[], icon: string, headRight?: HTMLElement | null) {
  return h("section", { class: "metric-section" },
    h("h2", { class: "section-title" }, h("span", {}, panelIcon(icon), title), headRight ?? null),
    h("div", { class: "metric-grid" }, ...cards.filter(Boolean)));
}

function TableCard(title: string, rows: [string, string][]) {
  return h("div", { class: "card metric-card span-all" },
    h("div", { class: "card-title" }, title),
    h("div", { class: "kv-table" },
      ...rows.map(([k, v]) => h("div", { class: "kv-table-row" },
        h("span", { class: "kv-table-key" }, k),
        h("span", { class: "kv-table-val" }, v)))));
}

function sections(s: SplashState) {
  const st = s.status;
  if (!st) return [h("div", { class: "placeholder" }, s.online ? "Waiting for /status…" : "Splash server offline.")];
  const m = st.metrics;
  const gap = m.decode_gap_ms;
  const active = st.active_requests ?? [];
  const phases = active.length ? active.map((r) => r.phase).join(" · ") : "idle";
  const causeRows: [string, GapCause][] = [
    ["prefill", m.decode_gap_causes?.prefill_unit],
    ["claim", m.decode_gap_causes?.claim_wait],
    ["ssd", m.decode_gap_causes?.ssd_read],
    ["pool", m.decode_gap_causes?.pool_release],
    ["replan", m.decode_gap_causes?.replan],
    ["other", m.decode_gap_causes?.other],
  ];
  const causes = causeRows.filter(([, c]) => c?.ms > 0);
  // measured gaps with no attributed cause are not "all clear" — say so
  const causesText = causes.length
    ? causes.map(([k, c]) => `${k} ${c.ms.toFixed(1)} ms`).join(" · ")
    : gap?.p50 ? "unattributed" : "all clear";
  const accounts = (st.memory_governor.accounts ?? [])
    .filter((a) => a.current_bytes > 0)
    .map((a) => [a.name, bytes(a.current_bytes)] as [string, string]);
  const cd = m.current_decode_batch;
  const cp = m.current_prefill_batch;
  const ane = st.ane_ffn;
  const dtype = st.identity?.cache?.dtype ?? "";
  // canonical order for every engine: Performance → Requests → Memory →
  // Cache → Model → System; sections the engine does not report are omitted
  return [
    Section("Performance", [
      Card("Decode", tok(m.decode_tokens_per_second),
        m.draft_acceptance_rate != null ? `draft ${pct(m.draft_acceptance_rate)} · ${num(m.accepted_draft_tokens)} / ${num(m.drafted_tokens)} tok` : "aggregate"),
      Card("Prefill", tok(m.prefill_tokens_per_second),
        st.model_timing?.prefill?.last_wall_ms ? `last batch ${ms(st.model_timing.prefill.last_wall_ms)}` : "prompt processing"),
      Card("Batches now", cd ? `${cd.width} wide · ${ms(cd.wall_ms)}` : "—",
        cp ? `prefill ${ms(cp.wall_ms)} · ${cp.tokens_per_second.toFixed(0)} tok/s` : "decode idle"),
      ...(ane ? [Card("ANE", ane.state === "split" ? `${pct(ane.share)} FFN` : ane.state || "off",
        `${ms(ane.ane_ms)} · ${num(ane.evaluations)} evals · ${num(ane.split_commands)} splits · ${num(ane.reruns)} reruns`)] : []),
      Card("TTFT p50", ms(p50(m.ttft_ms)), p95(m.ttft_ms) != null ? `p95 ${ms(p95(m.ttft_ms))}` : ""),
      Card("ITL p50", ms(p50(m.itl_ms)),
        [p95(m.itl_ms) != null ? `p95 ${ms(p95(m.itl_ms))}` : "", gap?.p50 != null ? `gap ${ms(gap.p50)}` : ""].filter(Boolean).join(" · ")),
      Card("Decode gaps", causesText, gap ? `p50 ${ms(gap.p50)} · p95 ${ms(gap.p95)}` : ""),
    ], "bolt", right(tok(m.decode_tokens_per_second))),
    Section("Requests", [
      Card("Active requests", num(active.length),
        `${phases} — in ${num(st.requests.submitted)} · done ${num(st.requests.completed)} · failed ${num(st.requests.failed)}`),
      Card("Queue", num((st.scheduler.queued ?? 0) + (st.admission.waiting ?? 0)),
        `sched ${num(st.scheduler.queued)} · prefill ${num(st.scheduler.prefilling)} · decode ${num(st.scheduler.decoding)} · pending ${num(st.transport.pending)}`),
    ], "list", right(`${num(active.length)} active`)),
    Section("Memory", [
      Card("Metal", bytes(st.memory_actual.current_bytes),
        `peak ${bytes(st.memory_actual.peak_bytes)} · headroom ${bytes(st.memory_governor.headroom_bytes)}`),
      Card("KV pages", `${num(st.kv.pages_active)} / ${num(st.kv.pages_allocated)}`,
        `${bytes(st.kv.active_bytes)} / ${bytes(st.kv.allocated_bytes)}`),
      Card("KV on disk", bytes(st.kv.window.slim_bytes),
        `${num(st.kv.window.slim_pages)} slim pages`),
      Card("Window", `${num(st.kv.window.full_pages)} full · ${num(st.kv.window.slim_pages)} slim`, ""),
      accounts.length ? TableCard("Accounts", accounts) : null,
    ], "chip", Badge(st.memory_pressure || "ok", "ok")),
    Section("Cache", [
      Card("Prefix hit rate", st.cache?.hit_rate != null ? pct(st.cache.hit_rate) : "—",
        `${num(st.cache?.reused_tokens ?? 0)} tok reused`),
    ], "diamond"),
    Section("Model", [
      Card("Context", num(st.maximum_context_tokens),
        `window ${num(st.memory_plan.model.maximum_context_tokens)} · bound ${st.memory_plan.budget.context_bounds.bound || "—"}`),
      Card("Weights", st.weights.released ? "released" : st.weights.restoring ? "restoring" : "resident",
        st.weights.restores ? `${num(st.weights.restores)} restores` : ""),
      h("div", { class: "card metric-card" },
        h("div", { class: "card-title" }, "Quantization"),
        h("div", { class: "card-value ellipsis", title: dtype }, dtype || "—"),
        st.identity?.kv?.format ? h("div", { class: "card-subtitle muted" }, `KV ${st.identity.kv.format}`) : null),
      Card("Modalities", (st.input_modalities ?? []).join(" · ") || "—", ""),
    ], "layers"),
    Section("System", [
      Card("Health", st.ready ? "ready" : "not ready",
        `${st.memory_pressure || "—"} · thermal ${st.thermal_state || "—"}`),
      Card("Uptime", uptime(st.instance?.started_at), st.instance.model?.replace(/^local\//, "") || ""),
      Card("Device", st.memory_plan.device.device_name || "—",
        `${num(st.memory_plan.device.gpu_core_count)} GPU cores · ${bytes(st.memory_plan.device.physical_memory_bytes)}`),
      Card("SSD cache read", bytes(st.disk.read_bytes), `written 1h ${bytes(st.disk.written_last_hour_bytes)}`),
      Card("Loop tick", st.loop.tick_host_ms?.p99 != null ? ms(st.loop.tick_host_ms.p99) : "—",
        st.loop.tick_host_ms?.max != null ? `max ${ms(st.loop.tick_host_ms.max)}` : ""),
    ], "monitor", right(`up ${uptime(st.instance?.started_at)}`)),
  ];
}

// mlx-serve dashboard: the engine has no Splash /status — its always-on
// /metrics.json (Prometheus) is the data source. Throughput and averages
// derive from the counters/histogram sums: decode tok/s =
// generation_tokens_total / decode_time_seconds.sum, TTFT avg = sum/count.
function mlxSections(m: EngineMetrics | null, loading: boolean): HTMLElement[] {
  if (loading) return [h("div", { class: "placeholder" }, "Reading /metrics.json…")];
  if (!m) return [h("div", { class: "placeholder" }, "Metrics unavailable — the engine reports /metrics.json (mlx-serve runs with --metrics).")];
  const c = m.counters;
  const g = m.gauges;
  const dec = m.histograms.decode_time_seconds;
  const decodeTokS = dec.sum > 0 ? c.generation_tokens_total / dec.sum : null;
  const pre = m.histograms.prefill_time_seconds;
  const prefillTokS = pre.sum > 0 ? c.prefill_tokens_total / pre.sum : null;
  const ttft = m.histograms.time_to_first_token_seconds;
  const e2e = m.histograms.e2e_request_latency_seconds;
  const hitRate = c.prefix_cache_queries_total > 0
    ? pct(c.prefix_cache_hits_total / c.prefix_cache_queries_total)
    : "—";
  return [
    Section("Performance", [
      Card("Decode", tok(decodeTokS), `${num(c.generation_tokens_total)} tok total`),
      Card("Prefill", tok(prefillTokS), `${num(c.prompt_tokens_total)} prompt tok`),
      Card("TTFT avg", ttft.count > 0 ? ms(ttft.sum / ttft.count) : "—", `${num(ttft.count)} requests`),
      Card("E2E latency avg", e2e.count > 0 ? ms(e2e.sum / e2e.count) : "—", `${num(e2e.count)} requests`),
      Card("GPU", `${Math.round(g.gpu_utilization_pct)}%`, "utilization"),
    ], "bolt", right(tok(decodeTokS))),
    Section("Requests", [
      Card("Running", num(g.requests_running),
        `waiting ${num(g.requests_waiting)} · prefilling ${num(g.requests_prefilling)}`),
      Card("Completed", num(c.requests_success_total),
        `failed ${num(c.requests_failed_total)} · cancelled ${num(c.requests_cancelled_total)} · rejected ${num(c.requests_rejected_total)}`),
      Card("Batch width", num(g.batched_group_size), "sequences decoded together"),
    ], "list", right(`${num(g.requests_running)} active`)),
    Section("Memory", [
      Card("Memory", `${num(g.memory_mb)} MB`, `GPU ${Math.round(g.gpu_utilization_pct)}%`),
      Card("Weights resident", bytes(g.weights_live_bytes), ""),
      Card("KV live", bytes(g.live_kv_bytes), `hot cache ${bytes(g.hot_cache_bytes)}`),
      Card("MLX cache", bytes(g.mlx_cache_bytes), ""),
      Card("ANE", g.ane_layers > 0 ? `${num(g.ane_layers)} layers` : "inactive",
        g.ane_int8_bytes > 0 ? `${bytes(g.ane_int8_bytes)} INT8` : "no ANE bytes"),
    ], "chip"),
    Section("Cache", [
      Card("Hit rate", hitRate, `${num(c.prefix_cache_hits_total)} / ${num(c.prefix_cache_queries_total)} queries`),
      Card("Cached tokens", num(c.prefix_cache_tokens_total), "tokens kept warm"),
    ], "diamond"),
  ];
}

// llama.cpp dashboard: llama-server runs with --metrics, serving a
// Prometheus text exposition at /metrics on the port the app already knows.
// Averages come from the counters directly (predicted tokens / predicted
// seconds); the live decode rate comes from the engine's n_gen/tg_3s log
// lines — the /metrics predict counters only move when a request finishes.
function llamaSections(m: LlamaMetrics | null, loading: boolean, llamaReq: LlamaRequest, runnerLabel: string): HTMLElement[] {
  if (loading) return [h("div", { class: "placeholder" }, "Reading /metrics…")];
  if (!m) return [h("div", { class: "placeholder" }, "Metrics unavailable — llama.cpp serves /metrics (Prometheus) when started with --metrics.")];
  const decAvg = m.predicted_seconds_total > 0 ? m.predicted_tokens_total / m.predicted_seconds_total : null;
  const preAvg = m.prompt_seconds_total > 0 ? m.prompt_tokens_total / m.prompt_seconds_total : null;
  const cacheTotal = m.prompt_tokens_total + m.prompt_tokens_cached_total;
  const cacheHit = cacheTotal > 0 ? m.prompt_tokens_cached_total / cacheTotal : null;
  const specRate = m.spec_draft_tokens_total > 0 ? m.spec_accepted_tokens_total / m.spec_draft_tokens_total : null;
  const req = llamaReq;
  const live = req.phase === "decode" && req.tok_s > 0 ? req.tok_s : null;
  const liveCards: (HTMLElement | null)[] = [];
  if (req.phase === "prefill") {
    const bar = h("div", { class: "progress live-progress span-all", "aria-label": "Prompt prefill progress" },
      h("div", { class: "progress-bar", style: `width:${Math.min(100, Math.round(req.progress * 100))}%` }));
    liveCards.push(Card("Prefilling", `${num(req.tok_s)} tok/s`,
      `${num(req.tokens)} tok · ${Math.round(req.progress * 100)}%`));
    liveCards.push(bar);
  } else if (req.phase === "decode") {
    liveCards.push(Card("Decoding", tok(req.tok_s), `${num(req.tokens)} tok generated`));
  } else if (req.last_prompt_tokens > 0) {
    liveCards.push(Card("Prefill last", tok(req.last_prompt_toks),
      `${num(req.last_prompt_tokens)} prompt tok · ${num(req.last_total_ms / 1000, 1)} s total`));
    liveCards.push(Card("Decode last", tok(req.last_eval_toks),
      `${num(req.last_eval_tokens)} tok generated${req.last_graphs_reused > 0 ? ` · ${num(req.last_graphs_reused)} graphs reused` : ""}`));
  }
  return [
    Section("Performance", [
      Card("Decode", tok(decAvg), `${num(m.predicted_tokens_total)} tok total`),
      Card("Decode (live)", tok(live), `${num(m.decode_steps_total)} decode steps`),
      Card("Prefill", tok(preAvg), `${num(m.prompt_tokens_total)} prompt tok processed`),
      ...(specRate != null ? [Card("Spec decode", pct(specRate), `${num(m.spec_accepted_tokens_total)} / ${num(m.spec_draft_tokens_total)} drafted tok accepted`)] : []),
    ], "bolt", right(tok(decAvg))),
    Section("Requests", [
      ...liveCards,
      Card("Processing", num(m.requests_processing),
        `deferred ${num(m.requests_deferred)} · busy slots ${num(m.busy_slots_per_decode)}`),
    ], "list", right(req.phase === "prefill" ? "prefilling" : req.phase === "decode" ? "decoding" : `${num(m.requests_processing)} active`)),
    Section("Memory", [
      Card("Resident", m.resident_mb > 0 ? `${num(m.resident_mb)} MB` : "—", "engine process RSS"),
      Card("Runner", runnerLabel || "Managed llama.cpp", "selected llama.cpp build"),
    ], "chip"),
    Section("Cache", [
      Card("Hit rate", cacheHit != null ? pct(cacheHit) : "—",
        `${num(m.prompt_tokens_cached_total)} / ${num(cacheTotal)} tokens`),
    ], "diamond"),
  ];
}

function confirmClearCache(stats: CacheStats): Promise<boolean> {
  return new Promise((resolve) => {
    const dirs = stats.directories.length
      ? h("pre", { class: "error-detail", style: "white-space:pre-wrap;font-size:0.72rem;margin:8px 0" }, stats.directories.join("\n"))
      : null;
    const dlg = Modal("Clear cache?", h("div", {},
      h("p", { style: "margin:0 0 8px" }, `Remove ${num(stats.files)} cache files (${bytes(stats.bytes)})?`),
      dirs,
      h("p", { class: "muted", style: "margin:0 0 12px;font-size:0.75rem" }, "Downloaded models and model folders are not removed."),
      h("div", { class: "row", style: "justify-content:flex-end" },
        h("button", { class: "btn", onclick: () => { dlg.close(); resolve(false); } }, "Cancel"),
        h("button", { class: "btn btn-danger", onclick: () => { dlg.close(); resolve(true); } }, "Clear cache"))));
    openModal(dlg);
  });
}

function cacheSection(stats: CacheStats | null, refreshCache: () => void): HTMLElement {
  const revealButton = h("button", {
    class: "btn",
    style: "padding:2px 8px",
    disabled: !stats?.directories.length,
    title: stats?.directories.length ? `Reveal in Finder: ${stats.directories.join(", ")}` : "No cache folder",
    onclick: () => {
      const dir = stats?.directories[0];
      if (dir) void API.revealPath(dir).catch((e) => Toast(`Reveal failed: ${e}`));
    },
  }, "Open folder");
  const clearButton = h("button", {
    class: "btn btn-danger",
    style: "padding:2px 8px",
    title: "Clear app cache",
    onclick: async () => {
      if (!stats) return;
      if (!(await confirmClearCache(stats))) return;
      try {
        await API.clearCache();
        Toast("Cache cleared");
        refreshCache();
      } catch (e) {
        Toast(`Clear cache failed: ${e}`);
      }
    },
  }, "Clear");
  const actions = h("div", { class: "section-title-right", style: "display:flex;gap:6px" }, revealButton, clearButton);
  return Section("Cache & Disk", [
    Card("Cache files", stats ? num(stats.files) : "—", ""),
    Card("Cache size", stats ? bytes(stats.bytes) : "—", ""),
    Card("Disk free", stats ? bytes(stats.free_bytes) : "—", ""),
  ], "chip", actions);
}

export function DashboardView(): HTMLElement {
  let banner = liveBanner(state, null, null);
  const body = h("div", { class: "dashboard-body" }, ...sections(state));
  const root = h("section", { class: "view dashboard-view" }, header(state), banner, body);
  let cacheStats: CacheStats | null = null;
  function refreshCache() {
    void API.cacheStats().then((s) => {
      cacheStats = s;
      if (root.isConnected) render();
    }).catch(() => { cacheStats = null; });
  }
  // mlx-serve metrics: /metrics.json polled while the view is mounted —
  // the interval self-clears once the view is detached from the document
  let mlx: EngineMetrics | null = null;
  let mlxLoading = false;
  let lcpp: LlamaMetrics | null = null;
  let lcppReq: LlamaRequest | null = null;
  let lcppLoading = false;
  let lcppSessions: Session[] = [];
  let lcppSlots: SlotState[] = [];
  // reasoning efforts of the requests in flight through the router
  // (ring records with status 0), arrival-ordered — liveBanner pairs
  // them with the engine's active requests by position
  let inflightEfforts: string[] = [];
  const refreshInflight = () => {
    void API.apiRequests().then((recs) => {
      inflightEfforts = (recs ?? []).filter((r) => r.status === 0).map((r) => r.effort ?? "");
      if (root.isConnected) render();
    }).catch(() => { inflightEfforts = []; });
  };
  let llamaRunnerLabel = "Managed llama.cpp";
  const refreshLlamaRunnerLabel = () => {
    void Promise.all([
      API.customLlamaRunners().catch(() => []),
      API.installedEnginesFor("llama-cpp").catch(() => []),
    ]).then(([custom, official]) => {
      const activeCustom = custom.find((r) => r.current);
      if (activeCustom) {
        llamaRunnerLabel = `${activeCustom.tag} · custom`;
      } else {
        const activeOfficial = official.find((r) => r.current);
        llamaRunnerLabel = activeOfficial ? `${activeOfficial.version} · official` : "Managed llama.cpp";
      }
      if (root.isConnected) render();
    });
  };
  refreshLlamaRunnerLabel();
  refreshCache();
  refreshInflight();
  const render = () => {
    const b = liveBanner(state, mlx, lcppReq, lcppSessions, lcppSlots, inflightEfforts);
    root.replaceChild(b, banner);
    banner = b;
    if (state.engineKind === "mlx-serve") body.replaceChildren(...mlxSections(mlx, mlxLoading), cacheSection(cacheStats, refreshCache));
    else if (state.engineKind === "llama-cpp") body.replaceChildren(...llamaSections(lcpp, lcppLoading, lcppReq ?? ({} as LlamaRequest), llamaRunnerLabel), cacheSection(cacheStats, refreshCache));
    else body.replaceChildren(...sections(state), cacheSection(cacheStats, refreshCache));
    root.replaceChild(header(state), root.querySelector(".view-header")!);
  };
  const timer = window.setInterval(() => {
    if (!root.isConnected) {
      window.clearInterval(timer);
      return;
    }
    refreshCache();
    refreshInflight();
    if (state.engineKind === "llama-cpp") {
      lcppLoading = true;
      void API.llamaRequestMetrics().then((r) => { lcppReq = r; }).catch(() => { lcppReq = null; });
      void API.listSessions().then((ss) => { lcppSessions = ss ?? []; }).catch(() => { lcppSessions = []; });
      void API.slots().then((sl) => { lcppSlots = sl ?? []; }).catch(() => { lcppSlots = []; });
      void API.llamaMetrics().then((m) => {
        lcpp = m;
      }).catch(() => {
        lcpp = null;
      }).finally(() => {
        lcppLoading = false;
        render();
      });
      return;
    }
    if (state.engineKind !== "mlx-serve") {
      if (mlx !== null) { mlx = null; render(); }
      return;
    }
    mlxLoading = true;
    void API.engineMetrics().then((m) => {
      mlx = m;
    }).catch(() => {
      mlx = null;
    }).finally(() => {
      mlxLoading = false;
      render();
    });
  }, 2000);
  onStateChange(render);
  return root;
}
