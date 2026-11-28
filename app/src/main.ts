import { App } from "./app";
import { refreshStateNow } from "./state";
import { events } from "./mygo";

import "./style.css";

App(document.getElementById("app")!);

// State pushed by Go's poll loop (every 2 s). processStatus must never block
// the update: if it rejects, the state change is still applied (procStatus
// unchanged) — otherwise one failed call freezes every view.
events.splashState.on(() => {
  void refreshStateNow();
});
