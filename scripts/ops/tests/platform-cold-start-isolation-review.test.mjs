import assert from "node:assert/strict";
import { execFileSync, spawnSync } from "node:child_process";
import { existsSync, readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

const repoRoot = join(dirname(fileURLToPath(import.meta.url)), "../../..");
const composeEnv = {
  PATH: process.env.PATH,
  HOME: process.env.HOME,
  COMPOSE_DISABLE_ENV_FILE: "1",
};

function renderComposeJson(files) {
  const args = ["compose"];
  for (const file of files) {
    args.push("-f", file);
  }
  args.push("config", "--format", "json", "--no-interpolate", "--no-path-resolution");
  return JSON.parse(execFileSync("docker", args, { cwd: repoRoot, encoding: "utf8", env: composeEnv }));
}

function renderReleaseComposeJson() {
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
    ? Object.fromEntries(rawEnvironment.map((line) => {
      const index = line.indexOf("=");
      return index < 0 ? [line, null] : [line.slice(0, index), line.slice(index + 1)];
    }))
    : rawEnvironment;
}

function readRepoFileOrGit(relativePath) {
  const fullPath = join(repoRoot, relativePath);
  if (existsSync(fullPath)) {
    return readFileSync(fullPath, "utf8");
  }
  return execFileSync("git", ["show", `HEAD:${relativePath}`], { cwd: repoRoot, encoding: "utf8" });
}

test("#749 base orchestration isolates student cold-start and preserves external observation when Console is absent", () => {
  const { services } = renderComposeJson(["docker-compose.henukit.yml"]);

  assert.deepEqual(services.console.profiles, ["management"]);
  assert.deepEqual(services["console-gateway"].profiles, ["management"]);
  assert.equal(services["portal-summary"].profiles, undefined, "portal-summary must remain active when Console is stopped");

  assert.deepEqual(Object.keys(services.nginx.depends_on).sort(), ["portal", "portal-gateway"]);
  assert.deepEqual(Object.keys(services.portal.depends_on).sort(), ["portal-gateway"]);
  assert.deepEqual(Object.keys(services["portal-gateway"].depends_on).sort(), ["platform-core", "redis"]);
  assert.equal(services["portal-gateway"].depends_on.redis.condition, "service_healthy");
  assert.equal(services["portal-gateway"].depends_on["platform-core"].condition, "service_started");

  assert.equal(services.quizcraft.depends_on, undefined, "QuizCraft must not depend on Docker postgres/redis during host-bridge transition");
  assert.deepEqual(services.quizcraft.extra_hosts, ["host.docker.internal:host-gateway"]);
});

test("#749 release orchestration retains every baseline service, strips crawlers, and keeps student startup decoupled", () => {
  const { services } = renderReleaseComposeJson();
  const baselineServices = execFileSync(
    join(repoRoot, "scripts/ops/henukit-release-images.sh"),
    ["--records"],
    { cwd: repoRoot, encoding: "utf8" },
  )
    .trim()
    .split("\n")
    .map((line) => line.split("\t"))
    .filter(([, , , role]) => role === "baseline")
    .map(([, , service]) => service);

  assert.ok(baselineServices.includes("console"));
  assert.ok(baselineServices.includes("console-gateway"));
  for (const service of baselineServices) {
    assert.ok(services[service], `release Compose must retain baseline service ${service}`);
    assert.equal(services[service].profiles, undefined, `baseline service ${service} must not stay profiled in release Compose`);
  }

  assert.equal(services["getwork-mcp"], undefined);
  assert.equal(services["getwork-mcp-relay"], undefined);
  assert.deepEqual(Object.keys(services.nginx.depends_on).sort(), ["portal", "portal-gateway"]);
  assert.deepEqual(Object.keys(services.portal.depends_on).sort(), ["portal-gateway"]);
  assert.deepEqual(Object.keys(services["portal-gateway"].depends_on).sort(), ["platform-core", "redis"]);

  const careerEnv = serviceEnvironment(services["career-opportunities"]);
  assert.equal(careerEnv.CAREER_GETWORK_ENABLED, "${CAREER_GETWORK_ENABLED:-0}");
  assert.equal(careerEnv.CAREER_REQUIRE_AI, "1");
  assert.equal(services["career-opportunities"].depends_on["getwork-mcp"], undefined);
  assert.equal(services["career-opportunities"].depends_on["getwork-mcp-relay"], undefined);
});

test("#749 full release contract still rejects unqualified candidates missing mandatory secrets", () => {
  const raw = JSON.stringify(renderReleaseComposeJson());
  const required = Object.fromEntries(
    Array.from(raw.matchAll(/\$\{([A-Z0-9_]+):?\?/g), ([, name]) => [name, "synthetic-required-value"]),
  );

  // Full candidate with all mandatory values renders cleanly with Console intact.
  const full = execFileSync(
    "docker",
    ["compose", "-p", "review749", "-f", "-", "config", "--format", "json", "--no-path-resolution"],
    { cwd: repoRoot, encoding: "utf8", input: raw, env: { ...composeEnv, ...required, RELEASE_SHA: "a".repeat(40) } },
  );
  const fullServices = JSON.parse(full).services;
  assert.ok(fullServices.console && fullServices["console-gateway"] && fullServices["portal-gateway"]);

  for (const criticalSecret of [
    "PLATFORM_CLIENT_SECRET",
    "CONSOLE_PLATFORM_CLIENT_SECRET",
    "ACCOUNT_PORTFOLIO_POINT_CURSOR_KEY",
    "QUIZCRAFT_V2_DATABASE_URL",
    "CAREER_AI_API_KEY",
  ]) {
    const env = { ...composeEnv, ...required, RELEASE_SHA: "a".repeat(40), [criticalSecret]: "" };
    const result = spawnSync(
      "docker",
      ["compose", "-p", "review749", "-f", "-", "config", "--quiet"],
      { cwd: repoRoot, encoding: "utf8", input: raw, env },
    );
    assert.notEqual(result.status, 0, `release contract must reject empty ${criticalSecret}`);
    assert.match(result.stderr, new RegExp(`${criticalSecret} is required`));
  }
});

test("#749 edge Nginx keeps dynamic Docker DNS for optional services and scopes maintenance fence to Library only", () => {
  const edge = readRepoFileOrGit("infra/nginx/henukit.conf.example");

  assert.match(edge, /resolver 127\.0\.0\.11 valid=10s ipv6=off;/);
  for (const [varName, target] of [
    ["portal_upstream", "portal:3001"],
    ["portal_gateway_upstream", "portal-gateway:8084"],
    ["platform_core_upstream", "platform-core:8081"],
    ["account_portfolio_upstream", "account-portfolio:8097"],
    ["library_upstream", "library:8095"],
    ["console_upstream", "console:80"],
    ["console_gateway_upstream", "console-gateway:8082"],
  ]) {
    assert.match(edge, new RegExp(`set \\$${varName} ${target};`));
    assert.match(edge, new RegExp(`proxy_pass http://\\$${varName};`));
  }

  // No static proxy_pass to compose hostnames that could block nginx boot when an optional service is absent.
  assert.doesNotMatch(edge, /proxy_pass\s+http:\/\/(?:portal|portal-gateway|platform-core|account-portfolio|library|console|console-gateway)(?::\d+)?;/);

  // /materials/ never falls back to local or public files.
  assert.match(edge, /location \/materials\/ \{[\s\S]*?return 404 "资料文件只通过资料库的 OSS 下载入口提供。";/);

  // Maintenance fence appears only on /api/v1/library locations, never on /api/v1/oauth/ or generic /api/.
  const fenceMatches = edge.match(/if \(-f \/srv\/materials\/\.maintenance\)/g) ?? [];
  assert.equal(fenceMatches.length, 2, "maintenance fence must exist only on Portal and Console /api/v1/library locations");
  const genericApiBlock = edge.slice(edge.indexOf("location /api/ {"), edge.indexOf("location /console/ {"));
  assert.doesNotMatch(genericApiBlock, /\.maintenance/, "maintenance fence must not block unrelated student API routes");
});
