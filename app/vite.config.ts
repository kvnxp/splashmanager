import { defineConfig } from "vite";
import { resolveDevPort } from "./devport.ts";

export default defineConfig(async ({ command }) => {
  // The dev port is dynamic (devport.ts): registered in the app DB on the
  // first run, reused afterwards, re-picked when taken. `mygo dev` loads the
  // same port as devUrl, so strictPort must stay on — a port grabbed between
  // resolve and bind fails loudly instead of diverging from devUrl. Builds
  // never bind a port.
  const port = command === "serve" ? await resolveDevPort() : 5173;
  return {
    server: {
      port,
      strictPort: true,
      // The development app and the packaged builds are not the page's.
      watch: { ignored: ["**/.mygo/**", "**/build/**"] },
    },
  };
});