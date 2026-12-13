#!/usr/bin/env node

import { spawnSync } from "node:child_process";
import { createHash, randomUUID } from "node:crypto";
import {
  closeSync,
  chmodSync,
  constants,
  existsSync,
  fstatSync,
  fsyncSync,
  linkSync,
  lstatSync,
  mkdirSync,
  mkdtempSync,
  openSync,
  readFileSync,
  readlinkSync,
  readdirSync,
  readSync,
  renameSync,
  rmSync,
  symlinkSync,
  unlinkSync,
  writeFileSync,
} from "node:fs";
import { dirname, isAbsolute, join, posix, relative, resolve, sep } from "node:path";

const RELEASE_PATTERN = /^[a-f0-9]{40}-[a-f0-9]{16}$/;
const HASH_PATTERN = /^[a-f0-9]{64}$/;
const STAGE_PREFIX = ".incoming.";
const STAGE_PATTERN = /^\.incoming\.[A-Za-z0-9]{6}$/;
const MAX_METADATA_BYTES = 4 * 1024 * 1024;
const HASH_CHUNK_BYTES = 1024 * 1024;
const MAX_BUNDLE_BYTES = 32 * 1024 * 1024;
const LIBRARY_PRECHECK_LINE = /^Library public release precheck: part=(bundle|database_identity|database_route|catalog|write_capability|objects) outcome=(passed|mismatch|unknown) stage=([a-z_]{1,64}) category=([a-z_]{1,64})$/;
const LIBRARY_PRECHECK_PARTS = "database_identity,database_route,catalog,write_capability,objects";
// Parts the Library CLI can never confirm: no reviewed route exists to compare
// with, and a read cannot prove a write.
const UNCONFIRMABLE_PRECHECK_PARTS = new Set(["bundle", "database_route", "write_capability"]);
// The only route and write capability findings the best report may carry, as
// part, outcome, stage and category.
const UNCONFIRMABLE_PRECHECK_FINDINGS = new Set([
  "database_route,unknown,database_route,route_reference_unavailable",
  "write_capability,unknown,database_inspection,write_not_proven",
]);
const PRECHECK_OPTION = "--precheck-database-fingerprint";

function fail(message) {
  throw new Error(message);
}

function digest(bytes) {
  return createHash("sha256").update(bytes).digest("hex");
}

function canonicalJSON(value) {
  return Buffer.from(`${JSON.stringify(value, null, 2)}\n`, "utf8");
}

function parseOptions(argv) {
  const names = new Map([
    ["--release-id", "releaseID"],
    ["--receipt-sha256", "receiptSha256"],
    ["--sealed-root", "sealedRoot"],
    ["--public-root", "publicRoot"],
    ["--activation-owner", "activationOwner"],
    ["--oss-audit-root", "ossAuditRoot"],
    ["--activation-staging-root", "activationStagingRoot"],
    ["--bundle-builder", "bundleBuilder"],
    ["--library-activator", "libraryActivator"],
    [PRECHECK_OPTION, "precheckFingerprint"],
  ]);
  if (argv.length !== 18 && argv.length !== 20) fail("expected exactly nine fixed activation options");
  const options = {};
  for (let index = 0; index < argv.length; index += 2) {
    const name = names.get(argv[index]);
    const value = argv[index + 1];
    if (!name || !value || value.startsWith("--") || Object.hasOwn(options, name)) {
      fail(`invalid activation option: ${argv[index] || ""}`);
    }
    options[name] = value;
  }
  for (const [option, name] of names) {
    if (name !== "precheckFingerprint" && !Object.hasOwn(options, name)) fail(`missing activation option: ${option}`);
  }
  return options;
}

function validateOptions(options) {
  if (!RELEASE_PATTERN.test(options.releaseID || "")) fail("release ID is invalid");
  if (!HASH_PATTERN.test(options.receiptSha256 || "")) fail("receipt SHA-256 is invalid");
  if (Object.hasOwn(options, "precheckFingerprint") && !HASH_PATTERN.test(options.precheckFingerprint)) fail("precheck database fingerprint is invalid");
  for (const key of ["sealedRoot", "publicRoot", "ossAuditRoot", "activationStagingRoot", "bundleBuilder", "libraryActivator"]) {
    if (!isAbsolute(options[key] || "") || resolve(options[key]) === sep || options[key].includes("\0")) {
      fail(`${key} must be a non-root absolute path`);
    }
  }
  if (!/^(?:0|[1-9][0-9]*)$/.test(options.activationOwner || "")) fail("activation owner is invalid");
  options.activationOwner = Number(options.activationOwner);
  if (typeof process.getuid !== "function" || process.getuid() !== options.activationOwner) {
    fail("activation process identity does not match the fixed owner");
  }
  for (const forbidden of ["ALIBABA_CLOUD_ACCESS_KEY_ID", "ALIBABA_CLOUD_ACCESS_KEY_SECRET", "ALIBABA_CLOUD_SECURITY_TOKEN", "LIBRARY_OSS_BUCKET", "LIBRARY_OSS_REGION", "LIBRARY_OSS_INTERNAL_ENDPOINT", "LIBRARY_OSS_PUBLIC_ENDPOINT", "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY"]) {
    if (process.env[forbidden]) fail(`forbidden activation environment: ${forbidden}`);
  }
  if (!process.env.LIBRARY_DATABASE_URL || !process.env.LIBRARY_OSS_ECS_RAM_ROLE) fail("fixed Library activation configuration is incomplete");
}

