import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import test from "node:test";

const repoRoot = path.resolve(import.meta.dirname, "../../..");

function readText(relPath) {
  return fs.readFileSync(path.join(repoRoot, relPath), "utf8");
}

function assertMonotonicMigrations(relDir, expectedMinVersion) {
  const dir = path.join(repoRoot, relDir);
  const files = fs.readdirSync(dir).filter((f) => f.endsWith(".sql")).sort();
  const ups = new Map();
  const downs = new Map();

  for (const name of files) {
    const match = /^(\d{6})_([a-z0-9_]+)\.(up|down)\.sql$/.exec(name);
    assert.ok(match, `invalid migration filename in ${relDir}: ${name}`);
    const [, ver, slug, kind] = match;
    const map = kind === "up" ? ups : downs;
    assert.equal(
      map.has(ver),
      false,
      `duplicate ${kind} migration version ${ver} in ${relDir}: ${map.get(ver)} vs ${slug}`,
    );
    map.set(ver, slug);
  }

  const upVersions = [...ups.keys()].sort();
  assert.ok(upVersions.length > 0, `no migrations found in ${relDir}`);
  for (const ver of upVersions) {
    assert.equal(
      downs.get(ver),
      ups.get(ver),
      `missing or mismatched down migration for ${relDir}/${ver}_${ups.get(ver)}`,
    );
  }
  assert.equal(
    downs.size,
    ups.size,
    `orphan down migration detected in ${relDir}`,
  );
  const maxVersion = Number(upVersions[upVersions.length - 1]);
  assert.ok(
    maxVersion >= expectedMinVersion,
    `expected ${relDir} max migration >= ${expectedMinVersion}, got ${maxVersion}`,
  );
}

test("#750 keeps every experimental remote capability strictly default-off in compose and binaries", () => {
  const baseCompose = readText("docker-compose.henukit.yml");
  const prebuiltCompose = readText("docker-compose.henukit.prebuilt.yml");

  for (const [name, content] of [
    ["docker-compose.henukit.yml", baseCompose],
    ["docker-compose.henukit.prebuilt.yml", prebuiltCompose],
  ]) {
    assert.equal(
      content.includes("LIBRARY_COVER_PILOT_ENABLED"),
      false,
      `${name} must not enable LIBRARY_COVER_PILOT_ENABLED by default`,
    );
    assert.equal(
      content.includes("HENUKIT_EXPERIMENTAL_CONTROLLED_REMOTE_PREP"),
      false,
      `${name} must not enable remote materials prep intake by default`,
    );
    assert.equal(
      content.includes("PLATFORM_PROBE_ENABLED"),
      false,
      `${name} must not enable PLATFORM_PROBE_ENABLED by default`,
    );
    assert.equal(
      content.includes("NODE_PRECHECK"),
      false,
      `${name} must not enable QuizCraft node precheck by default`,
    );
  }

  assert.match(
    prebuiltCompose,
    /CAREER_GETWORK_ENABLED:\s*\$\{CAREER_GETWORK_ENABLED:-0\}/,
    "prebuilt compose must keep CAREER_GETWORK_ENABLED default-off (0)",
  );

  const libraryMain = readText("services/library/cmd/server/main.go");
  assert.match(
    libraryMain,
    /LIBRARY_COVER_PILOT_ENABLED.*true/,
    "library main must gate cover pilot behind explicit opt-in",
  );
  assert.match(
    libraryMain,
    /requires independent cover worker credentials/,
    "library cover pilot must fail closed without independent worker credentials",
  );

  const intakeScript = readText("scripts/ops/intake-henukit-materials-preparation.mjs");
  assert.match(
    intakeScript,
    /HENUKIT_EXPERIMENTAL_CONTROLLED_REMOTE_PREP\s*===\s*"1"/,
    "materials remote intake must stay default-off unless explicitly opted in",
  );

  const probeMain = readText("services/platform-core/cmd/probe/main.go");
  assert.match(
    probeMain,
    /os\.Getenv\("PLATFORM_PROBE_ENABLED"\)\s*!=\s*"1"/,
    "platform-core probe must stay disabled without PLATFORM_PROBE_ENABLED=1",
  );

  const quizServerMain = readText("products/quizcraft/go-service/cmd/server/main.go");
  assert.equal(
    quizServerMain.includes("NodePrecheckEnabled: true"),
    false,
    "QuizCraft server binary must never hard-enable NodePrecheckEnabled",
  );
});

test("#750 verifies monotonic up/down migration chains with zero version collisions", () => {
  assertMonotonicMigrations("services/platform-core/db/migrations", 28);
  assertMonotonicMigrations("services/library/db/migrations", 11);
  assertMonotonicMigrations("products/quizcraft/go-service/db/migrations", 11);
  assertMonotonicMigrations("services/notice/db/migrations", 6);
  assertMonotonicMigrations("services/career-opportunities/db/migrations", 4);
});

test("#750 pre-release admission report and referenced ADRs/reviews are complete and non-authorizing", () => {
  for (const rel of [
    "docs/adr/0031-materials-oss-download-only.md",
    "docs/adr/0061-library-material-submissions-and-contributor-leaderboard.md",
    "docs/adr/0062-controlled-materials-preparation-intake.md",
    "docs/operations/platform-cold-start-fault-isolation-review.md",
    "docs/operations/platform-node-powerloss-cover-cutback-drill.md",
    "docs/operations/platform-balanced-migration-admission-750.md",
  ]) {
    assert.equal(
      fs.existsSync(path.join(repoRoot, rel)),
      true,
      `required evidence document missing: ${rel}`,
    );
  }

  const report = readText("docs/operations/platform-balanced-migration-admission-750.md");
  for (let issue = 721; issue <= 750; issue += 1) {
    assert.ok(
      report.includes(`#${issue}`),
      `admission report missing mapping for ticket #${issue}`,
    );
  }
  assert.match(report, /ADR-0031/);
  assert.match(report, /ADR-0061/);
  assert.match(report, /ADR-0062/);
  assert.match(report, /不授权.*生产|未授权.*生产|严禁.*生产/);
});
