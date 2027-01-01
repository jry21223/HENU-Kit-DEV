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
  symlinkSync,
  writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, relative, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import test from "node:test";

const repoRoot = resolve(dirname(fileURLToPath(import.meta.url)), "../../..");
const intakeScript = join(repoRoot, "scripts/ops/intake-henukit-materials-preparation.mjs");
const compareScript = join(repoRoot, "scripts/ops/compare-henukit-materials.mjs");
const prepareScript = join(repoRoot, "scripts/ops/prepare-henukit-materials.mjs");
const sealScript = join(repoRoot, "scripts/ops/seal-henukit-materials.mjs");
const activateScript = join(repoRoot, "scripts/ops/activate-henukit-materials.mjs");
const bundleBuilder = join(repoRoot, "scripts/ops/build-henukit-library-activation-bundle.mjs");

const sha256 = (bytes) => createHash("sha256").update(bytes).digest("hex");
const canonicalJSON = (value) => Buffer.from(`${JSON.stringify(value, null, 2)}\n`, "utf8");

function git(cwd, args) {
  return execFileSync("git", args, { cwd, encoding: "utf8" }).trim();
}

function commitAll(cwd, message) {
  git(cwd, ["add", "."]);
  git(cwd, ["-c", "user.name=Fixture", "-c", "user.email=fixture@example.test", "commit", "-m", message]);
  return git(cwd, ["rev-parse", "HEAD"]);
}

function writeExecutable(path, body) {
  writeFileSync(path, body, { mode: 0o700 });
  chmodSync(path, 0o700);
}

