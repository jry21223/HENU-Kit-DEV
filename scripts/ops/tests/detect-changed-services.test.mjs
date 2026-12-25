import assert from "node:assert/strict";
import { execFileSync, spawnSync } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";
import {
  MANIFEST_SCHEMA_VERSION,
  PLAN_SCHEMA_VERSION,
  SERVICE_DEPENDENCY_RULES,
  computeServiceSourceHashes,
  loadInventory,
  planIncrementalBuild,
  validateDependencyCoverage,
} from "../detect-changed-services.mjs";

const detectorPath = fileURLToPath(
  new URL("../detect-changed-services.mjs", import.meta.url),
);
const inventoryPath = fileURLToPath(
  new URL("../henukit-release-images.sh", import.meta.url),
);
const inventory = loadInventory(inventoryPath);

const REGISTRY = "registry.cn-shanghai.aliyuncs.com";
const NAMESPACE = "henukit";
const BASELINE_SHA = "b".repeat(40);
const TARGET_SHA = "a".repeat(40);

function makeBaselineManifest({
  registry = REGISTRY,
  namespace = NAMESPACE,
  releaseSha = BASELINE_SHA,
  sourceHashes = null,
  overrides = {},
} = {}) {
  const computed = sourceHashes ?? computeServiceSourceHashes(inventory, null);
  const services = {};
  inventory.forEach((item, idx) => {
    const digestHex = idx.toString(16).padStart(64, "0");
    const digest = `sha256:${digestHex}`;
    const repository = `${registry}/${namespace}/${item.image}`;
    services[item.name] = {
      image: item.image,
      service: item.service,
      role: item.role,
      repository,
      tag: releaseSha,
      digest,
      image_ref: `${repository}@${digest}`,
      source_hash: computed[item.name],
      built_sha: releaseSha,
      rebuilt: true,
      ...(overrides[item.name] ?? {}),
    };
  });
  return {
    schema_version: MANIFEST_SCHEMA_VERSION,
    release_sha: releaseSha,
    baseline_sha: null,
    created_at: "2026-12-26T00:00:00Z",
    registry,
    namespace,
    runtime: {
      archive: `henukit-runtime-${releaseSha}.tar.gz`,
      sha256: "f".repeat(64),
    },
    services,
  };
}

test("dependency map strictly covers all 20 canonical inventory services and fails closed on omissions", () => {
  assert.equal(inventory.length, 20);
  validateDependencyCoverage(inventory);
  assert.equal(Object.keys(SERVICE_DEPENDENCY_RULES).length, 20);

  assert.throws(
    () =>
      validateDependencyCoverage([
        ...inventory,
        {
          name: "new-unmapped-service",
          image: "henukit-new-unmapped",
          service: "new-unmapped-service",
          role: "conditional",
          context: "services/new-unmapped",
          dockerfile: "services/new-unmapped/Dockerfile",
          build_args: "",
        },
      ]),
    /missing canonical inventory service\(s\): new-unmapped-service/,
  );
});

test("changing only apps/portal source rebuilds exactly 1 service (portal) and inherits 19 digests", () => {
  const baseline = makeBaselineManifest();
  const plan = planIncrementalBuild({
    inventory,
    targetSha: TARGET_SHA,
    baselineManifest: baseline,
    changedFiles: ["apps/portal/src/app/page.tsx", "apps/portal/src/components/Hero.tsx"],
    registry: REGISTRY,
    namespace: NAMESPACE,
  });

  assert.equal(plan.schema_version, PLAN_SCHEMA_VERSION);
  assert.equal(plan.full_rebuild, false);
  assert.equal(plan.baseline_sha, BASELINE_SHA);
  assert.deepEqual(plan.changed_services, ["portal"]);
  assert.equal(plan.reused_services.length, 19);
  assert.equal(plan.matrix.include.length, 1);
  assert.equal(plan.matrix.include[0].name, "portal");
  assert.equal(plan.inherited.portal, undefined);
  assert.equal(
    plan.inherited.console.image_ref,
    baseline.services.console.image_ref,
  );
  assert.equal(plan.inherited.console.rebuilt, false);
});

test("changing shared packages or JS workspace root files fans out to all affected JS services", () => {
  const baseline = makeBaselineManifest();
  for (const sharedPath of [
    "packages/design-tokens/tokens.css",
    "packages/api-contracts/openapi/portal-api.yaml",
    "pnpm-lock.yaml",
    "package.json",
    "pnpm-workspace.yaml",
    ".dockerignore",
    "apps/portal/package.json",
    "apps/console/package.json",
  ]) {
    const plan = planIncrementalBuild({
      inventory,
      targetSha: TARGET_SHA,
      baselineManifest: baseline,
      changedFiles: [sharedPath],
      registry: REGISTRY,
      namespace: NAMESPACE,
    });
    assert.deepEqual(
      plan.changed_services.slice().sort(),
      ["console", "portal"],
      `${sharedPath} must fan out to both console and portal`,
    );
    assert.equal(plan.reused_services.length, 18);
  }
});

test("changing shared Go contexts fans out to every service built from that directory", () => {
  const baseline = makeBaselineManifest();

  const platformPlan = planIncrementalBuild({
    inventory,
    targetSha: TARGET_SHA,
    baselineManifest: baseline,
    changedFiles: ["services/platform-core/internal/auth/session.go"],
    registry: REGISTRY,
    namespace: NAMESPACE,
  });
  assert.deepEqual(platformPlan.changed_services.slice().sort(), [
    "platform-core",
    "platform-mail-worker",
    "platform-smtp-provider",
  ]);
  assert.equal(platformPlan.reused_services.length, 17);

  const noticePlan = planIncrementalBuild({
    inventory,
    targetSha: TARGET_SHA,
    baselineManifest: baseline,
    changedFiles: ["services/notice/internal/store/pg.go"],
    registry: REGISTRY,
    namespace: NAMESPACE,
  });
  assert.deepEqual(noticePlan.changed_services.slice().sort(), [
    "notice",
    "notice-worker",
  ]);
  assert.equal(noticePlan.reused_services.length, 18);
});

