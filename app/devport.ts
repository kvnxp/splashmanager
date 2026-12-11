// The Vite dev server's port, shared by mygo.config.ts (the app window's
// devUrl) and vite.config.ts (the server itself). The first run picks a
// random free port and registers it in the app DB (meta key "vite_port");
// later runs reuse it and only re-pick when the registered port is taken by
// something else. Runs before the Go app exists, so a missing DB or table
// is normal on a first launch.
import { DatabaseSync } from "node:sqlite";
import { createServer } from "node:net";
import { homedir } from "node:os";
import { join } from "node:path";

const DB_PATH = join(homedir(), "splashmanager", "splashmanager.db");
const KEY = "vite_port";
const MIN_PORT = 50000;
const MAX_PORT = 60000;
const FALLBACK_PORT = 5173;

function openDB(): DatabaseSync | null {
  try {
    const db = new DatabaseSync(DB_PATH);
    db.exec("pragma busy_timeout = 3000");
    return db;
  } catch {
    return null;
  }
}

// readPort returns the registered port, or 0 when none is registered (no
// DB, no meta table, or a value outside the range).
function readPort(db: DatabaseSync): number {
  try {
    const row = db
      .prepare("select value from meta where key = ?")
      .get(KEY) as { value: string } | undefined;
    const n = row ? Number.parseInt(row.value, 10) : NaN;
    return Number.isInteger(n) && n >= MIN_PORT && n < MAX_PORT ? n : 0;
  } catch {
    return 0;
  }
}

function writePort(db: DatabaseSync, port: number): void {
  try {
    db.exec("create table if not exists meta (key text primary key, value text not null)");
    db.prepare(
      "insert into meta (key, value) values (?, ?) " +
        "on conflict(key) do update set value = excluded.value",
    ).run(KEY, String(port));
  } catch {
    // the DB may be locked by the app; the port still works this session
  }
}

// free reports whether nothing is listening on the port. Vite binds
// localhost as IPv6-only on some setups, so both stacks must be probed.
function freeOn(port: number, host: string): Promise<boolean> {
  return new Promise((resolve) => {
    const srv = createServer();
    srv.once("listening", () => srv.close(() => resolve(true)));
    srv.once("error", () => resolve(false));
    srv.listen(port, host);
  });
}

function free(port: number): Promise<boolean> {
  return freeOn(port, "127.0.0.1").then((v4) => v4 && freeOn(port, "::1"));
}

// resolveDevPort returns the port Vite should bind. A registered port is
// the single source of truth and is trusted as-is: the process holding it
// is the registered Vite itself (hot reloads and config-watch restarts
// re-evaluate this while Vite runs — re-picking there would desync
// mygo's devUrl, the router's dev_url and Vite). Only the first run picks
// a free random port and registers it; a stale registration (port taken
// by an unrelated process) fails loudly via Vite's strictPort instead of
// drifting silently.
export async function resolveDevPort(): Promise<number> {
  const db = openDB();
  if (!db) return FALLBACK_PORT;
  try {
    const stored = readPort(db);
    if (stored) return stored;
    for (let i = 0; i < 25; i++) {
      const port = MIN_PORT + Math.floor(Math.random() * (MAX_PORT - MIN_PORT));
      if (await free(port)) {
        writePort(db, port);
        return port;
      }
    }
  } finally {
    db.close();
  }
  return FALLBACK_PORT;
}