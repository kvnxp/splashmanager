import type { LoadProgress, SplashState } from "./mygo";

// App state pushed from Go every 2 s (poll loop) or on demand.
export type { SplashState };

export const state: SplashState & { procStatus: string; loadProgress?: LoadProgress } = {
  online: false,
  model: "",
  procStatus: "stopped",
};

// Re-render callbacks registered by views; the router calls them when
// state changes so the active view updates in place.
const listeners = new Set<() => void>();

export function onStateChange(fn: () => void) {
  listeners.add(fn);
}

export function setState(next: SplashState & { procStatus?: string; loadProgress?: LoadProgress }) {
  Object.assign(state, next);
  for (const fn of listeners) fn();
}
