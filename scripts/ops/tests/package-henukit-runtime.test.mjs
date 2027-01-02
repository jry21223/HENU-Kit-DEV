import assert from "node:assert/strict";
import { execFileSync, spawnSync } from "node:child_process";
import { appendFileSync, chmodSync, copyFileSync, existsSync, mkdtempSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

const packagerSource = fileURLToPath(
  new URL("../package-henukit-runtime.sh", import.meta.url),
);
const repoRoot = fileURLToPath(new URL("../../../", import.meta.url));

function runRuntimePackager(command, args, options) {
  try {
    return execFileSync(command, args, options);
  } catch (error) {
    error.message += `\nstatus: ${error.status}\nsignal: ${error.signal}\nstdout:\n${error.stdout?.toString() ?? ""}\nstderr:\n${error.stderr?.toString() ?? ""}`;
    throw error;
  }
}

test("runtime packager failures retain the command and exit status without output", () => {
  assert.throws(
    () => runRuntimePackager(process.execPath, ["-e", "process.exit(91)"], { stdio: "pipe" }),
    (error) => {
      assert.equal(error.status, 91);
      assert.match(error.message, /Command failed:/);
      assert.match(error.message, /process\.exit\(91\)/);
      assert.match(error.message, /status: 91/);
      return true;
    },
  );
});

test("runtime packager failures identify signal termination without output", () => {
  assert.throws(
    () => runRuntimePackager(process.execPath, ["-e", "process.kill(process.pid, 'SIGTERM')"], { stdio: "pipe" }),
    (error) => {
      assert.equal(error.status, null);
      assert.equal(error.signal, "SIGTERM");
      assert.match(error.message, /signal: SIGTERM/);
      return true;
    },
  );
});

test("runtime packager failures retain captured output and launch errors", () => {
  assert.throws(
    () => runRuntimePackager(process.execPath, ["-e", "console.log('packager stdout'); console.error('packager stderr'); process.exit(23)"], { stdio: "pipe" }),
    (error) => {
      assert.equal(error.status, 23);
      assert.match(error.message, /stdout:\npackager stdout\n/);
      assert.match(error.message, /stderr:\npackager stderr\n/);
      return true;
    },
  );
  assert.throws(
    () => runRuntimePackager(join(tmpdir(), "missing-henukit-packager", "packager"), [], { stdio: "pipe" }),
    (error) => {
      assert.equal(error.code, "ENOENT");
      assert.match(error.message, /ENOENT/);
      return true;
    },
  );
});

function createCleanSourceCheckout() {
  const root = mkdtempSync(join(tmpdir(), "henukit-runtime-source-"));
  const checkout = join(root, "checkout");
  execFileSync("git", ["worktree", "add", "--detach", checkout, "HEAD"], {
    cwd: repoRoot,
    stdio: "pipe",
  });
  const diff = execFileSync("git", ["diff", "--binary", "HEAD"], {
    cwd: repoRoot,
    encoding: "buffer",
    maxBuffer: 20 * 1024 * 1024,
  });
  if (diff.byteLength > 0) {
    const applied = spawnSync("git", ["apply", "--index", "--binary"], {
      cwd: checkout,
      input: diff,
      encoding: "utf8",
    });
    assert.equal(applied.status, 0, applied.stderr);
  }
  // A staged addition is already in the patch. Only copy helpers still absent
  // after applying it, so untracked and staged working trees both work.
  const newHelpers = [
    "scripts/ops/deploy-henukit-practice-scoped.py",
    "scripts/ops/deploy-henukit-portal-successor.py",
    "scripts/ops/deploy-henukit-account-membership.py",
    "scripts/ops/deploy-henukit-stack-transition.py",
    "scripts/ops/henukit-notice-url-transaction.py",
    "scripts/ops/henukit-preserve-existing.py",
  ].filter((path) => existsSync(join(repoRoot, path)) && !existsSync(join(checkout, path)));
  for (const helper of newHelpers) {
    copyFileSync(join(repoRoot, helper), join(checkout, helper));
    execFileSync("git", ["add", helper], { cwd: checkout });
  }
  if (diff.byteLength > 0 || newHelpers.length > 0) {
    execFileSync(
      "git",
      [
        "-c",
        "user.name=HENU Kit Test",
        "-c",
        "user.email=test@henukit.invalid",
        "commit",
        "-m",
        "test source snapshot",
      ],
      { cwd: checkout, stdio: "pipe" },
    );
  }
  const releaseSha = execFileSync("git", ["rev-parse", "HEAD"], {
    cwd: checkout,
    encoding: "utf8",
  }).trim();
  const sourceTree = execFileSync("git", ["rev-parse", "HEAD^{tree}"], {
    cwd: checkout,
    encoding: "utf8",
  }).trim();
  return {
    checkout,
    releaseSha,
    sourceTree,
    cleanup() {
      execFileSync("git", ["worktree", "remove", "--force", checkout], {
        cwd: repoRoot,
        stdio: "pipe",
      });
    },
  };
}

test("the materials mount stays an explicit bind when runtime packaging disables interpolation", () => {
  const compose = readFileSync(join(repoRoot, "docker-compose.henukit.yml"), "utf8");
  assert.match(
    compose,
    /- type: bind\n\s+source: \$\{HENUKIT_MATERIALS_PUBLIC_ROOT:-\/opt\/henukit-materials\/public\}\n\s+target: \/srv\/materials\n\s+read_only: true/,
  );
});

test("Portal remains independently startable without the management profile", () => {
  const rendered = execFileSync(
    "docker",
    [
      "compose", "-f", "docker-compose.henukit.yml", "config", "--format", "json",
      "--no-interpolate", "--no-path-resolution",
    ],
    { cwd: repoRoot, encoding: "utf8", env: composeEnv },
  );
  const { services } = JSON.parse(rendered);
  assert.deepEqual(services.console.profiles, ["management"]);
  assert.deepEqual(services["console-gateway"].profiles, ["management"]);
  assert.equal(services.portal.depends_on.console, undefined);
  assert.equal(services.portal.depends_on["console-gateway"], undefined);
  assert.equal(services.nginx.depends_on.console, undefined);
  assert.equal(services.nginx.depends_on["console-gateway"], undefined);
});

const composeEnv = {
  PATH: process.env.PATH,
  HOME: process.env.HOME,
  COMPOSE_DISABLE_ENV_FILE: "1",
};

function productionContract() {
  const rendered = execFileSync(
    "bash",
    [
      "--noprofile", "--norc", "-euo", "pipefail", "-c",
      `docker compose -f docker-compose.henukit.yml -f docker-compose.henukit.prebuilt.yml \
        config --format json --no-interpolate --no-path-resolution \
        | jq 'del(.services[] | select(((.profiles // []) | length) > 0))' \
        | docker compose -f - config --format json --no-interpolate --no-path-resolution`,
    ],
    { cwd: repoRoot, encoding: "utf8", env: composeEnv },
  );
  return JSON.parse(rendered);
}

function serviceEnvironment({ environment: rawEnvironment = {} }) {
  return Array.isArray(rawEnvironment)
    ? Object.fromEntries(rawEnvironment.map(line => {
      const index = line.indexOf("=");
      return index < 0 ? [line, null] : [line.slice(0, index), line.slice(index + 1)];
    }))
    : rawEnvironment;
}

test("release environment checks retain unassigned keys and complete expressions", () => {
  const environment = serviceEnvironment({ environment: ["UNASSIGNED", "EMPTY=", "EXPRESSION=a=b"] });
  assert.deepEqual(environment, { UNASSIGNED: null, EMPTY: "", EXPRESSION: "a=b" });
});

test("only the Portal Gateway receives the default-off Library submission companion switch", () => {
  const contract = productionContract();
  const { services } = contract;
  const key = "PORTAL_LIBRARY_COMPANION_ENABLED";
  const bindings = Object.entries(services)
    .map(([name, service]) => [name, serviceEnvironment(service)[key]])
    .filter(([, value]) => value !== undefined);
  assert.deepEqual(bindings, [["portal-gateway", "${PORTAL_LIBRARY_COMPANION_ENABLED:-0}"]]);
  // Re-render the whole release with synthetic inputs. A second consumer,
  // even under a different environment key, must fail the comparison.
  const input = JSON.stringify(contract);
  const required = Object.fromEntries(
    Array.from(input.matchAll(/\$\{([A-Z_0-9]+):?\?/g), ([, name]) => [name, "test-required-value"]),
  );
  for (const publicReadOnly of ["0", "1"]) {
    let baseline;
    for (const value of [undefined, "", "0", "1"]) {
      const env = {
        ...composeEnv,
        ...required,
        RELEASE_SHA: "a".repeat(40),
        LIBRARY_MCP_PUBLIC_READONLY: publicReadOnly,
      };
      if (value !== undefined) env[key] = value;
      const rendered = execFileSync(
        "docker",
        ["compose", "-p", "test", "-f", "-", "config", "--format", "json", "--no-path-resolution"],
        { cwd: repoRoot, encoding: "utf8", input, env },
      );
      const runtime = JSON.parse(rendered);
      const gateway = runtime.services["portal-gateway"].environment;
      const reader = runtime.services["library-mcp"].environment;
      assert.equal(gateway[key], value || "0");
      assert.equal(reader.LIBRARY_MCP_PUBLIC_READONLY, publicReadOnly);
      assert.equal(reader.LIBRARY_MCP_SUBMISSIONS_ENABLED, undefined);
      delete gateway[key];
      baseline ??= runtime;
      assert.deepEqual(runtime, baseline);
    }
  }
});

test("the no-interpolate production contract removes every profiled crawler service", () => {
  const contract = productionContract();
  assert.equal(contract.services["getwork-mcp"], undefined);
  assert.equal(contract.services["getwork-mcp-relay"], undefined);
  assert.equal(contract.services["career-opportunities"].depends_on["getwork-mcp-relay"], undefined);
  assert.equal(contract.services["career-opportunities"].depends_on["getwork-mcp"], undefined);
  const environment = serviceEnvironment(contract.services["career-opportunities"]);
  assert.equal(environment.CAREER_GETWORK_ENABLED, "${CAREER_GETWORK_ENABLED:-0}");
});

test("the no-interpolate production contract retains baseline Console services while keeping student entry decoupled", () => {
  const contract = productionContract();
  for (const baselineService of [
    "console",
    "console-gateway",
    "platform-core",
    "platform-mail-worker",
    "platform-smtp-provider",
    "portal",
    "portal-summary",
    "portal-api",
    "portal-gateway",
    "nginx",
  ]) {
    assert.ok(contract.services[baselineService], `production release contract must retain baseline service ${baselineService}`);
    assert.equal(contract.services[baselineService].profiles, undefined, `${baselineService} must not stay profiled in release contract`);
  }
  assert.equal(contract.services.nginx.depends_on.console, undefined);
  assert.equal(contract.services.nginx.depends_on["console-gateway"], undefined);
  assert.equal(contract.services.portal.depends_on.console, undefined);
  assert.equal(contract.services.portal.depends_on["console-gateway"], undefined);
  assert.deepEqual(Object.keys(contract.services["portal-gateway"].depends_on).sort(), [
    "platform-core",
    "redis",
  ]);
});

test("runtime binaries omit VCS metadata so unchanged materials remain rollback-compatible", () => {
  const source = readFileSync(packagerSource, "utf8");
  const buildLines = source.split("\n").filter((line) => line.trim().startsWith("go build "));
  assert.equal(buildLines.length, 5);
  for (const line of buildLines) {
    assert.match(line, /go build -buildvcs=false -trimpath /);
  }
});

test("runtime packaging fixes Git archive modes for root-trusted deployment assets", () => {
  const source = readFileSync(packagerSource, "utf8");
  assert.match(
    source,
    /git -C "\$repo_root" -c tar\.umask=0022 archive --format=tar "\$release_sha"/,
  );
});

test("runtime packaging rejects a receipt when tracked source changes", () => {
  const source = createCleanSourceCheckout();
  const { checkout, releaseSha, sourceTree } = source;
  const outputDirectory = mkdtempSync(join(tmpdir(), "henukit-runtime-dirty-"));
  const oauthGateReceipt = join(outputDirectory, "oauth-continuation.env");
  writeFileSync(
    oauthGateReceipt,
    `format=henukit-oauth-continuation-gate-v1\nrelease_sha=${releaseSha}\nsource_tree=${sourceTree}\nresult=pass\n`,
  );
  writeFileSync(join(checkout, "package.json"), '{"private":false}\n');
  try {
    const result = spawnSync(
      join(checkout, "scripts", "ops", "package-henukit-runtime.sh"),
      [
        "--sha",
        releaseSha,
        "--output-dir",
        outputDirectory,
        "--oauth-gate-receipt",
        oauthGateReceipt,
      ],
      { cwd: checkout, encoding: "utf8" },
    );
    assert.notEqual(result.status, 0);
    assert.match(result.stderr, /tracked files do not match requested SHA/);
  } finally {
    source.cleanup();
  }
});

test("the shared runtime packager produces the same fixed-SHA operator payload for local and Actions builds", () => {
  const source = createCleanSourceCheckout();
  const { checkout } = source;
  const packager = join(checkout, "scripts", "ops", "package-henukit-runtime.sh");
  const ignoredInjection = "services/deploy-webhook/injected.go";
  appendFileSync(join(checkout, ".gitignore"), `\n/${ignoredInjection}\n`);
  execFileSync("git", ["add", ".gitignore"], { cwd: checkout });
  execFileSync(
    "git",
    [
      "-c",
      "user.name=HENU Kit Test",
      "-c",
      "user.email=test@henukit.invalid",
      "commit",
      "-m",
      "ignore injected source fixture",
    ],
    { cwd: checkout, stdio: "pipe" },
  );
  const releaseSha = execFileSync("git", ["rev-parse", "HEAD"], {
    cwd: checkout,
    encoding: "utf8",
  }).trim();
  const sourceTree = execFileSync("git", ["rev-parse", "HEAD^{tree}"], {
    cwd: checkout,
    encoding: "utf8",
  }).trim();
  writeFileSync(
    join(checkout, ignoredInjection),
    "package main\n\nfunc init() { panic(\"ignored source injection\") }\n",
  );
  const supportDirectory = mkdtempSync(join(tmpdir(), "henukit-runtime-package-"));
  const outputDirectory = join(checkout, "release");
  const binDirectory = join(supportDirectory, "bin");
  const runtimeArchive = join(outputDirectory, `henukit-runtime-${releaseSha}.tar.gz`);
  const receiptDirectory = join(checkout, "release-gates");
  const oauthGateReceipt = join(receiptDirectory, "oauth-continuation.env");
  mkdirSync(outputDirectory);
  mkdirSync(binDirectory);
  mkdirSync(receiptDirectory);
  writeFileSync(
    oauthGateReceipt,
    `format=henukit-oauth-continuation-gate-v1\nrelease_sha=${releaseSha}\nsource_tree=${sourceTree}\nresult=pass\n`,
  );
  const docker = join(binDirectory, "docker");
  writeFileSync(
    docker,
    "#!/usr/bin/env bash\nset -Eeuo pipefail\nif [[ \"$1\" == \"compose\" ]]; then if [[ \" $* \" == *\" -f - \"* ]]; then cat >/dev/null; fi; printf '{\"services\":{\"portal\":{\"image\":\"henukit-portal:test\"}}}\\n'; exit 0; fi\n[[ \"$1\" == \"run\" ]]\noutput=\nhost_output=\nsource_root=\nwhile [[ $# -gt 0 ]]; do\n  if [[ \"$1\" == \"--volume\" && \"$2\" == *\":/out\" ]]; then output=\"${2%:/out}\"; fi\n  if [[ \"$1\" == \"--volume\" && \"$2\" == *\":/host-out\" ]]; then host_output=\"${2%:/host-out}\"; fi\n  if [[ \"$1\" == \"--volume\" && \"$2\" == *\":/src:ro\" ]]; then source_root=\"${2%:/src:ro}\"; fi\n  shift\ndone\n[[ -n \"$output\" && -n \"$host_output\" && -n \"$source_root\" ]]\nif [[ -e \"$source_root/services/deploy-webhook/injected.go\" ]]; then printf 'ignored source injection reached Docker\\n' >&2; exit 91; fi\nfor name in henukit-deploy-webhook materials-oss-canary materials-oss-release library-activate-public-release; do printf '#!/bin/sh\\nexit 0\\n' > \"$output/$name\"; chmod 0755 \"$output/$name\"; done\nprintf '#!/bin/sh\\nexit 0\\n' > \"$host_output/food-sanitize-post-image\"\nchmod 0755 \"$host_output/food-sanitize-post-image\"\n",
    { mode: 0o755 },
  );
  chmodSync(docker, 0o755);

  try {
    runRuntimePackager(packager, [
      "--sha", releaseSha,
      "--output-dir", outputDirectory,
      "--oauth-gate-receipt", oauthGateReceipt,
    ], {
      cwd: checkout,
      env: {
        ...process.env,
        PATH: `${binDirectory}:${process.env.PATH}`,
        GIT_CONFIG_COUNT: "1",
        GIT_CONFIG_KEY_0: "tar.umask",
        GIT_CONFIG_VALUE_0: "0002",
      },
      encoding: "utf8",
    });

  assert.equal(existsSync(runtimeArchive), true);
  assert.equal(existsSync(`${runtimeArchive}.sha256`), true);
  const files = execFileSync("tar", ["-tzf", runtimeArchive], { encoding: "utf8" });
  for (const file of [
    "./RELEASE_SHA",
    "./bin/deploy-henukit-artifact.sh",
    "./bin/henukit-preserve-existing.py",
    "./bin/deploy-henukit-food-scoped.py",
    "./bin/deploy-henukit-practice-scoped.py",
    "./bin/deploy-henukit-portal-successor.py",
    "./bin/deploy-henukit-account-membership.py",
    "./bin/deploy-henukit-stack-transition.py",
    "./bin/henukit-notice-url-transaction.py",
    "./migrations/quizcraft/000001_quizcraft_content.up.sql",
    "./migrations/quizcraft/000001_quizcraft_content.down.sql",
    "./bin/watch-henukit-actions.sh",
    "./bin/auto-deploy-henukit-actions.sh",
    "./infra/systemd/henukit-actions-auto-deploy.service",
    "./infra/systemd/henukit-actions-webhook-receiver.service",
    "./infra/systemd/henukit-actions-webhook.path",
    "./infra/systemd/henukit-actions-webhook.service",
    "./bin/adopt-henukit-degraded-baseline.sh",
    "./bin/rotate-henukit-release-signers.sh",
    "./bin/henukit-release-images.sh",
    "./bin/verify-henukit-local-release.sh",
    "./bin/food-sanitize-post-image",
    "./bin/import-legacy-portal-food-images.mjs",
    "./bin/provision-qq-binding-client.sh",
    "./docker-compose.henukit.release.yml",
    "./getwork-node-deploy/install_node.sh",
    "./getwork-node-deploy/install_production_tunnel_account.sh",
    "./getwork-node-deploy/verify_node.py",
    "./release-gates/account-production-boundary.env",
    "./release-gates/oauth-continuation.env",
    "./materials-runtime/install.sh",
    "./materials-runtime/SHA256SUMS",
    "./materials-runtime/bin/henukit-deploy-webhook",
    "./materials-runtime/bin/materials-oss-canary",
    "./materials-runtime/bin/materials-oss-release",
    "./materials-runtime/bin/library-activate-public-release",
    "./materials-runtime/libexec/henukit-materials-control",
    "./materials-runtime/libexec/resync-henukit-materials.mjs",
    "./materials-runtime/libexec/henukit-materials-activate",
    "./materials-runtime/libexec/activate-henukit-materials.mjs",
    "./materials-runtime/systemd/henukit-materials-webhook.service",
    "./materials-runtime/systemd/henukit-materials-webhook.path",
    "./materials-runtime/systemd/henukit-materials-runner.service",
  ]) {
    assert.match(files, new RegExp(`^${file.replaceAll(".", "\\.").replaceAll("/", "\\/")}$`, "m"));
  }
  const getworkInstallerMode = execFileSync(
    "tar",
    ["-tvzf", runtimeArchive, "./getwork-node-deploy/install_node.sh"],
    { encoding: "utf8" },
  )
    .trim()
    .split(/\s+/)[0];
  assert.equal(
    getworkInstallerMode,
    "-rwxr-xr-x",
    "the root installer must not inherit Git archive's group-writable default",
  );
  const qqProvisionerPath = "./bin/provision-qq-binding-client.sh";
  const qqProvisionerSource = execFileSync(
    "git",
    ["show", `${releaseSha}:services/platform-core/scripts/provision-qq-binding-client.sh`],
    { cwd: checkout, encoding: "buffer" },
  );
  const packagedQqProvisioner = execFileSync(
    "tar",
    ["-xOzf", runtimeArchive, qqProvisionerPath],
    { encoding: "buffer" },
  );
  assert.deepEqual(packagedQqProvisioner, qqProvisionerSource);
  const qqProvisionerMode = execFileSync(
    "tar",
    ["-tvzf", runtimeArchive, qqProvisionerPath],
    { encoding: "utf8" },
  )
    .trim()
    .split(/\s+/)[0];
  assert.equal(qqProvisionerMode, "-r-xr-xr-x");
  assert.doesNotMatch(files, /convert-henukit-slides|import-henukit-materials|migrations\/study/);
  const materialsChecksums = execFileSync(
    "tar",
    ["-xOzf", runtimeArchive, "./materials-runtime/SHA256SUMS"],
    { encoding: "utf8" },
  );
  for (const path of [
    "bin/henukit-deploy-webhook",
    "bin/materials-oss-release",
    "install.sh",
  ]) {
    assert.match(materialsChecksums, new RegExp(`^[0-9a-f]{64}  ${path.replaceAll(".", "\\.")}$`, "m"));
  }
  const materialsInstaller = execFileSync(
    "tar",
    ["-xOzf", runtimeArchive, "./materials-runtime/install.sh"],
    { encoding: "utf8" },
  );
  assert.match(materialsInstaller, /retire_root_file "\/usr\/local\/libexec\/henukit\/import-henukit-materials\.mjs" "Study importer"/);
  assert.match(materialsInstaller, /retire_root_file "\/etc\/henukit-deploy\/materials-postgresql\.conf" "Study PostgreSQL credential" "600"/);
  assert.doesNotMatch(materialsInstaller, /pg_dump|pg_restore|migrations\/study/);
  assert.equal(
    execFileSync("tar", ["-xOzf", runtimeArchive, "./RELEASE_SHA"], { encoding: "utf8" }).trim(),
    releaseSha,
  );
  } finally {
    source.cleanup();
  }
});
