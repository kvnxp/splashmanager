import { defineConfig } from "mygo-cli";
import { resolveDevPort } from "./devport.ts";

// `mygo dev` runs devCommand and loads devUrl; `mygo build` runs
// buildCommand and embeds frontendDist into the app. The dev port is
// dynamic: the first dev run registers a free random port (~50000+) in the
// app DB and every run reuses it (devport.ts) — the same port vite.config.ts
// binds, so the window always loads the running server.
//
// `version` is the single source of the app version, but the release
// workflow rewrites it from the git tag in CI (never committed back) —
// see docs/release.md. Keep the placeholder in sync locally.
export default defineConfig(async ({ command }) => {
  const port = command === "dev" ? await resolveDevPort() : 5173;
  return {
    name: "SplashManager",
    identifier: "com.kvnxp.splashmanager",
    version: "1.25.0",
    devUrl: `http://localhost:${port}`,
    devCommand: "bun run dev:web",
    buildCommand: "bun run build:web",
    frontendDist: "dist",
    bindings: "src/mygo.ts",
    out: "build",
    // Phones: `mygo dev -platform ios` and `mygo dev -platform android` run the app on a
    // simulator, an emulator or a device (`mygo devices` lists them, and
    // `mygo doctor` tells what is missing). What devices and stores need:
    // ios: { team: "ABCDE12345", infoPlist: { NSCameraUsageDescription: "Scan receipts." } },
    // android: { keystore: "upload.jks", keyAlias: "upload", permissions: ["CAMERA"] },
  };
});