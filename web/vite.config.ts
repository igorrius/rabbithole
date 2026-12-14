import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// Dev: run `rabbithole --no-open --port 7777` and `RABBITHOLE_DEV_API=http://127.0.0.1:7777 npm run dev`.
export default defineConfig({
  plugins: [react()],
  build: { outDir: "dist", emptyOutDir: true, chunkSizeWarningLimit: 2000 }, // local app, single bundle is fine
  server: {
    proxy: process.env.RABBITHOLE_DEV_API ? { "/api": process.env.RABBITHOLE_DEV_API } : undefined,
  },
  test: { environment: "node" },
});
