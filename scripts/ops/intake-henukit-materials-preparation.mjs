#!/usr/bin/env node
/**
 * Controlled intake bridge for experimental remote materials preparation evidence.
 *
 * The experimental remote preparation path is disabled by default. Even when
 * explicitly enabled for an approved isolated sample, this command never reads
 * an untrusted candidate directory, never modifies served files or databases,
 * and never grants publication authority. Formal sealing must still pull the
 * fixed source repository, ref, and exact SHA independently on the cloud host.
 */

import { spawnSync } from "node:child_process";
import { createHash, randomBytes } from "node:crypto";
import { lstatSync, readFileSync, writeFileSync } from "node:fs";
import { isAbsolute, join, posix, resolve, sep } from "node:path";

const MAX_METADATA_BYTES = 4 * 1024 * 1024;
const MAX_REVIEWED_MATERIALS = 1000;
const MAX_RECEIPT_TTL_MS = 30 * 60 * 1000;
const ALNUM = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789";

const DELIVERY_PATTERN = /^[A-Za-z0-9][A-Za-z0-9-]{0,127}$/;
const REPO_PATTERN = /^[A-Za-z0-9._-]+\/[A-Za-z0-9._-]+$/;
const REF_PATTERN = /^refs\/heads\/[A-Za-z0-9._/-]+$/;
const SHA_PATTERN = /^[a-f0-9]{40}$/;
const HASH_PATTERN = /^[a-f0-9]{64}$/;
const LOCATOR_PATTERN = /^\.attempt\.[A-Za-z0-9]{10}$/;
const NODE_PATTERN = /^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/;

const PUBLISHABLE_TYPES = new Set(["handout", "exam", "slides", "exercise", "answer", "note", "textbook"]);
const PUBLISHABLE_PRIVACIES = new Set(["public", "private"]);
const APPROVED_TEXTBOOK_LICENSES = new Set(["approved", "authorized-redistribution"]);

const RECEIPT_KEYS = new Set([
  "version",
  "kind",
  "delivery_id",
  "routing_generation",
  "node_id",
  "attempt_locator",
  "status",
  "issued_at",
  "expires_at",
  "evidence_sha256",
  "evidence",
]);
const EVIDENCE_KEYS = new Set(["version", "kind", "source", "pull", "assets"]);
const SOURCE_KEYS = new Set(["repository", "ref", "sha", "manifest_sha256"]);
const PULL_KEYS = new Set(["authority", "independent", "validation", "network_bytes", "temp_disk_bytes"]);
const ASSET_KEYS = new Set(["publicPath", "bytes", "sha256", "material_type", "privacy", "textbook_license"]);

function fail(message) {
  throw new Error(message);
}

function digest(bytes) {
  return createHash("sha256").update(bytes).digest("hex");
}

function usage() {
  console.error(`usage: intake-henukit-materials-preparation.mjs \\
  --mode <intake|auto> \\
  --repository <owner/name> \\
  --ref <refs/heads/name> \\
  --sha <40-lowercase-hex> \\
  --delivery <github-delivery-id> \\
  --expected-manifest-sha256 <64-lowercase-hex> \\
  --approved-samples <comma-separated-shas> \\
  --approved-nodes <comma-separated-node-ids> \\
  --routing-generation <positive-integer> \\
  [--receipt <absolute-path>] \\
  [--comparison <absolute-path>] \\
  [--enable-experimental-remote-prep] \\
  [--now <iso-8601-timestamp>] \\
  [--cloud-prepare-script <absolute-path>] \\
  [--source-repository <git-source>] \\
  [--candidate-dir <new-absolute-directory>] \\
  [--public-root <absolute-path>] \\
  [--audit-output <new-absolute-file>]`);
}

