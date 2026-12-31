// Messages exchanged between the tvshell shell (parent window) and a widget
// running in a sandboxed iframe. Every message carries `tvshell: 1`.

export interface Theme {
  accent: string;
  font?: string;
}

export interface Size {
  /** Grid cells. */
  w: number;
  h: number;
  /** CSS pixels of the widget's frame. */
  width: number;
  height: number;
}

export type ToWidget =
  | {
      tvshell: 1;
      type: "init";
      instanceId: string;
      settings: Record<string, unknown>;
      theme: Theme;
      size: Size;
      interactive: boolean;
    }
  | { tvshell: 1; type: "settings"; settings: Record<string, unknown> }
  | { tvshell: 1; type: "size"; size: Size }
  | { tvshell: 1; type: "focus"; focused: boolean }
  | { tvshell: 1; type: "enter" }
  | { tvshell: 1; type: "exit" }
  | { tvshell: 1; type: "key"; key: string }
  | { tvshell: 1; type: "visibility"; visible: boolean };

export type FromWidget =
  | { tvshell: 1; type: "ready" }
  | { tvshell: 1; type: "mounted" }
  | { tvshell: 1; type: "exit" }
  /** The widget didn't use this key: the shell leaves the widget and handles it. */
  | { tvshell: 1; type: "unhandled"; key: string }
  | { tvshell: 1; type: "error"; message: string };

export function isMessage<T extends { tvshell: 1; type: string }>(data: unknown): data is T {
  return (
    typeof data === "object" &&
    data !== null &&
    (data as { tvshell?: unknown }).tvshell === 1 &&
    typeof (data as { type?: unknown }).type === "string"
  );
}
