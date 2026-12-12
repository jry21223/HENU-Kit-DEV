import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { chmodSync, closeSync, mkdtempSync, mkdirSync, openSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { spawnSync } from "node:child_process";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import test from "node:test";

const repositoryRoot = join(dirname(fileURLToPath(import.meta.url)), "..", "..", "..");
const templatePath = join(repositoryRoot, "services", "deploy-webhook", "deploy", "henukit-materials-orchestrate");
const acceptedSHA = "a".repeat(40);
const manifestBytes = Buffer.from("approved manifest fixture\n");
const manifestSHA = createHash("sha256").update(manifestBytes).digest("hex");
const releaseID = `${acceptedSHA}-${manifestSHA.slice(0, 16)}`;
const receiptSHA = "c".repeat(64);
const adminRequestID = "12345678-1234-4234-8234-123456789abc";

function shellLiteral(value) {
  return `'${value.replaceAll("'", "'\\''")}'`;
}

function executable(path, body) {
  writeFileSync(path, body, { mode: 0o700 });
  chmodSync(path, 0o700);
}

function createFixture({
  publishExit = 0,
  publishedReleaseID = releaseID,
  publishedReceiptSHA = receiptSHA,
  publishedAssetCount = 1,
  malformedPublishOutput = false,
  nonCanonicalAssetCount = false,
  admin = false,
} = {}) {
  const root = mkdtempSync(join(tmpdir(), "henukit-materials-orchestrate-"));
  const state = join(root, "state");
  const sealed = join(root, "sealed");
  mkdirSync(state, { mode: 0o700 });
  mkdirSync(join(state, "candidates"), { mode: 0o700 });
  mkdirSync(sealed, { mode: 0o700 });
  const auditRoot = join(root, "admin-resync");
  const publicRoot = join(root, "public");
  mkdirSync(auditRoot, { mode: 0o700 }); mkdirSync(publicRoot, { mode: 0o700 });
  const previousID = `${"0".repeat(40)}-${"1".repeat(16)}`;
  writeFileSync(join(publicRoot, "ACTIVE_RELEASE"), `${previousID}\n`);
  if (admin) {
    mkdirSync(join(auditRoot, adminRequestID), { mode: 0o700 });
    writeFileSync(join(auditRoot, "active"), `${adminRequestID}\n`, { mode: 0o400 });
    writeFileSync(join(auditRoot, adminRequestID, "approval.env"), `request_id=${adminRequestID}\nsha=${acceptedSHA}\nmanifest_sha256=${manifestSHA}\nrepository=jry21223/HENU-Final-Review\nref=refs/heads/main\nprevious_release=${previousID}\n`, { mode: 0o400 });
    mkdirSync(join(sealed, releaseID), { mode: 0o700 });
    writeFileSync(join(sealed, releaseID, "manifest.json"), manifestBytes, { mode: 0o400 });
  }
  const webhookConfig = join(root, "materials-webhook.env");
  const sealConfig = join(root, "materials-seal.env");
  writeFileSync(webhookConfig, [
    "HENUKIT_WEBHOOK_REPOSITORY=jry21223/HENU-Final-Review",
    "HENUKIT_WEBHOOK_BRANCH=main",
    `HENUKIT_WEBHOOK_STATE_DIR=${state}`,
    "HENUKIT_MATERIALS_SOURCE_REPOSITORY=https://example.test/HENU-Final-Review.git",
    `HENUKIT_MATERIALS_CANDIDATE_ROOT=${join(state, "candidates")}`,
    "",
  ].join("\n"), { mode: 0o600 });
  writeFileSync(sealConfig, [
    `HENUKIT_MATERIALS_SEALED_ROOT=${sealed}`,
    "HENUKIT_MATERIALS_SOURCE_REPOSITORY=https://example.test/HENU-Final-Review.git",
    "HENUKIT_MATERIALS_SOURCE_REF=refs/heads/main",
    "",
  ].join("\n"), { mode: 0o600 });

  const calls = join(root, "calls");
  const prepare = join(root, "henukit-materials-prepare");
  const seal = join(root, "henukit-materials-seal");
  const publishRelease = join(root, "henukit-materials-publish-release-oss");
  const activate = join(root, "henukit-materials-activate");
  const runuser = join(root, "runuser");
  let publishAttestation = malformedPublishOutput ? "not-json" : JSON.stringify({
    version: 1,
    state: "release_committed_not_activated",
    release_id: publishedReleaseID,
    receipt_sha256: publishedReceiptSHA,
    manifest_sha256: "d".repeat(64),
    inventory_sha256: "e".repeat(64),
    tree_sha256: "f".repeat(64),
    asset_count: publishedAssetCount,
    release_commit_sha256: "1".repeat(64),
  });
  if (nonCanonicalAssetCount) {
    publishAttestation = publishAttestation.replace('"asset_count":1', '"asset_count":050');
  }
  executable(prepare, `#!/bin/sh\nprintf 'prepare %s\\n' "$*" >> ${shellLiteral(calls)}\nprintf '{"reviewed_assets":1}\\nattempt_locator=.attempt.Ab1Cd2Ef3G\\n'\n`);
  executable(seal, `#!/bin/sh\nprintf 'seal %s\\n' "$*" >> ${shellLiteral(calls)}\nprintf '{"attempt_locator":".attempt.Ab1Cd2Ef3G","release_id":"${releaseID}","receipt_sha256":"${receiptSHA}"}\\n'\n`);
  executable(publishRelease, `#!/bin/sh\nprintf 'publish-release %s\\n' "$*" >> ${shellLiteral(calls)}\nprintf '%s\\n' ${shellLiteral(publishAttestation)}\nexit ${publishExit}\n`);
  executable(activate, `#!/bin/sh\nprintf 'activate %s\\n' "$*" >> ${shellLiteral(calls)}\n`);
  executable(runuser, "#!/bin/sh\nshift 3\nexec \"$@\"\n");

  let template = readFileSync(templatePath, "utf8");
  template = template.replace('readonly webhook_config="/etc/henukit-deploy/materials-webhook.env"', `readonly webhook_config=${shellLiteral(webhookConfig)}`);
  template = template.replace('readonly seal_config="/etc/henukit-deploy/materials-seal.env"', `readonly seal_config=${shellLiteral(sealConfig)}`);
  template = template.replace('readonly config_owner="0"', `readonly config_owner="${process.getuid()}"`);
  template = template.replace('readonly runtime_owner="0"', `readonly runtime_owner="${process.getuid()}"`);
  template = template.replace('readonly prepare_wrapper="/usr/local/libexec/henukit/henukit-materials-prepare"', `readonly prepare_wrapper=${shellLiteral(prepare)}`);
  template = template.replace('readonly seal_wrapper="/usr/local/libexec/henukit/henukit-materials-seal"', `readonly seal_wrapper=${shellLiteral(seal)}`);
  template = template.replace('readonly publish_release_wrapper="/usr/local/libexec/henukit/henukit-materials-publish-release-oss"', `readonly publish_release_wrapper=${shellLiteral(publishRelease)}`);
  template = template.replace('readonly activate_wrapper="/usr/local/libexec/henukit/henukit-materials-activate"', `readonly activate_wrapper=${shellLiteral(activate)}`);
  template = template.replace('readonly runuser_bin="/usr/sbin/runuser"', `readonly runuser_bin=${shellLiteral(runuser)}`);
  template = template.replace('readonly admin_audit_root="/opt/henukit-materials/admin-resync"', `readonly admin_audit_root=${shellLiteral(auditRoot)}`);
  template = template.replace('readonly public_root="/opt/henukit-materials/public"', `readonly public_root=${shellLiteral(publicRoot)}`);
  const wrapper = join(root, "henukit-materials-orchestrate");
  executable(wrapper, template);
  return { root, wrapper, calls, publishRelease, auditRoot, sealed, prepare, seal, runuser };
}

function invoke(fixture, sha = acceptedSHA, correlationFlag = "--delivery", correlation = "delivery-1", lockFD) {
  return spawnSync(fixture.wrapper, [
    "--sha", sha,
    correlationFlag, correlation,
    "--repository", "jry21223/HENU-Final-Review",
    "--ref", "refs/heads/main",
  ], {
    encoding: "utf8",
    env: { ...process.env, PATH: fixture.root, BASH_ENV: join(fixture.root, "attacker") },
    ...(lockFD === undefined ? {} : { stdio: ["pipe", "pipe", "pipe", "ignore", "ignore", "ignore", "ignore", "ignore", "ignore", lockFD] }),
  });
}

test("Linux root orchestration keeps its lock away from the unprivileged prepare process", { skip: process.platform !== "linux" || process.getuid() !== 0 }, () => {
  const fixture = createFixture();
  const lockPath = join(fixture.root, "lock"); writeFileSync(lockPath, "", { mode: 0o600 });
  const lockFD = openSync(lockPath, "r");
  try {
    executable(fixture.runuser, `#!/bin/sh\n/usr/sbin/runuser -u nobody -- /bin/sh -c 'test ! -e /proc/self/fd/9' || exit 71\nshift 3\nexec "$@"\n`);
    executable(fixture.prepare, `#!/bin/sh\ntest ! -e /proc/self/fd/9 || exit 72\nprintf 'attempt_locator=.attempt.Ab1Cd2Ef3G\\n'\n`);
    executable(fixture.seal, `#!/bin/sh\ntest -e /proc/self/fd/9 || exit 73\nprintf '{"attempt_locator":".attempt.Ab1Cd2Ef3G","release_id":"${releaseID}","receipt_sha256":"${receiptSHA}"}\\n'\n`);
    const result = invoke(fixture, acceptedSHA, "--delivery", "delivery-1", lockFD);
    assert.equal(result.status, 0, result.stderr);
  } finally { closeSync(lockFD); rmSync(fixture.root, { recursive: true, force: true }); }
});

test("admin recovery preserves its separate authority and binds the full approved manifest before publication", () => {
  const fixture = createFixture({ admin: true });
  try {
    const result = invoke(fixture, acceptedSHA, "--admin-request", adminRequestID);
    assert.equal(result.status, 0, result.stderr);
    assert.match(readFileSync(fixture.calls, "utf8"), new RegExp(`prepare --sha ${acceptedSHA} --admin-request ${adminRequestID}`));
    assert.equal(readFileSync(join(fixture.auditRoot, adminRequestID, "sealed-receipt.sha256"), "utf8"), `${receiptSHA}\n`);
    assert.equal(JSON.parse(readFileSync(join(fixture.auditRoot, adminRequestID, "publish-commit.json"))).release_id, releaseID);
  } finally { rmSync(fixture.root, { recursive: true, force: true }); }
});

test("admin recovery rejects changed sealed manifest bytes before any OSS publication", () => {
  const fixture = createFixture({ admin: true });
  try {
    const path = join(fixture.sealed, releaseID, "manifest.json");
    chmodSync(path, 0o600); writeFileSync(path, "changed after approval\n");
    const result = invoke(fixture, acceptedSHA, "--admin-request", adminRequestID);
    assert.notEqual(result.status, 0); assert.match(result.stderr, /manifest digest differs/);
    assert.doesNotMatch(readFileSync(fixture.calls, "utf8"), /publish-release|activate/);
  } finally { rmSync(fixture.root, { recursive: true, force: true }); }
});

test("root materials orchestration binds one accepted event through prepare, seal, complete OSS publish, and activate", () => {
  const fixture = createFixture();
  try {
    const result = invoke(fixture);
    assert.equal(result.status, 0, result.stderr);
    assert.equal(readFileSync(fixture.calls, "utf8"), [
      `prepare --sha ${acceptedSHA} --delivery delivery-1 --repository jry21223/HENU-Final-Review --ref refs/heads/main`,
      `seal --attempt .attempt.Ab1Cd2Ef3G --sha ${acceptedSHA}`,
      `publish-release --release-id ${releaseID} --receipt-sha256 ${receiptSHA}`,
      `activate --release-id ${releaseID} --receipt-sha256 ${receiptSHA}`,
      "",
    ].join("\n"));
  } finally {
    rmSync(fixture.root, { recursive: true, force: true });
  }
});

test("root materials orchestration accepts only a valid SHA from the verified event boundary", () => {
  const fixture = createFixture();
  try {
    const result = invoke(fixture, "not-a-sha");
    assert.notEqual(result.status, 0);
    assert.match(result.stderr, /event SHA is invalid/);
    assert.throws(() => readFileSync(fixture.calls, "utf8"), /ENOENT/);
  } finally {
    rmSync(fixture.root, { recursive: true, force: true });
  }
});

test("root materials orchestration refuses to start when the fixed complete OSS publisher is unavailable", () => {
  const fixture = createFixture();
  try {
    rmSync(fixture.publishRelease);
    const result = invoke(fixture);
    assert.notEqual(result.status, 0);
    assert.match(result.stderr, /keep the materials runner disabled and reinstall the signed materials runtime/);
    assert.throws(() => readFileSync(fixture.calls, "utf8"), /ENOENT/);
  } finally {
    rmSync(fixture.root, { recursive: true, force: true });
  }
});

test("root materials orchestration never activates a release without a complete OSS commit", () => {
  const fixture = createFixture({ publishExit: 1 });
  try {
    const result = invoke(fixture);
    assert.notEqual(result.status, 0);
    assert.match(result.stderr, /keep the materials runner disabled and follow the production runbook/);
    assert.equal(readFileSync(fixture.calls, "utf8"), [
      `prepare --sha ${acceptedSHA} --delivery delivery-1 --repository jry21223/HENU-Final-Review --ref refs/heads/main`,
      `seal --attempt .attempt.Ab1Cd2Ef3G --sha ${acceptedSHA}`,
      `publish-release --release-id ${releaseID} --receipt-sha256 ${receiptSHA}`,
      "",
    ].join("\n"));
  } finally {
    rmSync(fixture.root, { recursive: true, force: true });
  }
});

test("root materials orchestration rejects a non-canonical JSON asset count", () => {
  const fixture = createFixture({ nonCanonicalAssetCount: true });
  try {
    const result = invoke(fixture);
    assert.notEqual(result.status, 0);
    assert.match(result.stderr, /keep the materials runner disabled and follow the production runbook/);
    assert.doesNotMatch(readFileSync(fixture.calls, "utf8"), /^activate /m);
  } finally {
    rmSync(fixture.root, { recursive: true, force: true });
  }
});

test("root materials orchestration rejects a complete OSS attestation for another sealed identity", () => {
  const fixture = createFixture({ publishedReleaseID: `${"2".repeat(40)}-${"3".repeat(16)}` });
  try {
    const result = invoke(fixture);
    assert.notEqual(result.status, 0);
    assert.match(result.stderr, /keep the materials runner disabled and follow the production runbook/);
    assert.doesNotMatch(readFileSync(fixture.calls, "utf8"), /^activate /m);
  } finally {
    rmSync(fixture.root, { recursive: true, force: true });
  }
});

test("root materials orchestration rejects a complete OSS attestation for another sealed receipt", () => {
  const fixture = createFixture({ publishedReceiptSHA: "2".repeat(64) });
  try {
    const result = invoke(fixture);
    assert.notEqual(result.status, 0);
    assert.match(result.stderr, /keep the materials runner disabled and follow the production runbook/);
    assert.doesNotMatch(readFileSync(fixture.calls, "utf8"), /^activate /m);
  } finally {
    rmSync(fixture.root, { recursive: true, force: true });
  }
});

test("root materials orchestration rejects malformed complete OSS attestation output", () => {
  const fixture = createFixture({ malformedPublishOutput: true });
  try {
    const result = invoke(fixture);
    assert.notEqual(result.status, 0);
    assert.match(result.stderr, /keep the materials runner disabled and follow the production runbook/);
    assert.doesNotMatch(readFileSync(fixture.calls, "utf8"), /^activate /m);
  } finally {
    rmSync(fixture.root, { recursive: true, force: true });
  }
});

for (const count of [509, 1000]) {
  test(`root materials orchestration accepts a complete OSS attestation for ${count} reviewed materials`, () => {
    const fixture = createFixture({ publishedAssetCount: count });
    try {
      const result = invoke(fixture);
      assert.equal(result.status, 0, result.stderr);
      assert.match(readFileSync(fixture.calls, "utf8"), /^activate /m);
    } finally {
      rmSync(fixture.root, { recursive: true, force: true });
    }
  });
}

test("root materials orchestration rejects a complete OSS attestation above the Library cap", () => {
  const fixture = createFixture({ publishedAssetCount: 1001 });
  try {
    const result = invoke(fixture);
    assert.notEqual(result.status, 0);
    assert.match(result.stderr, /keep the materials runner disabled and follow the production runbook/);
    assert.doesNotMatch(readFileSync(fixture.calls, "utf8"), /^activate /m);
  } finally {
    rmSync(fixture.root, { recursive: true, force: true });
  }
});

test("signed materials runtime installer carries only the fixed orchestration chain", () => {
  const installer = readFileSync(join(repositoryRoot, "services", "deploy-webhook", "deploy", "install-materials-runtime.sh"), "utf8");
  for (const required of [
    "henukit-materials-orchestrate",
    "henukit-materials-prepare",
    "henukit-materials-seal",
    "henukit-materials-publish-release-oss",
    "henukit-materials-activate",
    "materials-oss-release",
    "prepare-henukit-materials.mjs",
    "seal-henukit-materials.mjs",
    "activate-henukit-materials.mjs",
    "materials-activate.env",
  ]) assert.match(installer, new RegExp(required.replaceAll(".", "\\.")), required);
  assert.doesNotMatch(installer, /python3-pptx|import pptx|command -v (?:soffice|libreoffice)/);
  assert.doesNotMatch(installer, /install .*convert-henukit-slides\.py/);
  assert.doesNotMatch(installer, /HENUKIT_MATERIALS_CONVERTER=/);
  assert.doesNotMatch(installer, /scripts\/ops\/(?:sync-henukit-materials\.sh|henukit-materials-sync\.sh)/);
  assert.doesNotMatch(installer, /go build|enable_materials_sync/);
  assert.match(installer, /systemctl disable --now henukit-materials-webhook\.path/);
});

test("materials runtime installer rejects duplicate values for each retired configuration key", () => {
  const installer = readFileSync(join(repositoryRoot, "services", "deploy-webhook", "deploy", "install-materials-runtime.sh"), "utf8");
  assert.match(installer, /for retired_key in "\$\{retired_keys\[@\]\}"/);
  assert.match(installer, /retired_key_occurrences.*-le 1/);
  assert.doesNotMatch(installer, /retired_key_count.*-le 6/);
});

test("materials runtime installer recoverably retires the old Study importer and credentials", () => {
  const installer = readFileSync(join(repositoryRoot, "services", "deploy-webhook", "deploy", "install-materials-runtime.sh"), "utf8");
  for (const retiredPath of [
    "/usr/local/libexec/henukit/import-henukit-materials.mjs",
    "/etc/henukit-deploy/materials-postgresql.conf",
    "/etc/henukit-deploy/materials-legacy-inventory.json",
  ]) assert.match(installer, new RegExp(retiredPath.replaceAll(".", "\\.")));
  assert.match(installer, /retired_dir="\/opt\/henukit-materials\/retired\/\$release_sha"/);
  assert.match(installer, /mv -T "\$source" "\$retired_target"/);
  assert.doesNotMatch(installer, /pg_dump|pg_restore|migrations\/study/);
});