function assertDirectory(path, label, owner) {
  const metadata = lstatSync(path);
  if (metadata.isSymbolicLink() || !metadata.isDirectory()) fail(`${label} must be a real directory`);
  if (owner !== undefined && metadata.uid !== owner && metadata.uid !== 0) fail(`${label} has an unexpected owner`);
  if ((metadata.mode & 0o022) !== 0) fail(`${label} must not be writable by group or other`);
}

function readMetadata(path, label, owner) {
  const metadata = lstatSync(path);
  if (metadata.isSymbolicLink() || !metadata.isFile()) fail(`${label} must be a regular file`);
  if (owner !== undefined && metadata.uid !== owner && metadata.uid !== 0) fail(`${label} has an unexpected owner`);
  if ((metadata.mode & 0o022) !== 0) fail(`${label} must not be writable by group or other`);
  if (metadata.size > MAX_METADATA_BYTES) fail(`${label} exceeds its maximum size`);
  return readFileSync(path);
}

function validatePublicPath(value) {
  if (typeof value !== "string" || !value || value.includes("\\") || value.includes("\0") || posix.isAbsolute(value)) {
    fail("sealed asset path is unsafe");
  }
  const segments = value.split("/");
  if (segments.some((segment) => !segment || segment === "." || segment === ".." || segment.startsWith("."))) {
    fail(`sealed asset path is unsafe: ${value}`);
  }
  return segments;
}

function parseJSON(bytes, label) {
  try {
    return JSON.parse(bytes.toString("utf8"));
  } catch {
    fail(`${label} is not valid JSON`);
  }
}

function childPath(root, segments, label, type) {
  let current = root;
  for (let index = 0; index < segments.length; index += 1) {
    current = join(current, segments[index]);
    const metadata = lstatSync(current);
    if (metadata.isSymbolicLink()) fail(`${label} must not contain symbolic links`);
    if (index < segments.length - 1 && !metadata.isDirectory()) fail(`${label} path is not a directory`);
    if (index === segments.length - 1) {
      if (type === "file" && !metadata.isFile()) fail(`${label} must be a regular file`);
      if (type === "directory" && !metadata.isDirectory()) fail(`${label} must be a directory`);
    }
  }
  return current;
}

// Streams one sealed asset through SHA-256 and keeps the identity of the exact
// file that was hashed, so an installed hard link needs no second read.
function hashSealedAsset(path, publicPath, owner) {
  const before = lstatSync(path, { bigint: true });
  const descriptor = openSync(path, constants.O_RDONLY | constants.O_NOFOLLOW);
  try {
    const identity = fstatSync(descriptor, { bigint: true });
    if (!identity.isFile() || identity.dev !== before.dev || identity.ino !== before.ino) {
      fail(`sealed asset changed while being opened: ${publicPath}`);
    }
    if (identity.uid !== BigInt(owner) && identity.uid !== 0n) fail(`sealed asset has an unexpected owner: ${publicPath}`);
    if ((identity.mode & 0o022n) !== 0n) fail(`sealed asset must not be writable by group or other: ${publicPath}`);
    const hash = createHash("sha256");
    const buffer = Buffer.allocUnsafe(HASH_CHUNK_BYTES);
    let bytes = 0;
    for (;;) {
      const read = readSync(descriptor, buffer, 0, buffer.length, null);
      if (read === 0) break;
      hash.update(buffer.subarray(0, read));
      bytes += read;
    }
    return { bytes, sha256: hash.digest("hex"), identity };
  } finally {
    closeSync(descriptor);
  }
}

function matchesHashedIdentity(path, identity) {
  const metadata = lstatSync(path, { bigint: true });
  return metadata.dev === identity.dev && metadata.ino === identity.ino &&
    metadata.size === identity.size && metadata.mtimeNs === identity.mtimeNs;
}

function verifySealedRelease(options) {
  assertDirectory(options.sealedRoot, "sealed root", options.activationOwner);
  const release = join(options.sealedRoot, options.releaseID);
  assertDirectory(release, "sealed release", options.activationOwner);
  const receiptBytes = readMetadata(join(release, "sealed-release.json"), "sealed receipt", options.activationOwner);
  if (digest(receiptBytes) !== options.receiptSha256) fail("sealed receipt digest does not match approval");
  const receipt = parseJSON(receiptBytes, "sealed receipt");
  if (receipt.release_id !== options.releaseID) fail("sealed receipt release ID does not match approval");

  const inventoryBytes = readMetadata(join(release, "inventory.json"), "sealed inventory", options.activationOwner);
  if (digest(inventoryBytes) !== receipt.inventory_sha256) fail("sealed inventory digest does not match receipt");
  const inventory = parseJSON(inventoryBytes, "sealed inventory");
  const manifestBytes = readMetadata(join(release, "manifest.json"), "sealed manifest", options.activationOwner);
  if (digest(manifestBytes) !== receipt.manifest_sha256 || digest(manifestBytes) !== inventory.manifest_sha256) {
    fail("sealed manifest digest does not match receipt");
  }
  if (!Array.isArray(inventory.assets) || inventory.assets.length !== receipt.reviewed_assets) {
    fail("sealed inventory asset count does not match receipt");
  }

  const assets = [];
  for (const asset of inventory.assets) {
    const segments = validatePublicPath(asset?.public_path);
    if (!Number.isSafeInteger(asset?.bytes) || asset.bytes < 0 || !HASH_PATTERN.test(asset?.sha256 || "")) {
      fail(`sealed inventory asset is invalid: ${asset?.public_path || ""}`);
    }
    const source = childPath(release, ["public", ...segments], `sealed asset ${asset.public_path}`, "file");
    const { bytes, sha256, identity } = hashSealedAsset(source, asset.public_path, options.activationOwner);
    if (bytes !== asset.bytes || sha256 !== asset.sha256) {
      fail(`sealed asset does not match inventory: ${asset.public_path}`);
    }
    assets.push({ ...asset, segments, source, identity });
  }
  const treeEntries = assets
    .map((asset) => ({ path: `public/${asset.public_path}`, bytes: asset.bytes, sha256: asset.sha256 }))
    .sort((left, right) => Buffer.compare(Buffer.from(left.path), Buffer.from(right.path)));
  if (digest(canonicalJSON(treeEntries)) !== receipt.tree_sha256 || receipt.tree_sha256 !== inventory.tree_sha256) {
    fail("sealed asset tree does not match receipt");
  }
  return { release, receiptBytes, inventoryBytes, manifestBytes, assets };
}

