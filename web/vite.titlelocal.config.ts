import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
export default defineConfig({
  plugins: [react()],
  server: { port: 5196, strictPort: true, host: "127.0.0.1", proxy: { "/api": "http://127.0.0.1:8096", "/health": "http://127.0.0.1:8096" } },
});
