import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { existsSync, mkdirSync, readdirSync, readFileSync, readlinkSync, rmSync, writeFileSync } from "node:fs";
import { join, resolve } from "node:path";
import test from "node:test";
import {
  assertActiveReleaseConsistent,
  canonicalJSON,
  commitSourceRelease,
  createDrillEnv,
  publishIsolatedOSS,
  removeTree,
  runActivate,
  runControlledPrepAndSeal,
  sealScript,
  setFault,
  sha256,
  writeExdevPreload,
} from "./materials-switch-interruption-fixture.mjs";

function makeNumberedAssets(count, { prefix = "m", attribution = null } = {}) {
  const assets = [];
  for (let i = 0; i < count; i += 1) {
    const item = {
      publicPath: `高等数学/复习讲义/${prefix}_${String(i).padStart(4, "0")}.pdf`,
      title: `高等数学讲义_${prefix}_${String(i).padStart(4, "0")}.pdf`,
      bytes: Buffer.from(`%PDF-1.4\n${prefix}-${i}\n`, "utf8"),
    };
    if (attribution) item.attribution = attribution;
    assets.push(item);
  }
  return assets;
}

function bootstrapV1(env) {
  const v1 = commitSourceRelease(env, {
    assets: [
      { publicPath: "高等数学/复习讲义/基线讲义.pdf", title: "基线讲义.pdf", bytes: Buffer.from("%PDF-1.4\nv1-baseline\n", "utf8") },
    ],
    message: "bootstrap v1 baseline",
  });
  const prep1 = runControlledPrepAndSeal(env, v1, {
    delivery: "delivery-v1-baseline",
    locator: ".attempt.V1Base0001",
    tag: "v1",
  });
  assert.equal(prep1.intakeRes.status, 0, prep1.intakeRes.stderr);
  assert.equal(prep1.sealRes.status, 0, prep1.sealRes.stderr);
  publishIsolatedOSS(env, prep1.sealOutput.release_id, prep1.sealOutput.receipt_sha256);
  const act1 = runActivate(env, prep1.sealOutput.release_id, prep1.sealOutput.receipt_sha256);
  assert.equal(act1.status, 0, act1.stderr);
  assertActiveReleaseConsistent(env, prep1.sealOutput.release_id, 1);
  return { release: v1, sealOutput: prep1.sealOutput };
}

