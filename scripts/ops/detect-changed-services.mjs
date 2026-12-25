#!/usr/bin/env node
/**
 * Exact dependency-mapped incremental build planner for all 20 HENU Kit release images.
 *
 * Fail-closed guarantees:
 * - Every service declared in scripts/ops/henukit-release-images.sh must have an explicit
 *   dependency rule here (unknown services fail closed instead of silently skipping).
 * - When --full-rebuild is true, or no valid baseline digest manifest is available, or
 *   registry/namespace changed, or git diff cannot be computed, every service is rebuilt.
 * - Even when path-diffing says a service did not change, its deterministic source_hash
 *   (inventory build metadata + git tree object hashes for all watched paths) is compared
 *   against the baseline manifest; any drift or missing/invalid @sha256: digest forces a rebuild.
 */
import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { appendFileSync, existsSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";

export const PLAN_SCHEMA_VERSION = "henukit-incremental-build-plan-v1";
export const MANIFEST_SCHEMA_VERSION = "henukit-release-digest-manifest-v1";

const SHA40_RE = /^[0-9a-f]{40}$/;
const SHA256_HEX_RE = /^[0-9a-f]{64}$/;
const DIGEST_RE = /^sha256:[0-9a-f]{64}$/;

/**
 * Shared JS/pnpm workspace inputs copied by both apps/portal/Dockerfile and
 * apps/console/Dockerfile (both build with context ".").
 */
export const JS_WORKSPACE_SHARED_FILES = Object.freeze([
  "package.json",
  "pnpm-lock.yaml",
  "pnpm-workspace.yaml",
  ".dockerignore",
  "apps/console/package.json",
  "apps/portal/package.json",
  "apps/web/package.json",
  "apps/study-legacy-admin/package.json",
  "products/quizcraft/web-app/package.json",
  "scripts/tests/oauth-continuation-e2e/package.json",
]);

export const JS_WORKSPACE_SHARED_PREFIXES = Object.freeze([
  "packages/",
]);

/**
 * Complete zero-omission dependency map for all 20 services in henukit-release-images.sh.
 * Each entry lists every repository path prefix and exact file that can affect that image's
 * Docker build context or outputs.
 */
export const SERVICE_DEPENDENCY_RULES = Object.freeze({
  console: Object.freeze({
    prefixes: Object.freeze(["apps/console/", ...JS_WORKSPACE_SHARED_PREFIXES]),
    files: JS_WORKSPACE_SHARED_FILES,
  }),
  "console-gateway": Object.freeze({
    prefixes: Object.freeze(["services/console-gateway/"]),
    files: Object.freeze([]),
  }),
  "platform-core": Object.freeze({
    prefixes: Object.freeze(["services/platform-core/"]),
    files: Object.freeze([]),
  }),
  "platform-mail-worker": Object.freeze({
    prefixes: Object.freeze(["services/platform-core/"]),
    files: Object.freeze([]),
  }),
  "platform-smtp-provider": Object.freeze({
    prefixes: Object.freeze(["services/platform-core/"]),
    files: Object.freeze([]),
  }),
  portal: Object.freeze({
    prefixes: Object.freeze(["apps/portal/", ...JS_WORKSPACE_SHARED_PREFIXES]),
    files: JS_WORKSPACE_SHARED_FILES,
  }),
  "portal-summary": Object.freeze({
    prefixes: Object.freeze(["services/portal-summary/"]),
    files: Object.freeze([]),
  }),
  "portal-api": Object.freeze({
    prefixes: Object.freeze(["services/portal-api/"]),
    files: Object.freeze([]),
  }),
  "account-portfolio": Object.freeze({
    prefixes: Object.freeze(["services/account-portfolio/"]),
    files: Object.freeze([]),
  }),
  notice: Object.freeze({
    prefixes: Object.freeze(["services/notice/"]),
    files: Object.freeze([]),
  }),
  "notice-worker": Object.freeze({
    prefixes: Object.freeze(["services/notice/"]),
    files: Object.freeze([]),
  }),
  food: Object.freeze({
    prefixes: Object.freeze(["services/food/"]),
    files: Object.freeze([]),
  }),
  "food-mcp": Object.freeze({
    prefixes: Object.freeze(["services/food-mcp/"]),
    files: Object.freeze([]),
  }),
  library: Object.freeze({
    prefixes: Object.freeze(["services/library/"]),
    files: Object.freeze([]),
  }),
  "library-mcp": Object.freeze({
    prefixes: Object.freeze(["services/library-mcp/"]),
    files: Object.freeze([]),
  }),
  "career-opportunities": Object.freeze({
    prefixes: Object.freeze(["services/career-opportunities/"]),
    files: Object.freeze([]),
  }),
  "getwork-mcp": Object.freeze({
    prefixes: Object.freeze(["services/getwork-mcp/"]),
    files: Object.freeze([]),
  }),
  "career-mcp": Object.freeze({
    prefixes: Object.freeze(["services/career-mcp/"]),
    files: Object.freeze([]),
  }),
  "portal-gateway": Object.freeze({
    prefixes: Object.freeze(["services/portal-gateway/"]),
    files: Object.freeze([]),
  }),
  quizcraft: Object.freeze({
    prefixes: Object.freeze(["products/quizcraft/go-service/"]),
    files: Object.freeze([]),
  }),
});

/**
 * Files whose modification affects inventory/build definitions globally when
 * fine-grained git source-hash comparison is unavailable.
 */
export const GLOBAL_INVENTORY_FILES = Object.freeze([
  "scripts/ops/henukit-release-images.sh",
]);

export function loadInventory(inventoryScriptPath) {
  const matrixRaw = execFileSync(inventoryScriptPath, ["--github-matrix"], {
    encoding: "utf8",
  });
  const recordsRaw = execFileSync(inventoryScriptPath, ["--records"], {
    encoding: "utf8",
  });
  const matrixItems = JSON.parse(matrixRaw).include;
  const roleByName = new Map();
  const serviceByName = new Map();
  for (const line of recordsRaw.trim().split("\n")) {
    if (!line) continue;
    const [name, image, service, role] = line.split("\t");
    roleByName.set(name, role);
    serviceByName.set(name, service);
  }
  return matrixItems.map((item) => ({
    ...item,
    service: serviceByName.get(item.name) ?? item.name,
    role: roleByName.get(item.name) ?? "conditional",
  }));
}

export function validateDependencyCoverage(inventory) {
  const inventoryNames = new Set(inventory.map((item) => item.name));
  const ruleNames = new Set(Object.keys(SERVICE_DEPENDENCY_RULES));
  const missingRules = [...inventoryNames].filter((name) => !ruleNames.has(name));
  const extraRules = [...ruleNames].filter((name) => !inventoryNames.has(name));
  if (missingRules.length > 0) {
    throw new Error(
      `Dependency map is missing canonical inventory service(s): ${missingRules.join(", ")}`,
    );
  }
  if (extraRules.length > 0) {
    throw new Error(
      `Dependency map contains unknown service(s) not in canonical inventory: ${extraRules.join(", ")}`,
    );
  }
  for (const item of inventory) {
    const rule = SERVICE_DEPENDENCY_RULES[item.name];
    if (!rule.prefixes.length && !rule.files.length) {
      throw new Error(`Dependency rule for ${item.name} has no watched paths`);
    }
    const normalizedDockerfile = normalizeRepoPath(item.dockerfile);
    if (!pathMatchesRule(normalizedDockerfile, rule)) {
      throw new Error(
        `Dependency rule for ${item.name} does not cover its Dockerfile (${normalizedDockerfile})`,
      );
    }
    if (item.context !== ".") {
      const contextPrefix = `${normalizeRepoPath(item.context).replace(/\/+$/, "")}/`;
      if (!rule.prefixes.includes(contextPrefix)) {
        throw new Error(
          `Dependency rule for ${item.name} does not cover its build context (${contextPrefix})`,
        );
      }
    }
  }
}

export function normalizeRepoPath(rawPath) {
  return String(rawPath ?? "")
    .replaceAll("\\", "/")
    .replace(/^\.\//, "")
    .replace(/^\/+/, "")
    .trim();
}

export function pathMatchesRule(filePath, rule) {
  const normalized = normalizeRepoPath(filePath);
  if (!normalized) return false;
  if (rule.files.includes(normalized)) return true;
  for (const prefix of rule.prefixes) {
    if (normalized.startsWith(prefix)) return true;
  }
  return false;
}

export function affectedServicesForFiles(changedFiles, inventory, { trustSourceHashes = false } = {}) {
  const affected = new Set();
  const reasons = new Map();
  const mark = (name, reason) => {
    affected.add(name);
    if (!reasons.has(name)) reasons.set(name, []);
    const list = reasons.get(name);
    if (!list.includes(reason)) list.push(reason);
  };

  for (const raw of changedFiles) {
    const file = normalizeRepoPath(raw);
    if (!file) continue;
    if (!trustSourceHashes && GLOBAL_INVENTORY_FILES.includes(file)) {
      for (const item of inventory) {
        mark(item.name, `global:${file}`);
      }
      continue;
    }
    for (const item of inventory) {
      const rule = SERVICE_DEPENDENCY_RULES[item.name];
      if (pathMatchesRule(file, rule)) {
        mark(item.name, `path:${file}`);
      }
    }
  }
  return { affected, reasons };
}

export function readGitTreeEntries(repoRoot, sha) {
  const raw = execFileSync("git", ["-C", repoRoot, "ls-tree", "-r", "-z", sha], {
    encoding: "utf8",
    maxBuffer: 64 * 1024 * 1024,
  });
  const entries = [];
  for (const record of raw.split("\0")) {
    if (!record) continue;
    const tabIdx = record.indexOf("\t");
    if (tabIdx < 0) continue;
    const meta = record.slice(0, tabIdx);
    const path = record.slice(tabIdx + 1);
    const parts = meta.split(" ");
    const mode = parts[0];
    const objectHash = parts[2];
    entries.push({ mode, objectHash, path });
  }
  entries.sort((a, b) => (a.path < b.path ? -1 : a.path > b.path ? 1 : 0));
  return entries;
}

export function computeServiceSourceHashes(inventory, treeEntries) {
  const hashes = {};
  for (const item of inventory) {
    const rule = SERVICE_DEPENDENCY_RULES[item.name];
    const hasher = createHash("sha256");
    hasher.update(
      JSON.stringify({
        name: item.name,
        image: item.image,
        service: item.service,
        role: item.role,
        context: item.context,
        dockerfile: item.dockerfile,
        build_args: item.build_args,
      }),
    );
    hasher.update("\n");
    if (Array.isArray(treeEntries)) {
      for (const entry of treeEntries) {
        if (pathMatchesRule(entry.path, rule)) {
          hasher.update(`${entry.mode} ${entry.objectHash} ${entry.path}\n`);
        }
      }
    }
    hashes[item.name] = hasher.digest("hex");
  }
  return hashes;
}

export function validateBaselineManifest(manifest, { registry = "", namespace = "" } = {}) {
  if (!manifest || typeof manifest !== "object") {
    return { valid: false, reason: "baseline_manifest_unreadable" };
  }
  if (manifest.schema_version !== MANIFEST_SCHEMA_VERSION) {
    return { valid: false, reason: "baseline_schema_mismatch" };
  }
  if (!SHA40_RE.test(manifest.release_sha ?? "")) {
    return { valid: false, reason: "baseline_invalid_release_sha" };
  }
  if (typeof manifest.registry !== "string" || !manifest.registry) {
    return { valid: false, reason: "baseline_missing_registry" };
  }
  if (typeof manifest.namespace !== "string" || !manifest.namespace) {
    return { valid: false, reason: "baseline_missing_namespace" };
  }
  if (registry && manifest.registry !== registry) {
    return { valid: false, reason: "registry_changed" };
  }
  if (namespace && manifest.namespace !== namespace) {
    return { valid: false, reason: "namespace_changed" };
  }
  if (!manifest.services || typeof manifest.services !== "object") {
    return { valid: false, reason: "baseline_missing_services" };
  }
  return { valid: true, reason: "ok" };
}

function isValidBaselineServiceEntry(entry, item, registry, namespace) {
  if (!entry || typeof entry !== "object") return false;
  if (entry.image !== item.image) return false;
  if (!DIGEST_RE.test(entry.digest ?? "")) return false;
  if (!SHA40_RE.test(entry.built_sha ?? "")) return false;
  if (!SHA256_HEX_RE.test(entry.source_hash ?? "")) return false;
  const expectedRepo = `${registry}/${namespace}/${item.image}`;
  if (entry.image_ref !== `${expectedRepo}@${entry.digest}`) return false;
  return true;
}

export function planIncrementalBuild({
  inventory,
  targetSha,
  baselineManifest = null,
  changedFiles = null,
  treeEntries = null,
  fullRebuild = false,
  registry = "",
  namespace = "",
}) {
  validateDependencyCoverage(inventory);
  if (!SHA40_RE.test(targetSha ?? "")) {
    throw new Error(`Invalid target SHA: ${targetSha}`);
  }

  const sourceHashes = computeServiceSourceHashes(inventory, treeEntries);
  const allNames = inventory.map((item) => item.name);

  const buildAll = (reason) => ({
    schema_version: PLAN_SCHEMA_VERSION,
    target_sha: targetSha,
    baseline_sha: null,
    full_rebuild: true,
    reason,
    changed_services: allNames,
    reused_services: [],
    reasons: Object.fromEntries(allNames.map((name) => [name, [reason]])),
    source_hashes: sourceHashes,
    matrix: {
      include: inventory.map((item) => ({
        name: item.name,
        image: item.image,
        service: item.service,
        role: item.role,
        context: item.context,
        dockerfile: item.dockerfile,
        build_args: item.build_args,
        source_hash: sourceHashes[item.name],
      })),
    },
    inherited: {},
  });

  if (fullRebuild) {
    return buildAll("full_rebuild_requested");
  }

  if (!baselineManifest) {
    return buildAll("no_baseline_manifest");
  }

  const baselineCheck = validateBaselineManifest(baselineManifest, { registry, namespace });
  if (!baselineCheck.valid) {
    return buildAll(baselineCheck.reason);
  }

  if (!Array.isArray(changedFiles)) {
    return buildAll("changed_files_unavailable");
  }

  const effectiveRegistry = registry || baselineManifest.registry;
  const effectiveNamespace = namespace || baselineManifest.namespace;
  const hasTreeHashes = Array.isArray(treeEntries);

  const { affected, reasons } = affectedServicesForFiles(changedFiles, inventory, {
    trustSourceHashes: hasTreeHashes,
  });

  const changedServices = [];
  const reusedServices = [];
  const inherited = {};
  const finalReasons = {};

  for (const item of inventory) {
    const name = item.name;
    const baseEntry = baselineManifest.services[name];
    const svcReasons = [...(reasons.get(name) ?? [])];

    if (!isValidBaselineServiceEntry(baseEntry, item, effectiveRegistry, effectiveNamespace)) {
      affected.add(name);
      svcReasons.push("baseline_entry_missing_or_invalid");
    } else if (hasTreeHashes && baseEntry.source_hash !== sourceHashes[name]) {
      affected.add(name);
      svcReasons.push("source_hash_changed");
    }

    if (affected.has(name)) {
      changedServices.push(name);
      finalReasons[name] = svcReasons;
    } else {
      reusedServices.push(name);
      inherited[name] = {
        image: item.image,
        role: item.role,
        digest: baseEntry.digest,
        image_ref: baseEntry.image_ref,
        source_hash: hasTreeHashes ? sourceHashes[name] : baseEntry.source_hash,
        built_sha: baseEntry.built_sha,
        rebuilt: false,
      };
    }
  }

  const changedSet = new Set(changedServices);
  return {
    schema_version: PLAN_SCHEMA_VERSION,
    target_sha: targetSha,
    baseline_sha: baselineManifest.release_sha,
    full_rebuild: false,
    reason: changedServices.length === 0 ? "no_service_changes" : "incremental_diff",
    changed_services: changedServices,
    reused_services: reusedServices,
    reasons: finalReasons,
    source_hashes: sourceHashes,
    matrix: {
      include: inventory
        .filter((item) => changedSet.has(item.name))
        .map((item) => ({
          name: item.name,
          image: item.image,
          service: item.service,
          role: item.role,
          context: item.context,
          dockerfile: item.dockerfile,
          build_args: item.build_args,
          source_hash: sourceHashes[item.name],
        })),
    },
    inherited,
  };
}

function parseCliArgs(argv) {
  const args = {
    targetSha: "",
    baselineManifestPath: "",
    changedFilesPath: "",
    changedFilesCsv: "",
    fullRebuild: false,
    registry: "",
    namespace: "",
    repoRoot: "",
    inventoryScript: "",
    outputPath: "",
    githubOutputPath: "",
  };
  for (let i = 0; i < argv.length; i += 1) {
    const flag = argv[i];
    const next = () => {
      if (i + 1 >= argv.length) throw new Error(`Missing value for ${flag}`);
      i += 1;
      return argv[i];
    };
    switch (flag) {
      case "--target-sha":
        args.targetSha = next();
        break;
      case "--baseline-manifest":
        args.baselineManifestPath = next();
        break;
      case "--changed-files-file":
        args.changedFilesPath = next();
        break;
      case "--changed-files":
        args.changedFilesCsv = next();
        break;
      case "--full-rebuild": {
        const val = next().toLowerCase();
        if (val !== "true" && val !== "false" && val !== "1" && val !== "0") {
          throw new Error(`Invalid --full-rebuild value: ${val}`);
        }
        args.fullRebuild = val === "true" || val === "1";
        break;
      }
      case "--registry":
        args.registry = next();
        break;
      case "--namespace":
        args.namespace = next();
        break;
      case "--repo-root":
        args.repoRoot = next();
        break;
      case "--inventory":
        args.inventoryScript = next();
        break;
      case "--output":
        args.outputPath = next();
        break;
      case "--github-output":
        args.githubOutputPath = next();
        break;
      default:
        throw new Error(`Unknown option: ${flag}`);
    }
  }
  return args;
}

function readGitDiffFiles(repoRoot, baselineSha, targetSha) {
  try {
    const out = execFileSync(
      "git",
      ["-C", repoRoot, "diff", "--name-only", `${baselineSha}..${targetSha}`],
      { encoding: "utf8", stdio: ["ignore", "pipe", "pipe"] },
    );
    return out
      .split("\n")
      .map((line) => line.trim())
      .filter(Boolean);
  } catch {
    return null;
  }
}

function writeGitHubOutput(outputPath, plan) {
  const lines = [
    `changed_matrix=${JSON.stringify(plan.matrix)}`,
    `has_changes=${plan.changed_services.length > 0 ? "true" : "false"}`,
    `changed_count=${plan.changed_services.length}`,
    `reused_count=${plan.reused_services.length}`,
    `changed_services=${plan.changed_services.join(",")}`,
    `reused_services=${plan.reused_services.join(",")}`,
    `full_rebuild=${plan.full_rebuild ? "true" : "false"}`,
    `reason=${plan.reason}`,
    `baseline_sha=${plan.baseline_sha ?? ""}`,
  ];
  appendFileSync(outputPath, `${lines.join("\n")}\n`, "utf8");
}

function runCli() {
  const scriptDir = dirname(fileURLToPath(import.meta.url));
  const args = parseCliArgs(process.argv.slice(2));
  const repoRoot = args.repoRoot || resolve(scriptDir, "../..");
  const inventoryScript = args.inventoryScript || resolve(scriptDir, "henukit-release-images.sh");
  const inventory = loadInventory(inventoryScript);

  let baselineManifest = null;
  if (args.baselineManifestPath && existsSync(args.baselineManifestPath)) {
    try {
      baselineManifest = JSON.parse(readFileSync(args.baselineManifestPath, "utf8"));
    } catch {
      baselineManifest = null;
    }
  }

  let changedFiles = null;
  let treeEntries = null;
  if (args.changedFilesPath) {
    changedFiles = readFileSync(args.changedFilesPath, "utf8")
      .split("\n")
      .map((line) => line.trim())
      .filter(Boolean);
  } else if (args.changedFilesCsv !== "") {
    changedFiles = args.changedFilesCsv
      .split(",")
      .map((item) => item.trim())
      .filter(Boolean);
  } else if (baselineManifest && SHA40_RE.test(baselineManifest.release_sha ?? "")) {
    changedFiles = readGitDiffFiles(repoRoot, baselineManifest.release_sha, args.targetSha);
  }

  if (!args.changedFilesPath && args.changedFilesCsv === "") {
    try {
      treeEntries = readGitTreeEntries(repoRoot, args.targetSha);
    } catch {
      treeEntries = null;
    }
  }

  const plan = planIncrementalBuild({
    inventory,
    targetSha: args.targetSha,
    baselineManifest,
    changedFiles,
    treeEntries,
    fullRebuild: args.fullRebuild,
    registry: args.registry,
    namespace: args.namespace,
  });

  const serialized = `${JSON.stringify(plan, null, 2)}\n`;
  if (args.outputPath) {
    writeFileSync(args.outputPath, serialized, { mode: 0o600 });
  } else {
    process.stdout.write(serialized);
  }
  if (args.githubOutputPath) {
    writeGitHubOutput(args.githubOutputPath, plan);
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  try {
    runCli();
  } catch (error) {
    process.stderr.write(`detect-changed-services: ${error.message}\n`);
    process.exit(1);
  }
}
