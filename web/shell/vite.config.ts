import { defineConfig } from "vite";

// The daemon (tvshelld --dev, default 127.0.0.1:8080) serves the API; during
// `pnpm dev` vite proxies to it.
const daemon = process.env.TVSHELL_DAEMON ?? "http://127.0.0.1:8080";

export default defineConfig({
  base: "/shell/",
  build: {
    outDir: "../../internal/webui/dist/shell",
    emptyOutDir: true,
    target: "es2022",
  },
  server: {
    proxy: {
      "/api": daemon,
      "/ws": { target: daemon, ws: true },
      "/widgets": daemon,
      "/widget-host": daemon,
      "/sdk": daemon,
      "/media": daemon,
    },
  },
});
