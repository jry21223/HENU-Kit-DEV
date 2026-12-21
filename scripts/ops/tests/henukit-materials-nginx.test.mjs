import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdtempSync, mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { request } from "node:http";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

const repositoryRoot = join(dirname(fileURLToPath(import.meta.url)), "..", "..", "..");
const nginx = readFileSync(join(repositoryRoot, "infra", "nginx", "henukit.conf.example"), "utf8");
const compose = readFileSync(join(repositoryRoot, "docker-compose.henukit.yml"), "utf8");
const nginxConfigPath = join(repositoryRoot, "infra", "nginx", "henukit.conf.example");

function docker(args) {
  return spawnSync("docker", args, { encoding: "utf8" });
}

function sendRequest(port, { method = "GET", path, host = "henukit.cn", body = "" }) {
  return new Promise((resolve, reject) => {
    const headers = { Host: host };
    if (body) {
      headers["Content-Type"] = "application/json";
      headers["Content-Length"] = Buffer.byteLength(body);
    }
    const outgoing = request({ hostname: "127.0.0.1", port, method, path, headers }, (incoming) => {
      const chunks = [];
      incoming.on("data", (chunk) => chunks.push(chunk));
      incoming.on("end", () =>
        resolve({ status: incoming.statusCode, headers: incoming.headers, body: Buffer.concat(chunks).toString("utf8") }),
      );
    });
    outgoing.on("error", reject);
    if (body) {
      outgoing.write(body);
    }
    outgoing.end();
  });
}

function get(port, path, host = "henukit.cn") {
  return sendRequest(port, { method: "GET", path, host });
}

async function waitForNginx(port) {
  let lastError;
  for (let attempt = 0; attempt < 40; attempt += 1) {
    try {
      return await get(port, "/materials/not-public");
    } catch (error) {
      lastError = error;
      await new Promise((resolve) => setTimeout(resolve, 100));
    }
  }
  throw lastError;
}

function locationBlocks(start) {
  const blocks = [];
  let offset = 0;
  while ((offset = nginx.indexOf(start, offset)) !== -1) {
    const opening = nginx.indexOf(" {", offset) + 1;
    let depth = 0;
    for (let index = opening; index < nginx.length; index += 1) {
      if (nginx[index] === "{") depth += 1;
      if (nginx[index] === "}") depth -= 1;
      if (depth === 0) {
        blocks.push(nginx.slice(offset, index + 1));
        offset = index + 1;
        break;
      }
    }
  }
  return blocks;
}

test("the edge never serves local material bytes when OSS is the sole download owner", () => {
  assert.doesNotMatch(nginx, /alias \/srv\/materials\//);
  assert.doesNotMatch(nginx, /Cache-Control "public, max-age=86400, immutable"/);
  assert.doesNotMatch(nginx, /@materials_missing/);
  const [materials] = locationBlocks("location /materials/");
  assert.ok(materials, "one fail-closed local materials location must exist");
  assert.match(materials, /add_header Cache-Control "no-store" always;/);
  assert.match(materials, /return 404 "资料文件只通过资料库的 OSS 下载入口提供。";/);
});

test("the local mount remains read-only solely for the activation maintenance fence", () => {
  assert.match(
    compose,
    /source: \$\{HENUKIT_MATERIALS_PUBLIC_ROOT:-\/opt\/henukit-materials\/public\}\n\s+target: \/srv\/materials\n\s+read_only: true/,
  );
  assert.doesNotMatch(compose, /source: .*\/current(?:\}|\s*$)/m);
  assert.match(nginx, /if \(-f \/srv\/materials\/\.maintenance\)/);
});