function removeTree(path) {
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

function createIsolatedEnvironment() {
  const root = mkdtempSync(join(repoRoot, ".henukit-materials-intake-test-"));
  const sourceRepo = join(root, "source");
  const sealedRoot = join(root, "sealed");
  const publicRoot = join(root, "public");
  const ossAuditRoot = join(root, "oss-audit");
  const ossObjectsRoot = join(root, "oss-objects");
  const activationStagingRoot = join(root, "activation-staging");
  const previousReleaseID = `${"0".repeat(40)}-${"1".repeat(16)}`;
  const previousPublic = join(publicRoot, "releases", previousReleaseID, "public");

  for (const dir of [
    join(sourceRepo, "软件工程"),
    sealedRoot,
    publicRoot,
    ossAuditRoot,
    ossObjectsRoot,
    activationStagingRoot,
    previousPublic,
  ]) {
    mkdirSync(dir, { recursive: true, mode: 0o700 });
  }

  writeFileSync(join(previousPublic, "previous.pdf"), "previous live release\n", { mode: 0o444 });
  symlinkSync(relative(publicRoot, previousPublic), join(publicRoot, "current"));
  writeFileSync(join(publicRoot, "ACTIVE_RELEASE"), `${previousReleaseID}\n`, { mode: 0o444 });

  const handoutBytes = Buffer.from("%PDF-1.4\nreviewed handout material\n", "utf8");
  const textbookBytes = Buffer.from("%PDF-1.4\nauthorized textbook material\n", "utf8");
  const pendingBytes = Buffer.from("%PDF-1.4\npending review excluded\n", "utf8");
  const handoutPath = "软件工程/复习讲义.pdf";
  const textbookPath = "软件工程/授权教材.pdf";
  const pendingPath = "软件工程/待复核笔记.pdf";

  writeFileSync(join(sourceRepo, handoutPath), handoutBytes);
  writeFileSync(join(sourceRepo, textbookPath), textbookBytes);
  writeFileSync(join(sourceRepo, pendingPath), pendingBytes);

  const manifestDoc = {
    version: 1,
    subjects: [
      {
        name: "软件工程",
        assets: [
          {
            role: "复习讲义",
            title: "软件工程_复习讲义",
            publicPath: handoutPath,
            bytes: handoutBytes.length,
            sha256: sha256(handoutBytes),
          },
          {
            role: "电子版教材",
            title: "软件工程_授权教材",
            publicPath: textbookPath,
            bytes: textbookBytes.length,
            sha256: sha256(textbookBytes),
            reviewStatus: "verified",
            licenseStatus: "authorized-redistribution",
            sourceNote: "synthetic isolated license note",
          },
          {
            role: "待复核资料",
            title: "软件工程_待复核笔记",
            publicPath: pendingPath,
            bytes: pendingBytes.length,
            sha256: sha256(pendingBytes),
          },
        ],
      },
    ],
  };
  const manifestBytes = canonicalJSON(manifestDoc);
  writeFileSync(join(sourceRepo, "manifest.json"), manifestBytes);
  git(root, ["init", "--initial-branch=main", sourceRepo]);
  const commitSHA = commitAll(sourceRepo, "approved reviewed materials sample");
  const manifestSHA = sha256(manifestBytes);
  const releaseID = `${commitSHA}-${manifestSHA.slice(0, 16)}`;

  const evidenceAssets = [
    {
      publicPath: handoutPath,
      bytes: handoutBytes.length,
      sha256: sha256(handoutBytes),
      material_type: "handout",
      privacy: "public",
      textbook_license: "not-applicable",
    },
    {
      publicPath: textbookPath,
      bytes: textbookBytes.length,
      sha256: sha256(textbookBytes),
      material_type: "textbook",
      privacy: "private",
      textbook_license: "approved",
    },
  ];
  const makeEvidence = (authority) => ({
    version: 1,
    kind: "materials-preparation-evidence",
    source: {
      repository: "jry21223/HENU-Final-Review",
      ref: "refs/heads/main",
      sha: commitSHA,
      manifest_sha256: manifestSHA,
    },
    pull: {
      authority,
      independent: true,
      validation: "independent",
      network_bytes: 2048,
      temp_disk_bytes: 4096,
    },
    assets: evidenceAssets,
  });

  const remoteEvidence = makeEvidence("remote-prepared");
  const originalEvidence = makeEvidence("cloud-original");
  const remoteEvidencePath = join(root, "remote-evidence.json");
  const originalEvidencePath = join(root, "original-evidence.json");
  const comparisonPath = join(root, "comparison-report.json");
  writeFileSync(remoteEvidencePath, canonicalJSON(remoteEvidence), { mode: 0o600 });
  writeFileSync(originalEvidencePath, canonicalJSON(originalEvidence), { mode: 0o600 });

  const compareRun = spawnSync(
    process.execPath,
    [compareScript, "--prepared", remoteEvidencePath, "--original", originalEvidencePath, "--output", comparisonPath],
    { encoding: "utf8" },
  );
  assert.equal(compareRun.status, 0, compareRun.stderr);
  const comparisonReport = JSON.parse(readFileSync(comparisonPath, "utf8"));

  const now = "2026-12-20T04:00:00.000Z";
  const receipt = {
    version: 1,
    kind: "controlled-materials-preparation-receipt",
    delivery_id: "delivery-isolated-739",
    routing_generation: 1,
    node_id: "wsl-approved-1",
    attempt_locator: ".attempt.Ab1Cd2Ef3G",
    status: "prepared",
    issued_at: "2026-12-20T03:59:30.000Z",
    expires_at: "2026-12-20T04:05:00.000Z",
    evidence_sha256: comparisonReport.evidence_sha256.prepared,
    evidence: remoteEvidence,
  };
  const receiptPath = join(root, "controlled-receipt.json");
  writeFileSync(receiptPath, canonicalJSON(receipt), { mode: 0o600 });

  // Isolated Library activator simulating catalog activation, download store, and submission convergence.
  const libraryDBPath = join(root, "library-db.json");
  writeFileSync(
    libraryDBPath,
    canonicalJSON({
      active_release_id: previousReleaseID,
      catalog: [],
      submissions: [
        {
          id: "sub-approved-pr-open",
          status: "pr_open",
          sha256: sha256(handoutBytes),
          contribution_events: [],
        },
        {
          id: "sub-pending-review",
          status: "pending_review",
          sha256: sha256(pendingBytes),
          contribution_events: [],
        },
        {
          id: "sub-rejected",
          status: "rejected",
          sha256: sha256(textbookBytes),
          contribution_events: [],
        },
      ],
    }),
    { mode: 0o600 },
  );

  const libraryActivator = join(root, "library-activate-public-release");
  writeExecutable(
    libraryActivator,
    `#!${process.execPath}
import { readFileSync, writeFileSync } from "node:fs";
if (process.argv.includes("--check-db")) process.exit(0);
const bundlePath = process.argv[process.argv.indexOf("--bundle") + 1];
const bundle = JSON.parse(readFileSync(bundlePath, "utf8"));
const dbPath = ${JSON.stringify(libraryDBPath)};
const db = JSON.parse(readFileSync(dbPath, "utf8"));
const manifest = JSON.parse(Buffer.from(bundle.manifest_json, "base64").toString("utf8"));
const commit = JSON.parse(Buffer.from(bundle.release_commit_json, "base64").toString("utf8"));
const previous = db.active_release_id || "";
const replayed = previous === bundle.release_id;
const activeHashes = new Set(commit.assets.map((item) => item.sha256));
db.active_release_id = bundle.release_id;
db.catalog = commit.assets.map((item) => ({
  public_path: item.public_path,
  sha256: item.sha256,
  bytes: item.bytes,
  object_key: item.object_key,
  object_version_id: item.object_version_id,
}));
db.manifest_subject_count = manifest.subjects.length;
for (const sub of db.submissions) {
  if (["pr_creating", "pr_open", "pr_failed"].includes(sub.status) && activeHashes.has(sub.sha256)) {
    sub.status = "published";
    sub.published_release_id = bundle.release_id;
    sub.contribution_events.push({ delta: 1, reason: "published", release_id: bundle.release_id });
  }
}
writeFileSync(dbPath, JSON.stringify(db, null, 2) + "\\n");
process.stdout.write(JSON.stringify({
  release_id: bundle.release_id,
  previous_release_id: replayed ? "" : previous,
  material_count: bundle.objects.length,
  replayed,
}) + "\\n");
`,
  );

  return {
    root,
    sourceRepo,
    sealedRoot,
    publicRoot,
    ossAuditRoot,
    ossObjectsRoot,
    activationStagingRoot,
    previousReleaseID,
    previousPublic,
    commitSHA,
    manifestSHA,
    releaseID,
    handoutPath,
    handoutBytes,
    textbookPath,
    textbookBytes,
    pendingPath,
    remoteEvidence,
    comparisonPath,
    comparisonReport,
    receipt,
    receiptPath,
    now,
    libraryDBPath,
    libraryActivator,
  };
}

function publishIsolatedOSS(env, releaseID, receiptSHA, { writeCommit = true } = {}) {
  const sealedDir = join(env.sealedRoot, releaseID);
  const receipt = JSON.parse(readFileSync(join(sealedDir, "sealed-release.json"), "utf8"));
  const inventory = JSON.parse(readFileSync(join(sealedDir, "inventory.json"), "utf8"));
  const releaseAuditDir = join(env.ossAuditRoot, releaseID);
  const objectsAuditDir = join(releaseAuditDir, "objects");
  mkdirSync(objectsAuditDir, { recursive: true, mode: 0o700 });

  const assets = [];
  for (let i = 0; i < inventory.assets.length; i += 1) {
    const item = inventory.assets[i];
    const bytes = readFileSync(join(sealedDir, "public", ...item.public_path.split("/")));
    assert.equal(sha256(bytes), item.sha256);
    const objectKey = `releases/${releaseID}/receipts/${receiptSHA}/objects/${item.sha256}/${item.public_path}`;
    const versionID = `v-isolated-${i + 1}`;
    const storedPath = join(env.ossObjectsRoot, `${sha256(Buffer.from(objectKey))}.${versionID}`);
    writeFileSync(storedPath, bytes, { mode: 0o400 });
    const objReceipt = {
      version: 1,
      state: "published_not_activated",
      release_id: releaseID,
      receipt_sha256: receiptSHA,
      public_path: item.public_path,
      sha256: item.sha256,
      bytes: item.bytes,
      object_key: objectKey,
      object_version_id: versionID,
    };
    writeFileSync(join(objectsAuditDir, `${sha256(Buffer.from(item.public_path))}.json`), canonicalJSON(objReceipt), { mode: 0o400 });
    assets.push({
      public_path: item.public_path,
      sha256: item.sha256,
      bytes: item.bytes,
      object_key: objectKey,
      object_version_id: versionID,
    });
  }

  if (writeCommit) {
    const commit = {
      version: 1,
      state: "release_committed_not_activated",
      release_id: releaseID,
      receipt_sha256: receiptSHA,
      manifest_sha256: receipt.manifest_sha256,
      inventory_sha256: receipt.inventory_sha256,
      tree_sha256: receipt.tree_sha256,
      asset_count: assets.length,
      assets,
    };
    writeFileSync(join(releaseAuditDir, "release-commit.json"), canonicalJSON(commit), { mode: 0o400 });
  }
}

function runIntake(env, extraArgs = [], extraEnv = {}) {
  return spawnSync(
    process.execPath,
    [
      intakeScript,
      "--repository", "jry21223/HENU-Final-Review",
      "--ref", "refs/heads/main",
      "--sha", env.commitSHA,
      "--delivery", "delivery-isolated-739",
      "--expected-manifest-sha256", env.manifestSHA,
      "--approved-samples", env.commitSHA,
      "--approved-nodes", "wsl-approved-1",
      "--routing-generation", "1",
      "--now", env.now,
      ...extraArgs,
    ],
    {
      encoding: "utf8",
      env: { ...process.env, ...extraEnv },
    },
  );
}

function parseHandoffStdout(stdout) {
  const lines = stdout.trim().split("\n");
  const locatorLine = lines.at(-1);
  assert.match(locatorLine, /^attempt_locator=(\.attempt\.[A-Za-z0-9]{10})$/);
  const jsonText = lines.slice(0, -1).join("\n");
  return {
    handoff: JSON.parse(jsonText),
    attemptLocator: locatorLine.slice("attempt_locator=".length),
  };
}

test("default-off protection blocks controlled remote intake and keeps cloud original preparation untouched", () => {
  const env = createIsolatedEnvironment();
  try {
    // Direct intake fails closed without both explicit opt-in flag and env variable.
    const blocked = runIntake(env, [
      "--mode", "intake",
      "--receipt", env.receiptPath,
      "--comparison", env.comparisonPath,
    ]);
    assert.notEqual(blocked.status, 0);
    assert.match(blocked.stderr, /disabled by default/);

    // Flag alone without env variable also stays disabled.
    const flagOnly = runIntake(env, [
      "--mode", "intake",
      "--enable-experimental-remote-prep",
      "--receipt", env.receiptPath,
      "--comparison", env.comparisonPath,
    ]);
    assert.notEqual(flagOnly.status, 0);
    assert.match(flagOnly.stderr, /disabled by default/);

    // Auto mode without opt-in stays on original cloud prepare-henukit-materials.mjs.
    const candidateDir = join(env.root, "default-cloud-candidate");
    const autoDefault = runIntake(env, [
      "--mode", "auto",
      "--receipt", env.receiptPath,
      "--comparison", env.comparisonPath,
      "--cloud-prepare-script", prepareScript,
      "--source-repository", env.sourceRepo,
      "--candidate-dir", candidateDir,
    ]);
    assert.equal(autoDefault.status, 0, autoDefault.stderr);
    const { handoff } = parseHandoffStdout(autoDefault.stdout);
    assert.equal(handoff.preparation_mode, "cloud-original");
    assert.equal(handoff.experimental_remote_prep_enabled, false);
    assert.equal(existsSync(join(candidateDir, "READY")), true);
  } finally {
    removeTree(env.root);
  }
});

test("controlled remote preparation replaces unprivileged prepare and completes isolated seal, OSS commit, activation, and read-back", () => {
  const env = createIsolatedEnvironment();
  try {
    const cloudMarker = join(env.root, "cloud-prepare-should-not-run");
    const fakeCloudPrepare = join(env.root, "fake-prepare.mjs");
    writeFileSync(fakeCloudPrepare, `import { writeFileSync } from "node:fs"; writeFileSync(${JSON.stringify(cloudMarker)}, "ran");`, { mode: 0o600 });

    const auditOutput = join(env.root, "handoff-audit.json");
    const intake = runIntake(
      env,
      [
        "--mode", "auto",
        "--enable-experimental-remote-prep",
        "--receipt", env.receiptPath,
        "--comparison", env.comparisonPath,
        "--cloud-prepare-script", fakeCloudPrepare,
        "--source-repository", env.sourceRepo,
        "--candidate-dir", join(env.root, "unused-candidate"),
        "--audit-output", auditOutput,
      ],
      { HENUKIT_EXPERIMENTAL_CONTROLLED_REMOTE_PREP: "1" },
    );
    assert.equal(intake.status, 0, intake.stderr);
    assert.equal(existsSync(auditOutput), true);
    assert.equal(JSON.parse(readFileSync(auditOutput, "utf8")).evidence_sha256, env.comparisonReport.evidence_sha256.prepared);
    const overwriteAttempt = runIntake(
      env,
      [
        "--mode", "intake",
        "--enable-experimental-remote-prep",
        "--receipt", env.receiptPath,
        "--comparison", env.comparisonPath,
        "--audit-output", auditOutput,
      ],
      { HENUKIT_EXPERIMENTAL_CONTROLLED_REMOTE_PREP: "1" },
    );
    assert.notEqual(overwriteAttempt.status, 0, "audit output must never overwrite an existing file");
    assert.equal(existsSync(cloudMarker), false, "verified controlled preparation should replace the unprivileged cloud prepare step");
    const { handoff, attemptLocator } = parseHandoffStdout(intake.stdout);
    assert.equal(handoff.preparation_mode, "controlled-remote-evidence");
    assert.equal(handoff.cloud_independent_seal_required, true);
    assert.equal(handoff.candidate_dir_consumed, false);
    assert.equal(handoff.delivery_id, "delivery-isolated-739");
    assert.equal(handoff.evidence_sha256, env.comparisonReport.evidence_sha256.prepared);
    assert.equal(attemptLocator, ".attempt.Ab1Cd2Ef3G");

    // Formal sealing independently pulls the fixed source repository/ref/SHA without touching any candidate directory.
    const seal = spawnSync(
      process.execPath,
      [
        sealScript,
        "--attempt", attemptLocator,
        "--sealed-root", env.sealedRoot,
        "--repository", env.sourceRepo,
        "--ref", "refs/heads/main",
        "--sha", env.commitSHA,
        "--sealed-owner", String(process.getuid()),
      ],
      { encoding: "utf8" },
    );
    assert.equal(seal.status, 0, seal.stderr);
    const sealOutput = JSON.parse(seal.stdout);
    assert.equal(sealOutput.attempt_locator, attemptLocator);
    assert.equal(sealOutput.release_id, env.releaseID);
    assert.equal(existsSync(join(env.sealedRoot, env.releaseID, "public", env.pendingPath)), false);

    // Complete isolated OSS publication writes release-commit.json binding exact object_key + object_version_id.
    publishIsolatedOSS(env, sealOutput.release_id, sealOutput.receipt_sha256, { writeCommit: true });

    // Real activate-henukit-materials.mjs + real build-henukit-library-activation-bundle.mjs + isolated Library activator.
    const activate = spawnSync(
      process.execPath,
      [
        activateScript,
        "--release-id", sealOutput.release_id,
        "--receipt-sha256", sealOutput.receipt_sha256,
        "--sealed-root", env.sealedRoot,
        "--public-root", env.publicRoot,
        "--oss-audit-root", env.ossAuditRoot,
        "--activation-staging-root", env.activationStagingRoot,
        "--bundle-builder", bundleBuilder,
        "--library-activator", env.libraryActivator,
        "--activation-owner", String(process.getuid()),
      ],
      {
        encoding: "utf8",
        env: {
          ...process.env,
          LIBRARY_DATABASE_URL: "postgres://isolated.invalid/library",
          LIBRARY_OSS_ECS_RAM_ROLE: "henukit-library-isolated",
        },
      },
    );
    assert.equal(activate.status, 0, activate.stderr);

    // Read-back verification: active release marker, pointer, no fence/journal, catalog, download bytes, and post-review submissions.
    assert.equal(readFileSync(join(env.publicRoot, "ACTIVE_RELEASE"), "utf8"), `${env.releaseID}\n`);
    const currentResolved = resolve(env.publicRoot, readlinkSync(join(env.publicRoot, "current")));
    assert.equal(currentResolved, join(env.publicRoot, "releases", env.releaseID, "public"));
    assert.equal(existsSync(join(env.publicRoot, ".maintenance")), false);
    assert.equal(existsSync(join(env.publicRoot, "activation-journal.json")), false);

    const db = JSON.parse(readFileSync(env.libraryDBPath, "utf8"));
    assert.equal(db.active_release_id, env.releaseID);
    assert.equal(db.catalog.length, 2);
    for (const entry of db.catalog) {
      const storedPath = join(env.ossObjectsRoot, `${sha256(Buffer.from(entry.object_key))}.${entry.object_version_id}`);
      const downloaded = readFileSync(storedPath);
      assert.equal(downloaded.length, entry.bytes);
      assert.equal(sha256(downloaded), entry.sha256);
    }
    const subByID = new Map(db.submissions.map((item) => [item.id, item]));
    assert.equal(subByID.get("sub-approved-pr-open").status, "published");
    assert.equal(subByID.get("sub-approved-pr-open").contribution_events.length, 1);
    assert.equal(subByID.get("sub-pending-review").status, "pending_review");
    assert.equal(subByID.get("sub-pending-review").contribution_events.length, 0);
    assert.equal(subByID.get("sub-rejected").status, "rejected");
    assert.equal(subByID.get("sub-rejected").contribution_events.length, 0);
  } finally {
    removeTree(env.root);
  }
});

test("rejects tampered digests, escaping paths, mismatched SHA/ref, candidate dir injection, and admin requests without changing active release", () => {
  const env = createIsolatedEnvironment();
  try {
    const cases = [
      {
        name: "tampered evidence_sha256",
        mutate: (r) => { r.evidence.assets[0].bytes = 9999; },
        expected: /evidence digest does not match/,
      },
      {
        name: "tampered manifest_sha256",
        mutate: (r) => { r.evidence.source.manifest_sha256 = "f".repeat(64); },
        expected: /manifest SHA-256 does not match/,
      },
      {
        name: "escaping publicPath",
        mutate: (r) => {
          r.evidence.assets[0].publicPath = "../escape.pdf";
          r.evidence_sha256 = sha256(Buffer.from(JSON.stringify({ source: r.evidence.source, assets: r.evidence.assets })));
        },
        expected: /publicPath is unsafe/,
      },
      {
        name: "mismatched SHA",
        mutate: (r) => {
          r.evidence.source.sha = "9".repeat(40);
          r.evidence_sha256 = sha256(Buffer.from(JSON.stringify({ source: r.evidence.source, assets: r.evidence.assets })));
        },
        expected: /source SHA does not match/,
      },
      {
        name: "mismatched ref",
        mutate: (r) => {
          r.evidence.source.ref = "refs/heads/other";
          r.evidence_sha256 = sha256(Buffer.from(JSON.stringify({ source: r.evidence.source, assets: r.evidence.assets })));
        },
        expected: /source ref does not match/,
      },
      {
        name: "candidate_dir injection",
        mutate: (r) => { r.candidate_dir = "/tmp/untrusted-candidate"; },
        expected: /unsupported field/,
      },
      {
        name: "target_release override",
        mutate: (r) => { r.target_release = env.releaseID; },
        expected: /unsupported field/,
      },
      {
        name: "stale routing_generation",
        mutate: (r) => { r.routing_generation = 0; },
        expected: /routing_generation/,
      },
      {
        name: "unapproved node",
        mutate: (r) => { r.node_id = "untrusted-node"; },
        expected: /node is not approved/,
      },
      {
        name: "duplicate asset path",
        mutate: (r) => {
          r.evidence.assets.push({ ...r.evidence.assets[0], sha256: "e".repeat(64) });
          r.evidence_sha256 = sha256(Buffer.from(JSON.stringify({ source: r.evidence.source, assets: r.evidence.assets })));
        },
        expected: /duplicate asset path/,
      },
      {
        name: "duplicate asset SHA-256",
        mutate: (r) => {
          r.evidence.assets.push({ ...r.evidence.assets[0], publicPath: "软件工程/复习讲义-dup.pdf" });
          r.evidence_sha256 = sha256(Buffer.from(JSON.stringify({ source: r.evidence.source, assets: r.evidence.assets })));
        },
        expected: /duplicate asset SHA-256/,
      },
    ];

    for (const item of cases) {
      const mutated = structuredClone(env.receipt);
      item.mutate(mutated);
      const mutatedPath = join(env.root, `mutated-${item.name.replace(/[^a-z0-9]+/gi, "-")}.json`);
      writeFileSync(mutatedPath, canonicalJSON(mutated), { mode: 0o600 });
      const res = runIntake(
        env,
        [
          "--mode", "auto",
          "--enable-experimental-remote-prep",
          "--receipt", mutatedPath,
          "--comparison", env.comparisonPath,
          "--cloud-prepare-script", prepareScript,
          "--source-repository", env.sourceRepo,
          "--candidate-dir", join(env.root, `unused-${item.name.replace(/[^a-z0-9]+/gi, "-")}`),
        ],
        { HENUKIT_EXPERIMENTAL_CONTROLLED_REMOTE_PREP: "1" },
      );
      assert.notEqual(res.status, 0, item.name);
      assert.match(res.stderr, item.expected, item.name);
      // Active release must remain untouched.
      assert.equal(readFileSync(join(env.publicRoot, "ACTIVE_RELEASE"), "utf8"), `${env.previousReleaseID}\n`);
    }

    // Admin request flag must never be accepted by experimental remote preparation.
    const adminAttempt = runIntake(
      env,
      [
        "--mode", "intake",
        "--enable-experimental-remote-prep",
        "--admin-request", "12345678-1234-4234-8234-123456789abc",
        "--receipt", env.receiptPath,
      ],
      { HENUKIT_EXPERIMENTAL_CONTROLLED_REMOTE_PREP: "1" },
    );
    assert.notEqual(adminAttempt.status, 0);
    assert.match(adminAttempt.stderr, /administrative recovery requests must use the cloud original path/);

    // Symlinked receipt file is rejected.
    const symlinkedReceipt = join(env.root, "symlink-receipt.json");
    symlinkSync(env.receiptPath, symlinkedReceipt);
    const symlinkRes = runIntake(
      env,
      [
        "--mode", "intake",
        "--enable-experimental-remote-prep",
        "--receipt", symlinkedReceipt,
        "--comparison", env.comparisonPath,
      ],
      { HENUKIT_EXPERIMENTAL_CONTROLLED_REMOTE_PREP: "1" },
    );
    assert.notEqual(symlinkRes.status, 0);
    assert.match(symlinkRes.stderr, /regular non-symlink file/);

    // Non-equal #738 comparison report is rejected.
    const nonEqualComparison = structuredClone(env.comparisonReport);
    nonEqualComparison.equal = false;
    const nonEqualPath = join(env.root, "non-equal-comparison.json");
    writeFileSync(nonEqualPath, canonicalJSON(nonEqualComparison), { mode: 0o600 });
    const nonEqualRes = runIntake(
      env,
      [
        "--mode", "intake",
        "--enable-experimental-remote-prep",
        "--receipt", env.receiptPath,
        "--comparison", nonEqualPath,
      ],
      { HENUKIT_EXPERIMENTAL_CONTROLLED_REMOTE_PREP: "1" },
    );
    assert.notEqual(nonEqualRes.status, 0);
    assert.match(nonEqualRes.stderr, /comparison report is not equal/);
  } finally {
    removeTree(env.root);
  }
});

test("node offline or expired receipt reclaims authority by generation and falls back only to cloud-original without waiting", () => {
  const env = createIsolatedEnvironment();
  try {
    const expiredReceipt = structuredClone(env.receipt);
    expiredReceipt.expires_at = "2026-12-20T03:59:59.000Z";
    const expiredPath = join(env.root, "expired-receipt.json");
    writeFileSync(expiredPath, canonicalJSON(expiredReceipt), { mode: 0o600 });

    const candidateDir = join(env.root, "fallback-cloud-candidate");
    const fallback = runIntake(
      env,
      [
        "--mode", "auto",
        "--enable-experimental-remote-prep",
        "--receipt", expiredPath,
        "--comparison", env.comparisonPath,
        "--cloud-prepare-script", prepareScript,
        "--source-repository", env.sourceRepo,
        "--candidate-dir", candidateDir,
      ],
      { HENUKIT_EXPERIMENTAL_CONTROLLED_REMOTE_PREP: "1" },
    );
    assert.equal(fallback.status, 0, fallback.stderr);
    const { handoff } = parseHandoffStdout(fallback.stdout);
    assert.equal(handoff.preparation_mode, "cloud-original-fallback");
    assert.equal(handoff.fallback_reason, "receipt_expired");
    assert.equal(handoff.reclaimed_from_generation, 1);
    assert.equal(handoff.active_generation, 2);
    assert.equal(existsSync(join(candidateDir, "READY")), true);

    // Offline node status also reclaims without waiting and routes only to cloud-original.
    const offlineReceipt = structuredClone(env.receipt);
    offlineReceipt.status = "offline";
    const offlinePath = join(env.root, "offline-receipt.json");
    writeFileSync(offlinePath, canonicalJSON(offlineReceipt), { mode: 0o600 });
    const offlineCandidateDir = join(env.root, "offline-fallback-candidate");
    const offlineFallback = runIntake(
      env,
      [
        "--mode", "auto",
        "--enable-experimental-remote-prep",
        "--receipt", offlinePath,
        "--comparison", env.comparisonPath,
        "--cloud-prepare-script", prepareScript,
        "--source-repository", env.sourceRepo,
        "--candidate-dir", offlineCandidateDir,
      ],
      { HENUKIT_EXPERIMENTAL_CONTROLLED_REMOTE_PREP: "1" },
    );
    assert.equal(offlineFallback.status, 0, offlineFallback.stderr);
    const offlineParsed = parseHandoffStdout(offlineFallback.stdout);
    assert.equal(offlineParsed.handoff.preparation_mode, "cloud-original-fallback");
    assert.equal(offlineParsed.handoff.fallback_reason, "node_offline");
    assert.equal(offlineParsed.handoff.active_generation, 2);
    assert.equal(existsSync(join(offlineCandidateDir, "READY")), true);

    // Late receipt carrying revoked generation 1 is rejected once expected generation moved to 2.
    const stale = spawnSync(
      process.execPath,
      [
        intakeScript,
        "--mode", "intake",
        "--enable-experimental-remote-prep",
        "--repository", "jry21223/HENU-Final-Review",
        "--ref", "refs/heads/main",
        "--sha", env.commitSHA,
        "--delivery", "delivery-isolated-739",
        "--expected-manifest-sha256", env.manifestSHA,
        "--approved-samples", env.commitSHA,
        "--approved-nodes", "wsl-approved-1",
        "--routing-generation", "2",
        "--now", env.now,
        "--receipt", env.receiptPath,
        "--comparison", env.comparisonPath,
      ],
      {
        encoding: "utf8",
        env: { ...process.env, HENUKIT_EXPERIMENTAL_CONTROLLED_REMOTE_PREP: "1" },
      },
    );
    assert.notEqual(stale.status, 0);
    assert.match(stale.stderr, /routing_generation does not match active generation/);
  } finally {
    removeTree(env.root);
  }
});

test("keeps original active directory when only per-object OSS receipts exist or when source ref has drifted", () => {
  const env = createIsolatedEnvironment();
  try {
    // 1. Seal valid release, write ONLY per-object OSS receipts (no release-commit.json), attempt activate -> must fail and preserve previous directory.
    const seal = spawnSync(
      process.execPath,
      [
        sealScript,
        "--attempt", ".attempt.Ab1Cd2Ef3G",
        "--sealed-root", env.sealedRoot,
        "--repository", env.sourceRepo,
        "--ref", "refs/heads/main",
        "--sha", env.commitSHA,
        "--sealed-owner", String(process.getuid()),
      ],
      { encoding: "utf8" },
    );
    assert.equal(seal.status, 0, seal.stderr);
    const sealOutput = JSON.parse(seal.stdout);
    publishIsolatedOSS(env, sealOutput.release_id, sealOutput.receipt_sha256, { writeCommit: false });

    const activateWithoutCommit = spawnSync(
      process.execPath,
      [
        activateScript,
        "--release-id", sealOutput.release_id,
        "--receipt-sha256", sealOutput.receipt_sha256,
        "--sealed-root", env.sealedRoot,
        "--public-root", env.publicRoot,
        "--oss-audit-root", env.ossAuditRoot,
        "--activation-staging-root", env.activationStagingRoot,
        "--bundle-builder", bundleBuilder,
        "--library-activator", env.libraryActivator,
        "--activation-owner", String(process.getuid()),
      ],
      {
        encoding: "utf8",
        env: {
          ...process.env,
          LIBRARY_DATABASE_URL: "postgres://isolated.invalid/library",
          LIBRARY_OSS_ECS_RAM_ROLE: "henukit-library-isolated",
        },
      },
    );
    assert.notEqual(activateWithoutCommit.status, 0);
    assert.equal(readFileSync(join(env.publicRoot, "ACTIVE_RELEASE"), "utf8"), `${env.previousReleaseID}\n`);
    assert.equal(resolve(env.publicRoot, readlinkSync(join(env.publicRoot, "current"))), env.previousPublic);
    assert.equal(existsSync(join(env.publicRoot, ".maintenance")), false);

    // 2. Advance source ref (old ref drift): independent seal fails closed and previous active directory remains intact.
    writeFileSync(join(env.sourceRepo, "drift.txt"), "moved main ref\n");
    commitAll(env.sourceRepo, "advance main past accepted sha");
    const driftedSeal = spawnSync(
      process.execPath,
      [
        sealScript,
        "--attempt", ".attempt.Z9Yx8W7v6U",
        "--sealed-root", env.sealedRoot,
        "--repository", env.sourceRepo,
        "--ref", "refs/heads/main",
        "--sha", env.commitSHA,
        "--sealed-owner", String(process.getuid()),
      ],
      { encoding: "utf8" },
    );
    assert.notEqual(driftedSeal.status, 0);
    assert.match(driftedSeal.stderr, /does not match resolved refs\/heads\/main/);
    assert.equal(readFileSync(join(env.publicRoot, "ACTIVE_RELEASE"), "utf8"), `${env.previousReleaseID}\n`);
    assert.equal(resolve(env.publicRoot, readlinkSync(join(env.publicRoot, "current"))), env.previousPublic);
  } finally {
    removeTree(env.root);
  }
});