test("AC1 pre-maintenance rejections preserve live V1 catalog for DB unreachable, cross-mount EXDEV, >1000 assets, >500 over 4 MiB, and partial OSS receipts", () => {
  const env = createDrillEnv();
  try {
    const v1 = bootstrapV1(env);

    // 1. Database unreachable -> rejected before maintenance fence; V1 stays live.
    const v2Db = commitSourceRelease(env, {
      assets: [
        { publicPath: "高等数学/复习讲义/基线讲义.pdf", title: "基线讲义.pdf", bytes: Buffer.from("%PDF-1.4\nv1-baseline\n", "utf8") },
        { publicPath: "高等数学/复习讲义/新讲义.pdf", title: "新讲义.pdf", bytes: Buffer.from("%PDF-1.4\nv2-db-drill\n", "utf8") },
      ],
      message: "v2 db unreachable drill",
    });
    const prepDb = runControlledPrepAndSeal(env, v2Db, { delivery: "delivery-db-fail", locator: ".attempt.DbFail0001", tag: "db-fail" });
    assert.equal(prepDb.intakeRes.status, 0, prepDb.intakeRes.stderr);
    assert.equal(prepDb.sealRes.status, 0, prepDb.sealRes.stderr);
    publishIsolatedOSS(env, prepDb.sealOutput.release_id, prepDb.sealOutput.receipt_sha256);
    setFault(env, { db_unreachable: true });
    const actDbFail = runActivate(env, prepDb.sealOutput.release_id, prepDb.sealOutput.receipt_sha256);
    assert.notEqual(actDbFail.status, 0);
    assert.match(actDbFail.stderr, /Library activation database is unavailable/);
    assertActiveReleaseConsistent(env, v1.sealOutput.release_id, 1);
    setFault(env, {});

    // 2. Cross-mount EXDEV -> rejected before maintenance fence, no copy, stage cleaned, V1 stays live.
    const v2Exdev = commitSourceRelease(env, {
      assets: [{ publicPath: "高等数学/复习讲义/跨挂载.pdf", title: "跨挂载.pdf", bytes: Buffer.from("%PDF-1.4\nexdev-drill\n", "utf8") }],
      message: "v2 exdev drill",
    });
    const prepExdev = runControlledPrepAndSeal(env, v2Exdev, { delivery: "delivery-exdev", locator: ".attempt.Exdev00001", tag: "exdev" });
    assert.equal(prepExdev.intakeRes.status, 0, prepExdev.intakeRes.stderr);
    assert.equal(prepExdev.sealRes.status, 0, prepExdev.sealRes.stderr);
    publishIsolatedOSS(env, prepExdev.sealOutput.release_id, prepExdev.sealOutput.receipt_sha256);
    const preloadPath = writeExdevPreload(env.root);
    const actExdev = runActivate(env, prepExdev.sealOutput.release_id, prepExdev.sealOutput.receipt_sha256, { preloadPath });
    assert.notEqual(actExdev.status, 0);
    assert.match(actExdev.stderr, /sealed and public roots must share one filesystem mount/);
    assert.deepEqual(
      readdirSync(join(env.publicRoot, "releases")).filter((name) => name.startsWith(".incoming.")),
      [],
      "EXDEV failure must clean up its interrupted stage",
    );
    assertActiveReleaseConsistent(env, v1.sealOutput.release_id, 1);

    // 3. >1,000 reviewed materials (1,001) -> rejected at intake AND rejected before fence at activation/bundle.
    const v2Over1000 = commitSourceRelease(env, {
      assets: makeNumberedAssets(1001, { prefix: "over" }),
      message: "v2 1001 over limit",
    });
    const prepOver = runControlledPrepAndSeal(env, v2Over1000, { delivery: "delivery-1001", locator: ".attempt.Over100101", tag: "over1001" });
    assert.notEqual(prepOver.intakeRes.status, 0);
    assert.match(prepOver.intakeRes.stderr, /exceeds maximum 1000 reviewed materials/);
    // Even if sealed directly via cloud path, bundle/activation rejects >1000 before maintenance fence.
    const sealOver = spawnSync(
      process.execPath,
      [sealScript, "--attempt", ".attempt.Over100102", "--sealed-root", env.sealedRoot, "--repository", env.sourceRepo, "--ref", "refs/heads/main", "--sha", v2Over1000.commitSHA, "--sealed-owner", String(process.getuid())],
      { encoding: "utf8" },
    );
    assert.equal(sealOver.status, 0, sealOver.stderr);
    const sealOverOut = JSON.parse(sealOver.stdout);
    publishIsolatedOSS(env, sealOverOut.release_id, sealOverOut.receipt_sha256);
    const actOver = runActivate(env, sealOverOut.release_id, sealOverOut.receipt_sha256);
    assert.notEqual(actOver.status, 0);
    assert.match(actOver.stderr, /at most 1000 reviewed materials/);
    assertActiveReleaseConsistent(env, v1.sealOutput.release_id, 1);

    // 4. >500 reviewed materials (509) exceeding 4 MiB encoded catalog response budget -> rejected before fence.
    const heavyNames = Array.from({ length: 20 }, (_, idx) => `${"&".repeat(78)}${String(idx).padStart(2, "0")}`);
    const v2Over4MiB = commitSourceRelease(env, {
      assets: makeNumberedAssets(509, { prefix: "heavy", attribution: { authors: heavyNames, collectors: heavyNames } }),
      message: "v2 509 over 4 MiB",
    });
    const prepHeavy = runControlledPrepAndSeal(env, v2Over4MiB, { delivery: "delivery-over-4mib", locator: ".attempt.Over4MiB01", tag: "over4mib" });
    assert.equal(prepHeavy.intakeRes.status, 0, prepHeavy.intakeRes.stderr);
    assert.equal(prepHeavy.sealRes.status, 0, prepHeavy.sealRes.stderr);
    publishIsolatedOSS(env, prepHeavy.sealOutput.release_id, prepHeavy.sealOutput.receipt_sha256);
    const actHeavy = runActivate(env, prepHeavy.sealOutput.release_id, prepHeavy.sealOutput.receipt_sha256);
    assert.notEqual(actHeavy.status, 0);
    assert.match(actHeavy.stderr, /catalog exceeds the 4 MiB encoded response budget/);
    assertActiveReleaseConsistent(env, v1.sealOutput.release_id, 1);

    // 5. Partial OSS receipts (objects-only without release-commit.json AND truncated release-commit.json) -> rejected before fence.
    const v2PartialOss = commitSourceRelease(env, {
      assets: makeNumberedAssets(2, { prefix: "oss" }),
      message: "v2 partial oss drill",
    });
    const prepOss = runControlledPrepAndSeal(env, v2PartialOss, { delivery: "delivery-partial-oss", locator: ".attempt.PartOss001", tag: "partoss" });
    assert.equal(prepOss.intakeRes.status, 0, prepOss.intakeRes.stderr);
    assert.equal(prepOss.sealRes.status, 0, prepOss.sealRes.stderr);

    // 5a. Objects-only (no release-commit.json).
    publishIsolatedOSS(env, prepOss.sealOutput.release_id, prepOss.sealOutput.receipt_sha256, { writeCommit: false, truncateAssets: 1 });
    const actObjOnly = runActivate(env, prepOss.sealOutput.release_id, prepOss.sealOutput.receipt_sha256);
    assert.notEqual(actObjOnly.status, 0);
    assertActiveReleaseConsistent(env, v1.sealOutput.release_id, 1);

    // 5b. Incomplete release-commit.json (only 1 of 2 assets) or non-committed state.
    publishIsolatedOSS(env, prepOss.sealOutput.release_id, prepOss.sealOutput.receipt_sha256, {
      writeCommit: true, truncateAssets: 1, commitState: "published_not_activated",
    });
    const actIncomplete = runActivate(env, prepOss.sealOutput.release_id, prepOss.sealOutput.receipt_sha256);
    assert.notEqual(actIncomplete.status, 0);
    assertActiveReleaseConsistent(env, v1.sealOutput.release_id, 1);
  } finally {
    removeTree(env.root);
  }
});

