import { fileURLToPath, URL } from "node:url"

import tailwindcss from "@tailwindcss/vite"
import react from "@vitejs/plugin-react"
import { defineConfig } from "vite"

// Served by the gateway under /ui/. `pnpm dev` proxies the API to a running
// alchemy on ALCHEMY_HTTP (default 127.0.0.1:43528).
const api = process.env.ALCHEMY_HTTP ?? "http://127.0.0.1:43528"

export default defineConfig({
  base: "/ui/",
  plugins: [react(), tailwindcss()],
  resolve: {
    alias: { "@": fileURLToPath(new URL("./src", import.meta.url)) },
  },
  server: {
    port: 43529,
    strictPort: true,
    proxy: {
      "^/ui/(jobs/[^/]+/(graph|findings|decisions)|jobs$|sources|session|assertions)": api,
    },
  },
  build: { outDir: "dist", emptyOutDir: true, chunkSizeWarningLimit: 1200 },
})
