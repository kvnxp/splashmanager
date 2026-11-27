import { h } from "../ui";
import { state, onStateChange, type SplashState } from "../state";
import { Card } from "../components/card";
import { Badge } from "../components/badge";
import { StatusDot } from "../components/status-dot";
import { bytes, num, ms } from "../format";

function header(s: SplashState) {
  const right = h("div", { class: "view-header-right" }, StatusDot(s.online), s.online ? Badge("online", "ok") : Badge("offline", "error"));
  if (s.error) right.append(h("span", { class: "muted", title: s.error }, "⚠"));
  return h("header", { class: "view-header" }, h("h1", {}, "Dashboard"), right);
}

function thermalTone(t: string): "ok" | "warn" | "error" | "neutral" {
  switch (t) {
    case "nominal": return "ok";
    case "fair": return "warn";
    case "serious":
    case "critical": return "error";
    default: return "neutral";
  }
}

function cards(s: SplashState) {
  const st = s.status;
  if (!st) return [h("div", { class: "placeholder" }, s.online ? "Waiting for /status…" : "Splash server offline.")];
  const active = st.active_requests.length;
  const gap = st.metrics.decode_gap_ms;
  const ttft = st.latency?.http_ttft;
  return [
    Card("Model", s.model || "—", "currently served"),
    Card("Throughput", st.metrics.decode_tokens_per_second != null ? `${st.metrics.decode_tokens_per_second.toFixed(1)} tok/s` : "—", "aggregate decode"),
    Card("Active requests", num(active), `submitted ${num(st.requests.submitted)} · done ${num(st.requests.completed)} · failed ${num(st.requests.failed)}`),
    Card("Metal memory", bytes(st.memory_actual.current_bytes), `peak ${bytes(st.memory_actual.peak_bytes)}`),
    Card("Context", num(st.capabilities.max_context_tokens), `max ${num(st.maximum_context_tokens)}`),
    Card("Decode gap p50", gap?.p50 != null ? ms(gap.p50) : "—", gap?.p95 != null ? `p95 ${ms(gap.p95)}` : ""),
    Card("HTTP TTFT p50", ttft?.p50 != null ? ms(ttft.p50) : "—", ttft?.p95 != null ? `p95 ${ms(ttft.p95)}` : ""),
    Card("Thermal", st.thermal_state || "—", "macOS thermal state"),
    Card("Weights", st.weights.released ? "released" : st.weights.restoring ? "restoring" : "resident",
      st.weights.restores ? `${num(st.weights.restores)} restores` : ""),
    Card("SSD cache read", bytes(st.disk.read_bytes), `written 1h ${bytes(st.disk.written_last_hour_bytes)}`),
  ];
}

export function DashboardView(): HTMLElement {
  const grid = h("div", { class: "metric-grid" }, ...cards(state));
  const root = h("section", { class: "view" }, header(state), grid);
  const render = () => {
    grid.replaceChildren(...cards(state));
    root.replaceChild(header(state), root.querySelector(".view-header")!);
  };
  onStateChange(render);
  return root;
}
