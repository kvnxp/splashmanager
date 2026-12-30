import { API } from "./mygo";
import type { DownloadJob, LoadProgress, SplashState } from "./mygo";

// App state pushed from Go every 2 s (poll loop) or on demand.
export type { SplashState };

export const state: SplashState & { procStatus: string; procModel?: string; loadProgress?: LoadProgress; engineKind?: string; downloads?: DownloadJob[] } = {
  online: false,
  model: "",
  procStatus: "stopped",
  downloads: [],
};

// Re-render callbacks registered by views; the router calls them when
// state changes so the active view updates in place.
const listeners = new Set<() => void>();

export function onStateChange(fn: () => void) {
  listeners.add(fn);
}

export function setState(next: SplashState & { procStatus?: string; procModel?: string; loadProgress?: LoadProgress; engineKind?: string }) {
  Object.assign(state, next);
  for (const fn of listeners) fn();
}

// refreshStateNow pulls one snapshot immediately (the poll events tick every
// 2 s — Load/Unload call this so the UI reacts without waiting for a tick).
export async function refreshStateNow() {
  const s = await API.getState().catch(() => undefined);
  if (!s) return;
  const [procStatus, procModel, loadProgress, engineKind] = await Promise.all([
    API.processStatus().catch((e) => {
      console.error("processStatus:", e);
      return undefined;
    }),
    API.processServing().catch(() => undefined),
    API.loadProgress().catch(() => undefined),
    API.processEngineKind().catch(() => undefined),
  ]);
  setState({
    online: s.online,
    model: s.model ?? "",
    status: s.status ?? undefined,
    ...(procStatus !== undefined ? { procStatus } : {}),
    ...(procModel !== undefined ? { procModel } : {}),
    ...(loadProgress !== undefined ? { loadProgress } : {}),
    ...(engineKind !== undefined ? { engineKind } : {}),
  });
}
