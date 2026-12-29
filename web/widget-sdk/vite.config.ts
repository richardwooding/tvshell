import { defineConfig } from "vite";

// Builds the runtime that tvshelld serves at /sdk/runtime.js. The npm package
// itself (src/index.ts) is compiled by tsc into dist/.
export default defineConfig({
  build: {
    outDir: "../../internal/webui/dist/sdk",
    emptyOutDir: true,
    lib: {
      entry: "src/runtime.ts",
      formats: ["es"],
      fileName: () => "runtime.js",
    },
  },
});
