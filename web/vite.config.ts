import { readdirSync, readFileSync, writeFileSync } from "node:fs";
import { createHash } from "node:crypto";
import react from "@vitejs/plugin-react";
import { defineConfig, type Plugin } from "vite";

const hub = process.env.HUB ?? "http://127.0.0.1:8484";
const out = "../hub/internal/app/dist";

/** Tells the service worker which files make up this build, so the app opens without a network. */
function shell(): Plugin {
  return {
    name: "shell", apply: "build",
    closeBundle() {
      const files = ["/", "/manifest.webmanifest", "/favicon.svg", "/icons/blank.svg", ...readdirSync(`${out}/assets`).filter((f) => !/devanagari.*\.woff$|\.woff$/.test(f)).map((f) => `/assets/${f}`)];
      const sw = readFileSync("src/sw.js", "utf8");
      const mark = createHash("sha256").update(files.join() + sw).digest("hex").slice(0, 12);
      writeFileSync(`${out}/.gitkeep`, "");
      writeFileSync(`${out}/sw.js`, sw.replace("__FILES__", JSON.stringify(files)).replace("__MARK__", mark));
    },
  };
}

export default defineConfig({
  plugins: [react(), shell()],
  build: { outDir: out, emptyOutDir: true, assetsInlineLimit: 0 },
  server: { port: 5253, strictPort: true, proxy: Object.fromEntries(["/api", "/img", "/art", "/media", "/file", "/radio", "/study"].map((p) => [p, hub])) },
});