test("AC1 compliant boundary samples (0 empty reviewed, 509 within 4 MiB, and 1000 cap within 4 MiB) activate cleanly", () => {
  const env = createDrillEnv();
  try {
    bootstrapV1(env);

    // 0 reviewed materials (explicit empty reviewed catalog with only 待复核资料).
    const emptyRel = commitSourceRelease(env, {
      assets: [],
      pendingAssets: [{ publicPath: "高等数学/待复核资料.pdf", title: "待复核资料.pdf", bytes: Buffer.from("%PDF-1.4\npending\n") }],
      message: "compliant 0 reviewed",
    });
    const prepEmpty = runControlledPrepAndSeal(env, emptyRel, { delivery: "delivery-empty-0", locator: ".attempt.Empty00001", tag: "empty0" });
    assert.equal(prepEmpty.intakeRes.status, 0, prepEmpty.intakeRes.stderr);
    assert.equal(prepEmpty.sealRes.status, 0, prepEmpty.sealRes.stderr);
    publishIsolatedOSS(env, prepEmpty.sealOutput.release_id, prepEmpty.sealOutput.receipt_sha256);
    const actEmpty = runActivate(env, prepEmpty.sealOutput.release_id, prepEmpty.sealOutput.receipt_sha256);
    assert.equal(actEmpty.status, 0, actEmpty.stderr);
    assertActiveReleaseConsistent(env, prepEmpty.sealOutput.release_id, 0);

    // 509 reviewed materials within 4 MiB encoded response budget.
    const rel509 = commitSourceRelease(env, {
      assets: makeNumberedAssets(509, { prefix: "ok509" }),
      pendingAssets: [{ publicPath: "高等数学/待复核_509.pdf", bytes: Buffer.from("pending-509") }],
      message: "compliant 509 reviewed",
    });
    const prep509 = runControlledPrepAndSeal(env, rel509, { delivery: "delivery-ok-509", locator: ".attempt.Ok50900001", tag: "ok509" });
    assert.equal(prep509.intakeRes.status, 0, prep509.intakeRes.stderr);
    assert.equal(prep509.sealRes.status, 0, prep509.sealRes.stderr);
    publishIsolatedOSS(env, prep509.sealOutput.release_id, prep509.sealOutput.receipt_sha256);
    const act509 = runActivate(env, prep509.sealOutput.release_id, prep509.sealOutput.receipt_sha256);
    assert.equal(act509.status, 0, act509.stderr);
    assertActiveReleaseConsistent(env, prep509.sealOutput.release_id, 509);

    // 1,000 reviewed materials (exact upper cap) within 4 MiB encoded response budget.
    const rel1000 = commitSourceRelease(env, {
      assets: makeNumberedAssets(1000, { prefix: "ok1k" }),
      message: "compliant 1000 cap",
    });
    const prep1000 = runControlledPrepAndSeal(env, rel1000, { delivery: "delivery-ok-1000", locator: ".attempt.Ok10000001", tag: "ok1000" });
    assert.equal(prep1000.intakeRes.status, 0, prep1000.intakeRes.stderr);
    assert.equal(prep1000.sealRes.status, 0, prep1000.sealRes.stderr);
    publishIsolatedOSS(env, prep1000.sealOutput.release_id, prep1000.sealOutput.receipt_sha256);
    const act1000 = runActivate(env, prep1000.sealOutput.release_id, prep1000.sealOutput.receipt_sha256);
    assert.equal(act1000.status, 0, act1000.stderr);
    assertActiveReleaseConsistent(env, prep1000.sealOutput.release_id, 1000);
  } finally {
    removeTree(env.root);
  }
});

