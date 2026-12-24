// sse.ts reassembles Server-Sent Events response bodies into one
// pretty-printed JSON object, so the request-detail modal can show a
// stream as a single clean response instead of raw `data: {...}` chunk
// lines.
//
// Supported shapes:
// - OpenAI-style streams (chat.completion.chunk / completion.chunk):
//   delta.content / delta.text / delta.reasoning_content merge per choice;
//   finish_reason, usage, model, id come from the chunks.
// - Anthropic message streams (message_start, content_block_delta, …):
//   text, thinking and tool-input deltas merge into the message skeleton.
// Anything else returns null and the caller shows the raw body.

interface SSEEvent {
  event: string;
  data: string[];
}

const parseEvents = (raw: string): SSEEvent[] => {
  const events: SSEEvent[] = [];
  for (const block of raw.split(/\r?\n\r?\n/)) {
    let event = "";
    const data: string[] = [];
    for (const line of block.split(/\r?\n/)) {
      if (line.startsWith("event:")) event = line.slice(6).trim();
      else if (line.startsWith("data:")) data.push(line.slice(5).replace(/^ /, ""));
    }
    if (data.length > 0) events.push({ event, data });
  }
  return events;
};

const mergeOpenAI = (events: SSEEvent[]): string | null => {
  interface Choice {
    index: number;
    role: string;
    content: string;
    reasoning: string;
    finish: string | null;
  }
  let id = "";
  let object = "";
  let created = 0;
  let model = "";
  let usage: unknown = null;
  let sawChunk = false;
  const choices = new Map<number, Choice>();
  for (const ev of events) {
    for (const d of ev.data) {
      if (d === "[DONE]" || !d.startsWith("{")) continue;
      let c: Record<string, unknown>;
      try {
        c = JSON.parse(d) as Record<string, unknown>;
      } catch {
        continue; // broken/truncated chunk (e.g. capped tail) — skip it
      }
      if (typeof c.object === "string") {
        object = c.object;
        if (c.object.endsWith(".chunk")) sawChunk = true;
      }
      if (Array.isArray(c.choices) && c.choices.length > 0) sawChunk = true;
      if (typeof c.id === "string" && c.id) id = c.id;
      if (typeof c.created === "number") created = c.created;
      if (typeof c.model === "string" && c.model) model = c.model;
      if (c.usage) usage = c.usage;
      const chunks = Array.isArray(c.choices) ? c.choices : [];
      for (const raw2 of chunks) {
        const ch = raw2 as Record<string, unknown>;
        const idx = typeof ch.index === "number" ? ch.index : 0;
        const cur = choices.get(idx) ?? { index: idx, role: "", content: "", reasoning: "", finish: null };
        const delta = (ch.delta ?? {}) as Record<string, unknown>;
        if (typeof delta.role === "string" && delta.role) cur.role = delta.role;
        if (typeof delta.content === "string") cur.content += delta.content;
        if (typeof delta.text === "string") cur.content += delta.text;
        if (typeof delta.reasoning_content === "string") cur.reasoning += delta.reasoning_content;
        if (typeof ch.finish_reason === "string" && ch.finish_reason) cur.finish = ch.finish_reason;
        choices.set(idx, cur);
      }
    }
  }
  if (!sawChunk || choices.size === 0) return null;
  const out: Record<string, unknown> = {
    id,
    object: object.replace(/\.chunk$/, ""),
    created,
    model,
    choices: [...choices.values()].map((c) => ({
      index: c.index,
      message: {
        role: c.role || "assistant",
        ...(c.reasoning ? { reasoning_content: c.reasoning } : {}),
        content: c.content,
      },
      finish_reason: c.finish,
    })),
  };
  if (usage) out.usage = usage;
  return JSON.stringify(out, null, 2);
};

const mergeAnthropic = (events: SSEEvent[]): string | null => {
  let msg: Record<string, unknown> | null = null;
  const blocks: (Record<string, unknown> | undefined)[] = [];
  let sawEvent = false;
  for (const ev of events) {
    for (const d of ev.data) {
      if (!d.startsWith("{")) continue;
      let j: Record<string, unknown>;
      try {
        j = JSON.parse(d) as Record<string, unknown>;
      } catch {
        continue;
      }
      // match on the payload type or the SSE event name — engines vary
      // in whether they send `event:` lines at all
      const is = (name: string) => ev.event === name || j.type === name;
      if (is("message_start") && j.message) {
        msg = j.message as Record<string, unknown>;
        sawEvent = true;
      } else if (is("content_block_start")) {
        const idx = typeof j.index === "number" ? j.index : blocks.length;
        blocks[idx] = JSON.parse(JSON.stringify(j.content_block ?? {})) as Record<string, unknown>;
        sawEvent = true;
      } else if (is("content_block_delta")) {
        const b = typeof j.index === "number" ? blocks[j.index] : undefined;
        if (!b) continue;
        const delta = (j.delta ?? {}) as Record<string, unknown>;
        if (typeof delta.text === "string") b.text = String(b.text ?? "") + delta.text;
        if (typeof delta.thinking === "string") b.thinking = String(b.thinking ?? "") + delta.thinking;
        if (typeof delta.partial_json === "string") b.partial = String(b.partial ?? "") + delta.partial_json;
        sawEvent = true;
      } else if (is("message_delta")) {
        sawEvent = true;
        if (msg) {
          const d = (j.delta ?? {}) as Record<string, unknown>;
          if (typeof d.stop_reason === "string") msg.stop_reason = d.stop_reason;
          if (j.usage) msg.usage = { ...((msg.usage as object) ?? {}), ...(j.usage as object) };
        }
      }
    }
  }
  if (!sawEvent || !msg) return null;
  for (const b of blocks) {
    if (b && typeof b.partial === "string") {
      try {
        b.input = JSON.parse(b.partial);
      } catch {
        b.input = b.partial; // incomplete tool input — keep the raw string
      }
      delete b.partial;
    }
  }
  msg.content = blocks.filter((b): b is Record<string, unknown> => b !== undefined);
  return JSON.stringify(msg, null, 2);
};

// reassembleSSE returns the merged JSON text for an SSE body, or null when
// the body is not a stream shape we know how to merge (the caller then
// shows the raw body).
export const reassembleSSE = (raw: string): string | null => {
  if (!raw.includes("data:")) return null;
  const events = parseEvents(raw);
  if (events.length === 0) return null;
  // Anthropic merge self-guards on its event types (returns null for
  // anything else), so try it first regardless of `event:` lines
  return mergeAnthropic(events) ?? mergeOpenAI(events);
};

// formatJSON pretty-prints a JSON body; anything else passes through.
export const formatJSON = (text: string): string => {
  try {
    return JSON.stringify(JSON.parse(text), null, 2);
  } catch {
    return text;
  }
};