function run(command, args, options = {}) {
  const result = spawnSync(command, args, { encoding: "utf8", ...options });
  if (result.error) throw result.error;
  if (result.status !== 0) {
    const detail = [result.stderr, result.stdout].filter(Boolean).join("\n").trim();
    fail(`${command} failed${detail ? `: ${detail}` : ""}`);
  }
  return result.stdout;
}

// The installed tree shares the sealed files. Copying them instead would write the
// whole release again, which a small production host cannot absorb.
function linkSealedAsset(asset, target) {
  try {
    linkSync(asset.source, target);
  } catch (error) {
    if (error?.code === "EXDEV") fail("sealed and public roots must share one filesystem mount");
    throw error;
  }
}

function stageRelease(stage, sealed) {
  for (const [name, bytes] of [
    ["manifest.json", sealed.manifestBytes],
    ["inventory.json", sealed.inventoryBytes],
    ["sealed-release.json", sealed.receiptBytes],
  ]) {
    writeFileSync(join(stage, name), bytes, { mode: 0o400 });
  }
  mkdirSync(join(stage, "public"), { mode: 0o755 });
  for (const asset of sealed.assets) {
    const target = join(stage, "public", ...asset.segments);
    mkdirSync(dirname(target), { recursive: true, mode: 0o755 });
    linkSealedAsset(asset, target);
  }
}

function normalizeReadOnlyTree(root, label) {
  for (const name of readdirSync(root)) {
    if (!name || name.startsWith(".") || name.includes(sep)) fail(`${label} contains an unsafe path`);
    const path = join(root, name);
    const metadata = lstatSync(path);
    if (metadata.isSymbolicLink()) fail(`${label} must not contain symbolic links`);
    // Only directories are made read-only here. Files keep the sealed mode
    // because each one is the sealed release's own inode.
    if (metadata.isDirectory()) {
      normalizeReadOnlyTree(path, label);
      chmodSync(path, 0o555);
    } else if (!metadata.isFile()) {
      fail(`${label} contains a non-regular file`);
    }
  }
}

// Releases installed before hard links hold a full copy of every asset. Replace
// each copy with its verified sealed file rather than reading the release twice.
// Every rename is atomic, so an interrupted pass resumes on the next activation.
function relinkInstalledCopies(releasesRoot, finalRelease, sealed, owner) {
  assertDirectory(finalRelease, "installed release", owner);
  const copies = [];
  for (const asset of sealed.assets) {
    const installed = installedAsset(finalRelease, asset);
    if (matchesHashedIdentity(installed, asset.identity)) continue;
    if (lstatSync(installed).size !== asset.bytes) {
      fail(`installed asset does not match the sealed release: ${asset.public_path}`);
    }
    copies.push({ asset, installed });
  }
  const installedPublic = join(finalRelease, "public");
  if (copies.length > 0) {
    const stage = mkdtempSync(join(releasesRoot, STAGE_PREFIX));
    try {
      for (const { asset, installed } of copies) {
        const link = join(stage, "asset");
        linkSealedAsset(asset, link);
        chmodSync(dirname(installed), 0o755);
        renameSync(link, installed);
      }
    } finally {
      removeStage(stage);
    }
  }
  // Runs even with nothing to relink: a pass killed after its last rename left
  // the directories it opened writable.
  normalizeReadOnlyTree(installedPublic, "installed public tree");
  chmodSync(installedPublic, 0o555);
  if (copies.length > 0) fsyncTree(installedPublic);
}

function installedAsset(finalRelease, asset) {
  return childPath(finalRelease, ["public", ...asset.segments], `installed asset ${asset.public_path}`, "file");
}

function collectDerivedAssets(root, owner) {
  const assets = [];
  function visit(directory, prefix) {
    const directoryMetadata = lstatSync(directory);
    if (directoryMetadata.isSymbolicLink() || !directoryMetadata.isDirectory()) fail("derived slides must be real directories");
    if (directoryMetadata.uid !== owner && directoryMetadata.uid !== 0) fail("derived slides have an unexpected owner");
    if ((directoryMetadata.mode & 0o022) !== 0) fail("derived slides must not be writable by group or other");
    for (const name of readdirSync(directory).sort((left, right) => Buffer.compare(Buffer.from(left), Buffer.from(right)))) {
      if (!name || name.startsWith(".") || name.includes("\\") || name.includes("\0")) fail("derived slides contain an unsafe path");
      const path = join(directory, name);
      const relativePath = prefix ? `${prefix}/${name}` : name;
      const metadata = lstatSync(path);
      if (metadata.isSymbolicLink()) fail("derived slides must not contain symbolic links");
      if (metadata.isDirectory()) {
        visit(path, relativePath);
      } else if (metadata.isFile()) {
        if (metadata.uid !== owner && metadata.uid !== 0) fail("derived slides have an unexpected owner");
        if ((metadata.mode & 0o022) !== 0) fail("derived slides must not be writable by group or other");
        const bytes = readFileSync(path);
        assets.push({ path: relativePath, bytes: bytes.length, sha256: digest(bytes) });
      } else {
        fail("derived slides contain a non-regular file");
      }
    }
  }
  visit(root, "");
  return assets;
}

