// Web bridge for the page served by the relay (http://<host>:<port>/).
// Installs a network stand-in for the in-process mygo host bridge — calls
// go to POST /rpc, events arrive over GET /events (SSE). Inside the real
// app window the host has already set globalThis.mygo, so this is a no-op.

type Listener = (...args: any[]) => void;

if ((globalThis as any).mygo === undefined) {
  const subs = new Map<string, Set<Listener>>();
  let key: string | null = sessionStorage.getItem("sm_key");
  let loginPromise: Promise<string | null> | null = null;

  const headers = () => {
    const h: Record<string, string> = { "Content-Type": "application/json" };
    if (key) h.Authorization = `Bearer ${key}`;
    return h;
  };

  async function verifyKey(candidate: string): Promise<boolean> {
    try {
      const r = await fetch("/rpc", {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          Authorization: `Bearer ${candidate}`,
        },
        body: JSON.stringify({ method: "API.APIConfig", args: [] }),
      });
      if (!r.ok) return false;
      const d = await r.json().catch(() => null);
      return d?.ok === true;
    } catch {
      return false;
    }
  }

  async function rpc(method: string, args: unknown[]): Promise<unknown> {
    const doFetch = () =>
      fetch("/rpc", {
        method: "POST",
        headers: headers(),
        body: JSON.stringify({ method, args }),
      });
    let r = await doFetch();
    if (r.status === 401) {
      const k = await ensureLogin();
      if (k) {
        key = k;
        sessionStorage.setItem("sm_key", k);
        connect();
        r = await doFetch();
      } else {
        throw new Error("API key authentication cancelled");
      }
    }
    const d = await r.json().catch(() => null);
    if (!r.ok || !d?.ok) throw new Error(d?.error?.message ?? `call failed (${r.status})`);
    return d.value;
  }

  let source: EventSource | null = null;
  function connect() {
    source?.close();
    source = new EventSource(key ? `/events?key=${encodeURIComponent(key)}` : "/events");
    source.onmessage = (e) => {
      try {
        const { name, payload } = JSON.parse(e.data);
        subs.get(name)?.forEach((l) => l(payload));
      } catch {
        /* malformed frame */
      }
    };
  }

  // Minimal login overlay: the relay is key-protected, ask for the key.
  function login(): Promise<string | null> {
    return new Promise((res) => {
      const wrap = document.createElement("div");
      wrap.setAttribute("data-sm-api-key-login", "true");
      wrap.style.cssText = "position:fixed;inset:0;z-index:10001;display:flex;align-items:center;justify-content:center;background:rgba(0,0,0,.45)";
      const box = document.createElement("div");
      box.style.cssText = "background:var(--bg,#fff);color:var(--fg,#000);border-radius:10px;padding:18px 20px;box-shadow:0 8px 30px rgba(0,0,0,.3);max-width:340px;width:90%";
      const h3 = document.createElement("h3");
      h3.textContent = "API key required";
      h3.style.cssText = "margin:0 0 6px;font-size:15px";
      const p = document.createElement("p");
      p.textContent = "The relay is protected. Enter the API key from Settings → API.";
      p.style.cssText = "margin:0 0 12px;font-size:12px;opacity:.7";
      const inp = document.createElement("input");
      inp.type = "password";
      inp.placeholder = "API key";
      inp.style.cssText = "width:100%;box-sizing:border-box;padding:8px;border:1px solid #8884;border-radius:6px;font-size:13px";
      const go = document.createElement("button");
      go.textContent = "Connect";
      go.style.cssText = "margin-top:10px;width:100%;padding:8px;border:0;border-radius:6px;background:#0071e3;color:#fff;font-size:13px;cursor:pointer";
      const err = document.createElement("p");
      err.textContent = "";
      err.style.cssText = "margin:8px 0 0;font-size:12px;color:#c0392b";
      let done = false;
      const finish = (k: string | null) => {
        if (done) return;
        if (!k) {
          res(null);
          done = true;
          wrap.remove();
          return;
        }
        go.disabled = true;
        go.textContent = "Verifying…";
        void verifyKey(k).then((valid) => {
          if (!valid) {
            go.disabled = false;
            go.textContent = "Connect";
            err.textContent = "Invalid API key";
            inp.select();
            return;
          }
          done = true;
          wrap.remove();
          res(k);
        });
      };
      go.onclick = () => finish(inp.value.trim() || null);
      inp.addEventListener("keydown", (e) => {
        if (e.key === "Enter") finish(inp.value.trim() || null);
      });
      inp.addEventListener("input", () => { err.textContent = ""; });
       box.append(h3, p, inp, go, err);
       wrap.append(box);
       if (document.body) {
         document.body.append(wrap);
         inp.focus();
       } else {
         document.addEventListener("DOMContentLoaded", () => {
           document.body.append(wrap);
           inp.focus();
         });
       }
    });
  }

  function ensureLogin(): Promise<string | null> {
    if (loginPromise) return loginPromise;
    // Only clear stale overlays when actually starting a fresh login. Concurrent
    // 401s (which happen on every load before the key is set) must NOT remove
    // the modal that a previous ensureLogin already rendered.
    document.querySelectorAll("[data-sm-api-key-login]").forEach((el) => el.remove());
    loginPromise = login().finally(() => { loginPromise = null; });
    return loginPromise;
  }

  const setOf = (name: string) => {
    let set = subs.get(name);
    if (!set) subs.set(name, (set = new Set()));
    return set;
  };

  (globalThis as any).mygo = {
    call: (method: string, ...args: unknown[]) => rpc(method, args),
    callWith: (method: string, args: unknown[]) => rpc(method, args),
    on: (name: string, l: Listener) => {
      setOf(name).add(l);
      return () => subs.get(name)?.delete(l);
    },
    once: (name: string, l: Listener) => {
      const set = setOf(name);
      const w: Listener = (...a) => {
        set.delete(w);
        l(...a);
      };
      set.add(w);
      return () => set.delete(w);
    },
    channel: () => ({ close() {} }),
    locale: navigator.language,
    dir: "ltr",
    preferences: { get: () => ({}), set: () => {} },
    windowActive: true,
    window: new Proxy({}, { get: () => async () => {} }),
  };

  // If the relay is key-protected and we have no key, ask before anything
  // else; then open the event stream.
  void (async () => {
    try {
      const a = (await (await fetch("/auth")).json()) as { required: boolean };
      if (a.required) {
        let valid = false;
        if (key) valid = await verifyKey(key);
        if (!valid) {
          sessionStorage.removeItem("sm_key");
          key = null;
          const k = await ensureLogin();
          if (!k) return;
          key = k;
          sessionStorage.setItem("sm_key", k);
        }
      }
    } catch {
      /* relay without /auth or offline: proceed, calls will surface errors */
    }
    connect();
  })();
}
