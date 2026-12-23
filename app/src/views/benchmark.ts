import { h, clear } from "../ui";
import { API, type BenchmarkRequest, type BenchmarkHistoryEntry, type ActiveRequest } from "../mygo";
import { Modal, openModal } from "../components/modal";
import { Badge } from "../components/badge";
import { num, ms, stageLabel } from "../format";
import { state } from "../state";

// The benchmark tests: one streaming chat completion each over a generated
// prompt (a random run id defeats any prefix cache) with max_tokens 256 and
// temperature 0.7. The 5k variant ends in an essay question, the 10k
// variant in a science question the model answers. One run reports the
// prefill speed (prompt tokens / TTFT) and the decode speed
// ((generated − 1) / decode time). Finished tests are persisted in the app
// database and listed in the history modal.
type Variant = "5k" | "10k";

// metricCard renders one dashboard-style metric cell (title, value,
// optional subtitle) for the test metrics modal.
const metricCard = (title: string, value: string, subtitle = "") =>
  h("div", { class: "card metric-card" },
    h("div", { class: "card-title" }, title),
    h("div", { class: "card-value ellipsis", title: value }, value),
    subtitle ? h("div", { class: "card-subtitle muted" }, subtitle) : null);

// fmtClock formats a timestamp as a wall-clock time (HH:MM:SS).
const fmtClock = (at: number) => new Date(at).toLocaleTimeString([], { hour12: false });

// variantLabel names a test variant for the summary/history lines.
const variantLabel = (v: Variant) =>
  v === "10k" ? "10k prefill benchmark (science question)" : "Unified 5k benchmark (generated prompt)";