function verifyInstalledRelease(finalRelease, sealed, owner, releaseID) {
  assertDirectory(finalRelease, "installed release", owner);
  const expectedRootEntries = ["derived-inventory.json", "inventory.json", "manifest.json", "public", "sealed-release.json", "slides"];
  const actualRootEntries = readdirSync(finalRelease).sort();
  if (JSON.stringify(actualRootEntries) !== JSON.stringify(expectedRootEntries)) {
    fail("installed release contains unexpected entries");
  }
  for (const [name, expected] of [
    ["manifest.json", sealed.manifestBytes],
    ["inventory.json", sealed.inventoryBytes],
    ["sealed-release.json", sealed.receiptBytes],
  ]) {
    if (!readMetadata(join(finalRelease, name), `installed ${name}`, owner).equals(expected)) {
      fail("installed release metadata does not match the sealed release");
    }
  }
  for (const asset of sealed.assets) {
    if (!matchesHashedIdentity(installedAsset(finalRelease, asset), asset.identity)) {
      fail(`installed asset does not match the sealed release: ${asset.public_path}`);
    }
  }
  const expectedPublicPaths = sealed.assets.map((asset) => asset.public_path).sort();
  const actualPublicPaths = [];
  function collectPublic(directory, prefix) {
    for (const name of readdirSync(directory).sort()) {
      const path = join(directory, name);
      const relativePath = prefix ? `${prefix}/${name}` : name;
      const metadata = lstatSync(path);
      if (metadata.isSymbolicLink()) fail("installed public tree must not contain symbolic links");
      if (metadata.uid !== owner && metadata.uid !== 0) fail("installed public tree has an unexpected owner");
      if ((metadata.mode & 0o022) !== 0) fail("installed public tree must not be writable by group or other");
      if (metadata.isDirectory()) collectPublic(path, relativePath);
      else if (metadata.isFile()) actualPublicPaths.push(relativePath);
      else fail("installed public tree contains a non-regular file");
    }
  }
  collectPublic(join(finalRelease, "public"), "");
  if (JSON.stringify(actualPublicPaths.sort()) !== JSON.stringify(expectedPublicPaths)) {
    fail("installed public tree does not match the sealed inventory");
  }
  const slidesRoot = childPath(finalRelease, ["slides"], "installed slides", "directory");
  const derivedInventory = parseJSON(
    readMetadata(join(finalRelease, "derived-inventory.json"), "installed derived inventory", owner),
    "installed derived inventory",
  );
  const actualDerivedAssets = collectDerivedAssets(slidesRoot, owner);
  if (
    derivedInventory?.version !== 1 ||
    derivedInventory.release_id !== releaseID ||
    !Array.isArray(derivedInventory.assets) ||
    !canonicalJSON(derivedInventory.assets).equals(canonicalJSON(actualDerivedAssets))
  ) {
    fail("installed derived slides do not match their inventory");
  }
}

function replaceCurrent(publicRoot, target) {
  const next = join(publicRoot, ".current.next");
  const stale = lstatIfExists(next);
  if (stale) {
    if (!stale.isSymbolicLink()) fail("stale current pointer is invalid");
    unlinkSync(next);
  }
  symlinkSync(relative(publicRoot, target), next);
  renameSync(next, join(publicRoot, "current"));
  fsyncDirectory(publicRoot);
}

function restoreCurrent(publicRoot, previousTarget) {
  const current = join(publicRoot, "current");
  if (previousTarget === null) {
    if (existsSync(current) || lstatIfExists(current)) unlinkSync(current);
    return;
  }
  replaceCurrent(publicRoot, resolve(publicRoot, previousTarget));
}

function lstatIfExists(path) {
  try {
    return lstatSync(path);
  } catch (error) {
    if (error?.code === "ENOENT") return null;
    throw error;
  }
}

function fsyncDirectory(path) {
  const descriptor = openSync(path, constants.O_RDONLY);
  try {
    fsyncSync(descriptor);
  } finally {
    closeSync(descriptor);
  }
}

function fsyncTree(root) {
  const metadata = lstatSync(root);
  if (metadata.isSymbolicLink()) fail("release tree must not contain symbolic links");
  if (metadata.isFile()) {
    const descriptor = openSync(root, constants.O_RDONLY);
    try {
      fsyncSync(descriptor);
    } finally {
      closeSync(descriptor);
    }
    return;
  }
  if (!metadata.isDirectory()) fail("release tree contains a non-regular entry");
  for (const name of readdirSync(root)) fsyncTree(join(root, name));
  fsyncDirectory(root);
}

function atomicWrite(path, bytes, mode) {
  const temporary = `${path}.${process.pid}.${randomUUID()}.next`;
  const descriptor = openSync(temporary, constants.O_WRONLY | constants.O_CREAT | constants.O_EXCL, mode);
  try {
    writeFileSync(descriptor, bytes);
    fsyncSync(descriptor);
  } finally {
    closeSync(descriptor);
  }
  renameSync(temporary, path);
  fsyncDirectory(dirname(path));
}

function removeRegular(path, label) {
  const metadata = lstatIfExists(path);
  if (!metadata) return;
  if (metadata.isSymbolicLink() || !metadata.isFile()) fail(`${label} must be a regular file`);
  unlinkSync(path);
  fsyncDirectory(dirname(path));
}

