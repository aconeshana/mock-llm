import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

const env = (globalThis as { process?: { env?: Record<string, string | undefined> } }).process?.env;
const backendTarget = env?.MOCK_LLM_TARGET || "http://127.0.0.1:18081";

export default defineConfig({
  plugins: [react()],
  server: {
    port: 5173,
    proxy: {
      "/api": backendTarget,
      "/__mock": backendTarget,
      "/v1": backendTarget,
      "/v1beta": backendTarget,
      "/healthz": backendTarget,
      "/studio": backendTarget,
    },
  },
  build: {
    outDir: "dist",
    emptyOutDir: true,
  },
});
