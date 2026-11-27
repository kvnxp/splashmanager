import { App } from "./app";
import { setState } from "./state";
import { API, events } from "./mygo";

import "./style.css";

App(document.getElementById("app")!);

// State pushed by Go's poll loop (every 2 s).
events.splashState.on(async (s) => {
  setState({
    online: s.online,
    model: s.model ?? "",
    status: s.status ?? undefined,
    procStatus: await API.processStatus(),
  });
});