test("changing only scripts/ops/, docs/, or workflow files builds 0 services and inherits all 20 digests", () => {
  const baseline = makeBaselineManifest();
  const plan = planIncrementalBuild({
    inventory,
    targetSha: TARGET_SHA,
    baselineManifest: baseline,
    changedFiles: [
      "scripts/ops/watch-henukit-actions.sh",
      "scripts/ops/deploy-henukit-artifact.sh",
      "scripts/ops/tests/watch-henukit-actions.test.mjs",
      "docs/operations/henukit-artifact-deployment.md",
      ".github/workflows/deploy-henukit.yml",
      "docker-compose.henukit.prebuilt.yml",
    ],
    registry: REGISTRY,
    namespace: NAMESPACE,
  });

  assert.equal(plan.full_rebuild, false);
  assert.equal(plan.reason, "no_service_changes");
  assert.deepEqual(plan.changed_services, []);
  assert.equal(plan.reused_services.length, 20);
  assert.deepEqual(plan.matrix.include, []);
  assert.equal(Object.keys(plan.inherited).length, 20);
});

test("full_rebuild, missing baseline, registry/namespace change, and source_hash drift fail safe to rebuilding", () => {
  const baseline = makeBaselineManifest();

  const forced = planIncrementalBuild({
    inventory,
    targetSha: TARGET_SHA,
    baselineManifest: baseline,
    changedFiles: ["docs/README.md"],
    fullRebuild: true,
    registry: REGISTRY,
    namespace: NAMESPACE,
  });
  assert.equal(forced.full_rebuild, true);
  assert.equal(forced.changed_services.length, 20);

  const noBaseline = planIncrementalBuild({
    inventory,
    targetSha: TARGET_SHA,
    baselineManifest: null,
    changedFiles: ["apps/portal/src/app/page.tsx"],
    registry: REGISTRY,
    namespace: NAMESPACE,
  });
  assert.equal(noBaseline.full_rebuild, true);
  assert.equal(noBaseline.reason, "no_baseline_manifest");
  assert.equal(noBaseline.changed_services.length, 20);

  const registryChanged = planIncrementalBuild({
    inventory,
    targetSha: TARGET_SHA,
    baselineManifest: baseline,
    changedFiles: [],
    registry: "registry.cn-beijing.aliyuncs.com",
    namespace: NAMESPACE,
  });
  assert.equal(registryChanged.full_rebuild, true);
  assert.equal(registryChanged.reason, "registry_changed");
  assert.equal(registryChanged.changed_services.length, 20);

  const tamperedEntry = makeBaselineManifest({
    overrides: {
      library: { digest: "sha256:not-a-valid-hex-digest" },
    },
  });
  const badDigestPlan = planIncrementalBuild({
    inventory,
    targetSha: TARGET_SHA,
    baselineManifest: tamperedEntry,
    changedFiles: [],
    registry: REGISTRY,
    namespace: NAMESPACE,
  });
  assert.deepEqual(badDigestPlan.changed_services, ["library"]);
  assert.equal(badDigestPlan.reused_services.length, 19);

  // Source hash drift forces rebuild even if changedFiles is empty
  const treeEntries = [
    { mode: "100644", objectHash: "1".repeat(40), path: "services/food/cmd/server/main.go" },
  ];
  const hashesWithTree = computeServiceSourceHashes(inventory, treeEntries);
  const baselineWithTree = makeBaselineManifest({ sourceHashes: hashesWithTree });
  const mutatedTree = [
    { mode: "100644", objectHash: "2".repeat(40), path: "services/food/cmd/server/main.go" },
  ];
  const driftPlan = planIncrementalBuild({
    inventory,
    targetSha: TARGET_SHA,
    baselineManifest: baselineWithTree,
    changedFiles: [],
    treeEntries: mutatedTree,
    registry: REGISTRY,
    namespace: NAMESPACE,
  });
  assert.deepEqual(driftPlan.changed_services, ["food"]);
  assert.match(driftPlan.reasons.food.join(","), /source_hash_changed/);
});

test("CLI writes plan JSON and GitHub Actions outputs accurately", () => {
  const dir = mkdtempSync(join(tmpdir(), "henukit-detect-cli-"));
  try {
    const baselinePath = join(dir, "baseline.json");
    const outputPath = join(dir, "plan.json");
    const ghOutputPath = join(dir, "github_output.txt");
    writeFileSync(baselinePath, JSON.stringify(makeBaselineManifest()));

    const res = spawnSync(
      "node",
      [
        detectorPath,
        "--target-sha",
        TARGET_SHA,
        "--baseline-manifest",
        baselinePath,
        "--changed-files",
        "apps/portal/src/app/page.tsx",
        "--registry",
        REGISTRY,
        "--namespace",
        NAMESPACE,
        "--output",
        outputPath,
        "--github-output",
        ghOutputPath,
      ],
      { encoding: "utf8" },
    );
    assert.equal(res.status, 0, res.stderr);
    const plan = JSON.parse(readFileSync(outputPath, "utf8"));
    assert.deepEqual(plan.changed_services, ["portal"]);
    const ghOut = readFileSync(ghOutputPath, "utf8");
    assert.match(ghOut, /^has_changes=true$/m);
    assert.match(ghOut, /^changed_count=1$/m);
    assert.match(ghOut, /^reused_count=19$/m);
    assert.match(ghOut, /^changed_services=portal$/m);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});