function parseOptions(argv) {
  const options = {
    mode: "intake",
    repository: "",
    ref: "",
    sha: "",
    delivery: "",
    expectedManifestSha256: "",
    approvedSamples: "",
    approvedNodes: "",
    routingGeneration: "",
    receipt: "",
    comparison: "",
    enableExperimentalRemotePrep: false,
    now: "",
    cloudPrepareScript: "",
    sourceRepository: "",
    candidateDir: "",
    publicRoot: "",
    auditOutput: "",
  };
  const valueFlags = new Map([
    ["--mode", "mode"],
    ["--repository", "repository"],
    ["--ref", "ref"],
    ["--sha", "sha"],
    ["--delivery", "delivery"],
    ["--expected-manifest-sha256", "expectedManifestSha256"],
    ["--approved-samples", "approvedSamples"],
    ["--approved-nodes", "approvedNodes"],
    ["--routing-generation", "routingGeneration"],
    ["--receipt", "receipt"],
    ["--comparison", "comparison"],
    ["--now", "now"],
    ["--cloud-prepare-script", "cloudPrepareScript"],
    ["--source-repository", "sourceRepository"],
    ["--candidate-dir", "candidateDir"],
    ["--public-root", "publicRoot"],
    ["--audit-output", "auditOutput"],
  ]);
  const seen = new Set();

  for (let index = 0; index < argv.length; index += 1) {
    const arg = argv[index];
    if (arg === "--help" || arg === "-h") {
      usage();
      process.exit(0);
    }
    if (arg === "--admin-request") {
      fail("administrative recovery requests must use the cloud original path");
    }
    if (arg === "--enable-experimental-remote-prep") {
      if (seen.has(arg)) fail(`duplicate option: ${arg}`);
      seen.add(arg);
      options.enableExperimentalRemotePrep = true;
      continue;
    }
    const field = valueFlags.get(arg);
    if (!field) fail(`unknown option: ${arg}`);
    if (seen.has(arg)) fail(`duplicate option: ${arg}`);
    const value = argv[index + 1];
    if (!value || value.startsWith("--")) fail(`missing value for ${arg}`);
    seen.add(arg);
    options[field] = value;
    index += 1;
  }

  return options;
}

function parseList(raw, validator, label) {
  const values = raw
    .split(",")
    .map((entry) => entry.trim())
    .filter(Boolean);
  if (values.length === 0) fail(`${label} must name at least one approved entry`);
  const set = new Set();
  for (const value of values) {
    if (!validator(value)) fail(`${label} contains an invalid entry: ${value}`);
    set.add(value);
  }
  return set;
}

function assertNonRootAbsolute(path, label) {
  if (!path || !isAbsolute(path) || resolve(path) === sep || path.includes("\0")) {
    fail(`${label} must be a non-root absolute path`);
  }
}

function validateOptions(options) {
  if (!["intake", "auto"].includes(options.mode)) fail("--mode must be intake or auto");
  if (!REPO_PATTERN.test(options.repository)) fail("--repository must be in owner/name form");
  if (!REF_PATTERN.test(options.ref) || options.ref === "refs/heads/" || options.ref.includes("..") || options.ref.includes("//")) {
    fail("--ref must be a full, safe refs/heads/... branch ref");
  }
  if (!SHA_PATTERN.test(options.sha)) fail("--sha must be a lowercase 40-character Git SHA");
  if (!DELIVERY_PATTERN.test(options.delivery)) fail("--delivery must be a real accepted delivery ID");
  if (!HASH_PATTERN.test(options.expectedManifestSha256)) fail("--expected-manifest-sha256 must be a lowercase 64-character SHA-256");

  const generation = Number(options.routingGeneration);
  if (!/^[1-9][0-9]*$/.test(options.routingGeneration) || !Number.isSafeInteger(generation) || generation < 1) {
    fail("--routing-generation must be a positive safe integer");
  }
  options.routingGeneration = generation;

  options.approvedSampleSet = parseList(options.approvedSamples, (v) => SHA_PATTERN.test(v), "--approved-samples");
  options.approvedNodeSet = parseList(options.approvedNodes, (v) => NODE_PATTERN.test(v), "--approved-nodes");

  const nowMs = options.now ? Date.parse(options.now) : Date.now();
  if (!Number.isFinite(nowMs)) fail("--now must be a valid ISO-8601 timestamp");
  options.nowMs = nowMs;

  if (options.receipt) assertNonRootAbsolute(options.receipt, "--receipt");
  if (options.comparison) assertNonRootAbsolute(options.comparison, "--comparison");
  if (options.cloudPrepareScript) assertNonRootAbsolute(options.cloudPrepareScript, "--cloud-prepare-script");
  if (options.candidateDir) assertNonRootAbsolute(options.candidateDir, "--candidate-dir");
  if (options.publicRoot) assertNonRootAbsolute(options.publicRoot, "--public-root");
  if (options.auditOutput) assertNonRootAbsolute(options.auditOutput, "--audit-output");
}

