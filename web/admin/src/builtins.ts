import type { ObjectSchema } from "./schema";

export interface Placeable {
  id: string;
  name: string;
  description?: string;
  sizes: { w: number; h: number }[];
  settings?: ObjectSchema;
}

/** Widgets built into the shell (see web/shell/src/widgets). */
export const builtins: Placeable[] = [
  {
    id: "builtin:clock",
    name: "Clock",
    description: "Time and date",
    sizes: [
      { w: 8, h: 4 },
      { w: 6, h: 3 },
    ],
    settings: {
      type: "object",
      properties: {
        format24h: { type: "boolean", title: "24-hour time", default: true },
        showSeconds: { type: "boolean", title: "Show seconds", default: false },
        showDate: { type: "boolean", title: "Show date", default: true },
      },
    },
  },
  {
    id: "builtin:apps",
    name: "Apps",
    description: "Launch tiles for YouTube, Netflix, Disney+, Prime Video and your own apps",
    sizes: [{ w: 22, h: 4 }],
    settings: {
      type: "object",
      properties: {
        title: { type: "string", title: "Row title", default: "Apps" },
      },
    },
  },
  {
    id: "builtin:music",
    name: "Now playing",
    description: "The radio station this page plays (set it under the page, or on the Music tab)",
    sizes: [
      { w: 6, h: 2 },
      { w: 8, h: 3 },
      { w: 4, h: 2 },
    ],
  },
];

export const presetShaders: { name: string; source: string }[] = [
  {
    name: "Aurora",
    source: `void mainImage(out vec4 fragColor, in vec2 fragCoord) {
  vec2 uv = fragCoord / iResolution.xy;
  float t = iTime * 0.05;
  float a = sin(uv.x * 3.0 + t * 2.0) * 0.5 + 0.5;
  float b = sin(uv.y * 2.0 - t * 3.0 + a * 2.0) * 0.5 + 0.5;
  vec3 col = mix(vec3(0.03, 0.05, 0.12), vec3(0.10, 0.22, 0.45), a * uv.y);
  col = mix(col, vec3(0.30, 0.10, 0.40), b * 0.35 * (1.0 - uv.y));
  fragColor = vec4(col, 1.0);
}`,
  },
  {
    name: "Plasma",
    source: `void mainImage(out vec4 fragColor, in vec2 fragCoord) {
  vec2 p = fragCoord / iResolution.y * 3.0;
  float t = iTime * 0.2;
  float v = sin(p.x + t) + sin(p.y + t * 1.3) + sin(p.x + p.y + t * 0.7);
  vec3 col = 0.5 + 0.35 * cos(v + vec3(0.0, 2.0, 4.0));
  fragColor = vec4(col * 0.45, 1.0);
}`,
  },
  {
    name: "Sunset gradient",
    source: `void mainImage(out vec4 fragColor, in vec2 fragCoord) {
  vec2 uv = fragCoord / iResolution.xy;
  float w = 0.02 * sin(uv.x * 6.0 + iTime * 0.1);
  vec3 col = mix(vec3(0.95, 0.45, 0.25), vec3(0.15, 0.10, 0.35), smoothstep(0.0, 1.0, uv.y + w));
  fragColor = vec4(col, 1.0);
}`,
  },
];
