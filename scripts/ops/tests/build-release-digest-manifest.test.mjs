import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";
import {
  assembleReleaseDigestManifest,
  verifyReleaseDigestManifest,
} from "../build-release-digest-manifest.mjs";
import {
  MANIFEST_SCHEMA_VERSION,
  computeServiceSourceHashes,
  loadInventory,
  planIncrementalBuild,
} from "../detect-changed-services.mjs";

const builderPath = fileURLToPath(
  new URL("../build-release-digest-manifest.mjs", import.meta.url),
);
const inventoryPath = fileURLToPath(
  new URL("../henukit-release-images.sh", import.meta.url),
);
const inventory = loadInventory(inventoryPath);

const REGISTRY = "registry.cn-shanghai.aliyuncs.com";
const NAMESPACE = "henukit";
const BASELINE_SHA = "b".repeat(40);
const TARGET_SHA = "a".repeat(40);
const RUNTIME_SHA256 = "9".repeat(64);

function makeBaseline() {
  const hashes = computeServiceSourceHashes(inventory, null);
  const services = {};
  inventory.forEach((item, idx) => {
    const digest = `sha256:${(idx + 1).toString(16).padStart(64, "0")}`;
    const repository = `${REGISTRY}/${NAMESPACE}/${item.image}`;
    services[item.name] = {
      image: item.image,
      service: item.service,
      role: item.role,
      repository,
      tag: BASELINE_SHA,
      digest,
      image_ref: `${repository}@${digest}`,
      source_hash: hashes[item.name],
      built_sha: BASELINE_SHA,
      rebuilt: true,
    };
  });
  return {
    schema_version: MANIFEST_SCHEMA_VERSION,
    release_sha: BASELINE_SHA,
    baseline_sha: null,
    created_at: "2026-12-26T00:00:00Z",
    registry: REGISTRY,
    namespace: NAMESPACE,
    runtime: {
      archive: `henukit-runtime-${BASELINE_SHA}.tar.gz`,
      sha256: "8".repeat(64),
    },
    services,
  };
}

test("assembles compact (<10 KB) verified 20-service manifest combining rebuilt and inherited digests", () => {
  const baseline = makeBaseline();
  const plan = planIncrementalBuild({
    inventory,
    targetSha: TARGET_SHA,
    baselineManifest: baseline,
    changedFiles: ["apps/portal/src/app/page.tsx"],
    registry: REGISTRY,
    namespace: NAMESPACE,
  });

  const newPortalDigest = `sha256:${"e".repeat(64)}`;
  const portalRepo = `${REGISTRY}/${NAMESPACE}/henukit-portal`;
  const manifest = assembleReleaseDigestManifest({
    inventory,
    releaseSha: TARGET_SHA,
    registry: REGISTRY,
    namespace: NAMESPACE,
    plan,
    builtRecords: [
      {
        name: "portal",
        image: "henukit-portal",
        repository: portalRepo,
        tag: TARGET_SHA,
        digest: newPortalDigest,
        image_ref: `${portalRepo}@${newPortalDigest}`,
        source_hash: plan.source_hashes.portal,
        built_sha: TARGET_SHA,
      },
    ],
    runtime: {
      archive: `henukit-runtime-${TARGET_SHA}.tar.gz`,
      sha256: RUNTIME_SHA256,
    },
  });

  const serialized = `${JSON.stringify(manifest)}\n`;
  assert.ok(
    Buffer.byteLength(serialized, "utf8") < 10 * 1024,
    `manifest must remain lightweight (<10 KB), got ${Buffer.byteLength(serialized, "utf8")} bytes`,
  );
  assert.equal(Object.keys(manifest.services).length, 20);
  assert.equal(manifest.services.portal.rebuilt, true);
  assert.equal(manifest.services.portal.digest, newPortalDigest);
  assert.equal(manifest.services.console.rebuilt, false);
  assert.equal(manifest.services.console.digest, baseline.services.console.digest);
  assert.equal(manifest.runtime.sha256, RUNTIME_SHA256);

  assert.equal(
    verifyReleaseDigestManifest(manifest, {
      inventory,
      expectedSha: TARGET_SHA,
      expectedRuntimeSha256: RUNTIME_SHA256,
      expectedRegistry: REGISTRY,
      expectedNamespace: NAMESPACE,
    }),
    true,
  );
});

