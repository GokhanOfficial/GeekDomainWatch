import { fileURLToPath } from "node:url";
import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vitest/config";

const src = (path: string) => fileURLToPath(new URL(`./src/${path}`, import.meta.url));

export default defineConfig({
  plugins: [react(), tailwindcss()],
  resolve: {
    alias: {
      // The npm package injects a <style> element at runtime, which the Go
      // server's CSP blocks. Radix resolves to this class-based lock instead.
      "react-remove-scroll": src("lib/remove-scroll.tsx"),
      "@": src(""),
    },
  },
  build: {
    outDir: "dist",
    emptyOutDir: true,
    sourcemap: false,
    // CSP allows data: only for images, so never inline any other asset.
    assetsInlineLimit: 0,
    rolldownOptions: {
      output: {
        codeSplitting: {
          groups: [
            { name: "react", test: /node_modules[\\/](react|react-dom|scheduler)[\\/]/ },
            { name: "query", test: /node_modules[\\/]@tanstack[\\/]/ },
            { name: "radix", test: /node_modules[\\/](radix-ui|@radix-ui|@floating-ui)[\\/]/ },
            { name: "qrcode", test: /node_modules[\\/]qrcode-generator[\\/]/ },
          ],
        },
      },
    },
  },
  server: {
    proxy: { "/api": process.env.GDW_API_TARGET ?? "http://localhost:8080" },
  },
  test: {
    environment: "jsdom",
    environmentOptions: { jsdom: { url: "https://watch.example.com/" } },
    setupFiles: ["src/test/setup.ts"],
    restoreMocks: true,
  },
});