function assertNoPendingActivationRecovery(publicRoot) {
  if (!publicRoot) return;
  for (const marker of [".maintenance", "activation-journal.json"]) {
    const markerPath = join(publicRoot, marker);
    try {
      lstatSync(markerPath);
      fail(
        `activation maintenance fence or recovery journal is pending (${marker}); retain fence and journal and recover the recorded release with the original activation runbook`,
      );
    } catch (error) {
      if (error?.code === "ENOENT") continue;
      throw error;
    }
  }
}

function assertAllowedKeys(object, allowed, label) {
  if (!object || typeof object !== "object" || Array.isArray(object)) {
    fail(`${label} must be a JSON object`);
  }
  for (const key of Object.keys(object)) {
    if (!allowed.has(key)) {
      fail(`${label} contains an unsupported field: ${key}`);
    }
  }
}

function readBoundedJSON(path, label) {
  let metadata;
  try {
    metadata = lstatSync(path);
  } catch (error) {
    if (error?.code === "ENOENT") return null;
    throw error;
  }
  if (metadata.isSymbolicLink() || !metadata.isFile()) fail(`${label} must be a regular non-symlink file`);
  if ((metadata.mode & 0o022) !== 0) fail(`${label} must not be writable by group or other`);
  if (metadata.size > MAX_METADATA_BYTES) fail(`${label} exceeds its maximum metadata size`);
  try {
    return JSON.parse(readFileSync(path, "utf8"));
  } catch (error) {
    fail(`${label} is not valid JSON: ${error.message}`);
  }
}

