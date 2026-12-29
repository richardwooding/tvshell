// A small JSON Schema subset for widget settings: an object whose properties
// are string, number, integer or boolean, optionally with enum, default,
// minimum and maximum. Enough for widget settings without a schema library.

export interface PropSchema {
  type?: "string" | "number" | "integer" | "boolean";
  title?: string;
  description?: string;
  enum?: (string | number)[];
  default?: unknown;
  minimum?: number;
  maximum?: number;
  format?: string;
}

export interface ObjectSchema {
  type: "object";
  properties?: Record<string, PropSchema>;
  required?: string[];
}

export function asObjectSchema(s: unknown): ObjectSchema | undefined {
  if (typeof s !== "object" || s === null) return undefined;
  const o = s as ObjectSchema;
  return o.type === "object" ? o : undefined;
}

/** Fills in defaults for missing settings. */
export function withDefaults(schema: ObjectSchema | undefined, settings: Record<string, unknown> = {}) {
  const out: Record<string, unknown> = { ...settings };
  for (const [k, p] of Object.entries(schema?.properties ?? {})) {
    if (out[k] === undefined && p.default !== undefined) out[k] = p.default;
  }
  return out;
}

/** Converts a raw form value to the property's type. */
export function coerce(p: PropSchema, raw: string | boolean): unknown {
  switch (p.type) {
    case "boolean":
      return raw === true || raw === "true";
    case "number":
    case "integer": {
      if (raw === "") return undefined;
      const n = Number(raw);
      if (Number.isNaN(n)) return undefined;
      return p.type === "integer" ? Math.round(n) : n;
    }
    default:
      return raw;
  }
}

/** Returns a list of human-readable problems, empty if valid. */
export function validate(schema: ObjectSchema | undefined, settings: Record<string, unknown>): string[] {
  const errs: string[] = [];
  for (const [k, p] of Object.entries(schema?.properties ?? {})) {
    const v = settings[k];
    const label = p.title ?? k;
    if (v === undefined || v === "") {
      if (schema?.required?.includes(k)) errs.push(`${label} is required`);
      continue;
    }
    if (p.enum && !p.enum.includes(v as string | number)) errs.push(`${label} must be one of ${p.enum.join(", ")}`);
    if (typeof v === "number") {
      if (p.minimum !== undefined && v < p.minimum) errs.push(`${label} must be at least ${p.minimum}`);
      if (p.maximum !== undefined && v > p.maximum) errs.push(`${label} must be at most ${p.maximum}`);
    }
  }
  return errs;
}
