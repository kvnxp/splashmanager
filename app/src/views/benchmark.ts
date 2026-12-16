import { h } from "../ui";
import { API, type BenchmarkRequest } from "../mygo";
import { Modal, openModal } from "../components/modal";

// A benchmark test for one prompt runs in two sequential steps: the
// prefill request (max_tokens 0) and the decode request (max_tokens 64,
// temperature 0.7). The summary of the last test reports the prompt
// tokens (context), the prefill and decode wall times, and their sum.
interface TestSummary {
  prompt: string;
  model: string;
  context: number;
  prefillMs: number;
  decodeMs: number;
  allMs: number;
}

// genId builds a client-chosen id for saved benchmarks.
const genId = () => `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 7)}`;

// preview truncates a prompt for display (the default prefill/long-
// context prompts are long paragraphs).
const preview = (s: string, n = 72) => (s.length > n ? `${s.slice(0, n).trimEnd()}…` : s);

// summaryLine renders the last test as one line:
// "Última prueba realizada: <prompt> · model: <model> · context: <n> tok · prefill: <ms> · decode: <ms> · all time: <ms>"
const summaryLine = (s: TestSummary) =>
  `Última prueba realizada: ${preview(s.prompt)} · model: ${s.model} · context: ${s.context} tok · prefill: ${s.prefillMs} ms · decode: ${s.decodeMs} ms · all time: ${s.allMs} ms`;

export function BenchmarkView(): HTMLElement {
  let prompts: BenchmarkRequest[] = [];
  let last: TestSummary | null = null;
  let history: TestSummary[] = [];
  let busy = false;

  // load the saved prompts (each stored as a BenchmarkRequest)
  const load = async () => {
    try {
      prompts = (await API.listBenchmarks()) ?? [];
    } catch { /* keep the empty list */ }
  };
  void load();

  // run one prompt: prefill (max_tokens 0) first, then decode
  // (max_tokens 64, temperature 0.7)
  const runTest = async (prompt: string) => {
    if (busy) return;
    busy = true;
    try {
      const preReq: BenchmarkRequest = { id: "", phase: "prefill", prompt, max_tokens: 0, temperature: 0 };
      const decReq: BenchmarkRequest = { id: "", phase: "decode", prompt, max_tokens: 64, temperature: 0.7 };
      const pres = await API.benchmark([preReq]);
      const decs = await API.benchmark([decReq]);
      const pre = pres?.[0];
      const dec = decs?.[0];
      if (pre && dec && !pre.err && !dec.err) {
        const s: TestSummary = {
          prompt,
          model: pre.model || dec.model,
          context: pre.prompt_tokens,
          prefillMs: pre.ms,
          decodeMs: dec.ms,
          allMs: pre.ms + dec.ms,
        };
        last = s;
        history = [s, ...history];
      }
    } catch { /* keep the previous summary */ }
    finally {
      busy = false;
    }
  };

  // "Add prompt": modal with a prompt input, a phase select
  // (prefill → only the prompt; decode → prompt + max new tokens
  // (default 64) + temperature (default 0.7))
  const openAddPrompt = () => {
    const inp = h("input", { class: "input", type: "text", placeholder: "Prompt…" }) as HTMLInputElement;
    const maxInp = h("input", { class: "input", type: "number", defaultValue: "64" }) as HTMLInputElement;
    const tempInp = h("input", { class: "input", type: "number", step: "any", defaultValue: "0.7" }) as HTMLInputElement;
    const phaseSel = h("select", { class: "input" }) as HTMLSelectElement;
    phaseSel.append(h("option", { value: "prefill" }, "prefill"));
    phaseSel.append(h("option", { value: "decode" }, "decode"));
    maxInp.style.display = "none";
    tempInp.style.display = "none";
    phaseSel.addEventListener("change", () => {
      const isDecode = phaseSel.value === "decode";
      maxInp.style.display = isDecode ? "" : "none";
      tempInp.style.display = isDecode ? "" : "none";
    });
    const add = h("button", { class: "btn btn-primary", onclick: () => {
      const prompt = inp.value.trim();
      if (!prompt) return;
      const phase = phaseSel.value;
      let req: BenchmarkRequest;
      if (phase === "prefill") {
        req = { id: genId(), phase: "prefill", prompt, max_tokens: 0, temperature: 0 };
      } else {
        req = { id: genId(), phase: "decode", prompt, max_tokens: Number(maxInp.value) || 64, temperature: Number(tempInp.value) || 0.7 };
      }
      prompts = [...prompts, req];
      void API.saveBenchmarks(prompts).catch(() => {});
      m.close();
    } }) as HTMLButtonElement;
    add.textContent = "Add";
    const extra = h("div", {}, phaseSel, inp, maxInp, tempInp);
    const body = h("div", {}, extra, h("div", { class: "row", style: "justify-content:flex-end" }, add));
    const m = Modal("Add prompt", body);
    openModal(m);
  };

  // "Historial": modal listing past test summaries
  const openHistory = () => {
    const body = h("div", {}, ...history.map((s) => h("div", { style: "margin-bottom:12px" }, summaryLine(s))));
    if (history.length === 0) body.append(h("div", { class: "muted" }, "No tests yet."));
    const m = Modal("Test history", body);
    openModal(m);
  };

  // summary of the last test (below the title)
  const summary = h("div", {}, last ? summaryLine(last) : "—");

  // prompts list: each row shows the phase and a prompt preview, ending
  // with an "Iniciar test" button
  const promptRow = (p: BenchmarkRequest) => {
    const btn = h("button", { class: "btn", disabled: busy, onclick: () => { void runTest(p.prompt); } }, "Iniciar test");
    return h("div", { class: "live-row" }, h("span", { class: "muted" }, `${p.phase}: ${preview(p.prompt)}`), btn);
  };

  const historialBtn = h("button", { class: "btn", onclick: () => openHistory() }, "Historial");
  const addBtn = h("button", { class: "btn", onclick: () => openAddPrompt() }, "Add prompt");

  const promptBox = h("div", {},
    ...(prompts.map((p) => promptRow(p))));
  if (prompts.length === 0) promptBox.append(h("div", { class: "muted" }, "No prompts yet."));

  return h("section", { class: "view" },
    h("header", { class: "view-header" }, h("h1", {}, "Benchmark"),
      h("div", { class: "view-header-right" }, historialBtn, addBtn)),
    summary,
    promptBox,
  );
}
