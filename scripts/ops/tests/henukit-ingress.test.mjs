import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";

const config = readFileSync(
  new URL("../../../infra/nginx/henukit-host.conf.example", import.meta.url),
  "utf8",
);
const composeEdge = readFileSync(
  new URL("../../../infra/nginx/henukit.conf.example", import.meta.url),
  "utf8",
);
const runbook = readFileSync(
  new URL("../../../docs/operations/henukit-domain-cutover.md", import.meta.url),
  "utf8",
);

test("henukit host ingress is canonical, hardened, and rollback-safe", () => {
  assert.match(config, /server_name henukit\.cn www\.henukit\.cn/);
  assert.match(config, /server_name www\.henukit\.cn/);
  assert.match(config, /return 308 https:\/\/henukit\.cn\$request_uri/);
  assert.match(config, /live\/henukit\.cn\/fullchain\.pem/);
  assert.match(config, /proxy_pass http:\/\/127\.0\.0\.1:8088/);
  assert.match(config, /Strict-Transport-Security/);
  assert.match(config, /X-Forwarded-For \$remote_addr/);
  assert.doesNotMatch(config, /X-Forwarded-For \$proxy_add_x_forwarded_for/);
  assert.doesNotMatch(config, /server_name _/);
  assert.match(runbook, /8\.146\.200\.82/);
  assert.match(runbook, /:22222/);
  assert.match(runbook, /dns23\.hichina\.com/);
  assert.match(runbook, /oauth_clients/);
  assert.match(runbook, /Full \(strict\)/);
  assert.match(runbook, /MX, SPF,\s+DKIM, DMARC and ownership records remain DNS-only/);
  assert.match(runbook, /superhuazai\.me/);
});

test("Compose edge exposes only the exact Account Portfolio payment callback", () => {
  const callback =
    "location = /api/v1/payment-providers/easypay/notifications";
  assert.ok(composeEdge.includes(callback));
  assert.match(
    composeEdge,
    /set \$account_portfolio_upstream account-portfolio:8097;[\s\S]*proxy_pass http:\/\/\$account_portfolio_upstream/,
  );
  assert.ok(
    composeEdge.indexOf(callback) < composeEdge.indexOf("location /api/"),
    "the exact callback must win before the generic Portal Gateway route",
  );
  assert.doesNotMatch(
    composeEdge,
    /location (?:\^~ )?\/api\/v1\/account\//,
    "owner account routes must never be exposed directly",
  );
});

test("Compose edge exposes only the exact Library internal GHA submission routes on henukit.cn", () => {
  const consoleServerStart = composeEdge.indexOf("server_name console.henukit.cn;");
  assert.ok(consoleServerStart > 0, "console.henukit.cn server block must exist");
  const portalServer = composeEdge.slice(0, consoleServerStart);
  const consoleServer = composeEdge.slice(consoleServerStart);

  const exactRoute =
    'location ~ "^/api/v1/library/internal/submissions/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/(ingest-payload|pr-callback)$"';
  const failClosedInternal = "location ~ ^/api/v1/library/internal(?:/|$)";
  const publicLibraryFence = "location ~ ^/api/v1/library(?:/|$)";

  assert.ok(portalServer.includes(exactRoute), "exact canonical UUID internal route must exist in henukit.cn");
  assert.ok(portalServer.includes(failClosedInternal), "fail-closed /api/v1/library/internal deny route must exist");
  assert.ok(
    portalServer.indexOf(exactRoute) < portalServer.indexOf(failClosedInternal),
    "exact internal submission route must match before the internal fail-closed route",
  );
  assert.ok(
    portalServer.indexOf(failClosedInternal) < portalServer.indexOf(publicLibraryFence),
    "internal routes must match before the generic /api/v1/library maintenance fence",
  );
  assert.match(
    portalServer,
    /limit_except POST \{\s*deny all;\s*\}/,
    "internal submission routes must allow POST only",
  );
  assert.match(portalServer, /client_max_body_size 64k;/);
  assert.match(
    portalServer,
    /set \$library_upstream library:8095;\s*rewrite \^\/api\/v1\/library\/internal\/submissions\/\(\[0-9a-f-\]\+\)\/\(\(\?:ingest-payload\|pr-callback\)\)\$ \/api\/v1\/internal\/submissions\/\$1\/\$2 break;\s*proxy_pass http:\/\/\$library_upstream;/,
  );

  assert.ok(
    !consoleServer.includes("/api/v1/library/internal") && !consoleServer.includes("library:8095"),
    "console.henukit.cn must never expose Library internal GHA routes directly",
  );
});

