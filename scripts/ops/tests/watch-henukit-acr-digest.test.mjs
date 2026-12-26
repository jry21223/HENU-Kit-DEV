import assert from "node:assert/strict";
import { execFileSync, spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import {
  chmodSync,
  chownSync,
  existsSync,
  mkdtempSync,
  mkdirSync,
  readFileSync,
  realpathSync,
  rmSync,
  statSync,
  symlinkSync,
  writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";
import { forwarderContract } from "./active-alias-fixture.mjs";

const watcherScript = fileURLToPath(
  new URL("../watch-henukit-actions.sh", import.meta.url),
);

const REGISTRY = "registry.cn-shanghai.aliyuncs.com";
const NAMESPACE = "henukit";
const PREV_SHA = "b".repeat(40);
const CAND_SHA = "a".repeat(40);

const TEST_IMAGES = [
  { name: "console", image: "henukit-console", role: "baseline" },
  { name: "console-gateway", image: "henukit-console-gateway", role: "baseline" },
  { name: "platform-core", image: "henukit-platform-core", role: "baseline" },
  { name: "platform-mail-worker", image: "henukit-platform-mail-worker", role: "baseline" },
  { name: "platform-smtp-provider", image: "henukit-platform-smtp-provider", role: "baseline" },
  { name: "portal", image: "henukit-portal", role: "baseline" },
  { name: "portal-summary", image: "henukit-portal-summary", role: "baseline" },
  { name: "portal-api", image: "henukit-portal-api", role: "baseline" },
  { name: "account-portfolio", image: "henukit-account-portfolio", role: "conditional" },
  { name: "notice", image: "henukit-notice", role: "conditional" },
  { name: "notice-worker", image: "henukit-notice-worker", role: "conditional" },
  { name: "food", image: "henukit-food", role: "conditional" },
  { name: "library", image: "henukit-library", role: "conditional" },
  { name: "getwork-mcp", image: "henukit-getwork-mcp", role: "conditional" },
  { name: "portal-gateway", image: "henukit-portal-gateway", role: "baseline" },
];

function writeExecutable(path, content) {
  writeFileSync(path, content, { mode: 0o755 });
  chmodSync(path, 0o755);
}

function makeDigestManifest({
  releaseSha,
  baselineSha = null,
  runtimeSha256,
  registry = REGISTRY,
  namespace = NAMESPACE,
  changedNames = new Set(),
} = {}) {
  const services = {};
  TEST_IMAGES.forEach((item, idx) => {
    const isChanged = changedNames.has(item.name);
    const seed = isChanged ? `new-${idx}` : `base-${idx}`;
    const digest = `sha256:${createHash("sha256").update(seed).digest("hex")}`;
    const repo = `${registry}/${namespace}/${item.image}`;
    services[item.name] = {
      image: item.image,
      role: item.role,
      digest,
      image_ref: `${repo}@${digest}`,
      source_hash: createHash("sha256").update(`src-${seed}`).digest("hex"),
      built_sha: isChanged ? releaseSha : (baselineSha ?? releaseSha),
      rebuilt: isChanged,
    };
  });
  return {
    schema_version: "henukit-release-digest-manifest-v1",
    release_sha: releaseSha,
    baseline_sha: baselineSha,
    created_at: "2026-12-26T00:00:00Z",
    registry,
    namespace,
    runtime: {
      archive: `henukit-runtime-${releaseSha}.tar.gz`,
      sha256: runtimeSha256,
    },
    services,
  };
}

function makeDigestCompose(manifest) {
  const lines = ["services:"];
  for (const [svc, entry] of Object.entries(manifest.services)) {
    if (svc === "getwork-mcp") continue;
    lines.push(`  ${svc}:`);
    lines.push(`    image: ${entry.image_ref}`);
    lines.push("    pull_policy: never");
  }
  return `${lines.join("\n")}\n`;
}

function setupAcrFixture({
  changedServices = ["portal"],
  tamperPulledDigestFor = "",
  tamperManifestRegistry = "",
  tamperRuntimeShaInManifest = false,
  omitDigestManifestArtifact = false,
  failCandidateHealth = false,
  deliveryMode = "acr-digest",
} = {}) {
  const root = mkdtempSync(join(realpathSync(tmpdir()), "henukit-acr-watch-"));
  const bin = join(root, "bin");
  const staging = join(root, "staging");
  const releases = join(root, "releases");
  const backups = join(root, "backups");
  const state = join(root, "state");
  const materialsRoot = join(root, "materials");
  const materialsRuntimePrefix = join(root, "runtime-prefix");
  const log = join(root, "calls.log");
  const activeFile = join(root, "active-sha");
  const restartedLog = join(root, "restarted-services.log");
  const currentLink = join(root, "current");
  const compatLink = join(root, "henukit", "current");
  const sourceLock = join(state, "source-deploy.lock");
  const sourceConfig = join(state, "source-deploy.env");
  const tokenFile = join(root, "github.token");
  const acrAuthFile = join(root, "acr-pull.env");
  const envFile = join(root, "henukit.env");
  const rollbackEnvFile = join(root, "henukit.rollback.env");
  const imageInventory = join(bin, "henukit-release-images.sh");
  const localImagesFile = join(root, "local-docker-images.txt");
  const runningImagesFile = join(root, "running-docker-images.txt");
  const artifactsSource = join(root, "gh-artifacts");

  for (const dir of [
    bin,
    staging,
    releases,
    backups,
    state,
    join(state, "approvals"),
    join(state, "prepared"),
    dirname(compatLink),
    artifactsSource,
  ]) {
    mkdirSync(dir, { recursive: true });
  }

  writeFileSync(sourceLock, "", { mode: 0o640 });
  if (typeof process.getuid === "function" && typeof process.getegid === "function") {
    const lockStat = statSync(sourceLock);
    if (lockStat.gid !== process.getegid()) {
      chownSync(sourceLock, process.getuid(), process.getegid());
      chmodSync(sourceLock, 0o640);
    }
  }
  writeFileSync(sourceConfig, `HENUKIT_DEPLOY_LOCK_FILE=${sourceLock}\n`, { mode: 0o600 });
  writeFileSync(join(state, "approvals", CAND_SHA), `${CAND_SHA}\n`, { mode: 0o600 });
  writeFileSync(join(state, "last-activated-sha"), `${PREV_SHA}\n`, { mode: 0o600 });
  writeFileSync(tokenFile, "test-read-only-token\n", { mode: 0o600 });
  writeFileSync(acrAuthFile, "ACR_USERNAME=henukit-puller\nACR_PASSWORD=test-acr-password-secret\n", {
    mode: 0o400,
  });
  writeFileSync(
    envFile,
    [
      "POSTGRES_USER=test",
      "PORTAL_API_MODE=live",
      "NEXT_PUBLIC_PORTAL_ALLOW_MOCK=0",
      "ACCOUNT_PORTFOLIO_EASYPAY_ENABLED=1",
      "ACCOUNT_PORTFOLIO_EASYPAY_BASE_URL=https://metaview.top/epay",
      "ACCOUNT_PORTFOLIO_EASYPAY_PID=henukit-production",
      "ACCOUNT_PORTFOLIO_EASYPAY_KEY=henukit-production-secret-32bytes",
      "ACCOUNT_PORTFOLIO_EASYPAY_NOTIFY_URL=https://henukit.cn/api/v1/payment-providers/easypay/notifications",
      "ACCOUNT_PORTFOLIO_EASYPAY_RETURN_URL=https://henukit.cn/account/membership",
      "GETWORK_MCP_ACCESS_TOKEN=fixture-getwork-mcp-random-credential-48bytes",
      "CAREER_GETWORK_ENABLED=0",
      "CAREER_AI_BASE_URL=https://dashscope.aliyuncs.com/compatible-mode/v1",
      "CAREER_AI_API_KEY=sk-live-fixture-credential-32bytes",
      "CAREER_AI_MODEL=qwen3.6-plus",
      "CAREER_ALLOW_INSECURE_AI_HTTP=0",
      "CAREER_SUIFY_ALLOW_INSECURE_AI_HTTP=0",
      "PLATFORM_CORE_CAREER_DIGEST_CLIENT_ID=career-opportunities",
      "PLATFORM_CORE_CAREER_DIGEST_KEY_ID=career-digest-key-1",
      "PLATFORM_CORE_CAREER_DIGEST_SECRET=fixture-career-digest-random-credential-48bytes",
    ].join("\n") + "\n",
    { mode: 0o600 },
  );
  writeFileSync(rollbackEnvFile, "ACCOUNT_PORTFOLIO_EASYPAY_ENABLED=0\n", { mode: 0o600 });
  writeFileSync(log, "");
  writeFileSync(restartedLog, "");

  // Build previous release (already running on ACR immutable @sha256: digests)
  const prevManifest = makeDigestManifest({
    releaseSha: PREV_SHA,
    runtimeSha256: "1".repeat(64),
    changedNames: new Set(),
  });
  const prevReleaseDir = join(releases, PREV_SHA);
  mkdirSync(join(prevReleaseDir, "bin"), { recursive: true });
  mkdirSync(join(prevReleaseDir, "materials-runtime"), { recursive: true });
  writeFileSync(join(prevReleaseDir, "RELEASE_SHA"), `${PREV_SHA}\n`, { mode: 0o444 });
  const composeServicesBlock = TEST_IMAGES.filter((x) => x.name !== "getwork-mcp")
    .map((x) => `  ${x.name}:`)
    .join("\n");
  writeFileSync(
    join(prevReleaseDir, "docker-compose.henukit.release.yml"),
    `services:\n${composeServicesBlock}\n`,
    { mode: 0o444 },
  );
  writeFileSync(
    join(prevReleaseDir, "release-digest-manifest.json"),
    `${JSON.stringify(prevManifest)}\n`,
    { mode: 0o400 },
  );
  writeFileSync(
    join(prevReleaseDir, "docker-compose.henukit.digests.yml"),
    makeDigestCompose(prevManifest),
    { mode: 0o400 },
  );
  const matContent = "fixture-materials-runtime\n";
  const matDigest = createHash("sha256").update(matContent).digest("hex");
  writeFileSync(join(prevReleaseDir, "materials-runtime", "marker"), matContent, { mode: 0o444 });
  writeFileSync(
    join(prevReleaseDir, "materials-runtime", "SHA256SUMS"),
    `${matDigest}  marker\n`,
    { mode: 0o444 },
  );
  writeExecutable(join(prevReleaseDir, "bin", "deploy-henukit-artifact.sh"), "#!/usr/bin/env bash\nexit 0\n");

  // Seed local Docker daemon with previous release's 14 active immutable images
  const prevActiveEntries = Object.entries(prevManifest.services)
    .filter(([svc]) => svc !== "getwork-mcp")
    .map(([svc, entry]) => `${svc}=${entry.image_ref}`);
  writeFileSync(localImagesFile, `${Object.values(prevManifest.services).filter((e) => e.image !== "henukit-getwork-mcp").map((e) => e.image_ref).join("\n")}\n`);
  writeFileSync(runningImagesFile, `${prevActiveEntries.join("\n")}\n`);
  writeFileSync(activeFile, `${PREV_SHA}\n`);

  symlinkSync(prevReleaseDir, currentLink, "dir");
  symlinkSync(prevReleaseDir, compatLink, "dir");
  forwarderContract(state, releases, compatLink, currentLink);

  // Build candidate runtime tarball & GitHub-trusted Release Digest Manifest
  const candRuntimeTree = join(root, "cand-runtime-tree");
  mkdirSync(join(candRuntimeTree, "bin"), { recursive: true });
  mkdirSync(join(candRuntimeTree, "release-gates"), { recursive: true });
  mkdirSync(join(candRuntimeTree, "materials-runtime"), { recursive: true });
  writeFileSync(join(candRuntimeTree, "RELEASE_SHA"), `${CAND_SHA}\n`);
  writeFileSync(
    join(candRuntimeTree, "docker-compose.henukit.release.yml"),
    `services:\n${composeServicesBlock}\n`,
  );
  writeFileSync(
    join(candRuntimeTree, "release-gates", "account-production-boundary.env"),
    `release_sha=${CAND_SHA}\nstatus=pass\naccount_console_mock_sources=absent\naccount_transitive_mock_sources=absent\naccount_payment_provider=easypay_or_disabled\nportal_require_gateway=1\nportal_allow_mock=0\nportal_api_default_mode=live\n`,
  );
  const oauthReceipt = `format=henukit-oauth-continuation-gate-v1\nrelease_sha=${CAND_SHA}\nsource_tree=${"d".repeat(40)}\nresult=pass\n`;
  writeFileSync(join(candRuntimeTree, "release-gates", "oauth-continuation.env"), oauthReceipt);
  writeFileSync(join(candRuntimeTree, "materials-runtime", "marker"), matContent, { mode: 0o444 });
  writeFileSync(
    join(candRuntimeTree, "materials-runtime", "SHA256SUMS"),
    `${matDigest}  marker\n`,
    { mode: 0o444 },
  );
  // Fake deploy-henukit-artifact.sh records which services actually changed image_ref (0 restarts for unchanged!)
  writeExecutable(
    join(candRuntimeTree, "bin", "deploy-henukit-artifact.sh"),
    `#!/usr/bin/env bash
set -Eeuo pipefail
runtime_dir="$1"
printf 'deploy %s\\n' "$*" >> "$FAKE_CALL_LOG"
[[ -f "$runtime_dir/docker-compose.henukit.digests.yml" ]] || exit 91
python3 - "$runtime_dir/docker-compose.henukit.digests.yml" "$FAKE_RUNNING_IMAGES_FILE" "$FAKE_RESTARTED_LOG" <<'PY'
import re, sys
digests_path, running_path, restarted_path = sys.argv[1:4]
current = {}
with open(running_path, "r", encoding="utf-8") as fh:
    for line in fh:
        line = line.strip()
        if "=" in line:
            k, v = line.split("=", 1)
            current[k] = v
desired = {}
cur_svc = None
with open(digests_path, "r", encoding="utf-8") as fh:
    for line in fh:
        m = re.match(r"^  ([a-z0-9-]+):\\s*$", line)
        if m:
            cur_svc = m.group(1)
            continue
        m2 = re.match(r"^    image:\\s*(\\S+)\\s*$", line)
        if m2 and cur_svc:
            desired[cur_svc] = m2.group(1)
restarted = []
for svc, ref in sorted(desired.items()):
    if current.get(svc) != ref:
        restarted.append(svc)
        current[svc] = ref
with open(running_path, "w", encoding="utf-8") as out:
    for svc in sorted(current.keys()):
        out.write(f"{svc}={current[svc]}\\n")
with open(restarted_path, "a", encoding="utf-8") as out:
    out.write(",".join(restarted) + "\\n")
PY
cat "$runtime_dir/RELEASE_SHA" > "$FAKE_ACTIVE_FILE"
`,
  );

  const runtimeArchive = `henukit-runtime-${CAND_SHA}.tar.gz`;
  execFileSync("tar", ["-C", candRuntimeTree, "-czf", join(artifactsSource, runtimeArchive), "."]);
  const runtimeSha256 = createHash("sha256")
    .update(readFileSync(join(artifactsSource, runtimeArchive)))
    .digest("hex");
  writeFileSync(
    join(artifactsSource, `${runtimeArchive}.sha256`),
    `${runtimeSha256}  ${runtimeArchive}\n`,
    { mode: 0o400 },
  );
  writeFileSync(join(artifactsSource, `oauth-continuation-${CAND_SHA}.env`), oauthReceipt, {
    mode: 0o400,
  });

  const candManifest = makeDigestManifest({
    releaseSha: CAND_SHA,
    baselineSha: PREV_SHA,
    runtimeSha256: tamperRuntimeShaInManifest ? "0".repeat(64) : runtimeSha256,
    registry: tamperManifestRegistry || REGISTRY,
    changedNames: new Set(changedServices),
  });
  if (!omitDigestManifestArtifact) {
    writeFileSync(
      join(artifactsSource, `henukit-release-digest-manifest-${CAND_SHA}.json`),
      `${JSON.stringify(candManifest)}\n`,
      { mode: 0o400 },
    );
  }

  // Inventory helper
  writeExecutable(
    imageInventory,
    `#!/usr/bin/env bash
set -Eeuo pipefail
case "\${1:-}" in
  --check) ;;
  --artifact-images|--load-images)
    printf '%s\\n' ${TEST_IMAGES.map((x) => x.image).join(" ")}
    ;;
  --baseline-images)
    printf '%s\\n' ${TEST_IMAGES.filter((x) => x.role === "baseline").map((x) => x.image).join(" ")}
    ;;
  --conditional-services)
    printf '%s\\n' ${TEST_IMAGES.filter((x) => x.role === "conditional").map((x) => `$'${x.name}\\t${x.image}'`).join(" ")}
    ;;
  --skippable-images) printf 'henukit-getwork-mcp\\n' ;;
  --skippable-services) printf 'getwork-mcp\\thenukit-getwork-mcp\\n' ;;
  *) exit 64 ;;
esac
`,
  );

  // Fake stat (same trusted-root simulation as watch-henukit-actions.test.mjs)
  writeExecutable(
    join(bin, "stat"),
    `#!/usr/bin/env bash
set -Eeuo pipefail
if [[ "\${1:-}" != "-c" ]]; then exec /usr/bin/stat "$@"; fi
format="\${2:-}"; path="\${3:-}"
if [[ "$format" == "%a" ]]; then
  if [[ -d "$path" ]]; then printf '700'
  elif [[ "$path" == "$FAKE_STATE_ROOT/rollback-contracts/"* ]]; then printf '400'
  else printf '600'
  fi
  exit 0
fi
if [[ "$format" == "%u" ]]; then
  if [[ -d "$path" || "$path" == "$FAKE_TRUSTED_INVENTORY" || "$path" == "$FAKE_CURRENT_LINK" ||
        "$path" == "$FAKE_ROLLBACK_ENV_FILE" || "$path" == "$FAKE_RELEASE_ROOT"/* ||
        "$path" == "$FAKE_BACKUP_ROOT"/* || "$path" == "$FAKE_STATE_ROOT/approvals/"* ||
        "$path" == "$FAKE_STATE_ROOT/prepared/"* || "$path" == "$FAKE_STATE_ROOT/last-activated-sha" ||
        "$path" == "$FAKE_MATERIALS_ROOT"/* ]]; then
    printf '0'
  else
    id -u
  fi
  exit 0
fi
exec /usr/bin/stat "$@"
`,
  );

  writeExecutable(join(bin, "flock"), "#!/usr/bin/env bash\nexit 0\n");
  writeExecutable(
    join(bin, "df"),
    "#!/usr/bin/env bash\nprintf 'Filesystem 1024-blocks Used Available Capacity Mounted on\\n/dev/fake 16777216 8388608 8388608 50%% /\\n'\n",
  );
  writeExecutable(
    join(bin, "systemctl"),
    `#!/usr/bin/env bash
set -Eeuo pipefail
if [[ "$1" == "show" ]]; then
  if [[ "$*" == *"henukit-deploy-webhook.service"* && "$*" == *"LoadState"* ]]; then printf 'not-found\\n'
  elif [[ "$*" == *"LoadState"* ]]; then printf 'loaded\\n'
  elif [[ "$*" == *"henukit-materials-webhook.service"* ]]; then printf 'active\\n'
  else printf 'inactive\\n'
  fi
elif [[ "$1" == "is-enabled" ]]; then
  printf 'disabled\\n'
fi
`,
  );
  writeExecutable(
    join(bin, "curl"),
    `#!/usr/bin/env bash
set -Eeuo pipefail
url="\${@: -1}"
if [[ "$FAKE_FAIL_CANDIDATE_HEALTH" == "1" && "$(cat "$FAKE_ACTIVE_FILE")" == "$FAKE_CAND_SHA" ]]; then
  exit 22
fi
if [[ "$url" == *"/quiz/" || "$url" == *"/study-api/healthz" ]]; then
  printf '404'
elif [[ "$url" == *"/api/v1/account/summary" ]]; then
  printf '401'
elif [[ "$url" == *"/api/v1/payment-providers/easypay/notifications" ]]; then
  printf '400'
else
  printf 'ok\\n'
fi
`,
  );
  writeExecutable(
    join(bin, "gh"),
    `#!/usr/bin/env bash
set -Eeuo pipefail
if [[ "$1 $2" == "run list" ]]; then
  printf '456\\t1\\t%s\\tcompleted\\tsuccess\\thttps://github.example/actions/runs/456\\n' "$FAKE_CAND_SHA"
  exit 0
fi
if [[ "$1" == "api" ]]; then
  printf '%s\\n' "$FAKE_CAND_SHA"
  exit 0
fi
[[ "$1 $2" == "run download" ]] || exit 70
printf 'gh %s\\n' "$*" >> "$FAKE_CALL_LOG"
dest=""
name=""
while [[ $# -gt 0 ]]; do
  if [[ "$1" == "--dir" ]]; then dest="$2"; shift 2
  elif [[ "$1" == "--name" ]]; then name="$2"; shift 2
  else shift
  fi
done
if [[ "$name" == "henukit-release-digest-manifest-$FAKE_CAND_SHA" ]]; then
  src="$FAKE_ARTIFACTS_SRC/henukit-release-digest-manifest-$FAKE_CAND_SHA.json"
  [[ -f "$src" ]] || exit 1
  mkdir -p "$dest/$name"
  cp "$src" "$dest/$name/"
elif [[ "$name" == "henukit-runtime-$FAKE_CAND_SHA" ]]; then
  mkdir -p "$dest/$name"
  cp "$FAKE_ARTIFACTS_SRC/henukit-runtime-$FAKE_CAND_SHA.tar.gz" "$dest/$name/"
  cp "$FAKE_ARTIFACTS_SRC/henukit-runtime-$FAKE_CAND_SHA.tar.gz.sha256" "$dest/$name/"
elif [[ "$name" == "henukit-oauth-continuation-gate-$FAKE_CAND_SHA" ]]; then
  mkdir -p "$dest/$name"
  cp "$FAKE_ARTIFACTS_SRC/oauth-continuation-$FAKE_CAND_SHA.env" "$dest/$name/"
else
  exit 1
fi
`,
  );

  writeExecutable(
    join(bin, "docker"),
    `#!/usr/bin/env bash
set -Eeuo pipefail
printf 'docker %s\\n' "$*" >> "$FAKE_CALL_LOG"
if [[ "$1" == "login" ]]; then
  cat >/dev/null
  exit 0
elif [[ "$1" == "pull" ]]; then
  ref="$2"
  if [[ -n "$FAKE_TAMPER_PULLED_DIGEST" && "$ref" == *"$FAKE_TAMPER_PULLED_DIGEST"* ]]; then
    # Record a mismatched RepoDigest under this ref to simulate registry tampering
    printf '%s|TAMPERED\\n' "$ref" >> "$FAKE_LOCAL_IMAGES_FILE"
  else
    printf '%s\\n' "$ref" >> "$FAKE_LOCAL_IMAGES_FILE"
  fi
  exit 0
elif [[ "$1 \${2:-}" == "image inspect" ]]; then
  ref="$3"
  if grep -Fqx "$ref|TAMPERED" "$FAKE_LOCAL_IMAGES_FILE" 2>/dev/null; then
    repo="\${ref%%@*}"
    printf 'linux/amd64\\n%s@sha256:%s\\n' "$repo" "$(printf '0%.0s' {1..64})"
    exit 0
  elif grep -Fqx "$ref" "$FAKE_LOCAL_IMAGES_FILE" 2>/dev/null; then
    printf 'linux/amd64\\n%s\\n' "$ref"
    exit 0
  else
    exit 1
  fi
elif [[ "$1 \${2:-}" == "ps -a" ]]; then
  exit 0
elif [[ "$1" == "ps" && "\${2:-}" == "-q" ]]; then
  awk -F= '{print "ctr-" $1}' "$FAKE_RUNNING_IMAGES_FILE"
  exit 0
elif [[ "$1" == "ps" ]]; then
  # Match real Docker daemon behavior: untagged @sha256: refs print as 12-char IDs.
  awk -F= '{ref=$2; if (ref ~ /@sha256:/) { sub(/.*@sha256:/, "", ref); print substr(ref, 1, 12) } else { print ref }}' "$FAKE_RUNNING_IMAGES_FILE"
  exit 0
elif [[ "$1" == "inspect" && "\${2:-}" == "--format" && "\${3:-}" == "{{.Config.Image}}" ]]; then
  for cid in "\${@:4}"; do
    svc="\${cid#ctr-}"
    awk -F= -v s="$svc" '$1 == s {print $2}' "$FAKE_RUNNING_IMAGES_FILE"
  done
  exit 0
elif [[ "$1" == "compose" ]]; then
  if [[ "$*" == *" up -d --remove-orphans"* ]]; then
    # Rollback compose call: apply the digests file passed on -f
    digests_file=""
    for arg in "$@"; do
      if [[ "$arg" == *"docker-compose.henukit.digests.yml" ]]; then
        digests_file="$arg"
      fi
    done
    if [[ -n "$digests_file" && -f "$digests_file" ]]; then
      python3 - "$digests_file" "$FAKE_RUNNING_IMAGES_FILE" <<'PY'
import re, sys
digests_path, running_path = sys.argv[1:3]
desired = {}
cur = None
with open(digests_path, "r", encoding="utf-8") as fh:
    for line in fh:
        m = re.match(r"^  ([a-z0-9-]+):\\s*$", line)
        if m: cur = m.group(1); continue
        m2 = re.match(r"^    image:\\s*(\\S+)\\s*$", line)
        if m2 and cur: desired[cur] = m2.group(1)
with open(running_path, "w", encoding="utf-8") as out:
    for svc in sorted(desired.keys()):
        out.write(f"{svc}={desired[svc]}\\n")
PY
    fi
    printf '%s\\n' "$RELEASE_SHA" > "$FAKE_ACTIVE_FILE"
  fi
  exit 0
elif [[ "$1" == "inspect" ]]; then
  printf 'healthy\\n'
  exit 0
elif [[ "$1" == "exec" ]]; then
  if [[ "$*" == *"pg_dump"* ]]; then printf 'PGDMP-fixture\\n'
  elif [[ "$*" == *"SHOW server_version"* ]]; then printf '16.4\\n'
  elif [[ "$*" == *"to_regclass"* ]]; then printf 't\\n'
  elif [[ "$*" == *"SELECT (SELECT count(*) FROM users)"* ]]; then printf '1,1,1\\n'
  elif [[ "$*" == *"account_portfolio_accounts"* ]]; then printf '1,1,1,1,1,1,1,1,1,1\\n'
  elif [[ "$*" == *"datname = 'account_portfolio'"* ]]; then printf '1\\n'
  fi
  exit 0
fi
`,
  );

  return {
    root,
    staging,
    releases,
    state,
    log,
    restartedLog,
    runningImagesFile,
    prevManifest,
    candManifest,
    env: {
      ...process.env,
      PATH: `${bin}:${process.env.PATH}`,
      HENUKIT_ENV_FILE: envFile,
      HENUKIT_ROLLBACK_ENV_FILE: rollbackEnvFile,
      GH_TOKEN_FILE: tokenFile,
      HENUKIT_STAGING_ROOT: staging,
      HENUKIT_RELEASE_ROOT: releases,
      HENUKIT_BACKUP_ROOT: backups,
      HENUKIT_STATE_ROOT: state,
      HENUKIT_MATERIALS_ROOT: materialsRoot,
      HENUKIT_MATERIALS_RUNTIME_PREFIX: materialsRuntimePrefix,
      HENUKIT_CURRENT_LINK: currentLink,
      HENUKIT_COMPAT_CURRENT_LINK: compatLink,
      HENUKIT_SOURCE_DEPLOY_LOCK: sourceLock,
      HENUKIT_SOURCE_DEPLOY_CONFIG: sourceConfig,
      HENUKIT_IMAGE_INVENTORY: imageInventory,
      HENUKIT_ACCOUNT_OPERATOR_ROLE_CODE: "operations-operator",
      HENUKIT_ACTIVE_RELEASE_ATTEMPTS: "2",
      HENUKIT_SKIP_OPTIONAL_IMAGES: "henukit-getwork-mcp",
      HENUKIT_ARTIFACT_DELIVERY_MODE: deliveryMode,
      HENUKIT_ACR_REGISTRY: REGISTRY,
      HENUKIT_ACR_NAMESPACE: NAMESPACE,
      HENUKIT_ACR_AUTH_FILE: acrAuthFile,
      HENUKIT_IMAGE_PULL_JOBS: "4",
      FAKE_CALL_LOG: log,
      FAKE_ACTIVE_FILE: activeFile,
      FAKE_RESTARTED_LOG: restartedLog,
      FAKE_LOCAL_IMAGES_FILE: localImagesFile,
      FAKE_RUNNING_IMAGES_FILE: runningImagesFile,
      FAKE_ARTIFACTS_SRC: artifactsSource,
      FAKE_CAND_SHA: CAND_SHA,
      FAKE_STATE_ROOT: state,
      FAKE_RELEASE_ROOT: releases,
      FAKE_BACKUP_ROOT: backups,
      FAKE_MATERIALS_ROOT: materialsRoot,
      FAKE_CURRENT_LINK: currentLink,
      FAKE_ROLLBACK_ENV_FILE: rollbackEnvFile,
      FAKE_TRUSTED_INVENTORY: imageInventory,
      FAKE_TAMPER_PULLED_DIGEST: tamperPulledDigestFor,
      FAKE_FAIL_CANDIDATE_HEALTH: failCandidateHealth ? "1" : "0",
    },
    cleanup() {
      rmSync(root, { recursive: true, force: true });
    },
  };
}

test("ACR digest fast lane pulls only the 1 changed image, keeps 13 unchanged services at 0 restarts, and never uses docker load", () => {
  const setup = setupAcrFixture({ changedServices: ["portal"] });
  try {
    const res = spawnSync(watcherScript, ["--once"], {
      encoding: "utf8",
      env: setup.env,
    });
    assert.equal(res.status, 0, res.stderr);
    assert.match(res.stdout, /staged GitHub-trusted ACR digest manifest/);
    assert.match(res.stdout, /activated and deterministic smoke checks passed/);

    const calls = readFileSync(setup.log, "utf8");
    const ghDownloads = calls.split("\n").filter((line) => line.startsWith("gh run download "));
    assert.equal(
      ghDownloads.length,
      3,
      `expected only 3 lightweight GitHub downloads (digest manifest, runtime, oauth receipt), got:\n${ghDownloads.join("\n")}`,
    );
    assert.doesNotMatch(calls, /docker load/, "ACR digest lane must never run docker load");

    const dockerPulls = calls.split("\n").filter((line) => line.startsWith("docker pull "));
    assert.equal(
      dockerPulls.length,
      1,
      `expected exactly 1 docker pull for changed portal image, got:\n${dockerPulls.join("\n")}`,
    );
    assert.equal(
      dockerPulls[0],
      `docker pull ${setup.candManifest.services.portal.image_ref}`,
    );

    const restarted = readFileSync(setup.restartedLog, "utf8").trim();
    assert.equal(
      restarted,
      "portal",
      "only changed service (portal) should restart; all 13 unchanged services must have 0 restarts",
    );

    const inventory = readFileSync(join(setup.staging, CAND_SHA, "ARTIFACT_INVENTORY"), "utf8");
    assert.match(inventory, /^format=henukit-artifact-inventory-v2-digest$/m);
    assert.match(inventory, /henukit-getwork-mcp\tskipped \(not enabled on target host\)/);
    assert.equal(existsSync(join(setup.releases, CAND_SHA, "release-digest-manifest.json")), true);
    assert.equal(existsSync(join(setup.releases, CAND_SHA, "docker-compose.henukit.digests.yml")), true);
  } finally {
    setup.cleanup();
  }
});

test("ACR RepoDigest mismatch fails closed before activating or touching running containers", () => {
  const setup = setupAcrFixture({
    changedServices: ["portal"],
    tamperPulledDigestFor: "henukit-portal",
  });
  try {
    const beforeRunning = readFileSync(setup.runningImagesFile, "utf8");
    const res = spawnSync(watcherScript, ["--once"], {
      encoding: "utf8",
      env: setup.env,
    });
    assert.notEqual(res.status, 0);
    assert.match(res.stderr, /SECURITY: ACR RepoDigest mismatch for henukit-portal/);
    const calls = readFileSync(setup.log, "utf8");
    assert.doesNotMatch(calls, /^deploy /m, "tampered image must never invoke deploy-henukit-artifact.sh");
    assert.equal(readFileSync(setup.runningImagesFile, "utf8"), beforeRunning);
  } finally {
    setup.cleanup();
  }
});

test("manifest with mismatched registry or runtime SHA-256 fails closed before backup or approval", () => {
  const badReg = setupAcrFixture({ tamperManifestRegistry: "evil.registry.invalid" });
  try {
    const res = spawnSync(watcherScript, ["--once"], { encoding: "utf8", env: badReg.env });
    assert.notEqual(res.status, 0);
    assert.match(res.stderr, /release digest manifest failed validation/);
    assert.doesNotMatch(readFileSync(badReg.log, "utf8"), /docker pull|deploy /);
  } finally {
    badReg.cleanup();
  }

  const badRuntime = setupAcrFixture({ tamperRuntimeShaInManifest: true });
  try {
    const res = spawnSync(watcherScript, ["--once"], { encoding: "utf8", env: badRuntime.env });
    assert.notEqual(res.status, 0);
    assert.match(res.stderr, /release digest manifest failed validation/);
    assert.doesNotMatch(readFileSync(badRuntime.log, "utf8"), /docker pull|deploy /);
  } finally {
    badRuntime.cleanup();
  }
});

test("failed ACR candidate rolls back cleanly using previous release's preserved digest Compose override", () => {
  const setup = setupAcrFixture({
    changedServices: ["portal"],
    failCandidateHealth: true,
  });
  try {
    const res = spawnSync(watcherScript, ["--once"], {
      encoding: "utf8",
      env: setup.env,
    });
    assert.notEqual(res.status, 0);
    assert.match(res.stderr, new RegExp(`rolled back to ${PREV_SHA}`));

    const calls = readFileSync(setup.log, "utf8");
    assert.match(
      calls,
      new RegExp(
        `docker compose .* -f .*/${PREV_SHA}/docker-compose\\.henukit\\.release\\.yml -f .*/${PREV_SHA}/docker-compose\\.henukit\\.digests\\.yml up -d --remove-orphans`,
      ),
      "rollback must pass previous release's preserved docker-compose.henukit.digests.yml",
    );
    const runningAfter = readFileSync(setup.runningImagesFile, "utf8");
    assert.match(
      runningAfter,
      new RegExp(`^portal=${setup.prevManifest.services.portal.image_ref.replaceAll(".", "\\.")}$`, "m"),
      "portal must be restored to previous release's exact @sha256: digest",
    );
  } finally {
    setup.cleanup();
  }
});

test("strict acr-digest mode fails closed when GitHub Actions run has no Release Digest Manifest", () => {
  const setup = setupAcrFixture({ omitDigestManifestArtifact: true, deliveryMode: "acr-digest" });
  try {
    const res = spawnSync(watcherScript, ["--once"], { encoding: "utf8", env: setup.env });
    assert.notEqual(res.status, 0);
    assert.match(res.stderr, /no trusted henukit-release-digest-manifest-.* and acr-digest mode is fail-closed/);
  } finally {
    setup.cleanup();
  }
});