test("fails closed when a changed service digest is missing or tampered", () => {
  const baseline = makeBaseline();
  const plan = planIncrementalBuild({
    inventory,
    targetSha: TARGET_SHA,
    baselineManifest: baseline,
    changedFiles: ["apps/portal/src/app/page.tsx"],
    registry: REGISTRY,
    namespace: NAMESPACE,
  });

  assert.throws(
    () =>
      assembleReleaseDigestManifest({
        inventory,
        releaseSha: TARGET_SHA,
        registry: REGISTRY,
        namespace: NAMESPACE,
        plan,
        builtRecords: [],
        runtime: {
          archive: `henukit-runtime-${TARGET_SHA}.tar.gz`,
          sha256: RUNTIME_SHA256,
        },
      }),
    /Missing built ACR digest record for changed service: portal/,
  );

  const portalRepo = `${REGISTRY}/${NAMESPACE}/henukit-portal`;
  const manifest = assembleReleaseDigestManifest({
    inventory,
    releaseSha: TARGET_SHA,
    registry: REGISTRY,
    namespace: NAMESPACE,
    plan,
    builtRecords: [
      {
        name: "portal",
        image: "henukit-portal",
        repository: portalRepo,
        tag: TARGET_SHA,
        digest: `sha256:${"e".repeat(64)}`,
        image_ref: `${portalRepo}@sha256:${"e".repeat(64)}`,
        source_hash: plan.source_hashes.portal,
        built_sha: TARGET_SHA,
      },
    ],
    runtime: {
      archive: `henukit-runtime-${TARGET_SHA}.tar.gz`,
      sha256: RUNTIME_SHA256,
    },
  });

  assert.throws(
    () =>
      verifyReleaseDigestManifest(manifest, {
        inventory,
        expectedSha: TARGET_SHA,
        expectedRuntimeSha256: "0".repeat(64),
      }),
    /runtime sha256 does not match/,
  );

  const mutated = structuredClone(manifest);
  mutated.services.portal.image_ref = `${portalRepo}@sha256:${"1".repeat(64)}`;
  assert.throws(
    () => verifyReleaseDigestManifest(mutated, { inventory, expectedSha: TARGET_SHA }),
    /image_ref mismatch/,
  );
});

test("CLI builds and verifies a 0-rebuild manifest (ops-only change)", () => {
  const dir = mkdtempSync(join(tmpdir(), "henukit-manifest-cli-"));
  try {
    const baseline = makeBaseline();
    const plan = planIncrementalBuild({
      inventory,
      targetSha: TARGET_SHA,
      baselineManifest: baseline,
      changedFiles: ["scripts/ops/watch-henukit-actions.sh"],
      registry: REGISTRY,
      namespace: NAMESPACE,
    });
    const planPath = join(dir, "plan.json");
    const builtDir = join(dir, "built");
    const runtimeChecksumPath = join(dir, `henukit-runtime-${TARGET_SHA}.tar.gz.sha256`);
    const outPath = join(dir, `henukit-release-digest-manifest-${TARGET_SHA}.json`);
    mkdirSync(builtDir);
    writeFileSync(planPath, JSON.stringify(plan));
    writeFileSync(
      runtimeChecksumPath,
      `${RUNTIME_SHA256}  henukit-runtime-${TARGET_SHA}.tar.gz\n`,
    );

    const buildRes = spawnSync(
      "node",
      [
        builderPath,
        "--sha",
        TARGET_SHA,
        "--registry",
        REGISTRY,
        "--namespace",
        NAMESPACE,
        "--plan",
        planPath,
        "--built-dir",
        builtDir,
        "--runtime-sha256-file",
        runtimeChecksumPath,
        "--output",
        outPath,
      ],
      { encoding: "utf8" },
    );
    assert.equal(buildRes.status, 0, buildRes.stderr);

    const parsed = JSON.parse(readFileSync(outPath, "utf8"));
    assert.equal(Object.values(parsed.services).filter((s) => s.rebuilt).length, 0);

    const verifyRes = spawnSync(
      "node",
      [
        builderPath,
        "--verify",
        outPath,
        "--sha",
        TARGET_SHA,
        "--runtime-sha256",
        RUNTIME_SHA256,
        "--registry",
        REGISTRY,
        "--namespace",
        NAMESPACE,
      ],
      { encoding: "utf8" },
    );
    assert.equal(verifyRes.status, 0, verifyRes.stderr);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});