export function BenchmarkView(): HTMLElement {
  let last: BenchmarkHistoryEntry | null = null;
  let history: BenchmarkHistoryEntry[] = [];
  let busy = false;

  // load the persisted history from the database; the newest entry becomes
  // the "last test run" card until a new test finishes
  void API.listBenchmarkHistory().then((rows) => {
    if (!rows || rows.length === 0) return;
    history = rows;
    const first = rows[0];
    if (!last && first) {
      last = first;
      render();
    }
  }).catch(() => { /* history unavailable */ });

  // openTestModal shows the run-test modal for one variant: a model select
  // at the top (preselected with the loaded model), the metrics area below,
  // and a [Cancel] [Start test] footer. Pressing "Start test" loads the
  // selected model on demand when it is not the served one, then runs the
  // unified streaming test. While the test runs, dashboard-style live rows
  // (progress bar, tok/s, tokens) track the engine's active request; the
  // final metric cards fill in when the test finishes.
  const openTestModal = (variant: Variant) => {
    if (busy) return;
    const sel = h("select", { class: "input", style: "width:100%" }) as HTMLSelectElement;
    const metricsBox = h("div", { class: "metric-grid" });
    const startBtn = h("button", { class: "btn btn-primary" }, "Start test") as HTMLButtonElement;
    const cancelBtn = h("button", { class: "btn" }, "Cancel") as HTMLButtonElement;

    const desc = variant === "10k"
      ? "10k test: one streaming request over a generated ~10,000-token passage answering a science question (max tokens 256, temperature 0.7)."
      : "Unified test: one streaming request over a generated ~5,000-token prompt (max tokens 256, temperature 0.7).";
    const body = h("div", {},
      h("div", { class: "muted", style: "font-size:0.75rem;margin-bottom:0.25rem" }, "Model"),
      sel,
      h("div", { class: "muted", style: "font-size:0.75rem;margin:0.5rem 0 0.75rem" }, desc),
      metricsBox);
    const m = Modal("Run test", body, { wide: true });
    m.el.append(h("div", { class: "modal-foot", style: "justify-content:flex-end" }, cancelBtn, startBtn));

    // the metric cards start as "—" placeholders and are filled when the
    // test finishes
    const emptyCards = () => metricsBox.replaceChildren(
      metricCard("Prefill", "—"), metricCard("Decode", "—"),
      metricCard("TTFT", "—"),
      metricCard("Context", "—"), metricCard("Generated", "—"),
      metricCard("All time", "—"), metricCard("Model", "—"));
    emptyCards();

    // fill the model select from the registry; the served model (if any)
    // is preselected
    const fillModels = async () => {
      let ids: string[] = [];
      try { ids = ((await API.knownModels()) ?? []).map((x) => x.id); } catch { /* empty list */ }
      if (state.model && !ids.includes(state.model)) ids = [state.model, ...ids];
      sel.replaceChildren(...ids.map((id) => h("option", { value: id }, id)));
      if (state.model && ids.includes(state.model)) sel.value = state.model;
      else {
        const first = ids[0];
        if (first) sel.value = first;
      }
    };
    void fillModels();

    const setStatus = (msg: string) =>
      metricsBox.replaceChildren(h("div", { class: "placeholder", style: "grid-column:1/-1" }, msg));

    // run loads the selected model on demand (when it is not the served
    // one), then runs the unified streaming test. While it runs, a 500 ms
    // timer redraws dashboard-style live rows (progress bar + tok/s +
    // tokens) from the engine's latest snapshot; the final metric cards
    // fill in when the test finishes.
    const run = async () => {
      const model = sel.value;
      if (!model) { setStatus("No model available."); return; }
      busy = true;
      startBtn.disabled = true; cancelBtn.disabled = true; sel.disabled = true;
      render();

      // live metrics: the stage drives what the rows show ("loading" →
      // the model-load progress; otherwise the engine's active request
      // rows)
      let stage = model !== state.model ? "loading" : "request";
      const samples = new Map<number, { done: number; ageMs: number; rate: number }>();

      // rateOf computes tokens per second from consecutive engine
      // snapshots (the dashboard's second-to-second clock):
      // Δ processed tokens / Δ request age
      const rateOf = (r: ActiveRequest, done: number): number | null => {
        const prev = samples.get(r.id);
        const dt = prev ? (r.age_ms - prev.ageMs) / 1000 : 0;
        const base = prev?.rate ?? 0;
        samples.set(r.id, { done, ageMs: r.age_ms, rate: base });
        if (!prev || dt <= 0.05) return base || null;
        const rate = (done - prev.done) / dt;
        if (rate <= 0) return base || null;
        samples.get(r.id)!.rate = rate;
        return rate;
      };

      // progressBar is the dashboard-style bar: a real percentage when
      // the total is known, an indeterminate slide otherwise
      const progressBar = (done: number, total: number | null, label: string) => {
        const pctV = total !== null && total > 0 ? Math.min(100, Math.round((done / total) * 100)) : null;
        return h("div", { class: "progress", style: "width:100%", "aria-label": label },
          h("div", { class: `progress-bar${pctV === null ? " indeterminate" : ""}`, style: pctV !== null ? `width:${pctV}%` : undefined }));
      };

      const liveBox = h("div", { style: "grid-column:1/-1;display:flex;flex-direction:column;gap:0.5rem" });
      metricsBox.replaceChildren(liveBox);

      // renderLive redraws the live rows from the latest engine snapshot
      const renderLive = () => {
        const rows: HTMLElement[] = [];
        if (stage === "loading") {
          const p = state.loadProgress;
          const pctV = p && p.steps > 0 ? Math.min(100, Math.round((p.step / p.steps) * 100)) : null;
          rows.push(h("div", { class: "live-row" },
            Badge("loading", "warn"),
            progressBar(p?.step ?? 0, p && p.steps > 0 ? p.steps : null, "load progress"),
            h("span", { class: "live-stats" }, `${stageLabel(p?.stage ?? "starting")}${pctV !== null ? ` · ${pctV}%` : ""}`)));
        } else {
          const cp = state.status?.metrics?.current_prefill_batch;
          const prefillRate = cp && cp.tokens_per_second > 0 ? cp.tokens_per_second : null;
          for (const r of state.status?.active_requests ?? []) {
            let done: number, total: number | null;
            if (r.phase === "prefill") { done = r.prompt_processed; total = r.prompt_tokens; }
            else if (r.phase === "decode") { done = r.generated_tokens; total = r.max_new_tokens ?? null; }
            else { done = 0; total = null; }
            // prefill advances in 2048-token chunks: Δ/Δage would alias to
            // chunk/poll spikes — use the engine's per-batch rate (else
            // the cumulative average); decode keeps the sampled Δ rate.
            const rate = r.phase === "prefill"
              ? (prefillRate ?? (done > 0 && r.age_ms > 0 ? done / (r.age_ms / 1000) : null))
              : r.phase === "decode" ? rateOf(r, done) : null;
            const stats = [
              rate != null ? `${rate.toFixed(1)} tok/s` : "",
              total !== null ? `${num(done)} / ${num(total)} tok` : `${num(done)} tok`,
            ].filter(Boolean);
            rows.push(h("div", { class: "live-row" },
              Badge(`${r.phase} #${r.id}`, r.phase === "decode" ? "ok" : "neutral"),
              progressBar(done, total, `${r.phase} progress`),
              h("span", { class: "live-stats" }, stats.join(" · "))));
          }
          if (rows.length === 0) rows.push(h("div", { class: "live-row" },
            Badge(stage, "neutral"),
            progressBar(0, null, `${stage} progress`),
            h("span", { class: "live-stats" }, "waiting for the engine…")));
        }
        liveBox.replaceChildren(...rows);
      };
      const liveTimer = window.setInterval(renderLive, 500);
      renderLive();

      try {
        if (model !== state.model) {
          let served = false;
          for (let i = 0; i < 600; i++) {
            const r = await API.autoLoad(model);
            if (r.served) { served = true; break; }
            if (!r.retry) throw new Error(r.reason || "cannot serve the model");
            await new Promise((res) => setTimeout(res, 1000));
          }
          if (!served) throw new Error("model load timed out");
        }
        const req: BenchmarkRequest = { id: "", variant, prompt: "", max_tokens: 256, temperature: 0.7 };
        const res = await API.benchmark([req]);
        const r = res?.[0];
        if (r && !r.err) {
          const s: BenchmarkHistoryEntry = {
            label: variantLabel(variant),
            model, // registry id (e.g. unsloth/<repo>), not the engine namespace
            prompt_tokens: r.prompt_tokens,
            generated_tokens: r.generated_tokens,
            ttft_ms: r.ttft_ms,
            prefill_tok_s: r.prefill_tok_s,
            decode_tok_s: r.decode_tok_s,
            decode_ms: r.decode_ms,
            total_ms: r.total_ms,
            at: Date.now(),
          };
          last = s;
          history = [s, ...history].slice(0, 200);
          void API.appendBenchmarkHistory(s).catch(() => { /* persistence failed */ });
          metricsBox.replaceChildren(
            metricCard("Prefill", `${s.prefill_tok_s.toFixed(1)} tok/s`, `ttft ${ms(s.ttft_ms)}`),
            metricCard("Decode", `${s.decode_tok_s.toFixed(1)} tok/s`, `${num(s.generated_tokens)} tok · ${ms(s.decode_ms)}`),
            metricCard("TTFT", ms(s.ttft_ms), "time to first token"),
            metricCard("Context", num(s.prompt_tokens), "prompt tokens"),
            metricCard("Generated", num(s.generated_tokens), "new tokens"),
            metricCard("All time", ms(s.total_ms), "whole request"),
            metricCard("Model", s.model),
          );
        } else {
          setStatus(r?.err || "Test failed");
        }
      } catch (e) {
        setStatus(String(e));
      } finally {
        window.clearInterval(liveTimer);
        busy = false;
        startBtn.disabled = false; cancelBtn.disabled = false; sel.disabled = false;
        render();
      }
    };

    startBtn.onclick = () => { void run(); };
    cancelBtn.onclick = () => m.close();
    openModal(m);
  };

  // The test mutates the state and the modal fills in asynchronously, so
  // the last-test card is refilled by render() instead of being built
  // once at construction.
  const summaryBox = h("div", {});
  const render = () => {
    if (last) {
      const s = last;
      summaryBox.replaceChildren(
        h("div", { class: "card", style: "margin-bottom:0.75rem" },
          h("div", { class: "card-title" }, `Last test run — ${s.label}`),
          h("div", { class: "card-value" }, `prefill ${s.prefill_tok_s.toFixed(1)} tok/s · decode ${s.decode_tok_s.toFixed(1)} tok/s`),
          h("div", { class: "card-subtitle muted" },
            `model ${s.model} · context ${num(s.prompt_tokens)} tok · generated ${num(s.generated_tokens)} tok · ttft ${s.ttft_ms} ms · all time ${s.total_ms} ms`)));
    } else {
      summaryBox.replaceChildren(h("div", { class: "placeholder" }, "No tests yet."));
    }
  };

  // openTestDetail shows one past test's full metrics in a wide modal.
  const openTestDetail = (s: BenchmarkHistoryEntry) => {
    const body = h("div", {},
      h("div", { class: "muted", style: "margin-bottom:0.75rem" }, `${s.label} · ${new Date(s.at).toLocaleString()}`),
      h("div", { class: "metric-grid" },
        metricCard("Prefill", `${s.prefill_tok_s.toFixed(1)} tok/s`, `ttft ${ms(s.ttft_ms)}`),
        metricCard("Decode", `${s.decode_tok_s.toFixed(1)} tok/s`, `${num(s.generated_tokens)} tok · ${ms(s.decode_ms)}`),
        metricCard("TTFT", ms(s.ttft_ms), "time to first token"),
        metricCard("Context", num(s.prompt_tokens), "prompt tokens"),
        metricCard("Generated", num(s.generated_tokens), "new tokens"),
        metricCard("Decode time", ms(s.decode_ms), "first token → stream end"),
        metricCard("All time", ms(s.total_ms), "whole request"),
        metricCard("Model", s.model)));
    const m = Modal("Test details", body, { wide: true });
    openModal(m);
  };

  // "History": a wide modal listing the persisted tests — each item is a
  // clickable card that opens the test's detail view; [Clear history]
  // deletes all stored results.
  const openHistory = () => {
    const body = h("div", {});
    const renderList = () => {
      clear(body);
      if (history.length === 0) {
        body.append(h("div", { class: "placeholder" }, "No tests yet."));
        return;
      }
      for (const s of history) {
        body.append(h("div", {
          class: "card",
          style: "cursor:pointer;margin-bottom:0.5rem",
          onclick: () => openTestDetail(s),
        },
          h("div", { class: "card-title" }, `${s.model} — ${s.label} — ${fmtClock(s.at)}`),
          h("div", { class: "card-subtitle muted" },
            `context ${num(s.prompt_tokens)} tok · generated ${num(s.generated_tokens)} tok · prefill ${s.prefill_tok_s.toFixed(1)} tok/s · decode ${s.decode_tok_s.toFixed(1)} tok/s · took ${(s.total_ms / 1000).toFixed(1)} s`)));
      }
      body.append(h("button", {
        class: "btn",
        style: "margin-top:0.25rem",
        onclick: () => openClearConfirm(),
      }, "Clear history"));
    };
    // openClearConfirm asks before deleting every stored test result.
    const openClearConfirm = () => {
      const body = h("div", {},
        h("p", { style: "margin:0 0 8px" }, "Delete all benchmark history?"),
        h("p", { class: "muted", style: "margin:0 0 10px" },
          `${history.length} stored test${history.length === 1 ? "" : "s"} will be removed.`),
        h("div", { class: "row", style: "justify-content:flex-end" },
          h("button", { class: "btn", onclick: () => cm.close() }, "Cancel"),
          h("button", { class: "btn btn-danger", onclick: () => {
            void API.clearBenchmarkHistory().then(() => {
              history = [];
              renderList();
              cm.close();
            }).catch(() => { /* store unavailable */ });
          } }, "Clear history"),
        ));
      const cm = Modal("Clear history", body);
      void openModal(cm);
    };
    renderList();
    const m = Modal("Test history", body, { wide: true });
    openModal(m);
  };

  const historyBtn = h("button", { class: "btn", onclick: () => openHistory() }, "History");

  // one card per variant, each with its own Start button
  const testCard = (title: string, desc: string, variant: Variant) =>
    h("div", { class: "card", style: "margin-bottom:0.75rem" },
      h("div", { class: "card-title" }, title),
      h("div", { class: "card-subtitle muted", style: "margin:0.25rem 0 0.75rem" }, desc),
      h("button", { class: "btn btn-primary", onclick: () => openTestModal(variant) }, "Start test"));

  render();

  return h("section", { class: "view" },
    h("header", { class: "view-header" }, h("h1", {}, "Benchmark"),
      h("div", { class: "view-header-right" }, historyBtn)),
    testCard("Unified 5k benchmark",
      "One streaming request over a generated ~5,000-token prompt (random run id, max tokens 256, temperature 0.7) measures the prefill speed (tokens / TTFT) and the decode speed ((generated − 1) / decode time) in a single run.",
      "5k"),
    testCard("10k prefill · science question",
      "One streaming request over a generated ~10,000-token passage (random run id, max tokens 256, temperature 0.7) that ends in a science question — the model answers it while the run measures prefill speed over the larger context.",
      "10k"),
    summaryBox,
  );
}