function applyIsolatedPRCallback(db, submissionID, outcome) {
  const sub = db.submissions.find((item) => item.id === submissionID);
  assert.ok(sub, `missing submission ${submissionID}`);
  if (outcome === "pr_open") {
    if (sub.status === "pr_open") return { status: 200, replayed: true };
    if (sub.status !== "pr_creating" && sub.status !== "pr_failed") {
      return { status: 409, code: "SUBMISSION_INVALID_STATE" };
    }
    sub.status = "pr_open";
    const eventId = `library:submission:${sub.id}:pr_open`;
    if (!db.notification_outbox.some((n) => n.source_event_id === eventId)) {
      db.notification_outbox.push({ source_service: "library", source_event_id: eventId, kind: "submission_pr_opened", submission_id: sub.id });
    }
    return { status: 200, replayed: false };
  }
  if (sub.status === "pr_failed") return { status: 200, replayed: true };
  if (sub.status !== "pr_creating") return { status: 409, code: "SUBMISSION_INVALID_STATE" };
  sub.status = "pr_failed";
  return { status: 200, replayed: false };
}

for (const dropMode of ["exit_nonzero", "truncated_stdout"]) {
  test(`AC2 dropped response (${dropMode}) after Library commit keeps fence/journal, blocks different targets, and converges with full 6-way consistency`, () => {
    const env = createDrillEnv();
    try {
      const v1 = bootstrapV1(env);
      const v2Handout = Buffer.from(`%PDF-1.4\nv2-handout-${dropMode}\n`, "utf8");
      const v2Textbook = Buffer.from(`%PDF-1.4\nv2-textbook-${dropMode}\n`, "utf8");
      const v2Pending = Buffer.from(`%PDF-1.4\nv2-pending-${dropMode}\n`, "utf8");
      const v2 = commitSourceRelease(env, {
        assets: [
          { publicPath: "高等数学/复习讲义/基线讲义.pdf", title: "基线讲义.pdf", bytes: Buffer.from("%PDF-1.4\nv1-baseline\n", "utf8") },
          { publicPath: "高等数学/复习讲义/新增讲义.pdf", title: "新增讲义.pdf", bytes: v2Handout },
          {
            publicPath: "高等数学/电子版教材/授权教材.pdf",
            role: "电子版教材",
            title: "授权教材.pdf",
            bytes: v2Textbook,
            material_type: "textbook",
            privacy: "private",
            textbook_license: "approved",
            reviewStatus: "verified",
            licenseStatus: "authorized-redistribution",
            sourceNote: "isolated synthetic textbook license",
          },
        ],
        pendingAssets: [{ publicPath: "高等数学/待复核笔记.pdf", bytes: v2Pending }],
        message: `v2 dropped response (${dropMode})`,
      });
      const v2Locator = ".attempt.Drop000001";
      const deliveryTag = dropMode.replaceAll("_", "-");
      const prep2 = runControlledPrepAndSeal(env, v2, { delivery: `delivery-v2-${deliveryTag}`, locator: v2Locator, tag: `v2-${deliveryTag}` });
      assert.equal(prep2.intakeRes.status, 0, prep2.intakeRes.stderr);
      assert.equal(prep2.sealRes.status, 0, prep2.sealRes.stderr);
      publishIsolatedOSS(env, prep2.sealOutput.release_id, prep2.sealOutput.receipt_sha256);

      // Inject response drop AFTER Library DB has already committed V2.
      setFault(env, { drop_response_after_commit: dropMode });
      const interrupted = runActivate(env, prep2.sealOutput.release_id, prep2.sealOutput.receipt_sha256);
      assert.notEqual(interrupted.status, 0);
      assert.ok(interrupted.stderr.trim().length > 0, "interrupted activation must preserve stderr log");

      // Maintenance fence and recovery journal must remain on disk; ACTIVE_RELEASE still V1.
      const fencePath = join(env.publicRoot, ".maintenance");
      const journalPath = join(env.publicRoot, "activation-journal.json");
      assert.equal(existsSync(fencePath), true);
      assert.equal(existsSync(journalPath), true);
      const journal = JSON.parse(readFileSync(journalPath, "utf8"));
      assert.equal(journal.phase, "library_running");
      assert.equal(journal.target_release, prep2.sealOutput.release_id);
      assert.equal(journal.receipt_sha256, prep2.sealOutput.receipt_sha256);
      assert.equal(journal.previous_release, v1.sealOutput.release_id);
      assert.equal(readFileSync(join(env.publicRoot, "ACTIVE_RELEASE"), "utf8"), `${v1.sealOutput.release_id}\n`);

      // Forbidden 1: activating a different target (rollback to V1) while journal is pending.
      const diffTarget = runActivate(env, v1.sealOutput.release_id, v1.sealOutput.receipt_sha256);
      assert.notEqual(diffTarget.status, 0);
      assert.match(diffTarget.stderr, new RegExp(`activation recovery requires release ${prep2.sealOutput.release_id}`));
      assert.equal(existsSync(fencePath), true);
      assert.equal(existsSync(journalPath), true);

      // Forbidden 2: same release ID with different receipt SHA-256.
      const diffReceipt = runActivate(env, prep2.sealOutput.release_id, "f".repeat(64));
      assert.notEqual(diffReceipt.status, 0);
      assert.equal(existsSync(fencePath), true);
      assert.equal(existsSync(journalPath), true);

      // Forbidden 3: starting a new controlled preparation intake while fence/journal are pending.
      const blockedIntake = runControlledPrepAndSeal(env, v2, {
        delivery: `delivery-blocked-${deliveryTag}`,
        locator: ".attempt.Blocked001",
        tag: `blocked-${deliveryTag}`,
      });
      assert.notEqual(blockedIntake.intakeRes.status, 0);
      assert.match(blockedIntake.intakeRes.stderr, /activation maintenance fence or recovery journal is pending/);
      assert.equal(existsSync(fencePath), true);
      assert.equal(existsSync(journalPath), true);

      // Clear injected response drop and recover using the EXACT same release ID + receipt SHA-256.
      setFault(env, {});
      const recovered = runActivate(env, prep2.sealOutput.release_id, prep2.sealOutput.receipt_sha256);
      assert.equal(recovered.status, 0, recovered.stderr);

      // Verify 6-way consistency: catalog, static tree, pointers, counts, raw digests, and audit.
      const db = assertActiveReleaseConsistent(env, prep2.sealOutput.release_id, 3);
      assert.equal(db.type_counts.handout, 2);
      assert.equal(db.type_counts.textbook, 1);
      assert.equal(existsSync(join(env.publicRoot, "releases", prep2.sealOutput.release_id, "public", "高等数学/待复核笔记.pdf")), false);

      // Audit correlation across intake handoff, sealed .audit, OSS commit (V1 retained), and Library activation events (no duplicate on replay).
      const handoffAudit = JSON.parse(readFileSync(prep2.auditPath, "utf8"));
      assert.equal(handoffAudit.attempt_locator, v2Locator);
      assert.equal(handoffAudit.delivery_id, `delivery-v2-${deliveryTag}`);
      const sealedAudit = JSON.parse(readFileSync(join(env.sealedRoot, ".audit", prep2.sealOutput.release_id, `${v2Locator.slice(".attempt.".length)}.json`), "utf8"));
      assert.equal(sealedAudit.release_id, prep2.sealOutput.release_id);
      assert.equal(sealedAudit.receipt_sha256, prep2.sealOutput.receipt_sha256);
      assert.equal(existsSync(join(env.ossAuditRoot, v1.sealOutput.release_id, "release-commit.json")), true, "historical V1 OSS commit must remain retained");
      const v2Events = db.activation_events.filter((ev) => ev.release_id === prep2.sealOutput.release_id);
      assert.equal(v2Events.length, 1, "idempotent replay must not duplicate Library activation audit events");
    } finally {
      removeTree(env.root);
    }
  });
}

