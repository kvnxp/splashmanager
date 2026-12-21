import type { EngineKind } from "./mygo";

// Upstream GitHub repo per managed engine kind, mirroring the release
// sources in app/splash/engines.go. Used to derive the release page URL
// shown in "View changelog" buttons.
const ENGINE_REPO: Record<EngineKind, string> = {
  "splash": "paperniuk/splash",
  "mlx-serve": "ddalcu/mlx-serve",
  "llama-cpp": "ggml-org/llama.cpp",
};

// engineChangelogURL returns the GitHub release page for a managed
// engine version — the page holding that release's notes. The version
// is the release tag verbatim (it is already the directory name of the
// installed engine and the tag used to build download URLs in Go).
export function engineChangelogURL(kind: EngineKind, version: string): string {
  return `https://github.com/${ENGINE_REPO[kind]}/releases/tag/${version}`;
}