function readActiveRelease(publicRoot) {
  const path = join(publicRoot, "ACTIVE_RELEASE");
  const metadata = lstatIfExists(path);
  if (!metadata) return null;
  if (metadata.isSymbolicLink() || !metadata.isFile() || metadata.size > 256) fail("active release marker is invalid");
  const value = readFileSync(path, "utf8").trim();
  if (!RELEASE_PATTERN.test(value)) fail("active release marker is invalid");
  return value;
}

function writeJournal(publicRoot, state) {
  atomicWrite(join(publicRoot, "activation-journal.json"), canonicalJSON(state), 0o400);
}

function readJournal(publicRoot) {
  const path = join(publicRoot, "activation-journal.json");
  const metadata = lstatIfExists(path);
  if (!metadata) return null;
  if (metadata.isSymbolicLink() || !metadata.isFile() || metadata.size > MAX_METADATA_BYTES) {
    fail("activation journal is invalid");
  }
  const state = parseJSON(readFileSync(path), "activation journal");
  if (
    state?.version !== 1 ||
    !RELEASE_PATTERN.test(state.target_release || "") ||
    !HASH_PATTERN.test(state.receipt_sha256 || "") ||
    !HASH_PATTERN.test(state.oss_commit_sha256 || "") ||
    !HASH_PATTERN.test(state.library_bundle_sha256 || "") ||
    !["prepared", "static_switched", "library_running", "library_committed", "database_running", "database_committed"].includes(state.phase) ||
    (state.previous_target !== null && typeof state.previous_target !== "string") ||
    (state.previous_release !== null && !RELEASE_PATTERN.test(state.previous_release || ""))
  ) {
    fail("activation journal is invalid");
  }
  return state;
}

function ensureFence(publicRoot) {
  const fence = join(publicRoot, ".maintenance");
  const metadata = lstatIfExists(fence);
  if (metadata) {
    if (metadata.isSymbolicLink() || !metadata.isFile()) fail("maintenance fence is invalid");
    return fence;
  }
  const descriptor = openSync(fence, constants.O_WRONLY | constants.O_CREAT | constants.O_EXCL, 0o400);
  try {
    fsyncSync(descriptor);
  } finally {
    closeSync(descriptor);
  }
  fsyncDirectory(publicRoot);
  return fence;
}

function currentTarget(publicRoot) {
  const current = join(publicRoot, "current");
  const metadata = lstatIfExists(current);
  if (!metadata) return null;
  if (!metadata.isSymbolicLink()) fail("current release pointer must be a symbolic link");
  const target = readlinkSync(current);
  const resolvedTarget = resolve(publicRoot, target);
  const releasesRoot = `${resolve(publicRoot, "releases")}${sep}`;
  if (!resolvedTarget.startsWith(releasesRoot)) fail("current release pointer escapes the releases root");
  return target;
}

function restoreMarker(publicRoot, previousRelease) {
  const marker = join(publicRoot, "ACTIVE_RELEASE");
  if (previousRelease === null) {
    removeRegular(marker, "active release marker");
    return;
  }
  atomicWrite(marker, `${previousRelease}\n`, 0o444);
}

function restoreOwnerPermissionsForRemoval(path) {
  const metadata = lstatSync(path);
  if (metadata.isSymbolicLink()) return;
  // Removing a file needs only its directory's permissions, and the file itself
  // may be the inode of a sealed release that stays.
  if (!metadata.isDirectory()) return;
  chmodSync(path, (metadata.mode & 0o777) | 0o700);
  for (const name of readdirSync(path)) {
    restoreOwnerPermissionsForRemoval(join(path, name));
  }
}

function removeReleaseTree(path) {
  restoreOwnerPermissionsForRemoval(path);
  rmSync(path, { recursive: true });
}

// The next activation removes a stage left behind, so failing to remove one
// must not mask the error that ended this activation.
function removeStage(path) {
  try {
    removeReleaseTree(path);
  } catch (error) {
    console.error(`activate-henukit-materials: warning: failed to remove stage: path=${path} error=${error?.message || String(error)}`);
  }
}

// The wrapper holds the activation lock for this whole process, so a stage found
// here was left by a killed run. Callers keep stages while a journal is pending.
function removeInterruptedStages(releasesRoot) {
  for (const name of readdirSync(releasesRoot)) {
    if (!STAGE_PATTERN.test(name)) continue;
    const path = join(releasesRoot, name);
    if (!lstatSync(path).isDirectory()) {
      console.error(`activate-henukit-materials: warning: skipping non-directory interrupted stage: path=${path}`);
      continue;
    }
    removeStage(path);
  }
}

function pruneReleaseRoot(root, rootLabel, keepReleases) {
  let entries;
  try {
    entries = readdirSync(root);
  } catch (error) {
    console.error(`activate-henukit-materials: warning: failed to list releases during retention cleanup: root=${rootLabel} path=${root} error=${error?.message || String(error)}`);
    return;
  }
  let removed = 0;
  for (const name of entries.sort()) {
    if (!RELEASE_PATTERN.test(name) || keepReleases.has(name)) continue;
    const entryPath = join(root, name);
    try {
      const metadata = lstatSync(entryPath);
      if (metadata.isSymbolicLink()) {
        console.error(`activate-henukit-materials: warning: skipping symlink during release retention cleanup: root=${rootLabel} entry=${name}`);
        continue;
      }
      if (!metadata.isDirectory()) {
        console.error(`activate-henukit-materials: warning: skipping non-directory entry during release retention cleanup: root=${rootLabel} entry=${name}`);
        continue;
      }
      removeReleaseTree(entryPath);
      removed += 1;
    } catch (error) {
      console.error(`activate-henukit-materials: warning: failed to prune retired release: root=${rootLabel} release=${name} error=${error?.message || String(error)}`);
    }
  }
  if (removed > 0) {
    try {
      fsyncDirectory(root);
    } catch (error) {
      console.error(`activate-henukit-materials: warning: failed to fsync root after retention cleanup: root=${rootLabel} path=${root} error=${error?.message || String(error)}`);
    }
  }
}