test("AC3 forward rollback via retained V1 and re-activation to V2 updates net contribution in original season, blocks duplicate notifications, and excludes unreviewed submissions", () => {
  const env = createDrillEnv();
  try {
    const v1 = bootstrapV1(env);
    const baseBytes = Buffer.from("%PDF-1.4\nv1-baseline\n", "utf8");
    const newOpenBytes = Buffer.from("%PDF-1.4\nv2-sub-open\n", "utf8");
    const newCreatingBytes = Buffer.from("%PDF-1.4\nv2-sub-creating\n", "utf8");
    const newFailedBytes = Buffer.from("%PDF-1.4\nv2-sub-failed\n", "utf8");

    // Seed approved + unreviewed submissions in Season 1 prior to V2 activation.
    const initialDb = JSON.parse(readFileSync(env.libraryDBPath, "utf8"));
    initialDb.active_season_id = "season-2026-1";
    initialDb.submissions = [
      { id: "sub-base", status: "published", season_id: "season-2026-1", sha256: sha256(baseBytes), contribution_events: [{ delta: 1, reason: "published", season_id: "season-2026-1", release_id: v1.sealOutput.release_id }] },
      { id: "sub-open", status: "pr_open", season_id: null, sha256: sha256(newOpenBytes), contribution_events: [] },
      { id: "sub-creating", status: "pr_creating", season_id: null, sha256: sha256(newCreatingBytes), contribution_events: [] },
      { id: "sub-failed", status: "pr_failed", season_id: null, sha256: sha256(newFailedBytes), contribution_events: [] },
      { id: "sub-pending", status: "pending_review", season_id: null, sha256: sha256(newOpenBytes), contribution_events: [] },
      { id: "sub-rejected", status: "rejected", season_id: null, sha256: sha256(newCreatingBytes), contribution_events: [] },
      { id: "sub-withdrawn", status: "withdrawn", season_id: null, sha256: sha256(newFailedBytes), contribution_events: [] },
    ];
    writeFileSync(env.libraryDBPath, canonicalJSON(initialDb), { mode: 0o600 });

    const v2 = commitSourceRelease(env, {
      assets: [
        { publicPath: "高等数学/复习讲义/基线讲义.pdf", title: "基线讲义.pdf", bytes: baseBytes },
        { publicPath: "高等数学/复习讲义/投稿甲.pdf", title: "投稿甲.pdf", bytes: newOpenBytes },
        { publicPath: "高等数学/笔记总结/投稿乙.pdf", role: "笔记总结", title: "投稿乙.pdf", bytes: newCreatingBytes, material_type: "note" },
        { publicPath: "高等数学/往年真题/投稿丙.pdf", role: "往年真题", title: "投稿丙.pdf", bytes: newFailedBytes, material_type: "exam" },
      ],
      message: "v2 with approved submissions in season 1",
    });
    const prep2 = runControlledPrepAndSeal(env, v2, { delivery: "delivery-v2-contrib", locator: ".attempt.Contrib001", tag: "v2-contrib" });
    assert.equal(prep2.intakeRes.status, 0, prep2.intakeRes.stderr);
    assert.equal(prep2.sealRes.status, 0, prep2.sealRes.stderr);
    publishIsolatedOSS(env, prep2.sealOutput.release_id, prep2.sealOutput.receipt_sha256);
    const act2 = runActivate(env, prep2.sealOutput.release_id, prep2.sealOutput.receipt_sha256);
    assert.equal(act2.status, 0, act2.stderr);

    const dbAfterV2 = assertActiveReleaseConsistent(env, prep2.sealOutput.release_id, 4);
    // Keep-2 retained V1 on disk and did not delete V1 OSS audit/objects.
    assert.equal(existsSync(join(env.sealedRoot, v1.sealOutput.release_id, "sealed-release.json")), true);
    assert.equal(existsSync(join(env.publicRoot, "releases", v1.sealOutput.release_id)), true);
    assert.equal(existsSync(join(env.ossAuditRoot, v1.sealOutput.release_id, "release-commit.json")), true);

    const byId = (db, id) => db.submissions.find((s) => s.id === id);
    const netOf = (db, id) => byId(db, id).contribution_events.reduce((acc, ev) => acc + ev.delta, 0);
    const pubNotifCount = (db, id) => db.notification_outbox.filter((n) => n.source_event_id === `library:submission:${id}:published`).length;

    for (const id of ["sub-open", "sub-creating", "sub-failed"]) {
      assert.equal(byId(dbAfterV2, id).status, "published");
      assert.equal(byId(dbAfterV2, id).season_id, "season-2026-1");
      assert.equal(netOf(dbAfterV2, id), 1);
      assert.equal(pubNotifCount(dbAfterV2, id), 1);
    }
    for (const id of ["sub-pending", "sub-rejected", "sub-withdrawn"]) {
      assert.equal(netOf(dbAfterV2, id), 0);
      assert.equal(byId(dbAfterV2, id).contribution_events.length, 0);
      assert.equal(pubNotifCount(dbAfterV2, id), 0);
    }

    // Advance active season to Season 2 before forward rollback to retained V1.
    dbAfterV2.active_season_id = "season-2026-2";
    writeFileSync(env.libraryDBPath, canonicalJSON(dbAfterV2), { mode: 0o600 });

    // Forward rollback to retained V1.
    const rollbackV1 = runActivate(env, v1.sealOutput.release_id, v1.sealOutput.receipt_sha256);
    assert.equal(rollbackV1.status, 0, rollbackV1.stderr);
    const dbAfterRollback = assertActiveReleaseConsistent(env, v1.sealOutput.release_id, 1);
    assert.equal(existsSync(join(env.sealedRoot, prep2.sealOutput.release_id, "sealed-release.json")), true, "keep-2 must retain V2 for re-recovery");
    assert.equal(existsSync(join(env.ossAuditRoot, prep2.sealOutput.release_id, "release-commit.json")), true, "V2 OSS commit must remain retained");
    assert.equal(netOf(dbAfterRollback, "sub-base"), 1);
    for (const id of ["sub-open", "sub-creating", "sub-failed"]) {
      const sub = byId(dbAfterRollback, id);
      assert.equal(sub.status, "published", "published status stays separate from active shelf presence");
      assert.equal(sub.season_id, "season-2026-1");
      assert.equal(netOf(dbAfterRollback, id), 0);
      assert.equal(sub.contribution_events.at(-1).reason, "removed_after_publish");
      assert.equal(sub.contribution_events.at(-1).season_id, "season-2026-1", "reversal must pin original season");
      assert.equal(pubNotifCount(dbAfterRollback, id), 1);
    }

    // Forward re-activation back to V2 during Season 2.
    const restoreV2 = runActivate(env, prep2.sealOutput.release_id, prep2.sealOutput.receipt_sha256);
    assert.equal(restoreV2.status, 0, restoreV2.stderr);
    const dbAfterRestore = assertActiveReleaseConsistent(env, prep2.sealOutput.release_id, 4);
    for (const id of ["sub-open", "sub-creating", "sub-failed"]) {
      const sub = byId(dbAfterRestore, id);
      assert.equal(sub.status, "published");
      assert.equal(sub.season_id, "season-2026-1", "restore must not move submission into Season 2");
      assert.equal(netOf(dbAfterRestore, id), 1);
      assert.equal(sub.contribution_events.at(-1).reason, "republished");
      assert.equal(sub.contribution_events.at(-1).season_id, "season-2026-1");
      assert.equal(pubNotifCount(dbAfterRestore, id), 1, "republish must NOT send another first-publish notification");
    }

    // Duplicate & out-of-order callbacks after publish/rollback/restore never emit duplicate first-publish notifications or change credits.
    assert.equal(applyIsolatedPRCallback(dbAfterRestore, "sub-open", "pr_open").status, 409);
    assert.equal(applyIsolatedPRCallback(dbAfterRestore, "sub-creating", "pr_open").status, 409);
    assert.equal(applyIsolatedPRCallback(dbAfterRestore, "sub-failed", "pr_failed").status, 409);
    for (const id of ["sub-open", "sub-creating", "sub-failed"]) {
      assert.equal(byId(dbAfterRestore, id).status, "published");
      assert.equal(netOf(dbAfterRestore, id), 1);
      assert.equal(pubNotifCount(dbAfterRestore, id), 1);
    }
    for (const id of ["sub-pending", "sub-rejected", "sub-withdrawn"]) {
      assert.equal(netOf(dbAfterRestore, id), 0);
      assert.equal(pubNotifCount(dbAfterRestore, id), 0);
    }
  } finally {
    removeTree(env.root);
  }
});
