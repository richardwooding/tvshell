import type { State } from "./types";

const headers = { "Content-Type": "application/json", "X-Tvshell-Client": "shell" };

export async function getState(): Promise<State> {
  const r = await fetch("/api/state");
  if (!r.ok) throw new Error(`state: ${r.status}`);
  return r.json();
}

export async function post(path: string, body?: unknown): Promise<void> {
  const r = await fetch(path, {
    method: "POST",
    headers,
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (!r.ok) throw new Error(`${path}: ${r.status} ${await r.text()}`);
}

export interface ServerMessage {
  type: string;
  data?: unknown;
}

/** Connects to /ws and reconnects with backoff. */
export function connect(onMessage: (m: ServerMessage) => void, onOpen?: () => void): () => void {
  let ws: WebSocket | undefined;
  let stopped = false;
  let delay = 500;
  const open = () => {
    const proto = location.protocol === "https:" ? "wss:" : "ws:";
    ws = new WebSocket(`${proto}//${location.host}/ws`);
    ws.onopen = () => {
      delay = 500;
      onOpen?.();
    };
    ws.onmessage = (ev) => {
      try {
        onMessage(JSON.parse(ev.data));
      } catch (e) {
        console.error("bad message", e);
      }
    };
    ws.onclose = () => {
      if (stopped) return;
      setTimeout(open, delay);
      delay = Math.min(delay * 2, 10_000);
    };
  };
  open();
  return () => {
    stopped = true;
    ws?.close();
  };
}