function pruneOldReleases(sealedRoot, releasesRoot, activeRelease, previousRelease) {
  if (previousRelease === activeRelease) return;
  const keepReleases = new Set([activeRelease]);
  if (typeof previousRelease === "string" && RELEASE_PATTERN.test(previousRelease)) {
    keepReleases.add(previousRelease);
  }
  pruneReleaseRoot(sealedRoot, "sealed_root", keepReleases);
  pruneReleaseRoot(releasesRoot, "public_releases_root", keepReleases);
}

// The precheck reads the pending recovery records and asks the Library CLI for
// its read-only checks. It never creates, writes, renames or removes anything,
// and it prints fixed identifiers only.
function recoveryLine(outcome, category) {
  return `Materials activation precheck: part=recovery outcome=${outcome} category=${category}`;
}

// The precheck never says a replay may proceed. It ends with not_verified when
// every part it can decide matched and only the route and the write capability
// remain unconfirmed, and with stop for anything else.
function verdictLine(verdict) {
  return `Materials activation precheck: verdict=${verdict}`;
}

function precheckRecovery(options) {
  let local;
  try {
    local = pendingRecoveryRecords(options);
  } catch {
    local = { finding: "local_state_unreadable", outcome: "unknown" };
  }
  if (local.finding) {
    process.stdout.write(`${recoveryLine(local.outcome ?? "mismatch", local.finding)}\n${verdictLine("stop")}\n`);
    process.exitCode = 1;
    return;
  }
  const result = spawnSync(options.libraryActivator, [
    "--precheck",
    "--bundle", local.bundle,
    "--expect-previous-release", local.previousRelease ?? "none",
    "--expect-previous-receipt", local.previousReceipt ?? "none",
    "--expect-database-fingerprint", options.precheckFingerprint,
  ], {
    encoding: "utf8",
    env: { PATH: "/usr/bin:/bin", LIBRARY_DATABASE_URL: process.env.LIBRARY_DATABASE_URL, LIBRARY_OSS_ECS_RAM_ROLE: process.env.LIBRARY_OSS_ECS_RAM_ROLE },
  });
  const lines = typeof result.stdout === "string" && result.stdout.endsWith("\n") ? result.stdout.slice(0, -1).split("\n") : [];
  const parts = lines.map((line) => LIBRARY_PRECHECK_LINE.exec(line));
  const shape = parts.map((part) => part?.[1]).join(",");
  // The best report: identity, catalog and objects matched, and the route and
  // write capability carry only the findings no read-only precheck can avoid.
  const onlyUnconfirmable = shape === LIBRARY_PRECHECK_PARTS && parts.every((part) =>
    part[2] === "passed" || UNCONFIRMABLE_PRECHECK_FINDINGS.has(part.slice(1).join(",")));
  // Only a passed part may claim completion, and parts that can never be
  // confirmed never pass.
  const consistent = parts.every((part) => part !== null && !(UNCONFIRMABLE_PRECHECK_PARTS.has(part[1]) && part[2] === "passed") &&
    (part[2] === "passed") === (part[3] === "complete") && (part[3] === "complete") === (part[4] === "matched"));
  const recognized = consistent && (
    (shape === "bundle" && result.status === 1) ||
    (shape === LIBRARY_PRECHECK_PARTS && result.status === (onlyUnconfirmable ? 2 : 1)));
  const report = recognized ? lines : [recoveryLine("unknown", "library_output_unrecognized")];
  const verdict = recognized && onlyUnconfirmable ? "not_verified" : "stop";
  process.stdout.write(`${[recoveryLine("passed", "matched"), ...report, verdictLine(verdict)].join("\n")}\n`);
  process.exitCode = verdict === "stop" ? 1 : 2;
}

