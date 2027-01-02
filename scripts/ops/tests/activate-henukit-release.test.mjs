import assert from "node:assert/strict";
import { execFileSync, spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import {
  chmodSync,
  existsSync,
  lstatSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  rmSync,
  symlinkSync,
  unlinkSync,
  writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";
import { forwarderContract } from "./active-alias-fixture.mjs";

const command = fileURLToPath(
  new URL("../activate-henukit-release.sh", import.meta.url),
);
const releaseSha = "a".repeat(40);
const recoveryBaselineSha = "c".repeat(40);

function executable(path, contents) {
  writeFileSync(path, contents, { mode: 0o755 });
  chmodSync(path, 0o755);
}

function signedLocalArtifacts(root) {
  const artifacts = join(root, "signed-local-artifacts");
  mkdirSync(artifacts);
  writeFileSync(
    join(artifacts, `henukit-release-${releaseSha}.manifest`),
    "verified-by-fixture\n",
  );
  return artifacts;
}

function fixture({
  blockerState = "closed",
  branchSha = releaseSha,
  compareStatus = "diverged",
  compareBehindBy = null,
  compareBaseSha = releaseSha,
  compareMergeBaseSha = null,
  compareFails = false,
  gatewayDeploymentFails = false,
  metadataDuplicate = false,
  metadataReleaseSha = releaseSha,
  metadataSymlink = false,
  preparationFails = false,
  existingApproval = false,
  existingApprovalBaseline = recoveryBaselineSha,
  existingApprovalSource = "local",
  runStatus = "completed",
  runConclusion = "success",
  runAttempt = "1",
  noTargetRun = false,
} = {}) {
  const effectiveCompareBehindBy =
    compareBehindBy ?? (compareStatus === "ahead" || compareStatus === "identical" ? "0" : "1");
  const effectiveCompareMergeBaseSha =
    compareMergeBaseSha ?? (compareStatus === "ahead" || compareStatus === "identical" ? releaseSha : "f".repeat(40));
  const root = mkdtempSync(join(tmpdir(), "activate-henukit-release-"));
  const bin = join(root, "bin");
  const state = join(root, "state");
  const log = join(root, "calls.log");
  const watcherEnvLog = join(root, "watcher-env.log");
  const branchShaFile = join(root, "branch-sha");
  const watcher = join(bin, "watcher");
  const envFile = join(root, "henukit.env");
  const tokenFile = join(root, "github.token");
  mkdirSync(bin);
  mkdirSync(join(state, "approvals"), { recursive: true });
  mkdirSync(join(state, "prepared"), { recursive: true });
  chmodSync(state, 0o700);
  chmodSync(join(state, "approvals"), 0o700);
  chmodSync(join(state, "prepared"), 0o700);
  const releases = join(root, "releases");
  const release = join(releases, releaseSha);
  mkdirSync(join(release, "bin"), { recursive: true });
  mkdirSync(join(release, "infra", "epay-gateway", "patches"), { recursive: true });
  writeFileSync(join(release, "RELEASE_SHA"), releaseSha + "\n", { mode: 0o444 });
  mkdirSync(join(releases, recoveryBaselineSha));
  writeFileSync(join(releases, recoveryBaselineSha, "RELEASE_SHA"), recoveryBaselineSha + "\n", { mode: 0o444 });
  const current = join(root, "current");
  const compatible = join(root, "compat-current");
  symlinkSync(release, current, "dir");
  symlinkSync(release, compatible, "dir");
  forwarderContract(state, releases, compatible, current);
  executable(join(release, "bin", "deploy-epay-gateway-patches.sh"), "#!/usr/bin/env bash\nexit 0\n");
  writeFileSync(join(release, "infra", "epay-gateway", "patches", "0001.patch"), "patch\n");
  writeFileSync(log, "");
  writeFileSync(watcherEnvLog, "");
  writeFileSync(branchShaFile, `${branchSha}\n`);
  writeFileSync(
    envFile,
    "ACCOUNT_PORTFOLIO_EASYPAY_ENABLED=0\nQUIZCRAFT_CORE_URL=http://host.docker.internal:10089\n",
    { mode: 0o600 },
  );
  writeFileSync(tokenFile, "test-token\n", { mode: 0o600 });
  if (existingApproval) {
    const backup = join(state, `platform-backup-${releaseSha.slice(0, 12)}.dump`);
    writeFileSync(backup, "verified backup\n", { mode: 0o600 });
    writeFileSync(`${backup}.meta`, `release_sha=${releaseSha}\n`, { mode: 0o600 });
    writeFileSync(join(state, "prepared", releaseSha), `${backup}\n`, { mode: 0o600 });
    writeFileSync(
      join(state, "prepared", `${releaseSha}.recovery-baseline`),
      `${existingApprovalBaseline}\n`,
      { mode: 0o600 },
    );
    writeFileSync(
      join(state, "prepared", `${releaseSha}.artifact-source`),
      existingApprovalSource === "actions"
        ? "actions:123:1\n"
        : `local:${createHash("sha256").update("verified-by-fixture\n").digest("hex")}\n`,
      { mode: 0o600 },
    );
    writeFileSync(join(state, "approvals", releaseSha), `${releaseSha}\n`, { mode: 0o600 });
  }

  executable(
    join(bin, "gh"),
    `#!/usr/bin/env bash
set -Eeuo pipefail
printf 'gh %s\n' "$*" >> "$FAKE_CALL_LOG"
if [[ "$*" == *"/issues/"* ]]; then
  printf '%s\n' "$FAKE_BLOCKER_STATE"
elif [[ "$*" == *"/branches/"* ]]; then
  cat "$FAKE_BRANCH_SHA_FILE"
elif [[ "$*" == *"/compare/"* ]]; then
  if [[ "$FAKE_COMPARE_FAILS" == "1" ]]; then
    exit 22
  fi
  printf '%s\t%s\t%s\t%s\n' \
    "$FAKE_COMPARE_STATUS" "$FAKE_COMPARE_BEHIND_BY" "$FAKE_COMPARE_BASE_SHA" "$FAKE_COMPARE_MERGE_BASE_SHA"
elif [[ "$1 $2" == "run list" ]]; then
  if [[ "$FAKE_NO_TARGET_RUN" == "1" ]]; then
    exit 0
  fi
  printf '123\t%s\t%s\t%s\t%s\n' \
    "$FAKE_RUN_ATTEMPT" "$FAKE_RELEASE_SHA" "$FAKE_RUN_STATUS" "$FAKE_RUN_CONCLUSION"
else
  exit 70
fi
`,
  );
  executable(
    watcher,
    `#!/usr/bin/env bash
set -Eeuo pipefail
printf 'watcher %s\n' "$*" >> "$FAKE_CALL_LOG"
printf 'target=%s expected=%s\n' "\${HENUKIT_TARGET_RELEASE_SHA:-}" "\${HENUKIT_EXPECTED_ACTIONS_IDENTITY:-}" >> "$FAKE_WATCHER_ENV_LOG"
if [[ "$FAKE_PREPARATION_FAILS" == "1" ]]; then
  printf 'Account production-boundary manifest did not pass\n' >&2
  exit 1
fi
approval="$HENUKIT_STATE_ROOT/approvals/$FAKE_RELEASE_SHA"
if [[ -f "$approval" ]]; then
  rm "$approval"
  printf '%s\n' "$FAKE_RELEASE_SHA" > "$HENUKIT_STATE_ROOT/last-activated-sha"
  if [[ "\${FAKE_WATCHER_ALIAS_DRIFT:-0}" == "1" ]]; then
    rm "$HENUKIT_COMPAT_CURRENT_LINK"
    ln -s "$HENUKIT_RELEASE_ROOT/cccccccccccccccccccccccccccccccccccccccc" "$HENUKIT_COMPAT_CURRENT_LINK"
  fi
else
  if [[ -n "\${FAKE_BRANCH_SHA_AFTER_PREPARE:-}" ]]; then
    printf '%s\n' "$FAKE_BRANCH_SHA_AFTER_PREPARE" > "$FAKE_BRANCH_SHA_FILE"
  fi
  backup="$HENUKIT_STATE_ROOT/platform-backup-\${FAKE_RELEASE_SHA:0:12}.dump"
  printf 'verified backup\n' > "$backup"
  if [[ "$FAKE_METADATA_SYMLINK" == "1" ]]; then
    printf 'release_sha=%s\n' "$FAKE_METADATA_RELEASE_SHA" > "$backup.metadata-target"
    ln -s "$backup.metadata-target" "$backup.meta"
  else
    printf 'release_sha=%s\n' "$FAKE_METADATA_RELEASE_SHA" > "$backup.meta"
    if [[ "$FAKE_METADATA_DUPLICATE" == "1" ]]; then
      printf 'release_sha=%s\n' "$FAKE_RELEASE_SHA" >> "$backup.meta"
    fi
  fi
  printf '%s\n' "$backup" > "$HENUKIT_STATE_ROOT/prepared/$FAKE_RELEASE_SHA"
  chmod 0600 "$backup" "$backup.meta" "$HENUKIT_STATE_ROOT/prepared/$FAKE_RELEASE_SHA"
fi
`,
  );
  executable(
    join(bin, "adopt-retained-release"),
    `#!/usr/bin/env bash
set -Eeuo pipefail
printf 'adopt-retained-release %s\n' "$*" >> "$FAKE_CALL_LOG"
`,
  );
  executable(
    join(bin, "ssh"),
    `#!/usr/bin/env bash
set -Eeuo pipefail
printf 'ssh %s\n' "$*" >> "$FAKE_CALL_LOG"
if [[ "$*" == *"mktemp -d"* ]]; then
  printf '/tmp/henukit-epay-release.test\n'
elif [[ "$*" == *"bash -s -- /root/epay-gateway"* ]]; then
  cat >/dev/null
  printf 'henukit-production\nhenukit-production-secret-32bytes\n'
elif [[ "$*" == *"deploy-epay-gateway-patches.sh"* && "$FAKE_GATEWAY_DEPLOYMENT_FAILS" == "1" ]]; then
  exit 1
else
  cat >/dev/null || true
fi
`,
  );

  return {
    root,
    state,
    log,
    watcherEnvLog,
    env: {
      ...process.env,
      PATH: `${bin}:${process.env.PATH}`,
      FAKE_BLOCKER_STATE: blockerState,
      FAKE_BRANCH_SHA: branchSha,
      FAKE_BRANCH_SHA_FILE: branchShaFile,
      FAKE_COMPARE_STATUS: compareStatus,
      FAKE_COMPARE_BEHIND_BY: effectiveCompareBehindBy,
      FAKE_COMPARE_BASE_SHA: compareBaseSha,
      FAKE_COMPARE_MERGE_BASE_SHA: effectiveCompareMergeBaseSha,
      FAKE_COMPARE_FAILS: compareFails ? "1" : "0",
      FAKE_CALL_LOG: log,
      FAKE_WATCHER_ENV_LOG: watcherEnvLog,
      FAKE_GATEWAY_DEPLOYMENT_FAILS: gatewayDeploymentFails ? "1" : "0",
      FAKE_METADATA_DUPLICATE: metadataDuplicate ? "1" : "0",
      FAKE_METADATA_RELEASE_SHA: metadataReleaseSha,
      FAKE_METADATA_SYMLINK: metadataSymlink ? "1" : "0",
      FAKE_PREPARATION_FAILS: preparationFails ? "1" : "0",
      FAKE_RELEASE_SHA: releaseSha,
      FAKE_RUN_ATTEMPT: runAttempt,
      FAKE_RUN_STATUS: runStatus,
      FAKE_RUN_CONCLUSION: runConclusion,
      FAKE_NO_TARGET_RUN: noTargetRun ? "1" : "0",
      HENUKIT_STATE_ROOT: state,
      HENUKIT_TRUST_ANCHOR: root,
      HENUKIT_RELEASE_ROOT: releases,
      HENUKIT_CURRENT_LINK: current,
      HENUKIT_COMPAT_CURRENT_LINK: compatible,
      HENUKIT_ENV_FILE: envFile,
      GH_TOKEN_FILE: tokenFile,
      HENUKIT_WATCHER: watcher,
      HENUKIT_RETAINED_RELEASE_ADOPTER: join(bin, "adopt-retained-release"),
    },
  };
}

test("automatic activation refuses a workflow attempt different from its authorization", () => {
  const setup = fixture({ runAttempt: "2" });
  const result = spawnSync(command, [releaseSha, "--execute"], {
    encoding: "utf8", env: { ...setup.env, HENUKIT_EXPECTED_ACTIONS_IDENTITY: "actions:123:1" },
  });
  assert.notEqual(result.status, 0);
  assert.match(result.stderr, /identity differs from the automatic authorization/);
  assert.doesNotMatch(readFileSync(setup.log, "utf8"), /ssh |watcher /);
});

test("same-SHA Notice configuration uses the original watcher without EasyPay or activation replay", () => {
  const setup = fixture();
  writeFileSync(join(setup.state, "last-activated-sha"), releaseSha + "\n", { mode: 0o600 });
  writeFileSync(join(setup.state, "direct-deploy.lock"), "", { mode: 0o600 });
  const plan = join(setup.root, "notice-plan.json");
  writeFileSync(plan, "{}\n", { mode: 0o600 }); // plan itself is verified inside the watcher/helper
  const result = spawnSync(command, [releaseSha, "--notice-url", "apply", "--plan", plan, "--execute"], {
    encoding: "utf8", env: setup.env,
  });
  assert.equal(result.status, 0, result.stderr);
  const calls = readFileSync(setup.log, "utf8");
  assert.match(calls, /watcher --notice-url apply --sha a{40} --plan /);
  assert.doesNotMatch(calls, /gh |ssh |watcher --once/);
});

test("already-active requires both real aliases before skipping activation", () => {
  const setup = fixture();
  writeFileSync(join(setup.state, "last-activated-sha"), releaseSha + "\n", { mode: 0o600 });
  unlinkSync(setup.env.HENUKIT_COMPAT_CURRENT_LINK);
  symlinkSync(join(setup.env.HENUKIT_RELEASE_ROOT, recoveryBaselineSha), setup.env.HENUKIT_COMPAT_CURRENT_LINK, "dir");
  const result = spawnSync(command, [releaseSha, "--execute"], { encoding: "utf8", env: setup.env });
  assert.notEqual(result.status, 0);
  assert.doesNotMatch(readFileSync(setup.log, "utf8"), /ssh |watcher /);
});

test("a non-SHA baseline stops before remote environment or approval writes", () => {
  const setup = fixture();
  const invalid = join(setup.env.HENUKIT_RELEASE_ROOT, "non-sha");
  mkdirSync(invalid);
  writeFileSync(join(invalid, "RELEASE_SHA"), "non-sha\n", { mode: 0o444 });
  unlinkSync(setup.env.HENUKIT_COMPAT_CURRENT_LINK);
  symlinkSync(invalid, setup.env.HENUKIT_COMPAT_CURRENT_LINK, "dir");
  const environment = readFileSync(setup.env.HENUKIT_ENV_FILE);
  const result = spawnSync(command, [releaseSha, "--execute"], { encoding: "utf8", env: setup.env });
  assert.notEqual(result.status, 0);
  assert.doesNotMatch(readFileSync(setup.log, "utf8"), /ssh |watcher /);
  assert.deepEqual(readFileSync(setup.env.HENUKIT_ENV_FILE), environment);
  assert.equal(existsSync(join(setup.state, "approvals", releaseSha)), false);
});

test("watcher marker without both aliases is not reported as activated", () => {
  const setup = fixture();
  setup.env.FAKE_WATCHER_ALIAS_DRIFT = "1";
  const result = spawnSync(command, [releaseSha, "--execute"], { encoding: "utf8", env: setup.env });
  assert.notEqual(result.status, 0);
  assert.match(result.stderr, /complete active-alias contract/);
  assert.doesNotMatch(result.stdout, new RegExp(`release ${releaseSha} activated`));
});

test("one command prepares, exact-SHA approves, and activates a release", () => {
  const setup = fixture();

  const output = execFileSync(command, [releaseSha, "--execute"], {
    encoding: "utf8",
    env: setup.env,
  });

  assert.match(output, new RegExp(`release ${releaseSha} activated`));
  assert.equal(
    readFileSync(join(setup.state, "last-activated-sha"), "utf8").trim(),
    releaseSha,
  );
  assert.equal(existsSync(join(setup.state, "approvals", releaseSha)), false);
  assert.match(readFileSync(join(setup.root, "henukit.env"), "utf8"), /EASYPAY_ENABLED=1/);
  assert.match(
    readFileSync(join(setup.root, "henukit.env"), "utf8"),
    /^QUIZCRAFT_CORE_URL=http:\/\/quizcraft:10089$/m,
    "containerized releases must atomically replace the retired host listener URL",
  );
  assert.doesNotMatch(
    readFileSync(join(setup.root, "henukit.env"), "utf8"),
    /host\.docker\.internal:10089/,
  );
  assert.equal((readFileSync(setup.log, "utf8").match(/^watcher /gm) ?? []).length, 2);
  const calls = readFileSync(setup.log, "utf8");
  assert.match(calls, /ssh root@metaview\.top .*deploy-epay-gateway-patches\.sh.*--execute/);
  assert.ok(calls.indexOf("deploy-epay-gateway-patches.sh") < calls.lastIndexOf("watcher --once"));
  assert.equal((calls.match(/gh api .*\/branches\//g) ?? []).length, 3);
  assert.equal((calls.match(/^gh run list/gm) ?? []).length, 3);
});

test("one command keeps the Account payment gates when its fixed-SHA artifacts come from the signed local path", () => {
  const setup = fixture();
  const artifacts = signedLocalArtifacts(setup.root);

  const output = execFileSync(
    command,
    [releaseSha, "--local-artifacts", artifacts, "--execute"],
    { encoding: "utf8", env: setup.env },
  );
  const calls = readFileSync(setup.log, "utf8");

  assert.match(output, new RegExp(`release ${releaseSha} activated`));
  assert.equal((calls.match(/^watcher /gm) ?? []).length, 2);
  assert.equal(
    (calls.match(/watcher --local-artifacts .* --sha a{40}/g) ?? []).length,
    2,
  );
  assert.equal((calls.match(/^gh run list/gm) ?? []).length, 0);
  assert.equal((calls.match(/gh api .*\/branches\//g) ?? []).length, 3);
  assert.match(calls, /ssh root@metaview\.top .*deploy-epay-gateway-patches\.sh.*--execute/);
});

test("normal activation audits an explicitly named historical release owner before approval", () => {
  const setup = fixture();
  setup.env.HENUKIT_RETAINED_RELEASE_OWNER_UID = "1002";
  writeFileSync(
    join(setup.state, "last-activated-sha"),
    `${recoveryBaselineSha}\n`,
    { mode: 0o600 },
  );

  execFileSync(command, [releaseSha, "--execute"], {
    encoding: "utf8",
    env: setup.env,
  });
  const calls = readFileSync(setup.log, "utf8");
  const adoption = new RegExp(
    `adopt-retained-release --sha ${recoveryBaselineSha} `
      + `--candidate-sha ${releaseSha} --expected-owner-uid 1002`,
    "g",
  );

  assert.equal((calls.match(adoption) ?? []).length, 2);
  assert.match(calls, /adopt-retained-release .*--preflight/);
  assert.match(calls, /adopt-retained-release .*--execute/);
  assert.ok(calls.indexOf("watcher --once") < calls.indexOf("adopt-retained-release"));
  assert.ok(calls.lastIndexOf("adopt-retained-release") < calls.indexOf("deploy-epay-gateway-patches.sh"));
  assert.ok(calls.lastIndexOf("adopt-retained-release") < calls.lastIndexOf("watcher --once"));
});

test("one command threads an explicit degraded-baseline recovery through both watcher passes", () => {
  const setup = fixture();
  const artifacts = signedLocalArtifacts(setup.root);
  const previousSha = "c".repeat(40);

  execFileSync(
    command,
    [
      releaseSha,
      "--local-artifacts", artifacts,
      "--recover-degraded-baseline", previousSha,
      "--execute",
    ],
    { encoding: "utf8", env: setup.env },
  );
  const calls = readFileSync(setup.log, "utf8");

  assert.equal(
    (calls.match(new RegExp(`--recover-degraded-baseline ${previousSha}`, "g")) ?? []).length,
    2,
  );
});

test("one command threads Actions degraded-baseline recovery through both watcher passes", () => {
  const setup = fixture();
  const previousSha = "c".repeat(40);

  execFileSync(
    command,
    [releaseSha, "--recover-degraded-baseline", previousSha, "--execute"],
    { encoding: "utf8", env: setup.env },
  );
  const calls = readFileSync(setup.log, "utf8");

  assert.equal(
    (calls.match(new RegExp(`watcher --once --recover-degraded-baseline ${previousSha}`, "g")) ?? []).length,
    2,
  );
  assert.equal((calls.match(/^gh run list/gm) ?? []).length, 3);
});

test("explicit local recovery resumes one valid unconsumed approval without preparing twice", () => {
  const setup = fixture({ existingApproval: true });
  const artifacts = signedLocalArtifacts(setup.root);
  const previousSha = "c".repeat(40);

  const output = execFileSync(
    command,
    [
      releaseSha,
      "--local-artifacts", artifacts,
      "--recover-degraded-baseline", previousSha,
      "--execute",
    ],
    { encoding: "utf8", env: setup.env },
  );
  const calls = readFileSync(setup.log, "utf8");

  assert.match(output, /resuming valid unconsumed approval/i);
  assert.equal((calls.match(/^watcher /gm) ?? []).length, 1);
  assert.equal(existsSync(join(setup.state, "approvals", releaseSha)), false);
  assert.equal(readFileSync(join(setup.state, "last-activated-sha"), "utf8").trim(), releaseSha);
});

test("explicit Actions recovery resumes one baseline-bound unconsumed approval", () => {
  const setup = fixture({ existingApproval: true, existingApprovalSource: "actions" });

  const output = execFileSync(
    command,
    [releaseSha, "--recover-degraded-baseline", recoveryBaselineSha, "--execute"],
    { encoding: "utf8", env: setup.env },
  );
  const calls = readFileSync(setup.log, "utf8");

  assert.match(output, /resuming valid unconsumed approval/i);
  assert.equal((calls.match(/^watcher /gm) ?? []).length, 1);
  assert.match(calls, new RegExp(`watcher --once --recover-degraded-baseline ${recoveryBaselineSha}`));
  assert.equal(existsSync(join(setup.state, "approvals", releaseSha)), false);
  assert.equal(readFileSync(join(setup.state, "last-activated-sha"), "utf8").trim(), releaseSha);
});

test("Actions recovery rejects an approval prepared from signed local artifacts", () => {
  const setup = fixture({ existingApproval: true, existingApprovalSource: "local" });

  const result = spawnSync(
    command,
    [releaseSha, "--recover-degraded-baseline", recoveryBaselineSha, "--execute"],
    { encoding: "utf8", env: setup.env },
  );

  assert.notEqual(result.status, 0);
  assert.match(result.stderr, /not bound to actions artifacts/i);
  assert.doesNotMatch(readFileSync(setup.log, "utf8"), /^watcher |^ssh /m);
});

test("Actions recovery rejects an approval prepared by an earlier run attempt", () => {
  const setup = fixture({
    existingApproval: true,
    existingApprovalSource: "actions",
    runAttempt: "2",
  });

  const result = spawnSync(
    command,
    [releaseSha, "--recover-degraded-baseline", recoveryBaselineSha, "--execute"],
    { encoding: "utf8", env: setup.env },
  );

  assert.notEqual(result.status, 0);
  assert.match(result.stderr, /not bound to actions artifacts/i);
  assert.doesNotMatch(readFileSync(setup.log, "utf8"), /^watcher |^ssh /m);
});

test("signed local recovery rejects an approval prepared from Actions artifacts", () => {
  const setup = fixture({ existingApproval: true, existingApprovalSource: "actions" });
  const artifacts = signedLocalArtifacts(setup.root);

  const result = spawnSync(
    command,
    [
      releaseSha,
      "--local-artifacts", artifacts,
      "--recover-degraded-baseline", recoveryBaselineSha,
      "--execute",
    ],
    { encoding: "utf8", env: setup.env },
  );

  assert.notEqual(result.status, 0);
  assert.match(result.stderr, /not bound to local artifacts/i);
  assert.doesNotMatch(readFileSync(setup.log, "utf8"), /^watcher |^ssh /m);
});

test("normal activation never silently reuses an existing approval", () => {
  const setup = fixture({ existingApproval: true });

  const result = spawnSync(command, [releaseSha, "--execute"], {
    encoding: "utf8",
    env: setup.env,
  });

  assert.notEqual(result.status, 0);
  assert.match(result.stderr, /approval already exists/i);
  assert.doesNotMatch(readFileSync(setup.log, "utf8"), /^watcher |^ssh /m);
});

test("recovery never reuses an approval prepared for a different baseline", () => {
  const setup = fixture({
    existingApproval: true,
    existingApprovalBaseline: "d".repeat(40),
  });

  const artifacts = signedLocalArtifacts(setup.root);
  const result = spawnSync(
    command,
    [
      releaseSha,
      "--local-artifacts", artifacts,
      "--recover-degraded-baseline", recoveryBaselineSha,
      "--execute",
    ],
    {
    encoding: "utf8",
    env: setup.env,
    },
  );

  assert.notEqual(result.status, 0);
  assert.match(result.stderr, /not bound to recovery baseline/i);
  assert.doesNotMatch(readFileSync(setup.log, "utf8"), /deploy-epay|--execute/);
});

test("activation rejects a writable approval directory before reading or writing state", () => {
  const setup = fixture();
  chmodSync(join(setup.state, "approvals"), 0o770);

  const result = spawnSync(command, [releaseSha, "--execute"], {
    encoding: "utf8",
    env: setup.env,
  });

  assert.notEqual(result.status, 0);
  assert.match(result.stderr, /trusted private parent chain/i);
  assert.equal(readFileSync(setup.log, "utf8"), "");
});

test("recreated private state cannot silently bootstrap missing alias authority", () => {
  const setup = fixture();
  rmSync(setup.state, { recursive: true, force: true });

  const result = spawnSync(command, [releaseSha, "--execute"], {
    encoding: "utf8",
    env: setup.env,
  });

  assert.notEqual(result.status, 0);
  assert.match(result.stderr, /reviewed versioned bootstrap/);
  assert.doesNotMatch(readFileSync(setup.log, "utf8"), /ssh |watcher /);
  for (const directory of [
    setup.state,
    join(setup.state, "approvals"),
    join(setup.state, "prepared"),
  ]) {
    assert.equal(lstatSync(directory).mode & 0o777, 0o700);
  }
});

test("one command refuses while QuizCraft cutover blocker remains open", () => {
  const setup = fixture({ blockerState: "open" });

  const result = spawnSync(command, [releaseSha, "--execute"], {
    encoding: "utf8",
    env: setup.env,
  });

  assert.notEqual(result.status, 0);
  assert.match(result.stderr, /blocker issue #166 must be closed/i);
  assert.doesNotMatch(readFileSync(setup.log, "utf8"), /^watcher /m);
});

test("one command never creates approval when preparation or mock gates fail", () => {
  const setup = fixture({ preparationFails: true });

  const result = spawnSync(command, [releaseSha, "--execute"], {
    encoding: "utf8",
    env: setup.env,
  });

  assert.notEqual(result.status, 0);
  assert.equal(existsSync(join(setup.state, "approvals", releaseSha)), false);
  assert.equal((readFileSync(setup.log, "utf8").match(/^watcher /gm) ?? []).length, 1);
  assert.match(readFileSync(join(setup.root, "henukit.env"), "utf8"), /EASYPAY_ENABLED=0/);
});

test("one command rejects prepared metadata bound to another full SHA", () => {
  const setup = fixture({ metadataReleaseSha: `${releaseSha.slice(0, 12)}${"b".repeat(28)}` });

  const result = spawnSync(command, [releaseSha, "--execute"], {
    encoding: "utf8",
    env: setup.env,
  });

  assert.notEqual(result.status, 0);
  assert.match(result.stderr, /backup evidence is not bound/i);
  assert.equal(existsSync(join(setup.state, "approvals", releaseSha)), false);
  assert.doesNotMatch(readFileSync(setup.log, "utf8"), /deploy-epay-gateway-patches/);
});

test("one command rejects symlinked prepared backup metadata", () => {
  const setup = fixture({ metadataSymlink: true });

  const result = spawnSync(command, [releaseSha, "--execute"], {
    encoding: "utf8",
    env: setup.env,
  });

  assert.notEqual(result.status, 0);
  assert.match(result.stderr, /metadata is missing or untrusted/i);
  assert.equal(existsSync(join(setup.state, "approvals", releaseSha)), false);
  assert.doesNotMatch(readFileSync(setup.log, "utf8"), /deploy-epay-gateway-patches/);
});

test("one command rejects duplicate release SHA metadata", () => {
  const setup = fixture({ metadataDuplicate: true });

  const result = spawnSync(command, [releaseSha, "--execute"], {
    encoding: "utf8",
    env: setup.env,
  });

  assert.notEqual(result.status, 0);
  assert.match(result.stderr, /exactly one release SHA/i);
  assert.equal(existsSync(join(setup.state, "approvals", releaseSha)), false);
  assert.doesNotMatch(readFileSync(setup.log, "utf8"), /deploy-epay-gateway-patches/);
});

test("one command never creates approval when the EasyPay gateway patch fails", () => {
  const setup = fixture({ gatewayDeploymentFails: true });

  const result = spawnSync(command, [releaseSha, "--execute"], {
    encoding: "utf8",
    env: setup.env,
  });

  assert.notEqual(result.status, 0);
  assert.equal(existsSync(join(setup.state, "approvals", releaseSha)), false);
  assert.equal((readFileSync(setup.log, "utf8").match(/^watcher /gm) ?? []).length, 1);
  assert.match(readFileSync(join(setup.root, "henukit.env"), "utf8"), /EASYPAY_ENABLED=0/);
});

test("one command activates an explicit main ancestor SHA even after main advances", () => {
  const setup = fixture({ branchSha: "b".repeat(40), compareStatus: "ahead" });

  const output = execFileSync(command, [releaseSha, "--execute"], {
    encoding: "utf8",
    env: setup.env,
  });
  const calls = readFileSync(setup.log, "utf8");
  const watcherEnv = readFileSync(setup.watcherEnvLog, "utf8");

  assert.match(output, new RegExp(`release ${releaseSha} activated`));
  assert.equal((calls.match(/gh api .*\/compare\/a{40}\.\.\.main\?per_page=1/g) ?? []).length, 3);
  assert.equal((calls.match(new RegExp(`gh run list .*--commit ${releaseSha}`, "g")) ?? []).length, 3);
  assert.equal(
    watcherEnv,
    `target=${releaseSha} expected=actions:123:1\ntarget=${releaseSha} expected=actions:123:1\n`,
  );
});

test("one command completes activation when main advances during Pass 1 preparation", () => {
  const setup = fixture({ branchSha: releaseSha, compareStatus: "ahead" });
  setup.env.FAKE_BRANCH_SHA_AFTER_PREPARE = "b".repeat(40);

  const output = execFileSync(command, [releaseSha, "--execute"], {
    encoding: "utf8",
    env: setup.env,
  });
  const calls = readFileSync(setup.log, "utf8");

  assert.match(output, new RegExp(`release ${releaseSha} activated`));
  assert.equal((calls.match(/gh api .*\/compare\/a{40}\.\.\.main\?per_page=1/g) ?? []).length, 2);
});

test("one command accepts a signed local ancestor SHA when main has advanced", () => {
  const setup = fixture({ branchSha: "b".repeat(40), compareStatus: "ahead" });
  const artifacts = signedLocalArtifacts(setup.root);

  const output = execFileSync(
    command,
    [releaseSha, "--local-artifacts", artifacts, "--execute"],
    { encoding: "utf8", env: setup.env },
  );
  const calls = readFileSync(setup.log, "utf8");
  const watcherEnv = readFileSync(setup.watcherEnvLog, "utf8");

  assert.match(output, new RegExp(`release ${releaseSha} activated`));
  assert.equal((calls.match(/gh api .*\/compare\/a{40}\.\.\.main\?per_page=1/g) ?? []).length, 3);
  assert.equal((calls.match(/^gh run list/gm) ?? []).length, 0);
  assert.equal(watcherEnv, `target=${releaseSha} expected=\ntarget=${releaseSha} expected=\n`);
});

test("one command refuses a non-ancestor, diverged, behind, or unknown SHA before preparing or modifying MetaView", () => {
  for (const options of [
    { branchSha: "b".repeat(40), compareStatus: "diverged" },
    { branchSha: "b".repeat(40), compareStatus: "behind" },
    { branchSha: "b".repeat(40), compareStatus: "ahead", compareBehindBy: "1" },
    { branchSha: "b".repeat(40), compareStatus: "ahead", compareMergeBaseSha: "d".repeat(40) },
    { branchSha: "b".repeat(40), compareFails: true },
  ]) {
    const setup = fixture(options);

    const result = spawnSync(command, [releaseSha, "--execute"], {
      encoding: "utf8",
      env: setup.env,
    });

    assert.notEqual(result.status, 0);
    assert.match(result.stderr, /not an ancestor of main|could not be verified as an ancestor of main/i);
    assert.doesNotMatch(readFileSync(setup.log, "utf8"), /^watcher |^ssh /m);
  }
});

test("one command refuses a SHA without a completed successful workflow run before preparing or modifying MetaView", () => {
  for (const options of [
    { runConclusion: "failure" },
    { runStatus: "in_progress", runConclusion: "null" },
    { noTargetRun: true },
  ]) {
    const setup = fixture(options);

    const result = spawnSync(command, [releaseSha, "--execute"], {
      encoding: "utf8",
      env: setup.env,
    });

    assert.notEqual(result.status, 0);
    assert.match(result.stderr, /has no completed successful deploy-henukit\.yml run on main/i);
    assert.doesNotMatch(readFileSync(setup.log, "utf8"), /^watcher |^ssh /m);
  }
});

test("one command refuses a conflicting HENUKIT_TARGET_RELEASE_SHA before calling GitHub or MetaView", () => {
  const setup = fixture();
  const result = spawnSync(command, [releaseSha, "--execute"], {
    encoding: "utf8",
    env: { ...setup.env, HENUKIT_TARGET_RELEASE_SHA: "b".repeat(40) },
  });

  assert.notEqual(result.status, 0);
  assert.match(result.stderr, /HENUKIT_TARGET_RELEASE_SHA conflicts/i);
  assert.equal(readFileSync(setup.log, "utf8"), "");
});

test("full approval entry refuses an active scoped release before external or environment writes", () => {
  const setup = fixture();
  writeFileSync(join(setup.state, "scoped-food-release"), "private scoped receipt\n", { mode: 0o600 });
  const before = readFileSync(setup.env.HENUKIT_ENV_FILE);
  const result = spawnSync(command, [releaseSha, "--execute"], { env: setup.env, encoding: "utf8" });
  assert.notEqual(result.status, 0);
  assert.match(result.stderr, /scoped Food release/);
  assert.deepEqual(readFileSync(setup.env.HENUKIT_ENV_FILE), before);
  assert.equal(existsSync(join(setup.state, "approvals", releaseSha)), false);
  assert.doesNotMatch(readFileSync(setup.log, "utf8"), /watcher|ssh|gateway/);
});

test("preservation rejects an unavailable existing authority before credential helpers", () => {
  const setup = fixture();
  const before = lstatSync(setup.env.HENUKIT_ENV_FILE);
  const contents = readFileSync(setup.env.HENUKIT_ENV_FILE);
  const result = spawnSync(command, [releaseSha, "--preserve-existing", "--execute"], {
    encoding: "utf8", env: setup.env,
  });
  assert.notEqual(result.status, 0);
  assert.match(result.stderr, /preserv|existing/i);
  assert.deepEqual(readFileSync(setup.env.HENUKIT_ENV_FILE), contents);
  assert.equal(lstatSync(setup.env.HENUKIT_ENV_FILE).ino, before.ino);
  assert.doesNotMatch(readFileSync(setup.log, "utf8"), /ssh |watcher /);
  assert.equal(existsSync(join(setup.state, "approvals", releaseSha)), false);
});

test("prepared preservation cannot downgrade through the original activator after receipt loss", () => {
  const setup = fixture();
  const backup = join(setup.state, "preserved-baseline.dump");
  writeFileSync(backup, "verified backup", { mode: 0o600 });
  writeFileSync(`${backup}.meta`, `release_sha=${releaseSha}\npreservation_mode=preserve-existing:${"d".repeat(64)}\n`, { mode: 0o600 });
  writeFileSync(join(setup.state, "prepared", releaseSha), `${backup}\n`, { mode: 0o600 });
  const before = lstatSync(setup.env.HENUKIT_ENV_FILE).ino;
  const result = spawnSync(command, [releaseSha, "--execute"], {
    encoding: "utf8", env: { ...setup.env, HENUKIT_BACKUP_ROOT: setup.state },
  });
  assert.notEqual(result.status, 0);
  assert.match(result.stderr, /preserv/);
  assert.equal(lstatSync(setup.env.HENUKIT_ENV_FILE).ino, before);
  assert.doesNotMatch(readFileSync(setup.log, "utf8"), /ssh |watcher /);
});

function setupDistinctBaselineForEpaySkip(setup, {
  baselineInstaller = "#!/usr/bin/env bash\nexit 0\n",
  baselinePatchName = "0001.patch",
  baselinePatchContent = "patch\n",
  extraBaselinePatch = false,
  symlinkTargetPatch = false,
} = {}) {
  const baselineDir = join(setup.env.HENUKIT_RELEASE_ROOT, recoveryBaselineSha);
  const targetDir = join(setup.env.HENUKIT_RELEASE_ROOT, releaseSha);
  mkdirSync(join(baselineDir, "bin"), { recursive: true });
  mkdirSync(join(baselineDir, "infra", "epay-gateway", "patches"), { recursive: true });
  executable(join(baselineDir, "bin", "deploy-epay-gateway-patches.sh"), baselineInstaller);
  writeFileSync(join(baselineDir, "infra", "epay-gateway", "patches", baselinePatchName), baselinePatchContent);
  if (extraBaselinePatch) {
    writeFileSync(join(baselineDir, "infra", "epay-gateway", "patches", "0002.patch"), "extra\n");
  }
  if (symlinkTargetPatch) {
    const outside = join(setup.root, "outside.patch");
    writeFileSync(outside, "patch\n");
    unlinkSync(join(targetDir, "infra", "epay-gateway", "patches", "0001.patch"));
    symlinkSync(outside, join(targetDir, "infra", "epay-gateway", "patches", "0001.patch"));
  }
  unlinkSync(setup.env.HENUKIT_COMPAT_CURRENT_LINK);
  symlinkSync(baselineDir, setup.env.HENUKIT_COMPAT_CURRENT_LINK, "dir");
  forwarderContract(setup.state, setup.env.HENUKIT_RELEASE_ROOT, setup.env.HENUKIT_COMPAT_CURRENT_LINK, setup.env.HENUKIT_CURRENT_LINK);
  // Simulate watcher switching active aliases to the target release on approval run.
  executable(
    setup.env.HENUKIT_WATCHER,
    `#!/usr/bin/env bash
set -Eeuo pipefail
printf 'watcher %s\n' "$*" >> "$FAKE_CALL_LOG"
approval="$HENUKIT_STATE_ROOT/approvals/$FAKE_RELEASE_SHA"
if [[ -f "$approval" ]]; then
  rm "$approval"
  rm "$HENUKIT_COMPAT_CURRENT_LINK"
  ln -s "$HENUKIT_RELEASE_ROOT/$FAKE_RELEASE_SHA" "$HENUKIT_COMPAT_CURRENT_LINK"
  printf '%s\n' "$FAKE_RELEASE_SHA" > "$HENUKIT_STATE_ROOT/last-activated-sha"
else
  backup="$HENUKIT_STATE_ROOT/platform-backup-\${FAKE_RELEASE_SHA:0:12}.dump"
  printf 'verified backup\n' > "$backup"
  printf 'release_sha=%s\n' "$FAKE_RELEASE_SHA" > "$backup.meta"
  printf '%s\n' "$backup" > "$HENUKIT_STATE_ROOT/prepared/$FAKE_RELEASE_SHA"
  chmod 0600 "$backup" "$backup.meta" "$HENUKIT_STATE_ROOT/prepared/$FAKE_RELEASE_SHA"
fi
`,
  );
}

test("--skip-epay-patches succeeds without MetaView SSH when baseline and target EPay manifests match", () => {
  const setup = fixture();
  setupDistinctBaselineForEpaySkip(setup);
  const envBefore = readFileSync(setup.env.HENUKIT_ENV_FILE, "utf8");
  const result = spawnSync(command, [releaseSha, "--skip-epay-patches", "--execute"], {
    encoding: "utf8",
    env: setup.env,
  });

  assert.equal(result.status, 0, result.stderr);
  assert.match(result.stdout, /epay_patches=skipped \(non-payment release\)/);
  assert.doesNotMatch(readFileSync(setup.log, "utf8"), /ssh |deploy-epay-gateway-patches/);
  assert.equal(readFileSync(setup.env.HENUKIT_ENV_FILE, "utf8"), envBefore);
  const receiptPath = join(setup.state, "prepared", `${releaseSha}.epay-patches-skipped`);
  assert.equal(existsSync(receiptPath), true);
  assert.equal(lstatSync(receiptPath).mode & 0o777, 0o600);
  const receipt = readFileSync(receiptPath, "utf8");
  assert.match(receipt, /^epay_patches=skipped \(non-payment release\)$/m);
  assert.match(receipt, new RegExp(`^release_sha=${releaseSha}$`, "m"));
  assert.match(receipt, new RegExp(`^baseline_sha=${recoveryBaselineSha}$`, "m"));
  assert.match(receipt, /^epay_manifest_sha256=[0-9a-f]{64}$/m);
});

test("--skip-epay-patches hard-fails when patch content differs from baseline", () => {
  const setup = fixture();
  setupDistinctBaselineForEpaySkip(setup, { baselinePatchContent: "old-patch\n" });
  const result = spawnSync(command, [releaseSha, "--skip-epay-patches", "--execute"], {
    encoding: "utf8",
    env: setup.env,
  });

  assert.notEqual(result.status, 0);
  assert.match(result.stderr, /EPay patch equality check failed|refusing --skip-epay-patches/);
  assert.doesNotMatch(readFileSync(setup.log, "utf8"), /ssh /);
  assert.equal(existsSync(join(setup.state, "approvals", releaseSha)), false);
  assert.equal(existsSync(join(setup.state, "prepared", `${releaseSha}.epay-patches-skipped`)), false);
});

test("--skip-epay-patches hard-fails when deploy-epay-gateway-patches.sh differs from baseline", () => {
  const setup = fixture();
  setupDistinctBaselineForEpaySkip(setup, { baselineInstaller: "#!/usr/bin/env bash\necho old\nexit 0\n" });
  const result = spawnSync(command, [releaseSha, "--skip-epay-patches", "--execute"], {
    encoding: "utf8",
    env: setup.env,
  });

  assert.notEqual(result.status, 0);
  assert.match(result.stderr, /EPay patch equality check failed|refusing --skip-epay-patches/);
  assert.doesNotMatch(readFileSync(setup.log, "utf8"), /ssh /);
  assert.equal(existsSync(join(setup.state, "approvals", releaseSha)), false);
});

test("--skip-epay-patches hard-fails when patch file set differs or contains a symlink", () => {
  const extra = fixture();
  setupDistinctBaselineForEpaySkip(extra, { extraBaselinePatch: true });
  const extraResult = spawnSync(command, [releaseSha, "--skip-epay-patches", "--execute"], {
    encoding: "utf8",
    env: extra.env,
  });
  assert.notEqual(extraResult.status, 0);
  assert.doesNotMatch(readFileSync(extra.log, "utf8"), /ssh /);
  assert.equal(existsSync(join(extra.state, "approvals", releaseSha)), false);

  const sym = fixture();
  setupDistinctBaselineForEpaySkip(sym, { symlinkTargetPatch: true });
  const symResult = spawnSync(command, [releaseSha, "--skip-epay-patches", "--execute"], {
    encoding: "utf8",
    env: sym.env,
  });
  assert.notEqual(symResult.status, 0);
  assert.doesNotMatch(readFileSync(sym.log, "utf8"), /ssh /);
  assert.equal(existsSync(join(sym.state, "approvals", releaseSha)), false);

  const symDir = fixture();
  setupDistinctBaselineForEpaySkip(symDir);
  const targetInfra = join(symDir.env.HENUKIT_RELEASE_ROOT, releaseSha, "infra");
  const baselineInfra = join(symDir.env.HENUKIT_RELEASE_ROOT, recoveryBaselineSha, "infra");
  rmSync(targetInfra, { recursive: true, force: true });
  symlinkSync(baselineInfra, targetInfra, "dir");
  const symDirResult = spawnSync(command, [releaseSha, "--skip-epay-patches", "--execute"], {
    encoding: "utf8",
    env: symDir.env,
  });
  assert.notEqual(symDirResult.status, 0);
  assert.doesNotMatch(readFileSync(symDir.log, "utf8"), /ssh /);
  assert.equal(existsSync(join(symDir.state, "approvals", releaseSha)), false);
});

test("--skip-epay-patches rejects combination with --preserve-existing", () => {
  const setup = fixture();
  for (const args of [
    [releaseSha, "--preserve-existing", "--skip-epay-patches", "--execute"],
    [releaseSha, "--skip-epay-patches", "--preserve-existing", "--execute"],
  ]) {
    const result = spawnSync(command, args, { encoding: "utf8", env: setup.env });
    assert.notEqual(result.status, 0);
    assert.match(result.stderr, /cannot be combined/);
  }
  assert.equal(readFileSync(setup.log, "utf8"), "");
});

test("--skip-epay-patches hard-fails when baseline release lacks EPay patch manifest", () => {
  const setup = fixture();
  const baselineDir = join(setup.env.HENUKIT_RELEASE_ROOT, recoveryBaselineSha);
  unlinkSync(setup.env.HENUKIT_COMPAT_CURRENT_LINK);
  symlinkSync(baselineDir, setup.env.HENUKIT_COMPAT_CURRENT_LINK, "dir");
  forwarderContract(setup.state, setup.env.HENUKIT_RELEASE_ROOT, setup.env.HENUKIT_COMPAT_CURRENT_LINK, setup.env.HENUKIT_CURRENT_LINK);
  const result = spawnSync(command, [releaseSha, "--skip-epay-patches", "--execute"], {
    encoding: "utf8",
    env: setup.env,
  });

  assert.notEqual(result.status, 0);
  assert.doesNotMatch(readFileSync(setup.log, "utf8"), /ssh /);
  assert.equal(existsSync(join(setup.state, "approvals", releaseSha)), false);
});

test("acr-digest delivery mode fails closed on missing ACR config or world-readable auth file before touching MetaView", () => {
  const setup = fixture();
  const badRegistry = spawnSync(command, [releaseSha, "--execute"], {
    encoding: "utf8",
    env: {
      ...setup.env,
      HENUKIT_ARTIFACT_DELIVERY_MODE: "acr-digest",
      HENUKIT_ACR_REGISTRY: "https://registry.cn-shanghai.aliyuncs.com",
      HENUKIT_ACR_NAMESPACE: "henukit",
    },
  });
  assert.notEqual(badRegistry.status, 0);
  assert.match(badRegistry.stderr, /HENUKIT_ACR_REGISTRY must be a valid registry hostname/);
  assert.equal(readFileSync(setup.log, "utf8"), "");

  const badAuth = join(setup.root, "acr-pull.env");
  writeFileSync(badAuth, "ACR_USERNAME=u\nACR_PASSWORD=p\n", { mode: 0o644 });
  const badPerms = spawnSync(command, [releaseSha, "--execute"], {
    encoding: "utf8",
    env: {
      ...setup.env,
      HENUKIT_ARTIFACT_DELIVERY_MODE: "acr-digest",
      HENUKIT_ACR_REGISTRY: "registry.cn-shanghai.aliyuncs.com",
      HENUKIT_ACR_NAMESPACE: "henukit",
      HENUKIT_ACR_AUTH_FILE: badAuth,
    },
  });
  assert.notEqual(badPerms.status, 0);
  assert.match(badPerms.stderr, /HENUKIT_ACR_AUTH_FILE mode must be 0400 or 0600/);
  assert.equal(readFileSync(setup.log, "utf8"), "");

});
