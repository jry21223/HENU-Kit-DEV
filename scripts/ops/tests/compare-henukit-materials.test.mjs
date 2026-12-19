import assert from "node:assert/strict";
import { execFileSync, spawnSync } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import test from "node:test";

const command = join(dirname(fileURLToPath(import.meta.url)), "..", "compare-henukit-materials.mjs");
const sha = "a".repeat(40);
const manifest = "b".repeat(64);
const content = "c".repeat(64);

function evidence(authority, assets = [{ publicPath: "materials/outline.pdf", bytes: 12, sha256: content, material_type: "textbook", privacy: "private", textbook_license: "approved" }]) {
  return {
    version: 1,
    kind: "materials-preparation-evidence",
    source: { repository: "jry21223/HENU-Final-Review", ref: "refs/heads/main", sha, manifest_sha256: manifest },
    pull: { authority, independent: true, validation: "independent", network_bytes: 1200, temp_disk_bytes: 2400 },
    assets,
  };
}

function run(prepared, original) {
  const root = mkdtempSync(join(tmpdir(), "henukit-materials-compare-"));
  const preparedPath = join(root, "prepared.json");
  const originalPath = join(root, "original.json");
  writeFileSync(preparedPath, JSON.stringify(prepared));
  writeFileSync(originalPath, JSON.stringify(original));
  const result = spawnSync(process.execPath, [command, "--prepared", preparedPath, "--original", originalPath], { encoding: "utf8" });
  rmSync(root, { recursive: true, force: true });
  return result;
}

test("compares two independent fixed-source inventories and records non-publication boundaries", () => {
  const result = run(evidence("remote-prepared"), evidence("cloud-original"));
  assert.equal(result.status, 0, result.stderr);
  const report = JSON.parse(result.stdout);
  assert.equal(report.equal, true);
  assert.equal(report.boundaries.formal_publish_requested, false);
  assert.equal(report.boundaries.activation_requested, false);
  assert.equal(report.boundaries.cloud_revalidation_required, true);
  assert.equal(report.pull_cost.prepared.network_bytes, 1200);
  assert.equal(report.pull_cost.original.temp_disk_bytes, 2400);
  assert.match(report.evidence_sha256.prepared, /^[a-f0-9]{64}$/);
});

test("locates missing, extra, changed, and same-content-different-path results", () => {
  const prepared = evidence("remote-prepared", [
    { publicPath: "materials/renamed.pdf", bytes: 12, sha256: content, material_type: "textbook", privacy: "private", textbook_license: "approved" },
    { publicPath: "materials/extra.pdf", bytes: 4, sha256: "d".repeat(64), material_type: "handout", privacy: "public", textbook_license: "not-applicable" },
  ]);
  const original = evidence("cloud-original", [
    { publicPath: "materials/outline.pdf", bytes: 12, sha256: content, material_type: "textbook", privacy: "private", textbook_license: "approved" },
    { publicPath: "materials/missing.pdf", bytes: 8, sha256: "e".repeat(64), material_type: "exam", privacy: "private", textbook_license: "not-applicable" },
  ]);
  const result = run(prepared, original);
  assert.equal(result.status, 2);
  const kinds = JSON.parse(result.stdout).differences.map((item) => item.kind);
  assert.deepEqual(kinds, ["same_content_different_path", "extra", "missing"]);
});

test("rejects ref drift, duplicate paths, and duplicate content before comparison", () => {
  const drifted = evidence("cloud-original");
  drifted.source.sha = "f".repeat(40);
  const drift = run(evidence("remote-prepared"), drifted);
  assert.equal(drift.status, 1);
  assert.match(drift.stderr, /fixed source identity differs at sha/);

  const duplicate = evidence("remote-prepared", [
    { publicPath: "materials/a.pdf", bytes: 1, sha256: content, material_type: "handout", privacy: "private", textbook_license: "not-applicable" },
    { publicPath: "materials/a.pdf", bytes: 1, sha256: "d".repeat(64), material_type: "handout", privacy: "private", textbook_license: "not-applicable" },
  ]);
  const duplicateResult = run(duplicate, evidence("cloud-original"));
  assert.equal(duplicateResult.status, 1);
  assert.match(duplicateResult.stderr, /duplicate asset path/);

  const duplicateHash = evidence("remote-prepared", [
    { publicPath: "materials/a.pdf", bytes: 1, sha256: content, material_type: "handout", privacy: "private", textbook_license: "not-applicable" },
    { publicPath: "materials/b.pdf", bytes: 1, sha256: content, material_type: "handout", privacy: "private", textbook_license: "not-applicable" },
  ]);
  const duplicateHashResult = run(duplicateHash, evidence("cloud-original"));
  assert.equal(duplicateHashResult.status, 1);
  assert.match(duplicateHashResult.stderr, /duplicate asset SHA-256/);
});

test("requires independent cloud validation and rejects unsafe or incomplete evidence", () => {
  const notIndependent = evidence("cloud-original");
  notIndependent.pull.independent = false;
  const result = run(evidence("remote-prepared"), notIndependent);
  assert.equal(result.status, 1);
  assert.match(result.stderr, /independent cloud-original pull/);

  const unsafe = evidence("remote-prepared", [{ publicPath: "../outside.pdf", bytes: 1, sha256: content, material_type: "handout", privacy: "private", textbook_license: "not-applicable" }]);
  const unsafeResult = run(unsafe, evidence("cloud-original"));
  assert.equal(unsafeResult.status, 1);
  assert.match(unsafeResult.stderr, /publicPath is unsafe/);

  const incomplete = evidence("remote-prepared");
  delete incomplete.assets[0].textbook_license;
  const incompleteResult = run(incomplete, evidence("cloud-original"));
  assert.equal(incompleteResult.status, 1);
  assert.match(incompleteResult.stderr, /missing textbook license/);
});

test("writes an explicit comparison report only to a new absolute destination", () => {
  const root = mkdtempSync(join(tmpdir(), "henukit-materials-compare-output-"));
  try {
    const preparedPath = join(root, "prepared.json");
    const originalPath = join(root, "original.json");
    const reportPath = join(root, "report.json");
    writeFileSync(preparedPath, JSON.stringify(evidence("remote-prepared")));
    writeFileSync(originalPath, JSON.stringify(evidence("cloud-original")));
    const result = spawnSync(process.execPath, [command, "--prepared", preparedPath, "--original", originalPath, "--output", reportPath], { encoding: "utf8" });
    assert.equal(result.status, 0, result.stderr);
    assert.equal(JSON.parse(readFileSync(reportPath, "utf8")).kind, "materials-preparation-comparison");
    const relative = spawnSync(process.execPath, [command, "--prepared", preparedPath, "--original", originalPath, "--output", "report.json"], { encoding: "utf8", cwd: root });
    assert.equal(relative.status, 1);
    assert.match(relative.stderr, /absolute path/);
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
});
