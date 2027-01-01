import assert from "node:assert/strict";
import { execFileSync, spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import {
  chmodSync,
  existsSync,
  lstatSync,
  mkdirSync,
  mkdtempSync,
  readdirSync,
  readFileSync,
  readlinkSync,
  rmSync,
  writeFileSync,
} from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

export const repoRoot = resolve(dirname(fileURLToPath(import.meta.url)), "../../..");
export const intakeScript = join(repoRoot, "scripts/ops/intake-henukit-materials-preparation.mjs");
export const compareScript = join(repoRoot, "scripts/ops/compare-henukit-materials.mjs");
export const sealScript = join(repoRoot, "scripts/ops/seal-henukit-materials.mjs");
export const activateScript = join(repoRoot, "scripts/ops/activate-henukit-materials.mjs");
export const bundleBuilder = join(repoRoot, "scripts/ops/build-henukit-library-activation-bundle.mjs");

export const sha256 = (bytes) => createHash("sha256").update(bytes).digest("hex");
export const canonicalJSON = (value) => Buffer.from(`${JSON.stringify(value, null, 2)}\n`, "utf8");

export function git(cwd, args) {
  return execFileSync("git", args, { cwd, encoding: "utf8" }).trim();
}

export function commitAll(cwd, message) {
  git(cwd, ["add", "-A"]);
  git(cwd, ["-c", "user.name=Fixture", "-c", "user.email=fixture@example.test", "commit", "-m", message]);
  return git(cwd, ["rev-parse", "HEAD"]);
}

export function removeTree(path) {
  if (!existsSync(path)) return;
  const restore = (cursor) => {
    const stat = lstatSync(cursor);
    if (stat.isSymbolicLink() || !stat.isDirectory()) return;
    chmodSync(cursor, (stat.mode & 0o777) | 0o700);
    for (const name of readdirSync(cursor)) restore(join(cursor, name));
  };
  restore(path);
  rmSync(path, { recursive: true, force: true });
}

export function writeExdevPreload(root) {
  const preloadPath = join(root, "exdev-preload.mjs");
  writeFileSync(
    preloadPath,
    `import fs from "node:fs";
import { syncBuiltinESMExports } from "node:module";
const realLinkSync = fs.linkSync;
fs.linkSync = (existingPath, newPath) => {
  if (String(newPath).includes("/releases/.incoming.")) {
    const err = new Error("EXDEV: cross-device link not permitted");
    err.code = "EXDEV";
    throw err;
  }
  return realLinkSync(existingPath, newPath);
};
syncBuiltinESMExports();
`,
    { mode: 0o600 },
  );
  return preloadPath;
}

const ISOLATED_LIBRARY_ACTIVATOR_BODY = `
const fault = JSON.parse(readFileSync(faultPath, "utf8"));

if (process.argv.includes("--check-db")) {
  if (fault.db_unreachable) {
    process.stderr.write("Library activation database is unavailable\\n");
    process.exit(1);
  }
  process.exit(0);
}

const bundlePath = process.argv[process.argv.indexOf("--bundle") + 1];
const bundle = JSON.parse(readFileSync(bundlePath, "utf8"));
const db = JSON.parse(readFileSync(dbPath, "utf8"));
const manifest = JSON.parse(Buffer.from(bundle.manifest_json, "base64").toString("utf8"));
const commit = JSON.parse(Buffer.from(bundle.release_commit_json, "base64").toString("utf8"));

const roleToType = {
  "复习讲义": "handout",
  "往年真题": "exam",
  "课件": "slides",
  "课件PPT": "slides",
  "题库练习": "exercise",
  "答案解析": "answer",
  "笔记总结": "note",
  "电子版教材": "textbook",
};
const manifestByPath = new Map();
for (const subject of manifest.subjects) {
  for (const asset of subject.assets) manifestByPath.set(asset.publicPath, asset);
}

const previous = db.active_release_id || "";
const replayed = previous === bundle.release_id;

if (!replayed) {
  db.active_release_id = bundle.release_id;
  db.catalog = commit.assets.map((item) => {
    const meta = manifestByPath.get(item.public_path) || {};
    return {
      public_path: item.public_path,
      sha256: item.sha256,
      bytes: item.bytes,
      material_type: roleToType[meta.role] || "handout",
      object_key: item.object_key,
      object_version_id: item.object_version_id,
    };
  });
  db.type_counts = {};
  for (const row of db.catalog) {
    db.type_counts[row.material_type] = (db.type_counts[row.material_type] || 0) + 1;
  }
  db.activation_events.push({
    release_id: bundle.release_id,
    previous_release_id: previous,
    material_count: db.catalog.length,
  });

  const activeHashes = new Set(db.catalog.map((item) => item.sha256));
  for (const sub of db.submissions) {
    if (!["pr_creating", "pr_open", "pr_failed", "published"].includes(sub.status)) continue;
    const net = sub.contribution_events.reduce((acc, ev) => acc + ev.delta, 0);
    const inCatalog = activeHashes.has(sub.sha256);
    if (inCatalog && net === 0) {
      if (sub.status === "published") {
        sub.published_release_id = bundle.release_id;
        sub.contribution_events.push({ delta: 1, reason: "republished", season_id: sub.season_id, release_id: bundle.release_id });
      } else {
        sub.status = "published";
        sub.season_id = db.active_season_id;
        sub.published_release_id = bundle.release_id;
        sub.contribution_events.push({ delta: 1, reason: "published", season_id: sub.season_id, release_id: bundle.release_id });
        const eventId = \`library:submission:\${sub.id}:published\`;
        if (!db.notification_outbox.some((n) => n.source_event_id === eventId)) {
          db.notification_outbox.push({
            source_service: "library",
            source_event_id: eventId,
            kind: "submission_published",
            submission_id: sub.id,
          });
        }
      }
    } else if (!inCatalog && net === 1) {
      sub.contribution_events.push({ delta: -1, reason: "removed_after_publish", season_id: sub.season_id, release_id: bundle.release_id });
    }
  }
  writeFileSync(dbPath, JSON.stringify(db, null, 2) + "\\n");
}

if (fault.drop_response_after_commit === "exit_nonzero") {
  process.stderr.write("injected response drop after Library DB commit (process exited 37)\\n");
  process.exit(37);
}
if (fault.drop_response_after_commit === "truncated_stdout") {
  process.stdout.write('{"release_id":"' + bundle.release_id);
  process.exit(0);
}

process.stdout.write(JSON.stringify({
  release_id: bundle.release_id,
  previous_release_id: replayed ? "" : previous,
  material_count: bundle.objects.length,
  replayed,
}) + "\\n");
`;

export function createDrillEnv() {
  const root = mkdtempSync(join(repoRoot, ".henukit-materials-740-test-"));
  const sourceRepo = join(root, "source");
  const sealedRoot = join(root, "sealed");
  const publicRoot = join(root, "public");
  const ossAuditRoot = join(root, "oss-audit");
  const ossObjectsRoot = join(root, "oss-objects");
  const activationStagingRoot = join(root, "activation-staging");
  for (const dir of [sourceRepo, sealedRoot, publicRoot, ossAuditRoot, ossObjectsRoot, activationStagingRoot]) {
    mkdirSync(dir, { recursive: true, mode: 0o700 });
  }
  git(root, ["init", "--initial-branch=main", sourceRepo]);

  const libraryDBPath = join(root, "library-db.json");
  const faultPath = join(root, "library-fault.json");
  writeFileSync(
    libraryDBPath,
    canonicalJSON({
      active_release_id: "",
      active_season_id: "season-2026-1",
      catalog: [],
      type_counts: {},
      activation_events: [],
      submissions: [],
      notification_outbox: [],
    }),
    { mode: 0o600 },
  );
  writeFileSync(faultPath, canonicalJSON({}), { mode: 0o600 });

  const libraryActivator = join(root, "library-activate-public-release");
  const activatorSource = `#!${process.execPath}
import { readFileSync, writeFileSync } from "node:fs";
const dbPath = ${JSON.stringify(libraryDBPath)};
const faultPath = ${JSON.stringify(faultPath)};
${ISOLATED_LIBRARY_ACTIVATOR_BODY}`;
  writeFileSync(libraryActivator, activatorSource, { mode: 0o700 });
  chmodSync(libraryActivator, 0o700);

  return {
    root,
    sourceRepo,
    sealedRoot,
    publicRoot,
    ossAuditRoot,
    ossObjectsRoot,
    activationStagingRoot,
    libraryDBPath,
    faultPath,
    libraryActivator,
    now: "2026-12-20T04:00:00.000Z",
  };
}

export function setFault(env, fault) {
  writeFileSync(env.faultPath, canonicalJSON(fault), { mode: 0o600 });
}

export function commitSourceRelease(env, { assets, pendingAssets = [], message }) {
  for (const entry of readdirSync(env.sourceRepo)) {
    if (entry === ".git") continue;
    rmSync(join(env.sourceRepo, entry), { recursive: true, force: true });
  }
  const subjectAssets = [];
  const evidenceAssets = [];
  for (const asset of assets) {
    const target = join(env.sourceRepo, ...asset.publicPath.split("/"));
    mkdirSync(dirname(target), { recursive: true });
    writeFileSync(target, asset.bytes);
    const entry = {
      role: asset.role || "复习讲义",
      title: asset.title || asset.publicPath.split("/").at(-1),
      publicPath: asset.publicPath,
      bytes: asset.bytes.length,
      sha256: sha256(asset.bytes),
    };
    if (asset.attribution) entry.attribution = asset.attribution;
    if (asset.reviewStatus) entry.reviewStatus = asset.reviewStatus;
    if (asset.licenseStatus) entry.licenseStatus = asset.licenseStatus;
    if (asset.sourceNote) entry.sourceNote = asset.sourceNote;
    subjectAssets.push(entry);
    evidenceAssets.push({
      publicPath: asset.publicPath,
      bytes: asset.bytes.length,
      sha256: sha256(asset.bytes),
      material_type: asset.material_type || "handout",
      privacy: asset.privacy || "public",
      textbook_license: asset.textbook_license || "not-applicable",
    });
  }
  for (const pending of pendingAssets) {
    const target = join(env.sourceRepo, ...pending.publicPath.split("/"));
    mkdirSync(dirname(target), { recursive: true });
    writeFileSync(target, pending.bytes);
    subjectAssets.push({
      role: "待复核资料",
      title: pending.title || pending.publicPath.split("/").at(-1),
      publicPath: pending.publicPath,
      bytes: pending.bytes.length,
      sha256: sha256(pending.bytes),
    });
  }
  const manifestBytes = canonicalJSON({
    version: 1,
    subjects: [{ name: "高等数学", assets: subjectAssets }],
  });
  writeFileSync(join(env.sourceRepo, "manifest.json"), manifestBytes);
  const commitSHA = commitAll(env.sourceRepo, message);
  const manifestSHA = sha256(manifestBytes);
  const releaseID = `${commitSHA}-${manifestSHA.slice(0, 16)}`;
  return { commitSHA, manifestSHA, releaseID, evidenceAssets };
}

export function runControlledPrepAndSeal(env, release, { delivery, locator, tag, publicRootArg = env.publicRoot } = {}) {
  const makeEvidence = (authority) => ({
    version: 1,
    kind: "materials-preparation-evidence",
    source: {
      repository: "jry21223/HENU-Final-Review",
      ref: "refs/heads/main",
      sha: release.commitSHA,
      manifest_sha256: release.manifestSHA,
    },
    pull: { authority, independent: true, validation: "independent", network_bytes: 1024, temp_disk_bytes: 2048 },
    assets: release.evidenceAssets,
  });
  const remotePath = join(env.root, `${tag}-remote-ev.json`);
  const origPath = join(env.root, `${tag}-orig-ev.json`);
  const compPath = join(env.root, `${tag}-comparison.json`);
  const receiptPath = join(env.root, `${tag}-receipt.json`);
  const auditPath = join(env.root, `${tag}-handoff-audit.json`);
  const remoteEv = makeEvidence("remote-prepared");
  writeFileSync(remotePath, canonicalJSON(remoteEv), { mode: 0o600 });
  writeFileSync(origPath, canonicalJSON(makeEvidence("cloud-original")), { mode: 0o600 });

  const compRes = spawnSync(process.execPath, [compareScript, "--prepared", remotePath, "--original", origPath, "--output", compPath], { encoding: "utf8" });
  const evidenceDigest = compRes.status === 0
    ? JSON.parse(readFileSync(compPath, "utf8")).evidence_sha256.prepared
    : sha256(Buffer.from(JSON.stringify({ source: remoteEv.source, assets: remoteEv.assets }), "utf8"));

  writeFileSync(
    receiptPath,
    canonicalJSON({
      version: 1,
      kind: "controlled-materials-preparation-receipt",
      delivery_id: delivery,
      routing_generation: 1,
      node_id: "wsl-approved-1",
      attempt_locator: locator,
      status: "prepared",
      issued_at: "2026-12-20T03:59:30.000Z",
      expires_at: "2026-12-20T04:05:00.000Z",
      evidence_sha256: evidenceDigest,
      evidence: remoteEv,
    }),
    { mode: 0o600 },
  );

  const intakeArgs = [
    intakeScript,
    "--mode", "intake",
    "--enable-experimental-remote-prep",
    "--repository", "jry21223/HENU-Final-Review",
    "--ref", "refs/heads/main",
    "--sha", release.commitSHA,
    "--delivery", delivery,
    "--expected-manifest-sha256", release.manifestSHA,
    "--approved-samples", release.commitSHA,
    "--approved-nodes", "wsl-approved-1",
    "--routing-generation", "1",
    "--now", env.now,
    "--receipt", receiptPath,
    "--audit-output", auditPath,
  ];
  if (compRes.status === 0) intakeArgs.push("--comparison", compPath);
  if (publicRootArg) intakeArgs.push("--public-root", publicRootArg);

  const intakeRes = spawnSync(process.execPath, intakeArgs, {
    encoding: "utf8",
    env: { ...process.env, HENUKIT_EXPERIMENTAL_CONTROLLED_REMOTE_PREP: "1" },
  });
  if (intakeRes.status !== 0) return { intakeRes, sealRes: null, sealOutput: null, auditPath };

  const sealRes = spawnSync(
    process.execPath,
    [sealScript, "--attempt", locator, "--sealed-root", env.sealedRoot, "--repository", env.sourceRepo, "--ref", "refs/heads/main", "--sha", release.commitSHA, "--sealed-owner", String(process.getuid())],
    { encoding: "utf8" },
  );
  return {
    intakeRes,
    sealRes,
    sealOutput: sealRes.status === 0 ? JSON.parse(sealRes.stdout) : null,
    auditPath,
  };
}

export function publishIsolatedOSS(env, releaseID, receiptSHA, { writeCommit = true, truncateAssets = null, commitState = "release_committed_not_activated" } = {}) {
  const sealedDir = join(env.sealedRoot, releaseID);
  const receipt = JSON.parse(readFileSync(join(sealedDir, "sealed-release.json"), "utf8"));
  const inventory = JSON.parse(readFileSync(join(sealedDir, "inventory.json"), "utf8"));
  const releaseAuditDir = join(env.ossAuditRoot, releaseID);
  const objectsAuditDir = join(releaseAuditDir, "objects");
  mkdirSync(objectsAuditDir, { recursive: true, mode: 0o700 });

  const limit = truncateAssets === null ? inventory.assets.length : truncateAssets;
  const assets = [];
  for (let i = 0; i < limit; i += 1) {
    const item = inventory.assets[i];
    const bytes = readFileSync(join(sealedDir, "public", ...item.public_path.split("/")));
    assert.equal(sha256(bytes), item.sha256);
    const objectKey = `releases/${releaseID}/receipts/${receiptSHA}/objects/${item.sha256}/${item.public_path}`;
    const versionID = `ver-${releaseID.slice(0, 8)}-${i + 1}`;
    const objectFile = join(env.ossObjectsRoot, `${sha256(Buffer.from(objectKey))}.${versionID}`);
    if (!existsSync(objectFile)) writeFileSync(objectFile, bytes, { mode: 0o400 });
    const objReceiptFile = join(objectsAuditDir, `${sha256(Buffer.from(item.public_path))}.json`);
    if (!existsSync(objReceiptFile)) {
      writeFileSync(
        objReceiptFile,
        canonicalJSON({
          version: 1, state: "published_not_activated", release_id: releaseID, receipt_sha256: receiptSHA,
          public_path: item.public_path, sha256: item.sha256, bytes: item.bytes, object_key: objectKey, object_version_id: versionID,
        }),
        { mode: 0o400 },
      );
    }
    assets.push({ public_path: item.public_path, sha256: item.sha256, bytes: item.bytes, object_key: objectKey, object_version_id: versionID });
  }
  if (writeCommit) {
    writeFileSync(
      join(releaseAuditDir, "release-commit.json"),
      canonicalJSON({
        version: 1, state: commitState, release_id: releaseID, receipt_sha256: receiptSHA,
        manifest_sha256: receipt.manifest_sha256, inventory_sha256: receipt.inventory_sha256,
        tree_sha256: receipt.tree_sha256, asset_count: assets.length, assets,
      }),
      { mode: 0o400 },
    );
  }
}

export function runActivate(env, releaseID, receiptSHA, { preloadPath = null } = {}) {
  const args = [];
  if (preloadPath) args.push("--import", pathToFileURL(preloadPath).href);
  args.push(
    activateScript,
    "--release-id", releaseID,
    "--receipt-sha256", receiptSHA,
    "--sealed-root", env.sealedRoot,
    "--public-root", env.publicRoot,
    "--oss-audit-root", env.ossAuditRoot,
    "--activation-staging-root", env.activationStagingRoot,
    "--bundle-builder", bundleBuilder,
    "--library-activator", env.libraryActivator,
    "--activation-owner", String(process.getuid()),
  );
  return spawnSync(process.execPath, args, {
    encoding: "utf8",
    env: {
      ...process.env,
      LIBRARY_DATABASE_URL: "postgres://isolated.invalid/library",
      LIBRARY_OSS_ECS_RAM_ROLE: "henukit-library-isolated",
      ISOLATED_LIBRARY_DB_PATH: env.libraryDBPath,
      ISOLATED_LIBRARY_FAULT_PATH: env.faultPath,
    },
  });
}

export function assertActiveReleaseConsistent(env, releaseID, expectedCount) {
  assert.equal(readFileSync(join(env.publicRoot, "ACTIVE_RELEASE"), "utf8"), `${releaseID}\n`);
  assert.equal(resolve(env.publicRoot, readlinkSync(join(env.publicRoot, "current"))), join(env.publicRoot, "releases", releaseID, "public"));
  assert.equal(existsSync(join(env.publicRoot, ".maintenance")), false);
  assert.equal(existsSync(join(env.publicRoot, "activation-journal.json")), false);

  const sealedDir = join(env.sealedRoot, releaseID);
  const installedDir = join(env.publicRoot, "releases", releaseID);
  const sealedReceipt = JSON.parse(readFileSync(join(sealedDir, "sealed-release.json"), "utf8"));
  const ossCommit = JSON.parse(readFileSync(join(env.ossAuditRoot, releaseID, "release-commit.json"), "utf8"));
  const derivedInv = JSON.parse(readFileSync(join(installedDir, "derived-inventory.json"), "utf8"));
  assert.deepEqual(derivedInv.assets, []);
  assert.deepEqual(readdirSync(join(installedDir, "slides")), []);

  const db = JSON.parse(readFileSync(env.libraryDBPath, "utf8"));
  assert.equal(db.active_release_id, releaseID);
  assert.equal(sealedReceipt.reviewed_assets, expectedCount);
  assert.equal(ossCommit.asset_count, expectedCount);
  assert.equal(db.catalog.length, expectedCount);
  const typeSum = Object.values(db.type_counts).reduce((a, b) => a + b, 0);
  assert.equal(typeSum, expectedCount);

  for (const row of db.catalog) {
    const sealedFile = join(sealedDir, "public", ...row.public_path.split("/"));
    const installedFile = join(installedDir, "public", ...row.public_path.split("/"));
    const sealedStat = lstatSync(sealedFile, { bigint: true });
    const installedStat = lstatSync(installedFile, { bigint: true });
    assert.equal(installedStat.dev, sealedStat.dev);
    assert.equal(installedStat.ino, sealedStat.ino);
    const installedBytes = readFileSync(installedFile);
    assert.equal(installedBytes.length, row.bytes);
    assert.equal(sha256(installedBytes), row.sha256);

    const ossBytes = readFileSync(join(env.ossObjectsRoot, `${sha256(Buffer.from(row.object_key))}.${row.object_version_id}`));
    assert.equal(ossBytes.length, row.bytes);
    assert.equal(sha256(ossBytes), row.sha256);
  }
  return db;
}
