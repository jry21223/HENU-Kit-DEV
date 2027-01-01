#!/usr/bin/env node
/**
 * Compare two independently collected materials preparation inventories.
 *
 * This is an evidence-only operation. It never publishes, activates, or
 * changes a sealed/public release. The cloud inventory remains authoritative
 * and must be independently pulled and validated before any later release flow.
 */

import { createHash } from "node:crypto";
import { readFileSync, writeFileSync } from "node:fs";
import { isAbsolute, posix } from "node:path";

const SHA = /^[a-f0-9]{40}$/;
const HASH = /^[a-f0-9]{64}$/;

function fail(message) {
  throw new Error(message);
}

function usage() {
  console.error("usage: compare-henukit-materials.mjs --prepared <evidence.json> --original <evidence.json> [--output <report.json>]");
}

function options(argv) {
  const result = { prepared: "", original: "", output: "" };
  const names = new Map([["--prepared", "prepared"], ["--original", "original"], ["--output", "output"]]);
  for (let index = 0; index < argv.length; index += 1) {
    const key = argv[index];
    if (key === "--help" || key === "-h") { usage(); process.exit(0); }
    const name = names.get(key);
    if (!name || !argv[index + 1] || argv[index + 1].startsWith("--")) fail(`missing value for ${key}`);
    result[name] = argv[index + 1];
    index += 1;
  }
  if (!result.prepared || !result.original) fail("--prepared and --original are required");
  return result;
}

function digest(bytes) {
  return createHash("sha256").update(bytes).digest("hex");
}

function safePath(value) {
  if (typeof value !== "string" || !value || value.includes("\\") || value.includes("\0") || posix.isAbsolute(value)) {
    fail("asset publicPath must be a non-empty POSIX relative path");
  }
  const segments = value.split("/");
  if (segments.some((segment) => !segment || segment === "." || segment === ".." || segment.startsWith("."))) {
    fail(`asset publicPath is unsafe: ${value}`);
  }
  return value;
}

function nonNegativeInteger(value, label) {
  if (!Number.isSafeInteger(value) || value < 0) fail(`${label} must be a non-negative safe integer`);
  return value;
}

function load(path, expectedAuthority) {
  let evidence;
  try { evidence = JSON.parse(readFileSync(path, "utf8")); } catch (error) { fail(`cannot read evidence ${path}: ${error.message}`); }
  if (evidence?.version !== 1 || evidence?.kind !== "materials-preparation-evidence") fail(`${path}: unsupported evidence version`);
  const source = evidence.source;
  if (!source || typeof source.repository !== "string" || !source.repository || !/^refs\/heads\/[A-Za-z0-9._/-]+$/.test(source.ref || "") || !SHA.test(source.sha || "") || !HASH.test(source.manifest_sha256 || "")) {
    fail(`${path}: invalid fixed source identity`);
  }
  const pull = evidence.pull;
  if (!pull || pull.independent !== true || pull.authority !== expectedAuthority || pull.validation !== "independent") {
    fail(`${path}: evidence must record an independent ${expectedAuthority} pull and validation`);
  }
  nonNegativeInteger(pull.network_bytes, `${path}: pull.network_bytes`);
  nonNegativeInteger(pull.temp_disk_bytes, `${path}: pull.temp_disk_bytes`);
  if (!Array.isArray(evidence.assets)) fail(`${path}: assets must be an array`);

  const assets = new Map();
  const hashes = new Map();
  for (const asset of evidence.assets) {
    const publicPath = safePath(asset?.publicPath);
    if (!HASH.test(asset?.sha256 || "")) fail(`${path}: invalid SHA-256 for ${publicPath}`);
    nonNegativeInteger(asset?.bytes, `${path}: bytes for ${publicPath}`);
    if (typeof asset?.material_type !== "string" || !asset.material_type) fail(`${path}: missing material type for ${publicPath}`);
    if (!["public", "private", "review-only"].includes(asset?.privacy)) fail(`${path}: invalid privacy for ${publicPath}`);
    if (typeof asset?.textbook_license !== "string" || !asset.textbook_license) fail(`${path}: missing textbook license for ${publicPath}`);
    if (assets.has(publicPath)) fail(`${path}: duplicate asset path: ${publicPath}`);
    if (hashes.has(asset.sha256)) fail(`${path}: duplicate asset SHA-256: ${asset.sha256}`);
    const normalized = {
      publicPath,
      bytes: asset.bytes,
      sha256: asset.sha256,
      material_type: asset.material_type,
      privacy: asset.privacy,
      textbook_license: asset.textbook_license,
    };
    assets.set(publicPath, normalized);
    hashes.set(asset.sha256, publicPath);
  }
  return { source, pull, assets };
}

function compare(prepared, original) {
  const sourceKeys = ["repository", "ref", "sha", "manifest_sha256"];
  for (const key of sourceKeys) {
    if (prepared.source[key] !== original.source[key]) fail(`fixed source identity differs at ${key}`);
  }

  const differences = [];
  for (const [publicPath, candidate] of prepared.assets) {
    const baseline = original.assets.get(publicPath);
    if (!baseline) {
      const samePath = [...original.assets.values()].find((asset) => asset.sha256 === candidate.sha256);
      differences.push(samePath
        ? { kind: "same_content_different_path", prepared_path: publicPath, original_path: samePath.publicPath, sha256: candidate.sha256 }
        : { kind: "extra", path: publicPath, prepared: candidate });
      continue;
    }
    const changed = ["bytes", "sha256", "material_type", "privacy", "textbook_license"].filter((key) => candidate[key] !== baseline[key]);
    if (changed.length) differences.push({ kind: "changed", path: publicPath, fields: changed, prepared: candidate, original: baseline });
  }
  for (const [publicPath, baseline] of original.assets) {
    if (!prepared.assets.has(publicPath) && ![...prepared.assets.values()].some((asset) => asset.sha256 === baseline.sha256)) {
      differences.push({ kind: "missing", path: publicPath, original: baseline });
    }
  }

  return {
    version: 1,
    kind: "materials-preparation-comparison",
    equal: differences.length === 0,
    source: prepared.source,
    counts: { prepared: prepared.assets.size, original: original.assets.size, differences: differences.length },
    differences,
    pull_cost: {
      prepared: { network_bytes: prepared.pull.network_bytes, temp_disk_bytes: prepared.pull.temp_disk_bytes },
      original: { network_bytes: original.pull.network_bytes, temp_disk_bytes: original.pull.temp_disk_bytes },
    },
    boundaries: {
      cloud_revalidation_required: true,
      formal_publish_requested: false,
      activation_requested: false,
      rollback_boundary: "unchanged; use the existing release activator and previous receipt",
    },
    evidence_sha256: {
      prepared: digest(Buffer.from(JSON.stringify({ source: prepared.source, assets: [...prepared.assets.values()] }))),
      original: digest(Buffer.from(JSON.stringify({ source: original.source, assets: [...original.assets.values()] }))),
    },
  };
}

try {
  const parsed = options(process.argv.slice(2));
  const prepared = load(parsed.prepared, "remote-prepared");
  const original = load(parsed.original, "cloud-original");
  const report = compare(prepared, original);
  const output = `${JSON.stringify(report, null, 2)}\n`;
  if (parsed.output) {
    if (!isAbsolute(parsed.output)) fail("--output must be an absolute path");
    writeFileSync(parsed.output, output, { mode: 0o600, flag: "wx" });
  }
  process.stdout.write(output);
  process.exitCode = report.equal ? 0 : 2;
} catch (error) {
  console.error(`compare-henukit-materials: ${error.message}`);
  process.exitCode = 1;
}
