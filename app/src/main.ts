import { App } from "./app";
import { setState } from "./state";
import { API, events } from "./mygo";

import "./style.css";

App(document.getElementById("app")!);

// State pushed by Go's poll loop (every 2 s). processStatus must never block
// the update: if it rejects, the state change is still applied (procStatus
// unchanged) — otherwise one failed call freezes every view.
events.splashState.on((s) => {
  void Promise.all([
    API.processStatus().catch((e) => {
      console.error("processStatus:", e);
      return undefined;
    }),
    API.loadProgress().catch(() => undefined),
  ]).then(([procStatus, loadProgress]) => {
    setState({
      online: s.online,
      model: s.model ?? "",
      status: s.status ?? undefined,
      ...(procStatus !== undefined ? { procStatus } : {}),
      ...(loadProgress !== undefined ? { loadProgress } : {}),
    });
  });
});
