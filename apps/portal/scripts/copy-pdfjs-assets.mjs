import { cpSync, existsSync, mkdirSync, rmSync } from "node:fs";
import { createRequire } from "node:module";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const require = createRequire(import.meta.url);
const appRoot = dirname(dirname(fileURLToPath(import.meta.url)));
const pdfjsRoot = dirname(require.resolve("pdfjs-dist/package.json"));
const outDir = join(appRoot, "public", "pdfjs");

const requiredFiles = [
  ["legacy/build/pdf.worker.min.mjs", "pdf.worker.min.mjs"],
  ["LICENSE", "LICENSE"],
];

const requiredDirs = ["cmaps", "standard_fonts", "wasm", "iccs"];

for (const [srcRel] of requiredFiles) {
  const full = join(pdfjsRoot, srcRel);
  if (!existsSync(full)) {
    throw new Error(`Missing pdfjs-dist asset file: ${full}`);
  }
}
for (const dir of requiredDirs) {
  const full = join(pdfjsRoot, dir);
  if (!existsSync(full)) {
    throw new Error(`Missing pdfjs-dist asset directory: ${full}`);
  }
}

rmSync(outDir, { recursive: true, force: true });
mkdirSync(outDir, { recursive: true });

for (const [srcRel, destRel] of requiredFiles) {
  cpSync(join(pdfjsRoot, srcRel), join(outDir, destRel));
}

for (const dir of requiredDirs) {
  cpSync(join(pdfjsRoot, dir), join(outDir, dir), { recursive: true });
}

console.log(`Copied self-hosted pdfjs-dist assets to ${outDir}`);