test("the activation fence returns public-ready no-store responses without server details", () => {
  assert.match(nginx, /server_tokens off;/);

  const libraryLocations = locationBlocks("location ~ ^/api/v1/library(?:/|$)");
  assert.equal(libraryLocations.length, 2, "henukit.cn and console.henukit.cn must both fence Library API routes");
  for (const location of libraryLocations) {
    assert.match(location, /default_type application\/json;/);
    assert.match(location, /charset utf-8;/);
    assert.match(
      location,
      /if \(-f \/srv\/materials\/\.maintenance\) \{\s*add_header Cache-Control "no-store" always;\s*add_header X-Content-Type-Options "nosniff" always;\s*return 503 '\{"error":\{"code":"LIBRARY_MAINTENANCE","message":"资料库正在更新，请稍后重试。"\},"request_id":"\$request_id"\}';\s*\}/,
    );
  }
  assert.match(libraryLocations[0], /set \$portal_gateway_upstream portal-gateway:8084;/);
  assert.match(libraryLocations[1], /set \$console_gateway_upstream console-gateway:8082;/);
});

test("all local material links return one actionable no-store response", () => {
  assert.match(nginx, /资料文件只通过资料库的 OSS 下载入口提供。/);
  assert.doesNotMatch(nginx, /location @materials_missing/);
  assert.doesNotMatch(nginx, /alias \/srv\/materials\//);
});

test("the real nginx edge rejects all local material URLs, fences the Library API, and routes internal GHA callbacks safely", async (context) => {
  const dockerInfo = docker(["info", "--format", "{{.ServerVersion}}"]).status;
  if (dockerInfo !== 0) {
    context.skip("Docker daemon is unavailable; CI runs this seam with Docker");
    return;
  }

  const fixture = mkdtempSync(join(tmpdir(), "henukit-materials-nginx-"));
  const materialsRoot = join(fixture, "materials");
  const releaseID = `${"a".repeat(40)}-${"b".repeat(16)}`;
  const publicRelease = join(materialsRoot, "releases", releaseID, "public");
  const suffix = `${process.pid}-${Date.now()}`;
  const network = `henukit-nginx-net-${suffix}`;
  const container = `henukit-materials-nginx-${suffix}`;
  const libraryStub = `henukit-library-stub-${suffix}`;
  const consoleStub = `henukit-console-stub-${suffix}`;
  const libraryStubConf = `server { listen 8095; location / { default_type application/json; return 200 '{"upstream":"library","method":"$request_method","uri":"$uri"}'; } }`;
  const consoleStubConf = `server { listen 8082; location / { default_type application/json; return 200 '{"upstream":"console-gateway","method":"$request_method","uri":"$uri"}'; } }`;
  mkdirSync(publicRelease, { recursive: true });
  writeFileSync(join(publicRelease, "guide.txt"), "reviewed material\n");
  writeFileSync(join(publicRelease, ".internal"), "must not be public\n");

  try {
    const syntaxCheck = docker([
      "run",
      "--rm",
      "--volume",
      `${nginxConfigPath}:/etc/nginx/conf.d/default.conf:ro`,
      "nginx:1.27-alpine",
      "nginx",
      "-t",
    ]);
    assert.equal(syntaxCheck.status, 0, `nginx -t failed: ${syntaxCheck.stderr}`);

    const createdNet = docker(["network", "create", network]);
    assert.equal(createdNet.status, 0, `docker network create failed: ${createdNet.stderr}`);

    const startedLibrary = docker([
      "run",
      "--detach",
      "--name",
      libraryStub,
      "--network",
      network,
      "--network-alias",
      "library",
      "--env",
      `STUB_CONF=${libraryStubConf}`,
      "nginx:1.27-alpine",
      "sh",
      "-c",
      'printf "%s\n" "$STUB_CONF" > /etc/nginx/conf.d/default.conf && exec nginx -g "daemon off;"',
    ]);
    assert.equal(startedLibrary.status, 0, `library stub must start: ${startedLibrary.stderr}`);

    const startedConsole = docker([
      "run",
      "--detach",
      "--name",
      consoleStub,
      "--network",
      network,
      "--network-alias",
      "console-gateway",
      "--env",
      `STUB_CONF=${consoleStubConf}`,
      "nginx:1.27-alpine",
      "sh",
      "-c",
      'printf "%s\n" "$STUB_CONF" > /etc/nginx/conf.d/default.conf && exec nginx -g "daemon off;"',
    ]);
    assert.equal(startedConsole.status, 0, `console stub must start: ${startedConsole.stderr}`);

    const started = docker([
      "run",
      "--detach",
      "--name",
      container,
      "--network",
      network,
      "--publish",
      "127.0.0.1::80",
      "--volume",
      `${nginxConfigPath}:/etc/nginx/conf.d/default.conf:ro`,
      "--volume",
      `${materialsRoot}:/srv/materials:ro`,
      "nginx:1.27-alpine",
    ]);
    assert.equal(started.status, 0, `nginx container must start: ${started.stderr}`);

    const published = docker(["port", container, "80/tcp"]);
    assert.equal(published.status, 0, published.stderr);
    const port = Number(published.stdout.trim().split(":").at(-1));
    assert.ok(Number.isInteger(port) && port > 0, `published port is invalid: ${published.stdout}`);
    await waitForNginx(port);

    for (const path of [
      `/materials/releases/${releaseID}/guide.txt`,
      "/materials/current/guide.txt",
      `/materials/releases/${releaseID}/missing.pdf`,
      `/materials/releases/${releaseID}/.internal`,
    ]) {
      const response = await get(port, path);
      assert.equal(response.status, 404);
      assert.equal(response.body, "资料文件只通过资料库的 OSS 下载入口提供。");
      assert.match(response.headers["content-type"] || "", /^text\/plain;.*charset=utf-8/i);
      assert.equal(response.headers["cache-control"], "no-store");
      assert.equal(response.headers["content-disposition"], undefined);
      assert.equal(response.headers["x-content-type-options"], "nosniff");
      assert.doesNotMatch(response.headers.server || "", /nginx\/\d/);
    }

    const validID = "12345678-90ab-4cde-8f01-23456789abcd";

    // Without .maintenance, console.henukit.cn must NOT route internal submission path to library:8095.
    const consoleInternalNoMaint = await sendRequest(port, {
      method: "POST",
      path: `/api/v1/library/internal/submissions/${validID}/ingest-payload`,
      host: "console.henukit.cn",
      body: `{"ingest_token":"tok"}`,
    });
    assert.equal(consoleInternalNoMaint.status, 200);
    assert.equal(JSON.parse(consoleInternalNoMaint.body).upstream, "console-gateway");

    // Enable activation maintenance fence.
    writeFileSync(join(materialsRoot, ".maintenance"), "");
    for (const host of ["henukit.cn", "console.henukit.cn"]) {
      const fencedAPI = await get(port, "/api/v1/library/workspace", host);
      assert.equal(fencedAPI.status, 503);
      assert.match(fencedAPI.headers["content-type"] || "", /^application\/json;.*charset=utf-8/i);
      assert.equal(fencedAPI.headers["cache-control"], "no-store");
      assert.equal(fencedAPI.headers["x-content-type-options"], "nosniff");
      const payload = JSON.parse(fencedAPI.body);
      assert.equal(payload.error.code, "LIBRARY_MAINTENANCE");
      assert.equal(payload.error.message, "资料库正在更新，请稍后重试。");
      assert.match(payload.request_id, /^[a-f0-9]{32}$/);
    }

    // Console subdomain remains fenced on internal path under .maintenance.
    const consoleInternalMaint = await sendRequest(port, {
      method: "POST",
      path: `/api/v1/library/internal/submissions/${validID}/ingest-payload`,
      host: "console.henukit.cn",
      body: `{"ingest_token":"tok"}`,
    });
    assert.equal(consoleInternalMaint.status, 503);
    assert.equal(JSON.parse(consoleInternalMaint.body).error.code, "LIBRARY_MAINTENANCE");

    // Exact canonical lowercase UUID POST routes on henukit.cn are exempt from .maintenance
    // and rewrite directly to library:8095/api/v1/internal/submissions/<uuid>/<action>.
    for (const action of ["ingest-payload", "pr-callback"]) {
      const res = await sendRequest(port, {
        method: "POST",
        path: `/api/v1/library/internal/submissions/${validID}/${action}`,
        host: "henukit.cn",
        body: `{"ok":true}`,
      });
      assert.equal(res.status, 200, `${action} should bypass .maintenance and hit library: ${res.body}`);
      assert.equal(res.headers["cache-control"], "no-store");
      assert.equal(res.headers["x-content-type-options"], "nosniff");
      const payload = JSON.parse(res.body);
      assert.equal(payload.upstream, "library");
      assert.equal(payload.method, "POST");
      assert.equal(payload.uri, `/api/v1/internal/submissions/${validID}/${action}`);
    }

    // Non-POST methods on the exact internal routes are denied with 403.
    for (const method of ["GET", "PUT", "DELETE"]) {
      const denied = await sendRequest(port, {
        method,
        path: `/api/v1/library/internal/submissions/${validID}/ingest-payload`,
        host: "henukit.cn",
      });
      assert.equal(denied.status, 403, `${method} must be rejected with 403`);
    }

    // Bodies over 64 KiB on internal submission routes are rejected with 413.
    const tooLarge = await sendRequest(port, {
      method: "POST",
      path: `/api/v1/library/internal/submissions/${validID}/pr-callback`,
      host: "henukit.cn",
      body: `{"pad":"${"a".repeat(70 * 1024)}"}`,
    });
    assert.equal(tooLarge.status, 413, `>64k payload must be rejected with 413`);

    // Invalid UUID, uppercase UUID, and arbitrary /api/v1/library/internal/* fail closed with 404 JSON.
    for (const badPath of [
      `/api/v1/library/internal/submissions/not-a-uuid/ingest-payload`,
      `/api/v1/library/internal/submissions/${validID.toUpperCase()}/ingest-payload`,
      `/api/v1/library/internal/submissions/${validID}/unknown`,
      `/api/v1/library/internal`,
      `/api/v1/library/internal/anything`,
    ]) {
      const notFound = await sendRequest(port, {
        method: "POST",
        path: badPath,
        host: "henukit.cn",
        body: `{}`,
      });
      assert.equal(notFound.status, 404, `${badPath} must return 404`);
      assert.match(notFound.headers["content-type"] || "", /^application\/json;.*charset=utf-8/i);
      assert.equal(notFound.headers["cache-control"], "no-store");
      assert.equal(notFound.headers["x-content-type-options"], "nosniff");
      const payload = JSON.parse(notFound.body);
      assert.equal(payload.error.code, "NOT_FOUND");
    }
  } finally {
    docker(["rm", "--force", container, libraryStub, consoleStub]);
    docker(["network", "rm", network]);
    rmSync(fixture, { recursive: true, force: true });
  }
});

test("assistant static export wins over Portal and both proxy hops stream chat", () => {
  const host = readFileSync(join(repositoryRoot, "infra/nginx/henukit-host.conf.example"), "utf8");
  assert.match(compose, /HENUKIT_ASSISTANT_OUT[^\n]+\s+target: \/srv\/assistant\s+read_only: true/);
  assert.match(nginx, /location = \/assistant \{[^}]*absolute_redirect off;[^}]*return 308 \/assistant\/\$is_args\$args;/);
  assert.match(nginx, /location \^~ \/assistant\/_next\/ \{[^}]*root \/srv;[^}]*immutable/);
  assert.match(nginx, /location \^~ \/assistant\/ \{[^}]*absolute_redirect off;[^}]*root \/srv;[^}]*index index.html;/);
  for (const config of [host, nginx]) {
    const chat = config.match(/location = \/api\/v1\/assistant\/chat \{([^}]+)\}/)?.[1];
    for (const setting of ["proxy_buffering off;", "proxy_cache off;", "proxy_request_buffering off;", "gzip off;"]) {
      assert.ok(chat?.includes(setting), setting);
    }
  }
});