function safeFileName(value) {
  return (
    typeof value === "string" &&
    value.length > 0 &&
    Buffer.byteLength(value, "utf8") <= 255 &&
    value.trim() === value &&
    value !== "." &&
    value !== ".." &&
    !value.startsWith(".") &&
    !/[,:?*<>|"\\/]/u.test(value) &&
    !/(副本|final_final|未命名|新建文件|^~\$|\.tmp$|\.crdownload$|\.download$)/iu.test(value) &&
    !/[\u0000-\u001f\u007f]/u.test(value)
  );
}

function validatePublicPath(value) {
  if (
    typeof value !== "string" ||
    !value ||
    Buffer.byteLength(value, "utf8") > 1023 ||
    value.includes("\\") ||
    value.includes("\0") ||
    posix.isAbsolute(value) ||
    /[\u0000-\u001f\u007f]/u.test(value)
  ) {
    fail(`asset publicPath is unsafe: ${String(value)}`);
  }
  const segments = value.split("/");
  if (segments.some((segment) => !segment || Buffer.byteLength(segment, "utf8") > 255 || segment === "." || segment === ".." || segment.startsWith("."))) {
    fail(`asset publicPath is unsafe: ${value}`);
  }
  if (!safeFileName(segments.at(-1))) {
    fail(`asset publicPath filename is unsafe: ${value}`);
  }
  return value;
}

function canonicalEvidenceDigest(source, assets) {
  return digest(
    Buffer.from(
      JSON.stringify({
        source: {
          repository: source.repository,
          ref: source.ref,
          sha: source.sha,
          manifest_sha256: source.manifest_sha256,
        },
        assets,
      }),
      "utf8",
    ),
  );
}

function validateEvidence(evidence, options) {
  assertAllowedKeys(evidence, EVIDENCE_KEYS, "preparation evidence");
  if (evidence.version !== 1 || evidence.kind !== "materials-preparation-evidence") {
    fail("unsupported preparation evidence version or kind");
  }
  assertAllowedKeys(evidence.source, SOURCE_KEYS, "evidence source");
  if (evidence.source.repository !== options.repository) fail("evidence source repository does not match fixed configuration");
  if (evidence.source.ref !== options.ref) fail("evidence source ref does not match fixed configuration");
  if (evidence.source.sha !== options.sha) fail("evidence source SHA does not match accepted delivery");
  if (evidence.source.manifest_sha256 !== options.expectedManifestSha256) {
    fail("evidence manifest SHA-256 does not match approved sample");
  }

  assertAllowedKeys(evidence.pull, PULL_KEYS, "evidence pull");
  if (
    evidence.pull.authority !== "remote-prepared" ||
    evidence.pull.independent !== true ||
    evidence.pull.validation !== "independent" ||
    !Number.isSafeInteger(evidence.pull.network_bytes) ||
    evidence.pull.network_bytes < 0 ||
    !Number.isSafeInteger(evidence.pull.temp_disk_bytes) ||
    evidence.pull.temp_disk_bytes < 0
  ) {
    fail("evidence must record an independent remote-prepared pull with bounded cost metrics");
  }

  if (!Array.isArray(evidence.assets)) fail("evidence assets must be an array");
  if (evidence.assets.length > MAX_REVIEWED_MATERIALS) {
    fail(`evidence exceeds maximum ${MAX_REVIEWED_MATERIALS} reviewed materials`);
  }

  const seenPaths = new Set();
  const seenHashes = new Set();
  const normalizedAssets = [];
  for (const asset of evidence.assets) {
    assertAllowedKeys(asset, ASSET_KEYS, "evidence asset");
    const publicPath = validatePublicPath(asset.publicPath);
    if (!HASH_PATTERN.test(asset.sha256 || "")) fail(`invalid asset SHA-256: ${publicPath}`);
    if (!Number.isSafeInteger(asset.bytes) || asset.bytes < 0) fail(`invalid asset byte count: ${publicPath}`);
    if (!PUBLISHABLE_TYPES.has(asset.material_type)) fail(`asset material_type is not publishable: ${publicPath}`);
    if (!PUBLISHABLE_PRIVACIES.has(asset.privacy)) fail(`asset privacy is not publishable: ${publicPath}`);
    if (typeof asset.textbook_license !== "string" || !asset.textbook_license.trim()) {
      fail(`missing textbook_license for ${publicPath}`);
    }
    if (asset.material_type === "textbook" && !APPROVED_TEXTBOOK_LICENSES.has(asset.textbook_license)) {
      fail(`textbook asset lacks verified license authorization: ${publicPath}`);
    }
    if (seenPaths.has(publicPath)) fail(`duplicate asset path: ${publicPath}`);
    if (seenHashes.has(asset.sha256)) fail(`duplicate asset SHA-256: ${asset.sha256}`);
    seenPaths.add(publicPath);
    seenHashes.add(asset.sha256);
    normalizedAssets.push({
      publicPath,
      bytes: asset.bytes,
      sha256: asset.sha256,
      material_type: asset.material_type,
      privacy: asset.privacy,
      textbook_license: asset.textbook_license,
    });
  }

  return {
    source: {
      repository: evidence.source.repository,
      ref: evidence.source.ref,
      sha: evidence.source.sha,
      manifest_sha256: evidence.source.manifest_sha256,
    },
    assets: normalizedAssets,
    computedDigest: canonicalEvidenceDigest(evidence.source, normalizedAssets),
  };
}

function validateComparison(comparison, expectedSource, expectedPreparedDigest) {
  if (!comparison || typeof comparison !== "object" || Array.isArray(comparison)) {
    fail("comparison report must be a JSON object");
  }
  if (comparison.version !== 1 || comparison.kind !== "materials-preparation-comparison") {
    fail("unsupported comparison report version or kind");
  }
  if (comparison.equal !== true) fail("preparation comparison report is not equal");
  for (const key of ["repository", "ref", "sha", "manifest_sha256"]) {
    if (comparison.source?.[key] !== expectedSource[key]) {
      fail(`comparison report source differs at ${key}`);
    }
  }
  if (
    comparison.boundaries?.cloud_revalidation_required !== true ||
    comparison.boundaries?.formal_publish_requested !== false ||
    comparison.boundaries?.activation_requested !== false
  ) {
    fail("comparison report boundaries violate cloud-revalidation or non-publication guarantees");
  }
  if (comparison.evidence_sha256?.prepared !== expectedPreparedDigest) {
    fail("comparison report prepared digest does not match submitted evidence");
  }
}

function generateAttemptLocator() {
  const bytes = randomBytes(10);
  let suffix = "";
  for (let i = 0; i < 10; i += 1) {
    suffix += ALNUM[bytes[i] % ALNUM.length];
  }
  return `.attempt.${suffix}`;
}

function runCloudOriginalPrepare(options, handoffFields) {
  if (!options.cloudPrepareScript || !options.sourceRepository || !options.candidateDir) {
    fail("cloud-original preparation requires --cloud-prepare-script, --source-repository, and --candidate-dir");
  }
  const result = spawnSync(
    process.execPath,
    [
      options.cloudPrepareScript,
      "--repository", options.sourceRepository,
      "--ref", options.ref,
      "--sha", options.sha,
      "--candidate-dir", options.candidateDir,
    ],
    { encoding: "utf8" },
  );
  if (result.error) throw result.error;
  if (result.status !== 0) {
    const detail = [result.stderr, result.stdout].filter(Boolean).join("\n").trim();
    fail(`cloud original preparation failed${detail ? `: ${detail}` : ""}`);
  }
  const locator = generateAttemptLocator();
  return {
    handoff: {
      version: 1,
      kind: "materials-preparation-handoff",
      delivery_id: options.delivery,
      source: {
        repository: options.repository,
        ref: options.ref,
        sha: options.sha,
        manifest_sha256: options.expectedManifestSha256,
      },
      attempt_locator: locator,
      cloud_independent_seal_required: true,
      candidate_dir_consumed: false,
      ...handoffFields,
    },
    locator,
  };
}

function emitHandoff(handoff, locator, auditOutput) {
  const serialized = `${JSON.stringify(handoff, null, 2)}\n`;
  if (auditOutput) {
    writeFileSync(auditOutput, serialized, { mode: 0o600, flag: "wx" });
  }
  process.stdout.write(`${serialized}attempt_locator=${locator}\n`);
}

function main() {
  if (typeof process.getuid === "function" && process.getuid() === 0) {
    fail("controlled materials preparation intake must run as an unprivileged user");
  }
  const options = parseOptions(process.argv.slice(2));
  validateOptions(options);
  assertNoPendingActivationRecovery(options.publicRoot);

  const experimentalEnabled =
    options.enableExperimentalRemotePrep &&
    process.env.HENUKIT_EXPERIMENTAL_CONTROLLED_REMOTE_PREP === "1";

  if (!experimentalEnabled) {
    if (options.mode === "intake") {
      fail("controlled remote preparation is disabled by default; keep using the cloud original preparation path");
    }
    const { handoff, locator } = runCloudOriginalPrepare(options, {
      preparation_mode: "cloud-original",
      experimental_remote_prep_enabled: false,
      reason: "experimental_remote_preparation_disabled",
      active_generation: options.routingGeneration,
    });
    emitHandoff(handoff, locator, options.auditOutput);
    return;
  }

  if (!options.approvedSampleSet.has(options.sha)) {
    if (options.mode === "intake") {
      fail("sample SHA is not approved for experimental controlled remote preparation");
    }
    const { handoff, locator } = runCloudOriginalPrepare(options, {
      preparation_mode: "cloud-original",
      experimental_remote_prep_enabled: true,
      reason: "sample_not_approved_for_experimental_remote_preparation",
      active_generation: options.routingGeneration,
    });
    emitHandoff(handoff, locator, options.auditOutput);
    return;
  }

  const receipt = options.receipt ? readBoundedJSON(options.receipt, "preparation receipt") : null;
  if (!receipt) {
    if (options.mode === "intake") fail("preparation receipt is required");
    const { handoff, locator } = runCloudOriginalPrepare(options, {
      preparation_mode: "cloud-original-fallback",
      experimental_remote_prep_enabled: true,
      fallback_reason: "receipt_missing",
      reclaimed_from_generation: options.routingGeneration,
      active_generation: options.routingGeneration + 1,
    });
    emitHandoff(handoff, locator, options.auditOutput);
    return;
  }

  assertAllowedKeys(receipt, RECEIPT_KEYS, "preparation receipt");
  if (receipt.version !== 1 || receipt.kind !== "controlled-materials-preparation-receipt") {
    fail("unsupported preparation receipt version or kind");
  }
  if (receipt.delivery_id !== options.delivery) fail("receipt delivery_id does not match accepted delivery");
  if (!Number.isSafeInteger(receipt.routing_generation) || receipt.routing_generation < 1) {
    fail("receipt routing_generation must be a positive safe integer");
  }
  if (receipt.routing_generation !== options.routingGeneration) {
    fail("receipt routing_generation does not match active generation");
  }
  if (typeof receipt.node_id !== "string" || !NODE_PATTERN.test(receipt.node_id) || !options.approvedNodeSet.has(receipt.node_id)) {
    fail("preparation node is not approved");
  }
  if (typeof receipt.attempt_locator !== "string" || !LOCATOR_PATTERN.test(receipt.attempt_locator)) {
    fail("receipt attempt_locator is invalid");
  }

  const issuedMs = Date.parse(receipt.issued_at || "");
  const expiresMs = Date.parse(receipt.expires_at || "");
  if (!Number.isFinite(issuedMs) || !Number.isFinite(expiresMs) || issuedMs > expiresMs || expiresMs - issuedMs > MAX_RECEIPT_TTL_MS) {
    fail("receipt timestamps or TTL are invalid");
  }

  // Non-blocking generation reclamation when node is offline or receipt has expired.
  if (receipt.status === "offline" || receipt.status === "expired" || options.nowMs > expiresMs) {
    const reason = receipt.status === "offline" ? "node_offline" : "receipt_expired";
    if (options.mode === "intake") {
      fail(`controlled preparation receipt is unavailable (${reason}); reclaim authority to generation ${options.routingGeneration + 1} for cloud-original takeover`);
    }
    const { handoff, locator } = runCloudOriginalPrepare(options, {
      preparation_mode: "cloud-original-fallback",
      experimental_remote_prep_enabled: true,
      fallback_reason: reason,
      reclaimed_from_generation: options.routingGeneration,
      active_generation: options.routingGeneration + 1,
    });
    emitHandoff(handoff, locator, options.auditOutput);
    return;
  }

  if (receipt.status !== "prepared") fail(`unsupported preparation receipt status: ${String(receipt.status)}`);

  const validated = validateEvidence(receipt.evidence, options);
  if (!HASH_PATTERN.test(receipt.evidence_sha256 || "") || receipt.evidence_sha256 !== validated.computedDigest) {
    fail("evidence digest does not match canonical preparation evidence");
  }

  if (options.comparison) {
    const comparison = readBoundedJSON(options.comparison, "comparison report");
    if (!comparison) fail("comparison report file is missing");
    validateComparison(comparison, validated.source, validated.computedDigest);
  }

  const handoff = {
    version: 1,
    kind: "materials-preparation-handoff",
    preparation_mode: "controlled-remote-evidence",
    experimental_remote_prep_enabled: true,
    delivery_id: receipt.delivery_id,
    routing_generation: receipt.routing_generation,
    node_id: receipt.node_id,
    attempt_locator: receipt.attempt_locator,
    source: validated.source,
    evidence_sha256: validated.computedDigest,
    reviewed_assets: validated.assets.length,
    cloud_independent_seal_required: true,
    candidate_dir_consumed: false,
  };
  emitHandoff(handoff, receipt.attempt_locator, options.auditOutput);
}

try {
  main();
} catch (error) {
  console.error(`intake-henukit-materials-preparation: ${error.message}`);
  process.exit(1);
}
