#!/usr/bin/env node
/**
 * Assemble and strictly verify the GitHub-trusted Release Digest Manifest
 * (henukit-release-digest-manifest-<sha>.json, schema v1).
 *
 * Every one of the 20 canonical release services must resolve to an immutable
 * `<registry>/<namespace>/<image>@sha256:<64-hex>` reference — either freshly
 * built and pushed in this run, or inherited from the verified baseline manifest.
 */
import { existsSync, readFileSync, readdirSync, writeFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import {
  MANIFEST_SCHEMA_VERSION,
  PLAN_SCHEMA_VERSION,
  loadInventory,
} from "./detect-changed-services.mjs";

const SHA40_RE = /^[0-9a-f]{40}$/;
const SHA256_HEX_RE = /^[0-9a-f]{64}$/;
const DIGEST_RE = /^sha256:[0-9a-f]{64}$/;
const REGISTRY_RE = /^[a-z0-9][a-z0-9.-]*(?::[0-9]{1,5})?$/;
const NAMESPACE_RE = /^[a-z0-9][a-z0-9._-]{0,63}$/;

export function parseRuntimeChecksumFile(content, releaseSha) {
  const lines = content.trim().split("\n").filter(Boolean);
  if (lines.length !== 1) {
    throw new Error("Runtime checksum file must contain exactly one line");
  }
  const match = lines[0].match(/^([0-9a-f]{64})\s+\*?([A-Za-z0-9._-]+)$/);
  if (!match) {
    throw new Error("Runtime checksum file has invalid format");
  }
  const [, sha256, archive] = match;
  const expectedArchive = `henukit-runtime-${releaseSha}.tar.gz`;
  if (archive !== expectedArchive) {
    throw new Error(`Runtime checksum archive ${archive} does not match ${expectedArchive}`);
  }
  return { archive, sha256 };
}

export function assembleReleaseDigestManifest({
  inventory,
  releaseSha,
  registry,
  namespace,
  plan,
  builtRecords,
  runtime,
  createdAt = new Date().toISOString(),
}) {
  if (!SHA40_RE.test(releaseSha ?? "")) {
    throw new Error(`Invalid release SHA: ${releaseSha}`);
  }
  if (!REGISTRY_RE.test(registry ?? "")) {
    throw new Error(`Invalid ACR registry host: ${registry}`);
  }
  if (!NAMESPACE_RE.test(namespace ?? "")) {
    throw new Error(`Invalid ACR namespace: ${namespace}`);
  }
  if (!plan || plan.schema_version !== PLAN_SCHEMA_VERSION) {
    throw new Error("Incremental build plan schema is missing or invalid");
  }
  if (plan.target_sha !== releaseSha) {
    throw new Error(`Incremental build plan target_sha ${plan.target_sha} != ${releaseSha}`);
  }
  if (!runtime || !SHA256_HEX_RE.test(runtime.sha256 ?? "")) {
    throw new Error("Verified runtime SHA-256 is required");
  }
  const expectedArchive = `henukit-runtime-${releaseSha}.tar.gz`;
  if (runtime.archive !== expectedArchive) {
    throw new Error(`Runtime archive ${runtime.archive} != ${expectedArchive}`);
  }

  const changedSet = new Set(plan.changed_services ?? []);
  const reusedSet = new Set(plan.reused_services ?? []);
  const builtMap = new Map();
  for (const record of builtRecords ?? []) {
    if (!record || typeof record !== "object" || typeof record.name !== "string") {
      throw new Error("Built digest record is malformed");
    }
    if (builtMap.has(record.name)) {
      throw new Error(`Duplicate built digest record for ${record.name}`);
    }
    builtMap.set(record.name, record);
  }

  const services = {};
  for (const item of inventory) {
    const name = item.name;
    const expectedRepo = `${registry}/${namespace}/${item.image}`;
    const inChanged = changedSet.has(name);
    const inReused = reusedSet.has(name);
    if (inChanged === inReused) {
      throw new Error(
        `Service ${name} must be in exactly one of changed_services or reused_services`,
      );
    }

    if (inChanged) {
      const built = builtMap.get(name);
      if (!built) {
        throw new Error(`Missing built ACR digest record for changed service: ${name}`);
      }
      if (built.image !== item.image) {
        throw new Error(`Built record image mismatch for ${name}: ${built.image}`);
      }
      if (built.built_sha !== releaseSha) {
        throw new Error(`Built record SHA mismatch for ${name}: ${built.built_sha}`);
      }
      if (!DIGEST_RE.test(built.digest ?? "")) {
        throw new Error(`Built record digest is invalid for ${name}: ${built.digest}`);
      }
      if (built.repository !== expectedRepo) {
        throw new Error(`Built record repository mismatch for ${name}: ${built.repository}`);
      }
      const expectedRef = `${expectedRepo}@${built.digest}`;
      if (built.image_ref !== expectedRef) {
        throw new Error(`Built record image_ref mismatch for ${name}: ${built.image_ref}`);
      }
      const sourceHash = built.source_hash ?? plan.source_hashes?.[name];
      if (!SHA256_HEX_RE.test(sourceHash ?? "")) {
        throw new Error(`Built record source_hash is invalid for ${name}`);
      }
      services[name] = {
        image: item.image,
        role: item.role,
        digest: built.digest,
        image_ref: expectedRef,
        source_hash: sourceHash,
        built_sha: releaseSha,
        rebuilt: true,
      };
    } else {
      const inherited = plan.inherited?.[name];
      if (!inherited) {
        throw new Error(`Missing inherited baseline digest for reused service: ${name}`);
      }
      if (builtMap.has(name)) {
        throw new Error(`Unexpected built record for reused service: ${name}`);
      }
      if (inherited.image !== item.image) {
        throw new Error(`Inherited image mismatch for ${name}: ${inherited.image}`);
      }
      if (!DIGEST_RE.test(inherited.digest ?? "")) {
        throw new Error(`Inherited digest is invalid for ${name}: ${inherited.digest}`);
      }
      if (!SHA40_RE.test(inherited.built_sha ?? "")) {
        throw new Error(`Inherited built_sha is invalid for ${name}`);
      }
      const expectedRef = `${expectedRepo}@${inherited.digest}`;
      if (inherited.image_ref !== expectedRef) {
        throw new Error(`Inherited image_ref mismatch for ${name}: ${inherited.image_ref}`);
      }
      if (!SHA256_HEX_RE.test(inherited.source_hash ?? "")) {
        throw new Error(`Inherited source_hash is invalid for ${name}`);
      }
      services[name] = {
        image: item.image,
        role: item.role,
        digest: inherited.digest,
        image_ref: expectedRef,
        source_hash: inherited.source_hash,
        built_sha: inherited.built_sha,
        rebuilt: false,
      };
    }
  }

  for (const name of builtMap.keys()) {
    if (!Object.hasOwn(services, name)) {
      throw new Error(`Unexpected built digest record for unknown service: ${name}`);
    }
  }

  const manifest = {
    schema_version: MANIFEST_SCHEMA_VERSION,
    release_sha: releaseSha,
    baseline_sha: plan.baseline_sha ?? null,
    created_at: createdAt,
    registry,
    namespace,
    runtime: {
      archive: expectedArchive,
      sha256: runtime.sha256,
    },
    services,
  };

  verifyReleaseDigestManifest(manifest, {
    inventory,
    expectedSha: releaseSha,
    expectedRuntimeSha256: runtime.sha256,
    expectedRegistry: registry,
    expectedNamespace: namespace,
  });

  return manifest;
}

export function verifyReleaseDigestManifest(
  manifest,
  {
    inventory,
    expectedSha = "",
    expectedRuntimeSha256 = "",
    expectedRegistry = "",
    expectedNamespace = "",
  } = {},
) {
  if (!manifest || typeof manifest !== "object") {
    throw new Error("Release digest manifest must be a JSON object");
  }
  if (manifest.schema_version !== MANIFEST_SCHEMA_VERSION) {
    throw new Error(`Unsupported manifest schema_version: ${manifest.schema_version}`);
  }
  if (!SHA40_RE.test(manifest.release_sha ?? "")) {
    throw new Error("Manifest release_sha is invalid");
  }
  if (expectedSha && manifest.release_sha !== expectedSha) {
    throw new Error(`Manifest release_sha ${manifest.release_sha} != expected ${expectedSha}`);
  }
  if (manifest.baseline_sha !== null && !SHA40_RE.test(manifest.baseline_sha ?? "")) {
    throw new Error("Manifest baseline_sha must be null or a 40-char lowercase SHA");
  }
  if (!REGISTRY_RE.test(manifest.registry ?? "")) {
    throw new Error(`Manifest registry is invalid: ${manifest.registry}`);
  }
  if (!NAMESPACE_RE.test(manifest.namespace ?? "")) {
    throw new Error(`Manifest namespace is invalid: ${manifest.namespace}`);
  }
  if (expectedRegistry && manifest.registry !== expectedRegistry) {
    throw new Error(`Manifest registry ${manifest.registry} != expected ${expectedRegistry}`);
  }
  if (expectedNamespace && manifest.namespace !== expectedNamespace) {
    throw new Error(`Manifest namespace ${manifest.namespace} != expected ${expectedNamespace}`);
  }
  if (!manifest.runtime || typeof manifest.runtime !== "object") {
    throw new Error("Manifest runtime section is missing");
  }
  const expectedArchive = `henukit-runtime-${manifest.release_sha}.tar.gz`;
  if (manifest.runtime.archive !== expectedArchive) {
    throw new Error(`Manifest runtime archive ${manifest.runtime.archive} != ${expectedArchive}`);
  }
  if (!SHA256_HEX_RE.test(manifest.runtime.sha256 ?? "")) {
    throw new Error("Manifest runtime sha256 is invalid");
  }
  if (expectedRuntimeSha256 && manifest.runtime.sha256 !== expectedRuntimeSha256) {
    throw new Error("Manifest runtime sha256 does not match verified runtime tarball");
  }
  if (!manifest.services || typeof manifest.services !== "object") {
    throw new Error("Manifest services map is missing");
  }

  const expectedNames = new Set(inventory.map((item) => item.name));
  const actualNames = Object.keys(manifest.services);
  if (actualNames.length !== expectedNames.size) {
    throw new Error(
      `Manifest services count (${actualNames.length}) != canonical inventory (${expectedNames.size})`,
    );
  }
  for (const item of inventory) {
    const entry = manifest.services[item.name];
    if (!entry || typeof entry !== "object") {
      throw new Error(`Manifest is missing service: ${item.name}`);
    }
    if (entry.image !== item.image || entry.role !== item.role) {
      throw new Error(`Manifest metadata mismatch for service ${item.name}`);
    }
    const expectedRepo = `${manifest.registry}/${manifest.namespace}/${item.image}`;
    if (!DIGEST_RE.test(entry.digest ?? "")) {
      throw new Error(`Manifest digest is invalid for ${item.name}: ${entry.digest}`);
    }
    if (entry.image_ref !== `${expectedRepo}@${entry.digest}`) {
      throw new Error(`Manifest image_ref mismatch for ${item.name}: ${entry.image_ref}`);
    }
    if (!SHA256_HEX_RE.test(entry.source_hash ?? "")) {
      throw new Error(`Manifest source_hash is invalid for ${item.name}`);
    }
    if (!SHA40_RE.test(entry.built_sha ?? "")) {
      throw new Error(`Manifest built_sha is invalid for ${item.name}`);
    }
    if (typeof entry.rebuilt !== "boolean") {
      throw new Error(`Manifest rebuilt flag must be boolean for ${item.name}`);
    }
  }
  return true;
}

function loadBuiltRecords(builtDir) {
  if (!builtDir || !existsSync(builtDir)) return [];
  const records = [];
  const walk = (dir) => {
    for (const entry of readdirSync(dir, { withFileTypes: true })) {
      const fullPath = join(dir, entry.name);
      if (entry.isDirectory()) {
        walk(fullPath);
      } else if (entry.isFile() && entry.name.endsWith(".digest.json")) {
        records.push(JSON.parse(readFileSync(fullPath, "utf8")));
      }
    }
  };
  walk(builtDir);
  return records;
}

function parseCliArgs(argv) {
  const args = {
    verifyPath: "",
    sha: "",
    registry: "",
    namespace: "",
    planPath: "",
    builtDir: "",
    runtimeSha256File: "",
    runtimeSha256: "",
    inventoryScript: "",
    outputPath: "",
  };
  for (let i = 0; i < argv.length; i += 1) {
    const flag = argv[i];
    const next = () => {
      if (i + 1 >= argv.length) throw new Error(`Missing value for ${flag}`);
      i += 1;
      return argv[i];
    };
    switch (flag) {
      case "--verify":
        args.verifyPath = next();
        break;
      case "--sha":
        args.sha = next();
        break;
      case "--registry":
        args.registry = next();
        break;
      case "--namespace":
        args.namespace = next();
        break;
      case "--plan":
        args.planPath = next();
        break;
      case "--built-dir":
        args.builtDir = next();
        break;
      case "--runtime-sha256-file":
        args.runtimeSha256File = next();
        break;
      case "--runtime-sha256":
        args.runtimeSha256 = next();
        break;
      case "--inventory":
        args.inventoryScript = next();
        break;
      case "--output":
        args.outputPath = next();
        break;
      default:
        throw new Error(`Unknown option: ${flag}`);
    }
  }
  return args;
}

function runCli() {
  const scriptDir = dirname(fileURLToPath(import.meta.url));
  const args = parseCliArgs(process.argv.slice(2));
  const inventoryScript = args.inventoryScript || resolve(scriptDir, "henukit-release-images.sh");
  const inventory = loadInventory(inventoryScript);

  if (args.verifyPath) {
    const manifest = JSON.parse(readFileSync(args.verifyPath, "utf8"));
    verifyReleaseDigestManifest(manifest, {
      inventory,
      expectedSha: args.sha,
      expectedRuntimeSha256: args.runtimeSha256,
      expectedRegistry: args.registry,
      expectedNamespace: args.namespace,
    });
    return;
  }

  const plan = JSON.parse(readFileSync(args.planPath, "utf8"));
  const runtime = args.runtimeSha256File
    ? parseRuntimeChecksumFile(readFileSync(args.runtimeSha256File, "utf8"), args.sha)
    : { archive: `henukit-runtime-${args.sha}.tar.gz`, sha256: args.runtimeSha256 };
  const builtRecords = loadBuiltRecords(args.builtDir);

  const manifest = assembleReleaseDigestManifest({
    inventory,
    releaseSha: args.sha,
    registry: args.registry,
    namespace: args.namespace,
    plan,
    builtRecords,
    runtime,
  });

  const serialized = `${JSON.stringify(manifest)}\n`;
  if (args.outputPath) {
    writeFileSync(args.outputPath, serialized, { mode: 0o444 });
  } else {
    process.stdout.write(serialized);
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  try {
    runCli();
  } catch (error) {
    process.stderr.write(`build-release-digest-manifest: ${error.message}\n`);
    process.exit(1);
  }
}