test("Compose edge disables buffering and extends timeouts for Practice Ask AI SSE", () => {
  const consoleServerStart = composeEdge.indexOf("server_name console.henukit.cn;");
  assert.ok(consoleServerStart > 0, "console.henukit.cn server block must exist");
  const portalServer = composeEdge.slice(0, consoleServerStart);
  const consoleServer = composeEdge.slice(consoleServerStart);

  const route = "location = /api/v1/practice/ask-ai {";
  const routeStart = portalServer.indexOf(route);
  const genericApiStart = portalServer.indexOf("location /api/ {");
  assert.ok(routeStart > 0, "exact /api/v1/practice/ask-ai route must exist on henukit.cn");
  assert.ok(routeStart < genericApiStart, "exact /api/v1/practice/ask-ai route must precede location /api/");

  const block = portalServer.slice(routeStart, portalServer.indexOf("}", routeStart));
  for (const directive of [
    "proxy_buffering off;",
    "proxy_request_buffering off;",
    "proxy_cache off;",
    "gzip off;",
    "proxy_read_timeout 180s;",
    "proxy_send_timeout 180s;",
    "proxy_http_version 1.1;",
    "set $portal_gateway_upstream portal-gateway:8084;",
    "proxy_pass http://$portal_gateway_upstream;",
  ]) {
    assert.ok(block.includes(directive), `missing directive ${directive} in /api/v1/practice/ask-ai block`);
  }
  assert.ok(
    !consoleServer.includes("/api/v1/practice/ask-ai"),
    "console.henukit.cn must not expose /api/v1/practice/ask-ai",
  );
});

test("Compose edge disables buffering and gzip for Library PDF preview streams while keeping the maintenance fence", () => {
  const consoleServerStart = composeEdge.indexOf("server_name console.henukit.cn;");
  assert.ok(consoleServerStart > 0, "console.henukit.cn server block must exist");
  const portalServer = composeEdge.slice(0, consoleServerStart);
  const consoleServer = composeEdge.slice(consoleServerStart);

  const previewRoute = "location ~ ^/api/v1/library/materials/[^/]+/preview$ {";
  const failClosedInternal = "location ~ ^/api/v1/library/internal(?:/|$)";
  const publicLibraryFence = "location ~ ^/api/v1/library(?:/|$)";

  const previewStart = portalServer.indexOf(previewRoute);
  assert.ok(previewStart > 0, "Library PDF preview stream route must exist on henukit.cn");
  assert.ok(
    portalServer.indexOf(failClosedInternal) < previewStart,
    "Library internal fail-closed route must precede the preview route",
  );
  assert.ok(
    previewStart < portalServer.indexOf(publicLibraryFence),
    "Library PDF preview route must match before the generic /api/v1/library regex route",
  );

  // Extract the balanced location block (contains an inner `if (...) { ... }`).
  const openBrace = portalServer.indexOf("{", previewStart);
  let depth = 0;
  let endIndex = -1;
  for (let i = openBrace; i < portalServer.length; i += 1) {
    if (portalServer[i] === "{") depth += 1;
    else if (portalServer[i] === "}") {
      depth -= 1;
      if (depth === 0) {
        endIndex = i + 1;
        break;
      }
    }
  }
  assert.ok(endIndex > openBrace, "preview location block must be balanced");
  const block = portalServer.slice(previewStart, endIndex);

  for (const directive of [
    "if (-f /srv/materials/.maintenance)",
    "return 503",
    "proxy_buffering off;",
    "proxy_cache off;",
    "gzip off;",
    "proxy_read_timeout 180s;",
    "proxy_send_timeout 180s;",
    'proxy_set_header Accept-Encoding "";',
    "proxy_http_version 1.1;",
    "set $portal_gateway_upstream portal-gateway:8084;",
    "proxy_pass http://$portal_gateway_upstream;",
  ]) {
    assert.ok(block.includes(directive), `missing directive ${directive} in Library preview block`);
  }

  assert.ok(
    !consoleServer.includes("/api/v1/library/materials/[^/]+/preview"),
    "console.henukit.cn must not expose the public Library preview stream block",
  );
});
