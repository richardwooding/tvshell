// Mirrors the Go JSON types in internal/layout, internal/apps and
// internal/server.

export interface Wallpaper {
  kind: "color" | "image" | "slideshow" | "video" | "shader";
  color?: string;
  sources?: string[];
  intervalSeconds?: number;
  shader?: string;
  dim?: number;
}

export interface Instance {
  id: string;
  widget: string;
  x: number;
  y: number;
  w: number;
  h: number;
  settings?: Record<string, unknown>;
}

export interface Page {
  id: string;
  name: string;
  widgets: Instance[];
  wallpaper?: Wallpaper;
  /** Station id to play while this page shows. */
  music?: string;
}

export interface Station {
  id: string;
  name: string;
  url: string;
  source?: string;
}

export interface Music {
  stations: Station[];
  volume: number;
}

export interface Layout {
  version: number;
  revision: number;
  grid: { columns: number; rows: number };
  theme: { accent?: string; font?: string };
  wallpaper: Wallpaper;
  pages: Page[];
  /** Turn pages by themselves after idleSeconds without a keypress. */
  autoAdvance?: { idleSeconds: number; pageSeconds: number };
  music?: Music;
}

export interface App {
  id: string;
  name: string;
  url: string;
  color?: string;
  icon?: string;
  /** Left off the home screen (apps.yaml, or from the admin's Apps tab). */
  hidden?: boolean;
}

export interface WidgetInfo {
  id: string;
  name: string;
  version: string;
  description?: string;
  entry: string;
  sizes: { w: number; h: number }[];
  interactive?: boolean;
  settings?: unknown;
  source: string;
  host: string;
}

export interface State {
  layout: Layout;
  apps: App[];
  widgets: WidgetInfo[] | null;
  foreground: string;
  version: string;
}
