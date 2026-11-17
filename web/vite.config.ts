import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { visualizer } from "rollup-plugin-visualizer";
import { defineConfig, loadEnv } from "vite";

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, ".", "");
  const analyze = env.ANALYZE === "1";

  return {
    plugins: [
      react(),
      tailwindcss(),
      ...(analyze
        ? [
            visualizer({
              filename: "dist/stats.html",
              gzipSize: true,
              brotliSize: true,
              open: false,
            }),
          ]
        : []),
    ],
    worker: {
      format: "es",
    },
    server: {
      port: 5173,
      proxy: {
        "/api": "http://localhost:8080",
        "/health": "http://localhost:8080",
      },
    },
    build: {
      outDir: "dist",
      emptyOutDir: true,
      assetsInlineLimit: (filePath) =>
        filePath.includes("worker") ? false : undefined,
      rollupOptions: {
        output: {
          manualChunks: {
            "react-vendor": ["react", "react-dom", "react-router-dom"],
            "query-vendor": ["@tanstack/react-query"],
            "markdown-vendor": [
              "react-markdown",
              "remark-gfm",
              "rehype-sanitize",
            ],
            "table-vendor": ["@tanstack/react-table"],
          },
        },
      },
    },
  };
});