// pendingRecoveryRecords checks, read-only, that the fence, journal, pointer,
// marker, sealed receipt, OSS commit and pinned bundle all describe the
// approved same-release recovery.
function pendingRecoveryRecords(options) {
  const journal = readJournal(options.publicRoot);
  if (!journal) return { finding: "no_pending_recovery" };
  if (journal.target_release !== options.releaseID) return { finding: "journal_target_mismatch" };
  if (journal.receipt_sha256 !== options.receiptSha256) return { finding: "journal_receipt_mismatch" };
  if (journal.phase !== "library_running") return { finding: "journal_phase_unsupported" };
  const fence = lstatIfExists(join(options.publicRoot, ".maintenance"));
  if (!fence) return { finding: "fence_missing" };
  if (fence.isSymbolicLink() || !fence.isFile()) return { finding: "fence_invalid" };
  if (readActiveRelease(options.publicRoot) !== journal.previous_release) return { finding: "active_marker_mismatch" };
  const finalRelease = join(options.publicRoot, "releases", options.releaseID);
  const current = currentTarget(options.publicRoot);
  const installedPublic = lstatIfExists(join(finalRelease, "public"));
  // Activation writes exactly this relative link (replaceCurrent), so the text
  // must match; a lexically equivalent path may not resolve on disk.
  if (current !== relative(options.publicRoot, join(finalRelease, "public")) ||
    !installedPublic || installedPublic.isSymbolicLink() || !installedPublic.isDirectory()) {
    return { finding: "current_pointer_mismatch" };
  }
  const receiptBytes = readMetadata(join(options.sealedRoot, options.releaseID, "sealed-release.json"), "sealed receipt", options.activationOwner);
  if (digest(receiptBytes) !== options.receiptSha256) return { finding: "sealed_receipt_mismatch" };
  const commitBytes = readMetadata(join(options.ossAuditRoot, options.releaseID, "release-commit.json"), "OSS release commit", options.activationOwner);
  if (digest(commitBytes) !== journal.oss_commit_sha256) return { finding: "oss_commit_mismatch" };
  const bundleDirectory = join(options.activationStagingRoot, options.releaseID);
  if (!lstatIfExists(bundleDirectory)) return { finding: "bundle_missing" };
  try {
    assertDirectory(bundleDirectory, "release activation staging directory", options.activationOwner);
  } catch {
    return { finding: "bundle_mismatch" };
  }
  const bundle = join(bundleDirectory, `${options.receiptSha256}.json`);
  const metadata = lstatIfExists(bundle);
  if (!metadata) return { finding: "bundle_missing" };
  if (metadata.isSymbolicLink() || !metadata.isFile() || metadata.size > MAX_BUNDLE_BYTES ||
    (metadata.uid !== options.activationOwner && metadata.uid !== 0) || (metadata.mode & 0o022) !== 0) {
    return { finding: "bundle_mismatch" };
  }
  const bundleBytes = readFileSync(bundle);
  if (digest(bundleBytes) !== journal.library_bundle_sha256) return { finding: "bundle_mismatch" };
  const pinned = parseJSON(bundleBytes, "activation bundle");
  if (pinned?.release_id !== options.releaseID || pinned.sealed_receipt_json !== receiptBytes.toString("base64") ||
    pinned.release_commit_json !== commitBytes.toString("base64")) {
    return { finding: "bundle_mismatch" };
  }
  let previousReceipt = null;
  if (journal.previous_release !== null) {
    const previousPath = join(options.sealedRoot, journal.previous_release, "sealed-release.json");
    if (!lstatIfExists(previousPath)) return { finding: "previous_release_unavailable", outcome: "unknown" };
    previousReceipt = digest(readMetadata(previousPath, "previous sealed receipt", options.activationOwner));
  }
  // The same read-only checks the replay runs before its fence: every sealed
  // asset is hashed once and the installed tree must still match it.
  let sealed;
  try {
    sealed = verifySealedRelease(options);
  } catch {
    return { finding: "sealed_release_unverified", outcome: "unknown" };
  }
  try {
    verifyInstalledRelease(finalRelease, sealed, options.activationOwner, options.releaseID);
  } catch {
    return { finding: "installed_release_unverified", outcome: "unknown" };
  }
  // The replay rebuilds the bundle from these exact bytes and an empty slides
  // directory, so both must still match what the bundle pinned.
  const derivedInventory = readMetadata(join(finalRelease, "derived-inventory.json"), "installed derived inventory", options.activationOwner);
  if (digest(derivedInventory) !== pinned.derived?.index_sha256 || pinned.derived?.slides_sha256 !== digest(canonicalJSON([])) ||
    readdirSync(join(finalRelease, "slides")).length !== 0) {
    return { finding: "derived_inventory_mismatch" };
  }
  return { bundle, previousRelease: journal.previous_release, previousReceipt };
}

