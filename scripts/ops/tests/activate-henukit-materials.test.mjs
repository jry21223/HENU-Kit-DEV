import test from "node:test";
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import {
  chmodSync,
  cpSync,
  existsSync,
  linkSync,
  lstatSync,
  mkdirSync,
  mkdtempSync,
  readdirSync,
  readFileSync,
  readlinkSync,
  rmSync,
  symlinkSync,
  utimesSync,
  writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, relative, resolve } from "node:path";
import { execFileSync, spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";

const repoRoot = resolve(dirname(fileURLToPath(import.meta.url)), "../../..");
const activateScript = join(repoRoot, "scripts/ops/activate-henukit-materials.mjs");
const importScript = join(repoRoot, "scripts/ops/import-henukit-materials.mjs");
const bundleBuilder = join(repoRoot, "scripts/ops/build-henukit-library-activation-bundle.mjs");

const digest = (bytes) => createHash("sha256").update(bytes).digest("hex");
const canonicalJSON = (value) => Buffer.from(`${JSON.stringify(value, null, 2)}\n`, "utf8");

function writeExecutable(path, body) {
  writeFileSync(path, body, { mode: 0o755 });
  chmodSync(path, 0o755);
}

function createFixture({ psqlExit = 0, libraryExit = 0, sourceCharacter = "a", material = "reviewed material\n", emptyReviewed = false, reviewedCount = 1, attribution, activeMarker = true } = {}) {
  const root = mkdtempSync(join(tmpdir(), "henukit-materials-activate-"));
  const sealedRoot = join(root, "sealed");
  const publicRoot = join(root, "served");
  const ossAuditRoot = join(root, "oss-audit");
  const activationStagingRoot = join(root, "activation-staging");
  const previousRelease = join(publicRoot, "releases", "previous", "public");
  const previousReleaseID = `${"b".repeat(40)}-${"c".repeat(16)}`;
  const sourceSha = sourceCharacter.repeat(40);
  const publicPath = "软件工程/复习讲义.pdf";
  const assets = (emptyReviewed ? [] : Array.from({ length: reviewedCount }, (_, index) => {
    const path = index === 0 ? publicPath : `软件工程/复习讲义-${index}.pdf`;
    const bytes = Buffer.from(index === 0 ? material : `reviewed material ${index}\n`, "utf8");
    return { path, bytes, sha256: digest(bytes) };
  })).sort((left, right) => Buffer.compare(Buffer.from(left.path, "utf8"), Buffer.from(right.path, "utf8")));
  const manifest = canonicalJSON({
    subjects: [
      {
        name: "软件工程",
        assets: emptyReviewed ? [{
          title: "软件工程_复习讲义",
          role: "待复核讲义",
          publicPath,
          bytes: Buffer.byteLength(material),
          sha256: digest(Buffer.from(material, "utf8")),
        }] : assets.map((asset, index) => ({
          title: index === 0 ? "软件工程_复习讲义" : `软件工程_复习讲义_${index}`,
          role: "复习讲义",
          publicPath: asset.path,
          bytes: asset.bytes.length,
          sha256: asset.sha256,
          attribution,
        })),
      },
    ],
  });
  const manifestSha256 = digest(manifest);
  const releaseID = `${sourceSha}-${manifestSha256.slice(0, 16)}`;
  const release = join(sealedRoot, releaseID);
  const treeEntries = assets.map((asset) => ({ path: `public/${asset.path}`, bytes: asset.bytes.length, sha256: asset.sha256 }));
  const inventoryAssets = assets.map((asset) => ({ public_path: asset.path, bytes: asset.bytes.length, sha256: asset.sha256 }));
  const inventory = canonicalJSON({
    version: 1,
    source: {
      repository: "https://github.com/jry21223/HENU-Final-Review.git",
      ref: "refs/heads/main",
      sha: sourceSha,
    },
    manifest_sha256: manifestSha256,
    assets: inventoryAssets,
    slides: { status: "disabled", source_slide_assets: 0 },
    tree_sha256: digest(canonicalJSON(treeEntries)),
  });
  const receipt = canonicalJSON({
    version: 1,
    release_id: releaseID,
    source: {
      repository: "https://github.com/jry21223/HENU-Final-Review.git",
      ref: "refs/heads/main",
      sha: sourceSha,
    },
    manifest_sha256: manifestSha256,
    inventory_sha256: digest(inventory),
    tree_sha256: digest(canonicalJSON(treeEntries)),
    reviewed_assets: inventoryAssets.length,
    slides: { status: "disabled", source_slide_assets: 0 },
  });
  const receiptSha256 = digest(receipt);

  mkdirSync(join(release, "public"), { recursive: true });
  if (!emptyReviewed) {
    for (const asset of assets) {
      mkdirSync(join(release, "public", dirname(asset.path)), { recursive: true });
      writeFileSync(join(release, "public", asset.path), asset.bytes, { mode: 0o400 });
    }
  }
  writeFileSync(join(release, "manifest.json"), manifest);
  writeFileSync(join(release, "inventory.json"), inventory);
  writeFileSync(join(release, "sealed-release.json"), receipt);
  mkdirSync(join(ossAuditRoot, releaseID), { recursive: true, mode: 0o700 });
  mkdirSync(activationStagingRoot, { mode: 0o700 });
  writeFileSync(join(ossAuditRoot, releaseID, "release-commit.json"), JSON.stringify({
    version: 1,
    state: "release_committed_not_activated",
    release_id: releaseID,
    receipt_sha256: receiptSha256,
    manifest_sha256: manifestSha256,
    inventory_sha256: digest(inventory),
    tree_sha256: digest(canonicalJSON(treeEntries)),
    asset_count: inventoryAssets.length,
    assets: assets.map((asset, index) => ({
      public_path: asset.path,
      sha256: asset.sha256,
      bytes: asset.bytes.length,
      object_key: `releases/${releaseID}/receipts/${receiptSha256}/objects/${asset.sha256}/${asset.path}`,
      object_version_id: `version-${index + 1}`,
    })),
  }), { mode: 0o400 });
  mkdirSync(previousRelease, { recursive: true });
  writeFileSync(join(previousRelease, "old.pdf"), "previous material\n");
  symlinkSync(relative(publicRoot, previousRelease), join(publicRoot, "current"));
  if (activeMarker) writeFileSync(join(publicRoot, "ACTIVE_RELEASE"), `${previousReleaseID}\n`);

  const converter = join(root, "convert-slides");
  writeExecutable(converter, "#!/bin/sh\nset -eu\nmkdir -p \"$4\"\n");
  const psqlLog = join(root, "psql.sql");
  const psqlArgsLog = join(root, "psql.args");
  const psqlDatabaseLog = join(root, "psql.database");
  const pgServiceFile = join(root, "pg_service.conf");
  writeFileSync(pgServiceFile, "[materials]\nhost=trusted.example\ndbname=study\n", { mode: 0o600 });
  chmodSync(pgServiceFile, 0o600);
  const legacyInventory = join(root, "legacy-inventory.json");
  writeFileSync(legacyInventory, JSON.stringify({ version: 1, storage_keys: [] }), { mode: 0o600 });
  chmodSync(legacyInventory, 0o600);
  const psql = join(root, "psql");
  writeExecutable(psql, `#!/bin/sh\nset -eu\nprintf '%s\\n' "$@" > ${JSON.stringify(psqlArgsLog)}\nprintf '%s|%s' "\${PGSERVICEFILE:-}" "\${PGSERVICE:-}" > ${JSON.stringify(psqlDatabaseLog)}\ncat > ${JSON.stringify(psqlLog)}\nexit ${psqlExit}\n`);
  const libraryActivator = join(root, "library-activate-public-release");
  const libraryLog = join(root, "library-activation.json");
  const libraryState = join(root, "library-active-release");
  writeExecutable(libraryActivator, `#!${process.execPath}
import { existsSync, readFileSync, writeFileSync } from "node:fs";
const bundlePath = process.argv[process.argv.indexOf("--bundle") + 1];
const bundle = JSON.parse(readFileSync(bundlePath, "utf8"));
const release = bundle.release_id;
const previous = existsSync(${JSON.stringify(libraryState)}) ? readFileSync(${JSON.stringify(libraryState)}, "utf8").trim() : ${JSON.stringify(activeMarker ? previousReleaseID : "")};
const replayed = previous === release;
writeFileSync(${JSON.stringify(libraryState)}, release + "\\n");
writeFileSync(${JSON.stringify(libraryLog)}, JSON.stringify({ release, previous, replayed }) + "\\n");
${libraryExit === 0 ? `process.stdout.write(JSON.stringify({ release_id: release, previous_release_id: replayed ? "" : previous, material_count: bundle.objects.length, replayed }) + "\\n");` : `process.exit(${libraryExit});`}
`);

  return {
    root,
    sealedRoot,
    publicRoot,
    previousRelease,
    previousReleaseID,
    releaseID,
    receiptSha256,
    converter,
    psql,
    psqlLog,
    psqlArgsLog,
    psqlDatabaseLog,
    pgServiceFile,
    legacyInventory,
    ossAuditRoot,
    activationStagingRoot,
    libraryActivator,
    libraryLog,
    libraryState,
    publicPath,
  };
}

function libraryActivationOptions(fixture) {
  return [
    "--oss-audit-root", fixture.ossAuditRoot,
    "--activation-staging-root", fixture.activationStagingRoot,
    "--bundle-builder", bundleBuilder,
    "--library-activator", fixture.libraryActivator,
  ];
}

function activationEnvironment(fixture) {
  return { ...process.env, LIBRARY_DATABASE_URL: "postgres://fixed.invalid/library", LIBRARY_OSS_ECS_RAM_ROLE: "henukit-library-activation" };
}

function activationArgs(fixture, releaseID = fixture.releaseID, receiptSHA256 = fixture.receiptSha256) {
  return [
    activateScript,
    "--release-id", releaseID,
    "--receipt-sha256", receiptSHA256,
    "--sealed-root", fixture.sealedRoot,
    "--public-root", fixture.publicRoot,
    ...libraryActivationOptions(fixture),
    "--activation-owner", String(process.getuid()),
  ];
}

test("activates one sealed release without generating an online preview", () => {
  const fixture = createFixture();

  execFileSync(process.execPath, activationArgs(fixture), {
    cwd: repoRoot,
    encoding: "utf8",
    env: activationEnvironment(fixture),
  });

  const current = resolve(fixture.publicRoot, readlinkSync(join(fixture.publicRoot, "current")));
  assert.equal(current, join(fixture.publicRoot, "releases", fixture.releaseID, "public"));
  assert.equal(readFileSync(join(current, fixture.publicPath), "utf8"), "reviewed material\n");
  assert.deepEqual(
    JSON.parse(readFileSync(join(fixture.publicRoot, "releases", fixture.releaseID, "derived-inventory.json"), "utf8")),
    { version: 1, release_id: fixture.releaseID, assets: [] },
  );
  assert.equal(existsSync(fixture.psqlLog), false, "retired Study importer ran during Library activation");
  assert.equal(readFileSync(join(fixture.publicRoot, "ACTIVE_RELEASE"), "utf8"), `${fixture.releaseID}\n`);
  assert.equal(readFileSync(join(fixture.previousRelease, "old.pdf"), "utf8"), "previous material\n");
  assert.throws(() => readFileSync(join(fixture.publicRoot, ".maintenance")), /ENOENT/);
});

test("activates the first complete release when no prior active marker exists", () => {
  const fixture = createFixture({ activeMarker: false });

  execFileSync(process.execPath, activationArgs(fixture), {
    cwd: repoRoot,
    encoding: "utf8",
    env: activationEnvironment(fixture),
  });

  assert.equal(readFileSync(join(fixture.publicRoot, "ACTIVE_RELEASE"), "utf8"), `${fixture.releaseID}\n`);
  assert.equal(existsSync(join(fixture.publicRoot, ".maintenance")), false);
  assert.equal(existsSync(join(fixture.publicRoot, "activation-journal.json")), false);
  assert.equal(existsSync(fixture.psqlLog), false);
});

test("rollback is a forward activation of a retained complete OSS and derived release", () => {
  const fixture = createFixture();
  const next = createFixture({ sourceCharacter: "d", material: "next reviewed material\n" });
  const options = { cwd: repoRoot, encoding: "utf8", env: activationEnvironment(fixture) };

  execFileSync(process.execPath, activationArgs(fixture), options);
  cpSync(join(next.sealedRoot, next.releaseID), join(fixture.sealedRoot, next.releaseID), { recursive: true });
  cpSync(join(next.ossAuditRoot, next.releaseID), join(fixture.ossAuditRoot, next.releaseID), { recursive: true });
  execFileSync(process.execPath, activationArgs(fixture, next.releaseID, next.receiptSha256), options);
  execFileSync(process.execPath, activationArgs(fixture), options);

  assert.equal(readFileSync(join(fixture.publicRoot, "ACTIVE_RELEASE"), "utf8"), `${fixture.releaseID}\n`);
  assert.equal(resolve(fixture.publicRoot, readlinkSync(join(fixture.publicRoot, "current"))), join(fixture.publicRoot, "releases", fixture.releaseID, "public"));
  assert.equal(readFileSync(fixture.libraryState, "utf8"), `${fixture.releaseID}\n`);
  assert.equal(existsSync(join(fixture.publicRoot, "releases", next.releaseID)), true, "forward rollback deleted the newer retained release");
  assert.equal(existsSync(join(fixture.ossAuditRoot, next.releaseID, "release-commit.json")), true, "forward rollback deleted OSS audit evidence");
});

test("activates a complete empty reviewed release with a zero-material Library snapshot", () => {
  const fixture = createFixture({ emptyReviewed: true });
  execFileSync(process.execPath, activationArgs(fixture), { cwd: repoRoot, encoding: "utf8", env: activationEnvironment(fixture) });
  assert.equal(readFileSync(join(fixture.publicRoot, "ACTIVE_RELEASE"), "utf8"), `${fixture.releaseID}\n`);
  assert.equal(JSON.parse(readFileSync(fixture.libraryLog, "utf8")).release, fixture.releaseID);
  const bundle = JSON.parse(readFileSync(join(fixture.activationStagingRoot, fixture.releaseID, `${fixture.receiptSha256}.json`), "utf8"));
  assert.deepEqual(bundle.objects, []);
});

test("activates all 509 reviewed materials in a complete OSS release", () => {
  const fixture = createFixture({ reviewedCount: 509 });
  execFileSync(process.execPath, activationArgs(fixture), { cwd: repoRoot, encoding: "utf8", env: activationEnvironment(fixture) });

  const current = resolve(fixture.publicRoot, readlinkSync(join(fixture.publicRoot, "current")));
  assert.equal(readdirSync(join(current, dirname(fixture.publicPath))).length, 509);
  const bundle = JSON.parse(readFileSync(join(fixture.activationStagingRoot, fixture.releaseID, `${fixture.receiptSha256}.json`), "utf8"));
  assert.equal(bundle.objects.length, 509);
  assert.equal(readFileSync(join(fixture.publicRoot, "ACTIVE_RELEASE"), "utf8"), `${fixture.releaseID}\n`);
  assert.equal(existsSync(join(fixture.publicRoot, ".maintenance")), false);
  assert.equal(existsSync(join(fixture.publicRoot, "activation-journal.json")), false);
});

function publicFiles(releaseDirectory) {
  const files = new Map();
  function visit(directory, prefix) {
    for (const name of readdirSync(directory)) {
      const path = join(directory, name);
      const metadata = lstatSync(path);
      if (metadata.isDirectory()) visit(path, `${prefix}${name}/`);
      else files.set(`${prefix}${name}`, { path, ino: metadata.ino, mode: metadata.mode & 0o777 });
    }
  }
  visit(join(releaseDirectory, "public"), "");
  return files;
}

function assertSharesSealedFiles(fixture, releaseID, expectedCount) {
  const sealed = publicFiles(join(fixture.sealedRoot, releaseID));
  const installed = publicFiles(join(fixture.publicRoot, "releases", releaseID));
  assert.equal(installed.size, expectedCount);
  assert.deepEqual([...installed.keys()].sort(), [...sealed.keys()].sort());
  for (const [path, file] of installed) {
    assert.equal(file.ino, sealed.get(path).ino, `installed asset holds its own copy: ${path}`);
    assert.equal(sealed.get(path).mode, 0o400, `activation changed the sealed file mode: ${path}`);
  }
}

function incomingStages(fixture) {
  return readdirSync(join(fixture.publicRoot, "releases")).filter((name) => name.startsWith(".incoming."));
}

test("installs 509 materials without writing a second copy or changing sealed modes", () => {
  const fixture = createFixture({ reviewedCount: 509 });
  try {
    execFileSync(process.execPath, activationArgs(fixture), { cwd: repoRoot, encoding: "utf8", env: activationEnvironment(fixture) });

    assertSharesSealedFiles(fixture, fixture.releaseID, 509);
    assert.deepEqual(incomingStages(fixture), []);
  } finally {
    cleanupFixture(fixture.root);
  }
});

function assertPreviousReleaseUntouched(fixture) {
  assert.equal(resolve(fixture.publicRoot, readlinkSync(join(fixture.publicRoot, "current"))), fixture.previousRelease);
  assert.equal(readFileSync(join(fixture.publicRoot, "ACTIVE_RELEASE"), "utf8"), `${fixture.previousReleaseID}\n`);
  assert.equal(existsSync(join(fixture.publicRoot, ".maintenance")), false);
  assert.equal(existsSync(join(fixture.publicRoot, "activation-journal.json")), false);
  assert.equal(existsSync(fixture.libraryLog), false);
}

function rewriteReadOnly(path, text) {
  chmodSync(path, 0o600);
  writeFileSync(path, text);
  chmodSync(path, 0o400);
}

test("rejects a sealed file tampered before activation or after its inode was installed", () => {
  const fixture = createFixture();
  try {
    const options = { cwd: repoRoot, encoding: "utf8", stdio: "pipe", env: activationEnvironment(fixture) };
    const sealedFile = join(fixture.sealedRoot, fixture.releaseID, "public", fixture.publicPath);

    rewriteReadOnly(sealedFile, "tampered material\n");
    assert.throws(() => execFileSync(process.execPath, activationArgs(fixture), options), /sealed asset does not match inventory/);
    assertPreviousReleaseUntouched(fixture);
    assert.equal(existsSync(join(fixture.publicRoot, "releases", fixture.releaseID)), false);

    rewriteReadOnly(sealedFile, "reviewed material\n");
    execFileSync(process.execPath, activationArgs(fixture), options);
    rewriteReadOnly(sealedFile, "tampered material\n");
    assert.throws(() => execFileSync(process.execPath, activationArgs(fixture), options), /sealed asset does not match inventory/);
    assert.equal(existsSync(join(fixture.publicRoot, ".maintenance")), false);
  } finally {
    cleanupFixture(fixture.root);
  }
});

test("rejects an installed tree with an entry outside the sealed inventory", () => {
  const fixture = createFixture();
  try {
    const options = { cwd: repoRoot, encoding: "utf8", stdio: "pipe", env: activationEnvironment(fixture) };
    execFileSync(process.execPath, activationArgs(fixture), options);
    const installedPublic = join(fixture.publicRoot, "releases", fixture.releaseID, "public");
    chmodSync(installedPublic, 0o755);
    writeFileSync(join(installedPublic, "unexpected.pdf"), "unexpected\n", { mode: 0o444 });

    assert.throws(() => execFileSync(process.execPath, activationArgs(fixture), options), /installed public tree does not match the sealed inventory/);
    assert.equal(existsSync(join(fixture.publicRoot, ".maintenance")), false);
  } finally {
    cleanupFixture(fixture.root);
  }
});

test("an activation killed before the fence leaves the previous release live and converges on replay", () => {
  const fixture = createFixture({ reviewedCount: 509 });
  try {
    const options = { cwd: repoRoot, encoding: "utf8", env: activationEnvironment(fixture) };
    const killer = join(fixture.root, "kill-activation.mjs");
    writeFileSync(killer, 'process.kill(process.ppid, "SIGKILL");\n', { mode: 0o600 });
    const args = activationArgs(fixture);
    const killed = spawnSync(process.execPath, args.map((value) => (value === bundleBuilder ? killer : value)), options);
    assert.equal(killed.signal, "SIGKILL");
    assertPreviousReleaseUntouched(fixture);

    execFileSync(process.execPath, args, options);
    assert.equal(readFileSync(join(fixture.publicRoot, "ACTIVE_RELEASE"), "utf8"), `${fixture.releaseID}\n`);
    assertSharesSealedFiles(fixture, fixture.releaseID, 509);
  } finally {
    cleanupFixture(fixture.root);
  }
});

function leaveInterruptedStage(fixture, name) {
  const stage = join(fixture.publicRoot, "releases", name);
  const target = join(stage, "public", fixture.publicPath);
  mkdirSync(dirname(target), { recursive: true });
  linkSync(join(fixture.sealedRoot, fixture.releaseID, "public", fixture.publicPath), target);
  chmodSync(dirname(target), 0o555);
  chmodSync(join(stage, "public"), 0o555);
  return stage;
}

test("removes stages left by an activation killed while installing, without touching sealed files", () => {
  const fixture = createFixture();
  try {
    leaveInterruptedStage(fixture, ".incoming.a1B2c3");
    const releasesRoot = join(fixture.publicRoot, "releases");
    mkdirSync(join(releasesRoot, ".incoming.operator-notes"));
    const outside = join(fixture.root, "outside");
    mkdirSync(outside);
    writeFileSync(join(outside, "keep.txt"), "keep\n");
    symlinkSync(outside, join(releasesRoot, ".incoming.Zz9Yy8"));

    execFileSync(process.execPath, activationArgs(fixture), { cwd: repoRoot, encoding: "utf8", stdio: "pipe", env: activationEnvironment(fixture) });

    assert.deepEqual(incomingStages(fixture).sort(), [".incoming.Zz9Yy8", ".incoming.operator-notes"]);
    assert.equal(readFileSync(join(outside, "keep.txt"), "utf8"), "keep\n");
    assertSharesSealedFiles(fixture, fixture.releaseID, 1);
  } finally {
    cleanupFixture(fixture.root);
  }
});

test("keeps an interrupted stage while a recovery journal is pending", () => {
  const fixture = createFixture({ libraryExit: 37 });
  try {
    const options = { cwd: repoRoot, encoding: "utf8", stdio: "pipe", env: activationEnvironment(fixture) };
    assert.throws(() => execFileSync(process.execPath, activationArgs(fixture), options));
    assert.equal(existsSync(join(fixture.publicRoot, "activation-journal.json")), true);
    const stage = leaveInterruptedStage(fixture, ".incoming.d4E5f6");

    assert.throws(() => execFileSync(process.execPath, activationArgs(fixture), options));
    assert.equal(existsSync(stage), true);
  } finally {
    cleanupFixture(fixture.root);
  }
});

// Kills the activation right after the count-th call to one fs function, which
// lands the kill at a precise step of installing or relinking.
function killAfter(fixture, name, count) {
  const preload = join(fixture.root, `kill-after-${name}-${count}.mjs`);
  writeFileSync(preload, `import fs from "node:fs";
import { syncBuiltinESMExports } from "node:module";
const original = fs.${name};
let calls = 0;
fs.${name} = (...args) => {
  const result = original(...args);
  if (++calls === ${count}) process.kill(process.pid, "SIGKILL");
  return result;
};
syncBuiltinESMExports();
`, { mode: 0o600 });
  return ["--import", preload];
}

test("an activation killed while linking assets leaves the previous release live and converges on replay", () => {
  const fixture = createFixture({ reviewedCount: 509 });
  try {
    const options = { cwd: repoRoot, encoding: "utf8", env: activationEnvironment(fixture) };
    const killed = spawnSync(process.execPath, [...killAfter(fixture, "linkSync", 200), ...activationArgs(fixture)], options);
    assert.equal(killed.signal, "SIGKILL");
    assertPreviousReleaseUntouched(fixture);
    assert.equal(incomingStages(fixture).length, 1);
    assert.equal(existsSync(join(fixture.publicRoot, "releases", fixture.releaseID)), false);

    execFileSync(process.execPath, activationArgs(fixture), options);
    assert.equal(readFileSync(join(fixture.publicRoot, "ACTIVE_RELEASE"), "utf8"), `${fixture.releaseID}\n`);
    assertSharesSealedFiles(fixture, fixture.releaseID, 509);
    assert.deepEqual(incomingStages(fixture), []);
  } finally {
    cleanupFixture(fixture.root);
  }
});

function copySealedReleaseInto(fixture, release) {
  cpSync(join(release.sealedRoot, release.releaseID), join(fixture.sealedRoot, release.releaseID), { recursive: true });
  cpSync(join(release.ossAuditRoot, release.releaseID), join(fixture.ossAuditRoot, release.releaseID), { recursive: true });
}

// Releases installed before hard links hold their own 0444 copy of every asset.
function makeLegacyCopies(fixture, releaseID) {
  const release = join(fixture.publicRoot, "releases", releaseID);
  for (const { path } of publicFiles(release).values()) {
    const bytes = readFileSync(path);
    chmodSync(dirname(path), 0o755);
    rmSync(path);
    writeFileSync(path, bytes, { mode: 0o444 });
    chmodSync(dirname(path), 0o555);
  }
}

test("rolls back to a retained release that was installed as full copies", () => {
  const fixture = createFixture({ reviewedCount: 500 });
  const next = createFixture({ sourceCharacter: "d", reviewedCount: 509 });
  try {
    const options = { cwd: repoRoot, encoding: "utf8", stdio: "pipe", env: activationEnvironment(fixture) };
    execFileSync(process.execPath, activationArgs(fixture), options);
    makeLegacyCopies(fixture, fixture.releaseID);
    copySealedReleaseInto(fixture, next);
    execFileSync(process.execPath, activationArgs(fixture, next.releaseID, next.receiptSha256), options);
    assertSharesSealedFiles(fixture, next.releaseID, 509);

    execFileSync(process.execPath, activationArgs(fixture), options);

    assert.equal(readFileSync(join(fixture.publicRoot, "ACTIVE_RELEASE"), "utf8"), `${fixture.releaseID}\n`);
    assert.equal(resolve(fixture.publicRoot, readlinkSync(join(fixture.publicRoot, "current"))), join(fixture.publicRoot, "releases", fixture.releaseID, "public"));
    assertSharesSealedFiles(fixture, fixture.releaseID, 500);
    assertSharesSealedFiles(fixture, next.releaseID, 509);
    assert.deepEqual(incomingStages(fixture), []);
    const installedPublic = join(fixture.publicRoot, "releases", fixture.releaseID, "public");
    assert.equal(lstatSync(join(installedPublic, dirname(fixture.publicPath))).mode & 0o777, 0o555);
  } finally {
    cleanupFixture(next.root);
    cleanupFixture(fixture.root);
  }
});

test("a rollback killed while relinking full copies converges with read-only directories", () => {
  const fixture = createFixture({ reviewedCount: 500 });
  const next = createFixture({ sourceCharacter: "d", reviewedCount: 509 });
  try {
    const options = { cwd: repoRoot, encoding: "utf8", env: activationEnvironment(fixture) };
    execFileSync(process.execPath, activationArgs(fixture), options);
    makeLegacyCopies(fixture, fixture.releaseID);
    copySealedReleaseInto(fixture, next);
    execFileSync(process.execPath, activationArgs(fixture, next.releaseID, next.receiptSha256), options);
    const sealedFiles = publicFiles(join(fixture.sealedRoot, fixture.releaseID));
    const installed = join(fixture.publicRoot, "releases", fixture.releaseID);
    const assetDirectory = join(installed, "public", dirname(fixture.publicPath));
    const shared = () => [...publicFiles(installed)].filter(([path, file]) => file.ino === sealedFiles.get(path).ino).length;

    // The second kill lands right after the last rename, before directories are made read-only again.
    for (const [renames, expectedShared] of [[250, 250], [250, 500]]) {
      const killed = spawnSync(process.execPath, [...killAfter(fixture, "renameSync", renames), ...activationArgs(fixture)], options);
      assert.equal(killed.signal, "SIGKILL");
      assert.equal(readFileSync(join(fixture.publicRoot, "ACTIVE_RELEASE"), "utf8"), `${next.releaseID}\n`);
      assert.equal(shared(), expectedShared);
    }
    assert.equal(lstatSync(assetDirectory).mode & 0o777, 0o755);

    execFileSync(process.execPath, activationArgs(fixture), options);
    assert.equal(readFileSync(join(fixture.publicRoot, "ACTIVE_RELEASE"), "utf8"), `${fixture.releaseID}\n`);
    assertSharesSealedFiles(fixture, fixture.releaseID, 500);
    assert.equal(lstatSync(assetDirectory).mode & 0o777, 0o555);
    assert.deepEqual(incomingStages(fixture), []);
  } finally {
    cleanupFixture(next.root);
    cleanupFixture(fixture.root);
  }
});

test("a pending journal for another release stops activation before relinking full copies", () => {
  const fixture = createFixture();
  const next = createFixture({ sourceCharacter: "d" });
  try {
    const options = { cwd: repoRoot, encoding: "utf8", stdio: "pipe", env: activationEnvironment(fixture) };
    execFileSync(process.execPath, activationArgs(fixture), options);
    makeLegacyCopies(fixture, fixture.releaseID);
    copySealedReleaseInto(fixture, next);
    writeExecutable(fixture.libraryActivator, "#!/bin/sh\nexit 37\n");
    assert.throws(() => execFileSync(process.execPath, activationArgs(fixture, next.releaseID, next.receiptSha256), options));
    assert.equal(JSON.parse(readFileSync(join(fixture.publicRoot, "activation-journal.json"), "utf8")).target_release, next.releaseID);
    const installed = join(fixture.publicRoot, "releases", fixture.releaseID);
    const before = [...publicFiles(installed)].map(([path, file]) => [path, file.ino]);

    assert.throws(() => execFileSync(process.execPath, activationArgs(fixture), options), new RegExp(`activation recovery requires release ${next.releaseID}`));
    assert.deepEqual([...publicFiles(installed)].map(([path, file]) => [path, file.ino]), before);
    assert.deepEqual(incomingStages(fixture), []);
  } finally {
    cleanupFixture(next.root);
    cleanupFixture(fixture.root);
  }
});

test("rejects a full-copy release whose file size differs from the sealed inventory", () => {
  const fixture = createFixture();
  try {
    const options = { cwd: repoRoot, encoding: "utf8", stdio: "pipe", env: activationEnvironment(fixture) };
    execFileSync(process.execPath, activationArgs(fixture), options);
    makeLegacyCopies(fixture, fixture.releaseID);
    const installed = join(fixture.publicRoot, "releases", fixture.releaseID, "public", fixture.publicPath);
    chmodSync(installed, 0o600);
    writeFileSync(installed, "truncated\n");
    chmodSync(installed, 0o444);

    assert.throws(() => execFileSync(process.execPath, activationArgs(fixture), options), /installed asset does not match the sealed release/);
    assert.equal(existsSync(join(fixture.publicRoot, ".maintenance")), false);
  } finally {
    cleanupFixture(fixture.root);
  }
});

const otherFilesystem = existsSync("/dev/shm") && lstatSync("/dev/shm").dev !== lstatSync(tmpdir()).dev;

test("fails before the fence instead of copying when the roots are on different filesystems", { skip: !otherFilesystem }, () => {
  const fixture = createFixture();
  const sealedElsewhere = mkdtempSync("/dev/shm/henukit-materials-sealed-");
  try {
    cpSync(fixture.sealedRoot, sealedElsewhere, { recursive: true });
    const args = activationArgs({ ...fixture, sealedRoot: sealedElsewhere });

    assert.throws(
      () => execFileSync(process.execPath, args, { cwd: repoRoot, encoding: "utf8", stdio: "pipe", env: activationEnvironment(fixture) }),
      /sealed and public roots must share one filesystem mount/,
    );
    assertPreviousReleaseUntouched(fixture);
    assert.deepEqual(incomingStages(fixture), []);
  } finally {
    cleanupFixture(sealedElsewhere);
    cleanupFixture(fixture.root);
  }
});

test("rejects 1001 reviewed materials before maintenance, static switching, journaling, or Library activation", () => {
  const fixture = createFixture({ reviewedCount: 1001 });
  const beforeCurrent = readlinkSync(join(fixture.publicRoot, "current"));

  assert.throws(
    () => execFileSync(process.execPath, activationArgs(fixture), {
      cwd: repoRoot,
      encoding: "utf8",
      env: activationEnvironment(fixture),
      stdio: "pipe",
    }),
    /at most 1000 reviewed materials/,
  );

  assert.equal(readlinkSync(join(fixture.publicRoot, "current")), beforeCurrent);
  assert.equal(readFileSync(join(fixture.publicRoot, "ACTIVE_RELEASE"), "utf8"), `${fixture.previousReleaseID}\n`);
  assert.equal(existsSync(join(fixture.publicRoot, ".maintenance")), false);
  assert.equal(existsSync(join(fixture.publicRoot, "activation-journal.json")), false);
  assert.equal(existsSync(fixture.libraryLog), false);
  assert.equal(existsSync(fixture.psqlLog), false);
});

test("rejects a 509-material catalog above the encoded byte budget before fencing", () => {
  const names = Array.from({ length: 20 }, (_, index) => `${"&".repeat(78)}${String(index).padStart(2, "0")}`);
  const fixture = createFixture({ reviewedCount: 509, attribution: { authors: names, collectors: names } });
  const beforeCurrent = readlinkSync(join(fixture.publicRoot, "current"));

  assert.throws(
    () => execFileSync(process.execPath, activationArgs(fixture), {
      cwd: repoRoot, encoding: "utf8", env: activationEnvironment(fixture), stdio: "pipe",
    }),
    /catalog exceeds the 4 MiB encoded response budget/,
  );
  assert.equal(readlinkSync(join(fixture.publicRoot, "current")), beforeCurrent);
  assert.equal(readFileSync(join(fixture.publicRoot, "ACTIVE_RELEASE"), "utf8"), `${fixture.previousReleaseID}\n`);
  assert.equal(existsSync(join(fixture.publicRoot, ".maintenance")), false);
  assert.equal(existsSync(join(fixture.publicRoot, "activation-journal.json")), false);
  assert.equal(existsSync(fixture.libraryLog), false);
});

for (const scenario of [
  {
    name: "a non-replayed Library activation whose previous release drifted",
    response: (fixture) => ({
      release_id: fixture.releaseID,
      previous_release_id: `${"d".repeat(40)}-${"e".repeat(16)}`,
      material_count: 1,
      replayed: false,
    }),
  },
  {
    name: "a Library activation response with a partial material count",
    response: (fixture) => ({
      release_id: fixture.releaseID,
      previous_release_id: fixture.previousReleaseID,
      material_count: 0,
      replayed: false,
    }),
  },
]) {
  test(`keeps the cross-surface activation fenced after ${scenario.name}`, () => {
    const fixture = createFixture();
    writeExecutable(fixture.libraryActivator, `#!/bin/sh\nset -eu\nprintf '%s\\n' '${JSON.stringify(scenario.response(fixture))}'\n`);

    assert.throws(
      () => execFileSync(process.execPath, activationArgs(fixture), {
        cwd: repoRoot,
        encoding: "utf8",
        env: activationEnvironment(fixture),
        stdio: "pipe",
      }),
      /Library activation response is invalid/,
    );

    const journal = JSON.parse(readFileSync(join(fixture.publicRoot, "activation-journal.json"), "utf8"));
    assert.equal(journal.phase, "library_running");
    assert.equal(existsSync(join(fixture.publicRoot, ".maintenance")), true);
    assert.equal(readFileSync(join(fixture.publicRoot, "ACTIVE_RELEASE"), "utf8"), `${fixture.previousReleaseID}\n`);
    assert.equal(existsSync(fixture.psqlLog), false);
  });
}

test("reprints the Library CLI failure classification and keeps the uncertain activation fenced", () => {
  const fixture = createFixture();
  const classified = "Library public release activation failed: stage=database_commit category=database_connection_error commit_outcome=unknown";
  writeExecutable(fixture.libraryActivator, `#!/bin/sh\nprintf '%s\\n' '${classified}' >&2\nexit 1\n`);

  const result = spawnSync(process.execPath, activationArgs(fixture), {
    cwd: repoRoot,
    encoding: "utf8",
    env: activationEnvironment(fixture),
  });

  assert.equal(result.status, 1);
  assert.equal(result.stderr, `activate-henukit-materials: ${fixture.libraryActivator} failed: ${classified}\n`);
  assert.equal(JSON.parse(readFileSync(join(fixture.publicRoot, "activation-journal.json"), "utf8")).phase, "library_running");
  assert.equal(existsSync(join(fixture.publicRoot, ".maintenance")), true);
  assert.equal(readFileSync(join(fixture.publicRoot, "ACTIVE_RELEASE"), "utf8"), `${fixture.previousReleaseID}\n`);
});

test("keeps a historical uncertain Study journal fenced instead of resuming the retired importer", () => {
  const fixture = createFixture({ libraryExit: 37 });
  const args = activationArgs(fixture);
  const execOptions = { cwd: repoRoot, encoding: "utf8", env: activationEnvironment(fixture) };

  assert.throws(() => execFileSync(process.execPath, args, { ...execOptions, stdio: "pipe" }));
  const journalPath = join(fixture.publicRoot, "activation-journal.json");
  const journal = JSON.parse(readFileSync(journalPath, "utf8"));
  chmodSync(journalPath, 0o600);
  writeFileSync(journalPath, `${JSON.stringify({ ...journal, phase: "database_running" }, null, 2)}\n`);
  chmodSync(journalPath, 0o400);

  assert.throws(
    () => execFileSync(process.execPath, args, { ...execOptions, stdio: "pipe" }),
    /retired Study catalog activation has an uncertain historical outcome/,
  );
  assert.equal(existsSync(join(fixture.publicRoot, ".maintenance")), true);
  assert.equal(JSON.parse(readFileSync(journalPath, "utf8")).phase, "database_running");
  assert.equal(
    resolve(fixture.publicRoot, readlinkSync(join(fixture.publicRoot, "current"))),
    join(fixture.publicRoot, "releases", fixture.releaseID, "public"),
  );
  assert.equal(readFileSync(join(fixture.publicRoot, "ACTIVE_RELEASE"), "utf8"), `${fixture.previousReleaseID}\n`);
  assert.equal(existsSync(fixture.psqlLog), false);
});

test("Library commit-then-exit remains fenced and same-release replay recovers without phase regression", () => {
  const fixture = createFixture({ libraryExit: 37 });
  const args = activationArgs(fixture);
  assert.throws(() => execFileSync(process.execPath, args, { cwd: repoRoot, encoding: "utf8", stdio: "pipe", env: activationEnvironment(fixture) }));
  assert.equal(JSON.parse(readFileSync(fixture.libraryLog, "utf8")).release, fixture.releaseID);
  assert.equal(resolve(fixture.publicRoot, readlinkSync(join(fixture.publicRoot, "current"))), join(fixture.publicRoot, "releases", fixture.releaseID, "public"));
  assert.equal(readFileSync(join(fixture.publicRoot, "ACTIVE_RELEASE"), "utf8"), `${fixture.previousReleaseID}\n`);
  assert.equal(existsSync(join(fixture.publicRoot, ".maintenance")), true);
  const journalPath = join(fixture.publicRoot, "activation-journal.json");
  assert.equal(JSON.parse(readFileSync(journalPath, "utf8")).phase, "library_running");
  assert.equal(existsSync(fixture.psqlLog), false);

  assert.throws(() => execFileSync(process.execPath, args, { cwd: repoRoot, encoding: "utf8", stdio: "pipe", env: activationEnvironment(fixture) }));
  assert.equal(JSON.parse(readFileSync(journalPath, "utf8")).phase, "library_running", "restart regressed the uncertain phase");

  writeExecutable(fixture.libraryActivator, `#!/bin/sh\nset -eu\nprintf '%s\\n' '${JSON.stringify({ release_id: fixture.releaseID, previous_release_id: "", material_count: 1, replayed: true })}'\n`);
  execFileSync(process.execPath, args, { cwd: repoRoot, encoding: "utf8", env: activationEnvironment(fixture) });
  assert.equal(readFileSync(join(fixture.publicRoot, "ACTIVE_RELEASE"), "utf8"), `${fixture.releaseID}\n`);
  assert.equal(existsSync(join(fixture.publicRoot, ".maintenance")), false);
  assert.equal(existsSync(journalPath), false);
});

test("finishes a historical database-committed journal without restoring the retired importer", () => {
  const fixture = createFixture({ libraryExit: 37 });
  const args = activationArgs(fixture);
  const execOptions = { cwd: repoRoot, encoding: "utf8", env: activationEnvironment(fixture) };
  assert.throws(() => execFileSync(process.execPath, args, { ...execOptions, stdio: "pipe" }));
  const journalPath = join(fixture.publicRoot, "activation-journal.json");
  const journal = JSON.parse(readFileSync(journalPath, "utf8"));
  chmodSync(journalPath, 0o600);
  writeFileSync(journalPath, `${JSON.stringify({ ...journal, phase: "database_committed" }, null, 2)}\n`);
  chmodSync(journalPath, 0o400);
  writeExecutable(fixture.psql, "#!/bin/sh\nexit 47\n");
  writeExecutable(fixture.libraryActivator, "#!/bin/sh\nexit 48\n");

  execFileSync(process.execPath, args, execOptions);

  assert.equal(readFileSync(join(fixture.publicRoot, "ACTIVE_RELEASE"), "utf8"), `${fixture.releaseID}\n`);
  assert.equal(existsSync(join(fixture.publicRoot, ".maintenance")), false);
  assert.equal(existsSync(journalPath), false);
  assert.equal(existsSync(fixture.psqlLog), false);
});

test("rejects a pre-seeded release symlink without fencing or changing the active release", () => {
  const fixture = createFixture();
  const installed = join(fixture.publicRoot, "releases", fixture.releaseID);
  symlinkSync(join(fixture.sealedRoot, fixture.releaseID), installed);

  assert.throws(() => execFileSync(process.execPath, activationArgs(fixture), {
    cwd: repoRoot,
    encoding: "utf8",
    stdio: "pipe",
    env: activationEnvironment(fixture),
  }));

  assert.equal(existsSync(join(fixture.publicRoot, ".maintenance")), false);
  assert.equal(
    resolve(fixture.publicRoot, readlinkSync(join(fixture.publicRoot, "current"))),
    fixture.previousRelease,
  );
  assert.equal(readFileSync(join(fixture.publicRoot, "ACTIVE_RELEASE"), "utf8"), `${fixture.previousReleaseID}\n`);
  rmSync(installed);
});

function cleanupFixture(root) {
  function makeWritable(path) {
    const metadata = lstatSync(path);
    if (metadata.isSymbolicLink()) return;
    if (metadata.isDirectory()) {
      chmodSync(path, (metadata.mode & 0o777) | 0o700);
      for (const name of readdirSync(path)) makeWritable(join(path, name));
    } else if (metadata.isFile()) {
      chmodSync(path, (metadata.mode & 0o777) | 0o600);
    }
  }
  if (existsSync(root)) {
    makeWritable(root);
    rmSync(root, { recursive: true, force: true });
  }
}

function createReadOnlyReleaseTree(root, releaseID) {
  const releaseDir = join(root, releaseID);
  const publicDir = join(releaseDir, "public", "软件工程");
  const slidesDir = join(releaseDir, "slides");
  mkdirSync(publicDir, { recursive: true, mode: 0o755 });
  mkdirSync(slidesDir, { recursive: true, mode: 0o755 });
  const assetPath = join(publicDir, "复习讲义.pdf");
  writeFileSync(assetPath, `material ${releaseID}\n`, { mode: 0o444 });
  chmodSync(assetPath, 0o444);
  for (const name of ["manifest.json", "inventory.json", "sealed-release.json", "derived-inventory.json"]) {
    const filePath = join(releaseDir, name);
    writeFileSync(filePath, "{}\n", { mode: 0o400 });
    chmodSync(filePath, 0o400);
  }
  chmodSync(publicDir, 0o555);
  chmodSync(join(releaseDir, "public"), 0o555);
  chmodSync(slidesDir, 0o555);
  chmodSync(releaseDir, 0o555);
  return releaseDir;
}

test("retains active and immediate previous releases while pruning older releases by identity rather than mtime", () => {
  const fixture = createFixture({ activeMarker: false });
  let fourth;
  try {
    const first = createFixture({ sourceCharacter: "1", material: "first\n" });
    const second = createFixture({ sourceCharacter: "2", material: "second\n" });
    fourth = createFixture({ sourceCharacter: "4", material: "fourth\n" });
    const execOptions = { cwd: repoRoot, encoding: "utf8", env: activationEnvironment(fixture) };

    // Activate fixture release first so it becomes the active release (and next activation's previous_release).
    execFileSync(process.execPath, activationArgs(fixture), execOptions);

    // Seed two older retired releases into both roots with newer mtimes to verify keep-set ignores mtime.
    const future = new Date(Date.now() + 3600 * 1000);
    for (const item of [first, second]) {
      try {
        cpSync(join(item.sealedRoot, item.releaseID), join(fixture.sealedRoot, item.releaseID), { recursive: true });
        createReadOnlyReleaseTree(join(fixture.publicRoot, "releases"), item.releaseID);
        utimesSync(join(fixture.sealedRoot, item.releaseID), future, future);
        utimesSync(join(fixture.publicRoot, "releases", item.releaseID), future, future);
      } finally {
        cleanupFixture(item.root);
      }
    }

    // Seal and activate the new release.
    cpSync(join(fourth.sealedRoot, fourth.releaseID), join(fixture.sealedRoot, fourth.releaseID), { recursive: true });
    cpSync(join(fourth.ossAuditRoot, fourth.releaseID), join(fixture.ossAuditRoot, fourth.releaseID), { recursive: true });
    execFileSync(process.execPath, activationArgs(fixture, fourth.releaseID, fourth.receiptSha256), execOptions);

    assert.equal(readFileSync(join(fixture.publicRoot, "ACTIVE_RELEASE"), "utf8"), `${fourth.releaseID}\n`);
    assert.equal(existsSync(join(fixture.sealedRoot, fourth.releaseID)), true);
    assert.equal(existsSync(join(fixture.sealedRoot, fixture.releaseID)), true);
    assert.equal(existsSync(join(fixture.sealedRoot, second.releaseID)), false);
    assert.equal(existsSync(join(fixture.sealedRoot, first.releaseID)), false);

    assert.equal(existsSync(join(fixture.publicRoot, "releases", fourth.releaseID)), true);
    assert.equal(existsSync(join(fixture.publicRoot, "releases", fixture.releaseID)), true);
    assert.equal(existsSync(join(fixture.publicRoot, "releases", second.releaseID)), false);
    assert.equal(existsSync(join(fixture.publicRoot, "releases", first.releaseID)), false);
  } finally {
    if (fourth) cleanupFixture(fourth.root);
    cleanupFixture(fixture.root);
  }
});

test("removes read-only (0555/0444/0400) retired release trees in sealedRoot and publicRoot/releases", () => {
  const fixture = createFixture();
  try {
    const oldReleaseA = `${"1".repeat(40)}-${"a".repeat(16)}`;
    const oldReleaseB = `${"2".repeat(40)}-${"b".repeat(16)}`;
    createReadOnlyReleaseTree(fixture.sealedRoot, oldReleaseA);
    createReadOnlyReleaseTree(fixture.sealedRoot, oldReleaseB);
    createReadOnlyReleaseTree(join(fixture.publicRoot, "releases"), oldReleaseA);
    createReadOnlyReleaseTree(join(fixture.publicRoot, "releases"), oldReleaseB);

    execFileSync(process.execPath, activationArgs(fixture), {
      cwd: repoRoot,
      encoding: "utf8",
      env: activationEnvironment(fixture),
    });

    assert.equal(existsSync(join(fixture.sealedRoot, oldReleaseA)), false);
    assert.equal(existsSync(join(fixture.sealedRoot, oldReleaseB)), false);
    assert.equal(existsSync(join(fixture.publicRoot, "releases", oldReleaseA)), false);
    assert.equal(existsSync(join(fixture.publicRoot, "releases", oldReleaseB)), false);
    assert.equal(existsSync(join(fixture.publicRoot, "releases", fixture.releaseID)), true);
  } finally {
    cleanupFixture(fixture.root);
  }
});

test("never deletes .audit, ACTIVE_RELEASE, current, retired/, non-matching entries, or symlinks", () => {
  const fixture = createFixture();
  try {
    const oldReleaseID = `${"3".repeat(40)}-${"c".repeat(16)}`;
    const symlinkReleaseID = `${"4".repeat(40)}-${"d".repeat(16)}`;
    const externalTarget = join(fixture.root, "external-target");
    mkdirSync(externalTarget, { recursive: true });
    writeFileSync(join(externalTarget, "keep.txt"), "do not touch\n");

    mkdirSync(join(fixture.sealedRoot, ".audit", oldReleaseID), { recursive: true });
    writeFileSync(join(fixture.sealedRoot, ".audit", oldReleaseID, "attempt.json"), "{\"ok\":true}\n");
    mkdirSync(join(fixture.sealedRoot, "retired"), { recursive: true });
    writeFileSync(join(fixture.sealedRoot, "retired", "legacy.txt"), "keep\n");
    mkdirSync(join(fixture.sealedRoot, "non-release-dir"), { recursive: true });
    writeFileSync(join(fixture.sealedRoot, "notes.txt"), "keep\n");
    symlinkSync(externalTarget, join(fixture.sealedRoot, symlinkReleaseID));
    mkdirSync(join(fixture.sealedRoot, oldReleaseID), { recursive: true });

    const releasesRoot = join(fixture.publicRoot, "releases");
    mkdirSync(join(releasesRoot, "retired"), { recursive: true });
    writeFileSync(join(releasesRoot, "retired", "legacy.txt"), "keep\n");
    mkdirSync(join(releasesRoot, "non-release-dir"), { recursive: true });
    writeFileSync(join(releasesRoot, "notes.txt"), "keep\n");
    symlinkSync(externalTarget, join(releasesRoot, symlinkReleaseID));
    mkdirSync(join(releasesRoot, oldReleaseID), { recursive: true });

    const result = spawnSync(process.execPath, activationArgs(fixture), {
      cwd: repoRoot,
      encoding: "utf8",
      env: activationEnvironment(fixture),
    });

    assert.equal(result.status, 0, result.stderr);
    assert.match(result.stderr, /skipping symlink/i);
    assert.equal(existsSync(join(fixture.sealedRoot, oldReleaseID)), false);
    assert.equal(existsSync(join(releasesRoot, oldReleaseID)), false);

    assert.equal(readFileSync(join(fixture.sealedRoot, ".audit", oldReleaseID, "attempt.json"), "utf8"), "{\"ok\":true}\n");
    assert.equal(readFileSync(join(fixture.sealedRoot, "retired", "legacy.txt"), "utf8"), "keep\n");
    assert.equal(existsSync(join(fixture.sealedRoot, "non-release-dir")), true);
    assert.equal(readFileSync(join(fixture.sealedRoot, "notes.txt"), "utf8"), "keep\n");
    assert.equal(lstatSync(join(fixture.sealedRoot, symlinkReleaseID)).isSymbolicLink(), true);

    assert.equal(readFileSync(join(fixture.publicRoot, "ACTIVE_RELEASE"), "utf8"), `${fixture.releaseID}\n`);
    assert.equal(lstatSync(join(fixture.publicRoot, "current")).isSymbolicLink(), true);
    assert.equal(existsSync(join(releasesRoot, "previous", "public", "old.pdf")), true);
    assert.equal(readFileSync(join(releasesRoot, "retired", "legacy.txt"), "utf8"), "keep\n");
    assert.equal(existsSync(join(releasesRoot, "non-release-dir")), true);
    assert.equal(readFileSync(join(releasesRoot, "notes.txt"), "utf8"), "keep\n");
    assert.equal(lstatSync(join(releasesRoot, symlinkReleaseID)).isSymbolicLink(), true);
    assert.equal(readFileSync(join(externalTarget, "keep.txt"), "utf8"), "do not touch\n");
  } finally {
    cleanupFixture(fixture.root);
  }
});

test("handles first-ever activation and same-release replay without losing the active release", () => {
  const fixture = createFixture({ activeMarker: false });
  try {
    const oldReleaseA = `${"5".repeat(40)}-${"e".repeat(16)}`;
    const oldReleaseB = `${"6".repeat(40)}-${"f".repeat(16)}`;
    mkdirSync(join(fixture.sealedRoot, oldReleaseA), { recursive: true });
    mkdirSync(join(fixture.publicRoot, "releases", oldReleaseA), { recursive: true });

    // First-ever activation (previous_release === null)
    execFileSync(process.execPath, activationArgs(fixture), {
      cwd: repoRoot,
      encoding: "utf8",
      env: activationEnvironment(fixture),
    });
    assert.equal(existsSync(join(fixture.sealedRoot, oldReleaseA)), false);
    assert.equal(existsSync(join(fixture.publicRoot, "releases", oldReleaseA)), false);
    assert.equal(existsSync(join(fixture.sealedRoot, fixture.releaseID)), true);
    assert.equal(existsSync(join(fixture.publicRoot, "releases", fixture.releaseID)), true);

    // Same-release replay (target equals previous_release): must not delete any release
    mkdirSync(join(fixture.sealedRoot, oldReleaseB), { recursive: true });
    mkdirSync(join(fixture.publicRoot, "releases", oldReleaseB), { recursive: true });
    execFileSync(process.execPath, activationArgs(fixture), {
      cwd: repoRoot,
      encoding: "utf8",
      env: activationEnvironment(fixture),
    });
    assert.equal(existsSync(join(fixture.sealedRoot, oldReleaseB)), true);
    assert.equal(existsSync(join(fixture.publicRoot, "releases", oldReleaseB)), true);
    assert.equal(existsSync(join(fixture.sealedRoot, fixture.releaseID)), true);
    assert.equal(existsSync(join(fixture.publicRoot, "releases", fixture.releaseID)), true);
    assert.equal(readFileSync(join(fixture.publicRoot, "ACTIVE_RELEASE"), "utf8"), `${fixture.releaseID}\n`);
    assert.equal(
      resolve(fixture.publicRoot, readlinkSync(join(fixture.publicRoot, "current"))),
      join(fixture.publicRoot, "releases", fixture.releaseID, "public"),
    );
  } finally {
    cleanupFixture(fixture.root);
  }
});

test("same-release replay preserves the previous rollback release and allows subsequent rollback", () => {
  const fixture = createFixture({ activeMarker: false });
  let releaseB;
  try {
    releaseB = createFixture({ sourceCharacter: "d", material: "release B\n" });
    const execOptions = { cwd: repoRoot, encoding: "utf8", env: activationEnvironment(fixture) };

    // 1. Activate A for the first time.
    execFileSync(process.execPath, activationArgs(fixture), execOptions);

    // 2. Stage and activate B (keep set = {B, A}).
    cpSync(join(releaseB.sealedRoot, releaseB.releaseID), join(fixture.sealedRoot, releaseB.releaseID), { recursive: true });
    cpSync(join(releaseB.ossAuditRoot, releaseB.releaseID), join(fixture.ossAuditRoot, releaseB.releaseID), { recursive: true });
    execFileSync(process.execPath, activationArgs(fixture, releaseB.releaseID, releaseB.receiptSha256), execOptions);
    assert.equal(existsSync(join(fixture.sealedRoot, fixture.releaseID)), true);
    assert.equal(existsSync(join(fixture.publicRoot, "releases", fixture.releaseID)), true);

    // 3. Replay B: A must still exist in both roots.
    execFileSync(process.execPath, activationArgs(fixture, releaseB.releaseID, releaseB.receiptSha256), execOptions);
    assert.equal(readFileSync(join(fixture.publicRoot, "ACTIVE_RELEASE"), "utf8"), `${releaseB.releaseID}\n`);
    assert.equal(existsSync(join(fixture.sealedRoot, fixture.releaseID)), true);
    assert.equal(existsSync(join(fixture.publicRoot, "releases", fixture.releaseID)), true);

    // 4. Rollback to A must succeed.
    execFileSync(process.execPath, activationArgs(fixture), execOptions);
    assert.equal(readFileSync(join(fixture.publicRoot, "ACTIVE_RELEASE"), "utf8"), `${fixture.releaseID}\n`);
    assert.equal(
      resolve(fixture.publicRoot, readlinkSync(join(fixture.publicRoot, "current"))),
      join(fixture.publicRoot, "releases", fixture.releaseID, "public"),
    );
  } finally {
    if (releaseB) cleanupFixture(releaseB.root);
    cleanupFixture(fixture.root);
  }
});

test("activating another release deletes sealed releases that were never activated", () => {
  const fixture = createFixture();
  let pending;
  try {
    pending = createFixture({ sourceCharacter: "e", material: "pending sealed release\n" });
    cpSync(join(pending.sealedRoot, pending.releaseID), join(fixture.sealedRoot, pending.releaseID), { recursive: true });
    cpSync(join(pending.ossAuditRoot, pending.releaseID), join(fixture.ossAuditRoot, pending.releaseID), { recursive: true });

    execFileSync(process.execPath, activationArgs(fixture), {
      cwd: repoRoot,
      encoding: "utf8",
      env: activationEnvironment(fixture),
    });

    assert.equal(existsSync(join(fixture.sealedRoot, pending.releaseID)), false);
    assert.equal(existsSync(join(fixture.ossAuditRoot, pending.releaseID, "release-commit.json")), true);
    assert.throws(
      () => execFileSync(process.execPath, activationArgs(fixture, pending.releaseID, pending.receiptSha256), {
        cwd: repoRoot,
        encoding: "utf8",
        env: activationEnvironment(fixture),
        stdio: "pipe",
      }),
      /ENOENT/,
    );
  } finally {
    if (pending) cleanupFixture(pending.root);
    cleanupFixture(fixture.root);
  }
});

test("removes retired release trees containing nested symlinks without following or modifying symlink targets", () => {
  const fixture = createFixture();
  try {
    const oldReleaseID = `${"9".repeat(40)}-${"f".repeat(16)}`;
    const outsideDir = join(fixture.root, "outside-dir");
    const outsideFile = join(fixture.root, "outside-file.txt");
    mkdirSync(outsideDir, { mode: 0o700 });
    writeFileSync(join(outsideDir, "retained.txt"), "outside dir intact\n", { mode: 0o400 });
    chmodSync(outsideDir, 0o500);
    writeFileSync(outsideFile, "outside file intact\n", { mode: 0o400 });
    chmodSync(outsideFile, 0o400);

    for (const root of [fixture.sealedRoot, join(fixture.publicRoot, "releases")]) {
      const oldTree = join(root, oldReleaseID);
      const oldPublic = join(oldTree, "public");
      mkdirSync(oldPublic, { recursive: true, mode: 0o755 });
      symlinkSync(outsideDir, join(oldPublic, "link-dir"));
      symlinkSync(outsideFile, join(oldPublic, "link-file"));
      chmodSync(oldPublic, 0o555);
      chmodSync(oldTree, 0o555);
    }

    execFileSync(process.execPath, activationArgs(fixture), {
      cwd: repoRoot,
      encoding: "utf8",
      env: activationEnvironment(fixture),
    });

    assert.equal(existsSync(join(fixture.sealedRoot, oldReleaseID)), false);
    assert.equal(existsSync(join(fixture.publicRoot, "releases", oldReleaseID)), false);
    assert.equal(lstatSync(outsideDir).mode & 0o777, 0o500);
    assert.equal(lstatSync(outsideFile).mode & 0o777, 0o400);
    assert.equal(readFileSync(join(outsideDir, "retained.txt"), "utf8"), "outside dir intact\n");
    assert.equal(readFileSync(outsideFile, "utf8"), "outside file intact\n");
  } finally {
    cleanupFixture(fixture.root);
  }
});

test("logs warning to stderr on pruning failure without failing, rolling back, or recreating .maintenance", { skip: process.getuid() === 0 }, () => {
  const fixture = createFixture();
  try {
    const oldSealed = `${"7".repeat(40)}-${"0".repeat(16)}`;
    const oldPublic = `${"8".repeat(40)}-${"1".repeat(16)}`;
    mkdirSync(join(fixture.sealedRoot, oldSealed, "nested"), { recursive: true });
    writeFileSync(join(fixture.sealedRoot, oldSealed, "nested", "file.txt"), "cannot remove\n");
    mkdirSync(join(fixture.publicRoot, "releases", oldPublic), { recursive: true });
    chmodSync(fixture.sealedRoot, 0o555);

    const result = spawnSync(process.execPath, activationArgs(fixture), {
      cwd: repoRoot,
      encoding: "utf8",
      env: activationEnvironment(fixture),
    });

    assert.equal(result.status, 0, result.stderr);
    assert.match(result.stderr, /warning:.*prune retired release/i);
    assert.equal(readFileSync(join(fixture.publicRoot, "ACTIVE_RELEASE"), "utf8"), `${fixture.releaseID}\n`);
    assert.equal(
      resolve(fixture.publicRoot, readlinkSync(join(fixture.publicRoot, "current"))),
      join(fixture.publicRoot, "releases", fixture.releaseID, "public"),
    );
    assert.equal(existsSync(join(fixture.publicRoot, ".maintenance")), false);
    assert.equal(existsSync(join(fixture.publicRoot, "activation-journal.json")), false);
    assert.equal(existsSync(join(fixture.publicRoot, "releases", oldPublic)), false);
  } finally {
    chmodSync(fixture.sealedRoot, 0o700);
    cleanupFixture(fixture.root);
  }
});

// Read-only precheck of a pending same-release recovery.

const precheckFingerprint = "f".repeat(64);
const libraryLine = (part, outcome, stage, category) => `Library public release precheck: part=${part} outcome=${outcome} stage=${stage} category=${category}`;
// The best report the Library CLI can give: the route and the write capability
// are never confirmed.
const libraryComplete = [
  libraryLine("database_identity", "passed", "complete", "matched"),
  libraryLine("database_route", "unknown", "database_route", "route_reference_unavailable"),
  libraryLine("catalog", "passed", "complete", "matched"),
  libraryLine("write_capability", "unknown", "database_inspection", "write_not_proven"),
  libraryLine("objects", "passed", "complete", "matched"),
];
const recoveryLine = (outcome, category) => `Materials activation precheck: part=recovery outcome=${outcome} category=${category}`;
const verdictLine = (verdict) => `Materials activation precheck: verdict=${verdict}`;

// A pending recovery whose previous release is still retained under the sealed
// root, as the keep-2 policy leaves it.
function pendingRecovery(t) {
  const fixture = createFixture({ libraryExit: 37 });
  t.after(() => cleanupFixture(fixture.root));
  assert.throws(() => execFileSync(process.execPath, activationArgs(fixture), { cwd: repoRoot, stdio: "pipe", env: activationEnvironment(fixture) }));
  assert.equal(JSON.parse(readFileSync(join(fixture.publicRoot, "activation-journal.json"), "utf8")).phase, "library_running");
  const previousSealed = join(fixture.sealedRoot, fixture.previousReleaseID);
  mkdirSync(previousSealed, { mode: 0o700 });
  const previousReceipt = Buffer.from(`{"release_id":"${fixture.previousReleaseID}"}\n`);
  writeFileSync(join(previousSealed, "sealed-release.json"), previousReceipt, { mode: 0o400 });
  fixture.previousReceiptSha256 = digest(previousReceipt);
  fixture.precheckLog = join(fixture.root, "precheck-call.json");
  return fixture;
}

// A stand-in for the Library CLI's precheck that records how it was called.
function libraryPrecheck(fixture, { lines = libraryComplete, exit = 2 } = {}) {
  writeExecutable(fixture.libraryActivator, `#!${process.execPath}
import { writeFileSync } from "node:fs";
writeFileSync(${JSON.stringify(fixture.precheckLog)}, JSON.stringify({ args: process.argv.slice(2), env: Object.keys(process.env).sort() }));
process.stdout.write(${JSON.stringify(lines.map((line) => `${line}\n`).join(""))});
process.exit(${exit});
`);
}

// Every entry under the recovery roots, with content, mode, owner and times.
function recoveryState(fixture) {
  const entries = [];
  const walk = (path) => {
    const metadata = lstatSync(path, { bigint: true });
    const entry = [relative(fixture.root, path), metadata.mode, metadata.uid, metadata.size, metadata.mtimeNs, metadata.ctimeNs];
    if (metadata.isSymbolicLink()) entry.push(readlinkSync(path));
    else if (metadata.isFile()) entry.push(digest(readFileSync(path)));
    entries.push(entry.map(String).join(" "));
    if (metadata.isDirectory()) for (const name of readdirSync(path).sort()) walk(join(path, name));
  };
  for (const root of [fixture.sealedRoot, fixture.publicRoot, fixture.ossAuditRoot, fixture.activationStagingRoot]) walk(root);
  return entries;
}

function runPrecheck(fixture, args = activationArgs(fixture)) {
  return spawnSync(process.execPath, [...args, "--precheck-database-fingerprint", precheckFingerprint], {
    cwd: repoRoot,
    encoding: "utf8",
    env: activationEnvironment(fixture),
  });
}

function rewrite(path, bytes) {
  chmodSync(path, 0o600);
  writeFileSync(path, bytes);
  chmodSync(path, 0o400);
}

test("prechecks a pending same-release recovery through the Library CLI, never lets it proceed and changes no recovery state", (t) => {
  const fixture = pendingRecovery(t);
  libraryPrecheck(fixture);
  const before = recoveryState(fixture);

  const result = runPrecheck(fixture);

  assert.equal(result.stderr, "");
  assert.equal(result.stdout, `${[recoveryLine("passed", "matched"), ...libraryComplete, verdictLine("not_verified")].join("\n")}\n`);
  assert.equal(result.status, 2);
  assert.deepEqual(recoveryState(fixture), before);
  const call = JSON.parse(readFileSync(fixture.precheckLog, "utf8"));
  assert.deepEqual(call.args, [
    "--precheck",
    "--bundle", join(fixture.activationStagingRoot, fixture.releaseID, `${fixture.receiptSha256}.json`),
    "--expect-previous-release", fixture.previousReleaseID,
    "--expect-previous-receipt", fixture.previousReceiptSha256,
    "--expect-database-fingerprint", precheckFingerprint,
  ]);
  assert.deepEqual(call.env.filter((name) => name.startsWith("LIBRARY_")), ["LIBRARY_DATABASE_URL", "LIBRARY_OSS_ECS_RAM_ROLE"]);
});

test("reprints a Library precheck finding and stops without changing recovery state", (t) => {
  const fixture = pendingRecovery(t);
  const finding = [
    libraryLine("database_identity", "mismatch", "database_inspection", "database_identity_mismatch"),
    libraryComplete[1],
    libraryLine("catalog", "unknown", "skipped", "not_checked"),
    libraryLine("write_capability", "unknown", "skipped", "not_checked"),
    libraryLine("objects", "unknown", "object_verification", "object_lookup_failed"),
  ];
  libraryPrecheck(fixture, { lines: finding, exit: 1 });
  const before = recoveryState(fixture);

  const result = runPrecheck(fixture);

  assert.equal(result.status, 1);
  assert.equal(result.stdout, `${[recoveryLine("passed", "matched"), ...finding, verdictLine("stop")].join("\n")}\n`);
  assert.deepEqual(recoveryState(fixture), before);
});

test("stops when a Library part could not be decided, even without a contradiction", (t) => {
  const fixture = pendingRecovery(t);
  const undecided = [
    libraryLine("database_identity", "unknown", "database_begin", "database_unreachable"),
    libraryComplete[1],
    libraryLine("catalog", "unknown", "skipped", "not_checked"),
    libraryLine("write_capability", "unknown", "skipped", "not_checked"),
    libraryLine("objects", "unknown", "object_verification", "object_lookup_failed"),
  ];
  libraryPrecheck(fixture, { lines: undecided, exit: 1 });

  const result = runPrecheck(fixture);

  assert.equal(result.status, 1);
  assert.equal(result.stdout, `${[recoveryLine("passed", "matched"), ...undecided, verdictLine("stop")].join("\n")}\n`);
});

test("reports unrecognized Library precheck output as unknown instead of reprinting it", (t) => {
  const replace = (index, line) => libraryComplete.map((current, at) => (at === index ? line : current));
  for (const [name, lines, exit] of [
    ["free text", ["SYNTHETIC-SECRET-PLACEHOLDER\nLibrary public release precheck: part=database_identity outcome=passed"], 2],
    ["a complete report with exit 0", libraryComplete, 0],
    ["the cleanest report with exit 1", libraryComplete, 1],
    ["an undecided part with exit 2", replace(4, libraryLine("objects", "unknown", "object_verification", "object_lookup_failed")), 2],
    ["a contradiction with exit 2", replace(2, libraryLine("catalog", "mismatch", "database_inspection", "target_release_active")), 2],
    ["a route that claims to be confirmed", replace(1, libraryLine("database_route", "passed", "complete", "matched")), 2],
    ["a write capability that claims to be confirmed", replace(3, libraryLine("write_capability", "passed", "complete", "matched")), 2],
    ["a route finding reported as a contradiction", replace(1, libraryLine("database_route", "mismatch", "database_route", "route_reference_unavailable")), 2],
    ["a route finding from another stage", replace(1, libraryLine("database_route", "unknown", "skipped", "route_reference_unavailable")), 2],
    ["a write finding reported as a contradiction", replace(3, libraryLine("write_capability", "mismatch", "database_inspection", "write_not_proven")), 2],
    ["a write finding from another stage", replace(3, libraryLine("write_capability", "unknown", "skipped", "write_not_proven")), 2],
    ["passed with a finding's category", replace(0, libraryLine("database_identity", "passed", "database_inspection", "database_identity_mismatch")), 2],
    ["a finding that claims completion", replace(2, libraryLine("catalog", "mismatch", "complete", "matched")), 1],
    ["parts out of order", [libraryComplete[1], libraryComplete[0], ...libraryComplete.slice(2)], 2],
    ["a missing part", libraryComplete.slice(0, 4), 2],
    ["the earlier two-part report", [
      "Library public release precheck: part=database outcome=passed stage=complete category=matched write_access=not_proven",
      "Library public release precheck: part=objects outcome=passed stage=complete category=matched write_access=not_proven",
    ], 0],
    ["a passed bundle part", [libraryLine("bundle", "passed", "complete", "matched")], 1],
  ]) {
    const fixture = pendingRecovery(t);
    libraryPrecheck(fixture, { lines, exit });
    const result = runPrecheck(fixture);
    assert.equal(result.status, 1, name);
    assert.equal(result.stdout, `${[recoveryLine("passed", "matched"), recoveryLine("unknown", "library_output_unrecognized"), verdictLine("stop")].join("\n")}\n`, name);
  }
});

test("precheck stops on recovery records that do not belong to the approved release, before calling Library", (t) => {
  const cases = [
    ["no pending recovery", "mismatch", "no_pending_recovery", (fixture) => {
      rmSync(join(fixture.publicRoot, "activation-journal.json"));
    }],
    ["another approved release", "mismatch", "journal_target_mismatch", (fixture) => {
      const journalPath = join(fixture.publicRoot, "activation-journal.json");
      rewrite(journalPath, canonicalJSON({ ...JSON.parse(readFileSync(journalPath, "utf8")), target_release: `${"d".repeat(40)}-${"e".repeat(16)}` }));
    }],
    ["another approved receipt", "mismatch", "journal_receipt_mismatch", (fixture) => {
      const journalPath = join(fixture.publicRoot, "activation-journal.json");
      rewrite(journalPath, canonicalJSON({ ...JSON.parse(readFileSync(journalPath, "utf8")), receipt_sha256: "0".repeat(64) }));
    }],
    ["a journal in another phase", "mismatch", "journal_phase_unsupported", (fixture) => {
      const journalPath = join(fixture.publicRoot, "activation-journal.json");
      rewrite(journalPath, canonicalJSON({ ...JSON.parse(readFileSync(journalPath, "utf8")), phase: "static_switched" }));
    }],
    ["no maintenance fence", "mismatch", "fence_missing", (fixture) => {
      rmSync(join(fixture.publicRoot, ".maintenance"));
    }],
    ["an active marker other than the recorded previous release", "mismatch", "active_marker_mismatch", (fixture) => {
      rewrite(join(fixture.publicRoot, "ACTIVE_RELEASE"), `${"d".repeat(40)}-${"e".repeat(16)}\n`);
    }],
    ["a current pointer away from the target", "mismatch", "current_pointer_mismatch", (fixture) => {
      rmSync(join(fixture.publicRoot, "current"));
      symlinkSync("releases/previous/public", join(fixture.publicRoot, "current"));
    }],
    ["a current pointer through a missing directory", "mismatch", "current_pointer_mismatch", (fixture) => {
      rmSync(join(fixture.publicRoot, "current"));
      symlinkSync(`releases/missing/../${fixture.releaseID}/public`, join(fixture.publicRoot, "current"));
    }],
    ["a current pointer whose target is gone", "mismatch", "current_pointer_mismatch", (fixture) => {
      const installed = join(fixture.publicRoot, "releases", fixture.releaseID);
      chmodSync(installed, 0o755);
      cpSync(installed, `${installed}.moved`, { recursive: true });
      cleanupFixture(installed);
    }],
    ["a changed sealed manifest", "unknown", "sealed_release_unverified", (fixture) => {
      const manifestPath = join(fixture.sealedRoot, fixture.releaseID, "manifest.json");
      rewrite(manifestPath, Buffer.concat([readFileSync(manifestPath), Buffer.from(" ")]));
    }],
    ["an installed tree with an extra file", "unknown", "installed_release_unverified", (fixture) => {
      const installedPublic = join(fixture.publicRoot, "releases", fixture.releaseID, "public");
      chmodSync(installedPublic, 0o755);
      writeFileSync(join(installedPublic, "extra.pdf"), "extra", { mode: 0o444 });
      chmodSync(installedPublic, 0o555);
    }],
    ["installed derived inventory bytes that differ from the pinned bundle", "mismatch", "derived_inventory_mismatch", (fixture) => {
      const installed = join(fixture.publicRoot, "releases", fixture.releaseID);
      const inventoryPath = join(installed, "derived-inventory.json");
      chmodSync(installed, 0o755);
      const bytes = readFileSync(inventoryPath);
      rmSync(inventoryPath, { force: true });
      writeFileSync(inventoryPath, Buffer.concat([bytes, Buffer.from(" ")]), { mode: 0o400 });
      chmodSync(installed, 0o555);
    }],
    ["an empty directory under the disabled slides root", "mismatch", "derived_inventory_mismatch", (fixture) => {
      const slides = join(fixture.publicRoot, "releases", fixture.releaseID, "slides");
      chmodSync(slides, 0o755);
      mkdirSync(join(slides, "unused"), { mode: 0o555 });
      chmodSync(slides, 0o555);
    }],
    ["a staging directory others can write", "mismatch", "bundle_mismatch", (fixture) => {
      chmodSync(join(fixture.activationStagingRoot, fixture.releaseID), 0o770);
    }],
    ["no retained previous release", "unknown", "previous_release_unavailable", (fixture) => {
      cleanupFixture(join(fixture.sealedRoot, fixture.previousReleaseID));
    }],
    ["a changed sealed receipt", "mismatch", "sealed_receipt_mismatch", (fixture) => {
      const receiptPath = join(fixture.sealedRoot, fixture.releaseID, "sealed-release.json");
      rewrite(receiptPath, Buffer.concat([readFileSync(receiptPath), Buffer.from(" ")]));
    }],
    ["a changed OSS release commit", "mismatch", "oss_commit_mismatch", (fixture) => {
      const commitPath = join(fixture.ossAuditRoot, fixture.releaseID, "release-commit.json");
      rewrite(commitPath, Buffer.concat([readFileSync(commitPath), Buffer.from(" ")]));
    }],
    ["a missing activation bundle", "mismatch", "bundle_missing", (fixture) => {
      rmSync(join(fixture.activationStagingRoot, fixture.releaseID, `${fixture.receiptSha256}.json`));
    }],
    ["a changed activation bundle", "mismatch", "bundle_mismatch", (fixture) => {
      const bundlePath = join(fixture.activationStagingRoot, fixture.releaseID, `${fixture.receiptSha256}.json`);
      rewrite(bundlePath, Buffer.concat([readFileSync(bundlePath), Buffer.from(" ")]));
    }],
    ["an unreadable journal", "unknown", "local_state_unreadable", (fixture) => {
      rewrite(join(fixture.publicRoot, "activation-journal.json"), "SYNTHETIC-SECRET-PLACEHOLDER");
    }],
  ];
  for (const [name, outcome, category, change] of cases) {
    const fixture = pendingRecovery(t);
    libraryPrecheck(fixture);
    change(fixture);
    const before = recoveryState(fixture);
    const result = runPrecheck(fixture);
    assert.equal(result.status, 1, name);
    assert.equal(result.stderr, "", name);
    assert.equal(result.stdout, `${recoveryLine(outcome, category)}\n${verdictLine("stop")}\n`, name);
    assert.equal(existsSync(fixture.precheckLog), false, `${name}: Library was called`);
    assert.deepEqual(recoveryState(fixture), before, name);
  }
});

test("rejects a malformed precheck fingerprint before reading any recovery state", (t) => {
  const fixture = pendingRecovery(t);
  libraryPrecheck(fixture);
  const before = recoveryState(fixture);
  for (const value of ["F".repeat(64), "f".repeat(63), "--release-id"]) {
    const result = spawnSync(process.execPath, [...activationArgs(fixture), "--precheck-database-fingerprint", value], {
      cwd: repoRoot,
      encoding: "utf8",
      env: activationEnvironment(fixture),
    });
    assert.equal(result.status, 1, value);
    assert.equal(result.stderr, "", value);
    assert.equal(result.stdout, `${recoveryLine("unknown", "precheck_unavailable")}\n${verdictLine("stop")}\n`, value);
  }
  assert.equal(existsSync(fixture.precheckLog), false);
  assert.deepEqual(recoveryState(fixture), before);
});

test("reports a precheck that cannot start with a fixed line instead of its error text", (t) => {
  const fixture = pendingRecovery(t);
  libraryPrecheck(fixture);
  rmSync(fixture.libraryActivator);
  const before = recoveryState(fixture);

  const result = runPrecheck(fixture);

  assert.equal(result.status, 1);
  assert.equal(result.stderr, "");
  assert.equal(result.stdout, `${recoveryLine("unknown", "precheck_unavailable")}\n${verdictLine("stop")}\n`);
  assert.deepEqual(recoveryState(fixture), before);
});
