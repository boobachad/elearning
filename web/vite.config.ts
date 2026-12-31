import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { visualizer } from "rollup-plugin-visualizer";
import { defineConfig, loadEnv, type Plugin } from "vite";

const PDFJS_ASSET_DIRS = ["cmaps", "standard_fonts", "wasm", "iccs"] as const;

const PDFJS_CONTENT_TYPES: Record<string, string> = {
  ".mjs": "text/javascript; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".wasm": "application/wasm",
  ".bcmap": "application/octet-stream",
  ".icc": "application/octet-stream",
  ".pfb": "application/octet-stream",
  ".ttf": "font/ttf",
  ".otf": "font/otf",
};

function readPdfjsVersion(pdfjsRoot: string): string {
  const pkg = JSON.parse(
    fs.readFileSync(path.resolve(pdfjsRoot, "package.json"), "utf8"),
  ) as { version?: string };
  if (!pkg.version) {
    throw new Error("Unable to resolve pdfjs-dist version from package.json");
  }
  return pkg.version;
}

function resolvePdfjsAssetPath(
  pdfjsRoot: string,
  pdfjsVersion: string,
  requestPath: string,
): string | null {
  const versionPrefix = `/pdfjs/${pdfjsVersion}/`;
  const cleanRel = requestPath.startsWith(versionPrefix)
    ? requestPath.slice(versionPrefix.length)
    : requestPath.replace(/^\/pdfjs\//, "");
  if (!cleanRel || cleanRel.includes("\0")) {
    return null;
  }

  let candidate: string;
  let allowedRoot: string;
  if (cleanRel === "pdf.worker.min.mjs") {
    allowedRoot = path.resolve(pdfjsRoot, "build");
    candidate = path.resolve(allowedRoot, "pdf.worker.min.mjs");
  } else {
    const [topDir, ...rest] = cleanRel.split("/");
    if (
      !topDir ||
      !(PDFJS_ASSET_DIRS as readonly string[]).includes(topDir) ||
      rest.length === 0
    ) {
      return null;
    }
    allowedRoot = path.resolve(pdfjsRoot, topDir);
    candidate = path.resolve(allowedRoot, ...rest);
  }

  if (
    candidate !== allowedRoot &&
    !candidate.startsWith(`${allowedRoot}${path.sep}`)
  ) {
    return null;
  }
  return candidate;
}

function pdfjsStaticAssetsPlugin(pdfjsVersion: string): Plugin {
  const webRoot = path.dirname(fileURLToPath(import.meta.url));
  const pdfjsRoot = path.resolve(webRoot, "node_modules/pdfjs-dist");
  let outDir = path.resolve(webRoot, "dist");

  return {
    name: "pdfjs-static-assets",
    configResolved(config) {
      outDir = path.resolve(config.root, config.build.outDir);
    },
    configureServer(server) {
      server.middlewares.use((req, res, next) => {
        const rawUrl = req.url;
        if (!rawUrl?.startsWith("/pdfjs/")) {
          next();
          return;
        }
        const urlPath = rawUrl.split("?")[0] ?? "";
        let decodedPath: string;
        try {
          decodedPath = decodeURIComponent(urlPath);
        } catch {
          res.statusCode = 400;
          res.end("Bad request");
          return;
        }

        const filePath = resolvePdfjsAssetPath(
          pdfjsRoot,
          pdfjsVersion,
          decodedPath,
        );
        if (!filePath || !fs.existsSync(filePath)) {
          res.statusCode = 404;
          res.end("Not found");
          return;
        }
        const stat = fs.statSync(filePath);
        if (!stat.isFile()) {
          res.statusCode = 404;
          res.end("Not found");
          return;
        }

        const ext = path.extname(filePath).toLowerCase();
        const contentType =
          PDFJS_CONTENT_TYPES[ext] ?? "application/octet-stream";
        res.setHeader("Content-Type", contentType);
        res.setHeader("Cache-Control", "no-cache");
        res.setHeader("X-Content-Type-Options", "nosniff");
        fs.createReadStream(filePath).pipe(res);
      });
    },
    writeBundle() {
      const targetDir = path.resolve(outDir, "pdfjs", pdfjsVersion);
      fs.mkdirSync(targetDir, { recursive: true });
      fs.copyFileSync(
        path.resolve(pdfjsRoot, "build/pdf.worker.min.mjs"),
        path.resolve(targetDir, "pdf.worker.min.mjs"),
      );
      for (const dir of PDFJS_ASSET_DIRS) {
        fs.cpSync(path.resolve(pdfjsRoot, dir), path.resolve(targetDir, dir), {
          recursive: true,
        });
      }
    },
  };
}

const pdfjsVersion = readPdfjsVersion(
  path.resolve(
    path.dirname(fileURLToPath(import.meta.url)),
    "node_modules/pdfjs-dist",
  ),
);

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, ".", "");
  const analyze = env.ANALYZE === "1";

  return {
    resolve: {
      alias: {
        "@": path.resolve(path.dirname(fileURLToPath(import.meta.url)), "src"),
      },
    },
    define: {
      __PDFJS_VERSION__: JSON.stringify(pdfjsVersion),
    },
    plugins: [
      react(),
      tailwindcss(),
      pdfjsStaticAssetsPlugin(pdfjsVersion),
      ...(analyze
        ? [
            visualizer({
              filename: "stats.html",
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
      host: "127.0.0.1",
      port: 5173,
      strictPort: true,
      proxy: {
        "/api": "http://127.0.0.1:8080",
        "/health": "http://127.0.0.1:8080",
      },
    },
    build: {
      outDir: "dist",
      emptyOutDir: true,
      sourcemap: false,
      modulePreload: {
        resolveDependencies: (_filename, deps, context) => {
          if (context.hostType !== "html") {
            return deps;
          }
          return deps.filter(
            (dep) =>
              !dep.includes("markdown-vendor") &&
              !dep.includes("table-vendor") &&
              !dep.includes("radix-vendor"),
          );
        },
      },
      assetsInlineLimit: (filePath) =>
        filePath.includes("worker") || /\.(woff2?|ttf|otf|eot)$/i.test(filePath)
          ? false
          : undefined,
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
            "radix-vendor": [
              "@radix-ui/react-alert-dialog",
              "@radix-ui/react-checkbox",
              "@radix-ui/react-dialog",
              "@radix-ui/react-dropdown-menu",
              "@radix-ui/react-popover",
              "@radix-ui/react-slot",
              "@radix-ui/react-switch",
              "@radix-ui/react-tabs",
              "@radix-ui/react-tooltip",
            ],
          },
        },
      },
    },
  };
});