function main() {
  const options = parseOptions(process.argv.slice(2));
  validateOptions(options);
  assertDirectory(options.publicRoot, "public root", options.activationOwner);
  assertDirectory(options.ossAuditRoot, "OSS audit root", options.activationOwner);
  assertDirectory(options.activationStagingRoot, "activation staging root", options.activationOwner);
  for (const [path, label] of [[options.bundleBuilder, "bundle builder"], [options.libraryActivator, "Library activator"]]) {
    const metadata = lstatSync(path);
    if (metadata.isSymbolicLink() || !metadata.isFile()) fail(`${label} must be a regular file`);
    if (metadata.uid !== options.activationOwner && metadata.uid !== 0) fail(`${label} has an unexpected owner`);
    if ((metadata.mode & 0o022) !== 0) fail(`${label} must not be writable by group or other`);
  }
  if (Object.hasOwn(options, "precheckFingerprint")) {
    precheckRecovery(options);
    return;
  }
  const sealed = verifySealedRelease(options);
  // Recovery of another release must finish before this one touches any installed tree.
  const existingJournal = readJournal(options.publicRoot);
  if (existingJournal && existingJournal.target_release !== options.releaseID) {
    fail(`activation recovery requires release ${existingJournal.target_release}`);
  }
  const releasesRoot = join(options.publicRoot, "releases");
  mkdirSync(releasesRoot, { recursive: true, mode: 0o755 });
  if (!existingJournal) removeInterruptedStages(releasesRoot);
  const finalRelease = join(releasesRoot, options.releaseID);
  if (lstatIfExists(finalRelease)) {
    relinkInstalledCopies(releasesRoot, finalRelease, sealed, options.activationOwner);
  } else {
    const stage = mkdtempSync(join(releasesRoot, STAGE_PREFIX));
    let installed = false;
    try {
      stageRelease(stage, sealed);
      mkdirSync(join(stage, "slides"), { mode: 0o755 });
      normalizeReadOnlyTree(join(stage, "slides"), "derived slides");
      normalizeReadOnlyTree(join(stage, "public"), "installed public tree");
      const derivedInventory = canonicalJSON({
        version: 1,
        release_id: options.releaseID,
        assets: [],
      });
      writeFileSync(join(stage, "derived-inventory.json"), derivedInventory, { mode: 0o400 });
      chmodSync(join(stage, "public"), 0o555);
      chmodSync(join(stage, "slides"), 0o555);
      chmodSync(stage, 0o555);
      fsyncTree(stage);
      renameSync(stage, finalRelease);
      fsyncDirectory(releasesRoot);
      installed = true;
    } finally {
      if (!installed && existsSync(stage)) removeStage(stage);
    }
  }
  verifyInstalledRelease(finalRelease, sealed, options.activationOwner, options.releaseID);

  const bundleDirectory = join(options.activationStagingRoot, options.releaseID);
  if (!existsSync(bundleDirectory)) mkdirSync(bundleDirectory, { mode: 0o700 });
  assertDirectory(bundleDirectory, "release activation staging directory", options.activationOwner);
  const libraryBundle = join(bundleDirectory, `${options.receiptSha256}.json`);
  const cleanEnvironment = { PATH: "/usr/bin:/bin" };
  const bundleEvidence = parseJSON(run(process.execPath, [options.bundleBuilder,
    "--release-id", options.releaseID,
    "--receipt-sha256", options.receiptSha256,
    "--oss-commit", join(options.ossAuditRoot, options.releaseID, "release-commit.json"),
    "--sealed-release", join(sealed.release, "sealed-release.json"),
    "--installed-release", finalRelease,
    "--output", libraryBundle,
  ], { env: cleanEnvironment }), "activation bundle response");
  if (bundleEvidence?.release_id !== options.releaseID || !HASH_PATTERN.test(bundleEvidence?.bundle_sha256 || "") || !HASH_PATTERN.test(bundleEvidence?.oss_commit_sha256 || "") || bundleEvidence.material_count !== sealed.assets.length) {
    fail("activation bundle response is invalid");
  }

  const state = existingJournal || {
    version: 1,
    target_release: options.releaseID,
    receipt_sha256: options.receiptSha256,
    previous_target: currentTarget(options.publicRoot),
    previous_release: readActiveRelease(options.publicRoot),
    oss_commit_sha256: bundleEvidence.oss_commit_sha256,
    library_bundle_sha256: bundleEvidence.bundle_sha256,
    phase: "prepared",
  };
  if (state.receipt_sha256 !== options.receiptSha256) fail("activation journal receipt does not match approval");
  if (state.oss_commit_sha256 !== bundleEvidence.oss_commit_sha256 || state.library_bundle_sha256 !== bundleEvidence.bundle_sha256) fail("activation journal does not match the complete OSS release bundle");

  const fence = ensureFence(options.publicRoot);
  if (!existingJournal) writeJournal(options.publicRoot, state);
  let phase = state.phase;
  try {
    if (phase === "prepared") {
      replaceCurrent(options.publicRoot, join(finalRelease, "public"));
      phase = "static_switched";
      writeJournal(options.publicRoot, { ...state, phase });
    }
    if (phase === "static_switched") {
      phase = "library_running";
      writeJournal(options.publicRoot, { ...state, phase });
    }
    if (phase === "library_running") {
      const libraryEnvironment = {
        PATH: "/usr/bin:/bin",
        LIBRARY_DATABASE_URL: process.env.LIBRARY_DATABASE_URL,
        LIBRARY_OSS_ECS_RAM_ROLE: process.env.LIBRARY_OSS_ECS_RAM_ROLE,
      };
      const libraryResponse = parseJSON(run(options.libraryActivator, ["--bundle", libraryBundle], { env: libraryEnvironment }), "Library activation response");
      const previousReleaseMatches = libraryResponse?.replayed === true
        ? libraryResponse.previous_release_id === ""
        : libraryResponse?.previous_release_id === (state.previous_release ?? "");
      if (libraryResponse?.release_id !== options.releaseID || !previousReleaseMatches || libraryResponse.material_count !== bundleEvidence.material_count || typeof libraryResponse.replayed !== "boolean") {
        fail("Library activation response is invalid");
      }
      phase = "library_committed";
      writeJournal(options.publicRoot, { ...state, phase });
    }
    if (phase === "database_running") {
      fail("retired Study catalog activation has an uncertain historical outcome; keep the maintenance fence and reconcile the recorded release before retrying");
    }
    replaceCurrent(options.publicRoot, join(finalRelease, "public"));
    atomicWrite(join(options.publicRoot, "ACTIVE_RELEASE"), `${options.releaseID}\n`, 0o444);
    removeRegular(join(options.publicRoot, "activation-journal.json"), "activation journal");
    removeRegular(fence, "maintenance fence");
  } catch (error) {
    if (phase === "prepared" || phase === "static_switched") {
      restoreCurrent(options.publicRoot, state.previous_target);
      restoreMarker(options.publicRoot, state.previous_release);
      removeRegular(join(options.publicRoot, "activation-journal.json"), "activation journal");
      removeRegular(fence, "maintenance fence");
    }
    throw error;
  }
  pruneOldReleases(options.sealedRoot, releasesRoot, options.releaseID, state.previous_release);
}

try {
  main();
} catch (error) {
  // A precheck reports only fixed identifiers, even when it cannot start.
  if (process.argv.includes(PRECHECK_OPTION)) process.stdout.write(`${recoveryLine("unknown", "precheck_unavailable")}\n${verdictLine("stop")}\n`);
  else console.error(`activate-henukit-materials: ${error.message}`);
  process.exit(1);
}
