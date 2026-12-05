import { existsSync, readdirSync, readFileSync, writeFileSync } from "node:fs";
import { resolve } from "node:path";
import { defineConfig, type Plugin } from "vite";
import react from "@vitejs/plugin-react";

// The Go binary embeds dist/. A fresh clone builds Go before the first web
// build, so dist/.gitkeep is restored after Vite empties the directory.
const keepDist = {
  name: "keep-dist",
  closeBundle() {
    writeFileSync(resolve(import.meta.dirname, "dist/.gitkeep"), "");
  },
};

// PDF.js reads three kinds of file by URL at run time: character maps for
// CJK text, the standard fonts a PDF names without embedding, and the
// plain-JavaScript image decoders it uses when WebAssembly is off (the CSP
// allows no WebAssembly). They are served from our own origin under a
// versioned folder, so the immutable cache on /assets/ stays correct across
// upgrades. The worker itself is a hashed asset (PdfView.tsx imports it).
const pdfjsRoot = resolve(import.meta.dirname, "node_modules/pdfjs-dist");
const pdfjsVersion: string = JSON.parse(readFileSync(resolve(pdfjsRoot, "package.json"), "utf8")).version;
const pdfjsBase = `assets/pdfjs-${pdfjsVersion}`;

function pdfjsFiles(): Map<string, string> {
  const files = new Map<string, string>();
  const add = (dir: string, keep: (name: string) => boolean) => {
    for (const name of readdirSync(resolve(pdfjsRoot, dir))) {
      if (keep(name)) files.set(`${dir}/${name}`, resolve(pdfjsRoot, dir, name));
    }
  };
  add("cmaps", () => true);
  add("standard_fonts", () => true);
  add("wasm", name => name.endsWith("_nowasm_fallback.js") || name.startsWith("LICENSE"));
  return files;
}

const pdfjsAssets: Plugin = {
  name: "pdfjs-assets",
  generateBundle() {
    for (const [name, path] of pdfjsFiles()) {
      this.emitFile({ type: "asset", fileName: `${pdfjsBase}/${name}`, source: readFileSync(path) });
    }
  },
  configureServer(server) {
    const files = pdfjsFiles();
    server.middlewares.use(`/${pdfjsBase}/`, (req, res, next) => {
      const path = files.get(decodeURIComponent((req.url ?? "").split("?")[0].replace(/^\//, "")));
      if (!path || !existsSync(path)) return next();
      if (path.endsWith(".js")) res.setHeader("Content-Type", "text/javascript");
      res.end(readFileSync(path));
    });
  },
};

export default defineConfig({
  plugins: [react(), pdfjsAssets, keepDist],
  build: { outDir: "dist", emptyOutDir: true, sourcemap: false },
  server: {
    // In development run the Go server on :8080 with
    // SITEWISE_PUBLIC_ORIGIN=http://localhost:5173 so origin checks pass.
    proxy: { "/api": { target: "http://127.0.0.1:8080" } },
  },
});
