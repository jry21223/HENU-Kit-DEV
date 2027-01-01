import {
  cpSync,
  existsSync,
  mkdirSync,
  readFileSync,
  rmSync,
  writeFileSync,
} from "node:fs";
import { createRequire } from "node:module";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const require = createRequire(import.meta.url);
const appRoot = dirname(dirname(fileURLToPath(import.meta.url)));
const pdfjsPkgPath = require.resolve("pdfjs-dist/package.json");
const pdfjsPkg = JSON.parse(readFileSync(pdfjsPkgPath, "utf8"));
const pdfjsRoot = dirname(pdfjsPkgPath);
const outDir = join(appRoot, "public", "pdfjs");
const versionFile = join(outDir, ".version");

const requiredFiles = [
  ["legacy/build/pdf.worker.min.mjs", "pdf.worker.min.mjs"],
  ["LICENSE", "LICENSE"],
];

const requiredDirs = ["cmaps", "standard_fonts", "wasm", "iccs"];

const force = process.argv.includes("--force");
const alreadySynced =
  !force &&
  existsSync(versionFile) &&
  readFileSync(versionFile, "utf8").trim() === String(pdfjsPkg.version) &&
  requiredFiles.every(([, destRel]) => existsSync(join(outDir, destRel))) &&
  requiredDirs.every((dir) => existsSync(join(outDir, dir)));

if (alreadySynced) {
  process.exit(0);
}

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

writeFileSync(versionFile, `${pdfjsPkg.version}\n`, "utf8");
console.log(`Copied self-hosted pdfjs-dist@${pdfjsPkg.version} assets to ${outDir}`);
