import { describe, expect, it } from "vitest";
import { coerce, validate, withDefaults, type ObjectSchema } from "./schema";

const schema: ObjectSchema = {
  type: "object",
  required: ["city"],
  properties: {
    city: { type: "string", title: "City" },
    units: { type: "string", enum: ["metric", "imperial"], default: "metric" },
    refresh: { type: "integer", minimum: 5, maximum: 120, default: 15 },
    showIcon: { type: "boolean", default: true },
  },
};

describe("schema helpers", () => {
  it("fills defaults without overwriting", () => {
    expect(withDefaults(schema, { units: "imperial" })).toEqual({ units: "imperial", refresh: 15, showIcon: true });
  });

  it("coerces form values", () => {
    expect(coerce({ type: "integer" }, "12.7")).toBe(13);
    expect(coerce({ type: "number" }, "")).toBeUndefined();
    expect(coerce({ type: "boolean" }, true)).toBe(true);
    expect(coerce({ type: "string" }, "x")).toBe("x");
  });

  it("validates required, enum and ranges", () => {
    expect(validate(schema, { units: "kelvin", refresh: 1 })).toEqual([
      "City is required",
      "units must be one of metric, imperial",
      "refresh must be at least 5",
    ]);
    expect(validate(schema, { city: "Cape Town", units: "metric", refresh: 30 })).toEqual([]);
  });
});
