import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { createHash, createHmac } from "node:crypto";
import { mkdtempSync, writeFileSync } from "node:fs";
import http from "node:http";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";
import { gzipSync } from "node:zlib";

const uploader = fileURLToPath(
  new URL("../upload-henukit-artifacts-oss.py", import.meta.url),
);
const releaseSha = "c".repeat(40);
const bucket = "henukit-release-mirror";
const prefix = "henukit-releases";
const accessKeyId = "LTAI5tFixtureUploaderKeyId001";
const accessKeySecret = "FixtureUploaderSuperSecretValue001";

function runUploaderAsync(args, env) {
  return new Promise((resolve, reject) => {
    const child = spawn("python3", ["-I", uploader, ...args], {
      env,
      stdio: ["ignore", "pipe", "pipe"],
    });
    let stdout = "";
    let stderr = "";
    child.stdout.on("data", (chunk) => {
      stdout += chunk;
    });
    child.stderr.on("data", (chunk) => {
      stderr += chunk;
    });
    child.on("error", reject);
    child.on("close", (status) => resolve({ status, stdout, stderr }));
  });
}

function writeArtifactSet(dir) {
  const files = [
    [`henukit-portal-${releaseSha}.docker.tar.gz`, gzipSync("portal-image-bytes\n")],
    [`henukit-platform-core-${releaseSha}.docker.tar.gz`, gzipSync("platform-core-bytes\n")],
    [`henukit-runtime-${releaseSha}.tar.gz`, gzipSync("runtime-tarball-bytes\n")],
  ];
  const manifestLines = [];
  for (const [name, content] of files) {
    const digest = createHash("sha256").update(content).digest("hex");
    writeFileSync(join(dir, name), content);
    writeFileSync(join(dir, `${name}.sha256`), `${digest}  ${name}\n`);
    manifestLines.push(`${digest}  ${name}`);
  }
  manifestLines.sort((a, b) => a.split("  ")[1].localeCompare(b.split("  ")[1]));
  const manifestPath = join(dir, `henukit-release-checksums-${releaseSha}.sha256`);
  writeFileSync(manifestPath, `${manifestLines.join("\n")}\n`);
  return { files, manifestPath };
}

function verifyOssV1PutSignature(req, bucketName, secret) {
  const auth = req.headers.authorization || "";
  const match = /^OSS ([^:]+):(.+)$/.exec(auth);
  if (!match) return { ok: false, reason: "missing OSS authorization header" };
  const [, keyId, sig] = match;
  if (keyId !== accessKeyId) return { ok: false, reason: "unexpected access key id" };
  const objectKey = decodeURIComponent(req.url.replace(new RegExp(`^/${bucketName}/`), ""));
  const contentMd5 = req.headers["content-md5"] || "";
  const contentType = req.headers["content-type"] || "";
  const dateHeader = req.headers.date || "";
  const sse = req.headers["x-oss-server-side-encryption"] || "";
  if (sse !== "AES256") return { ok: false, reason: "missing AES256 SSE header" };
  const stringToSign = `PUT\n${contentMd5}\n${contentType}\n${dateHeader}\nx-oss-server-side-encryption:AES256\n/${bucketName}/${objectKey}`;
  const expectedSig = createHmac("sha1", secret).update(stringToSign).digest("base64");
  if (sig !== expectedSig) {
    return { ok: false, reason: "HMAC-SHA1 signature mismatch" };
  }
  return { ok: true, objectKey };
}

async function startMockOssServer({ failFirstKey = "", badEtagKey = "" } = {}) {
  const stored = new Map();
  const uploadOrder = [];
  let failedOnce = false;

  const server = http.createServer((req, res) => {
    const chunks = [];
    req.on("data", (chunk) => chunks.push(chunk));
    req.on("end", () => {
      const body = Buffer.concat(chunks);
      const authCheck = verifyOssV1PutSignature(req, bucket, accessKeySecret);
      if (!authCheck.ok) {
        res.writeHead(403, { "Content-Type": "text/plain" });
        res.end(authCheck.reason);
        return;
      }
      const key = authCheck.objectKey;
      const computedMd5Base64 = createHash("md5").update(body).digest("base64");
      const computedMd5Hex = createHash("md5").update(body).digest("hex");
      if (req.headers["content-md5"] !== computedMd5Base64) {
        res.writeHead(400, { "Content-Type": "text/plain" });
        res.end("BadDigest");
        return;
      }
      if (failFirstKey && key.endsWith(failFirstKey) && !failedOnce) {
        failedOnce = true;
        res.writeHead(503, { "Content-Type": "text/plain" });
        res.end("ServiceUnavailable");
        return;
      }
      stored.set(key, body);
      uploadOrder.push(key);
      const etag = badEtagKey && key.endsWith(badEtagKey)
        ? `"${"0".repeat(32)}"`
        : `"${computedMd5Hex.toUpperCase()}"`;
      res.writeHead(200, { ETag: etag });
      res.end();
    });
  });

  await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
  const { port } = server.address();
  return {
    endpoint: `http://127.0.0.1:${port}`,
    stored,
    uploadOrder,
    close: () => {
      server.closeAllConnections?.();
      return new Promise((resolve) => server.close(resolve));
    },
  };
}

test("upload-henukit-artifacts-oss uploads verified archives, retries 503, uploads manifest last, and never leaks secrets", async () => {
  const dir = mkdtempSync(join(tmpdir(), "henukit-oss-upload-"));
  const { files, manifestPath } = writeArtifactSet(dir);
  const mock = await startMockOssServer({
    failFirstKey: `henukit-portal-${releaseSha}.docker.tar.gz`,
  });

  try {
    const result = await runUploaderAsync(
      [
        "--artifact-dir",
        dir,
        "--sha",
        releaseSha,
        "--checksum-manifest",
        manifestPath,
        "--jobs",
        "4",
        "--retries",
        "3",
      ],
      {
        ...process.env,
        HENUKIT_RELEASE_OSS_BUCKET: bucket,
        HENUKIT_RELEASE_OSS_ENDPOINT: mock.endpoint,
        HENUKIT_RELEASE_OSS_PREFIX: prefix,
        HENUKIT_RELEASE_OSS_ACCESS_KEY_ID: accessKeyId,
        HENUKIT_RELEASE_OSS_ACCESS_KEY_SECRET: accessKeySecret,
      },
    );

    assert.equal(result.status, 0, result.stderr);
    const combinedOutput = `${result.stdout}\n${result.stderr}`;
    assert.doesNotMatch(combinedOutput, new RegExp(accessKeyId));
    assert.doesNotMatch(combinedOutput, new RegExp(accessKeySecret));
    assert.doesNotMatch(combinedOutput, /Authorization/i);

    // 3 archives + 3 .sha256 companions + 1 checksum manifest = 7 objects.
    assert.equal(mock.stored.size, 7);
    for (const [name, content] of files) {
      const storedBytes = mock.stored.get(`${prefix}/${releaseSha}/${name}`);
      assert.ok(storedBytes, `expected uploaded object for ${name}`);
      assert.deepEqual(storedBytes, content);
      assert.ok(mock.stored.has(`${prefix}/${releaseSha}/${name}.sha256`));
    }
    const manifestKey = `${prefix}/${releaseSha}/henukit-release-checksums-${releaseSha}.sha256`;
    assert.equal(mock.uploadOrder.at(-1), manifestKey, "checksum manifest must be uploaded last");
  } finally {
    await mock.close();
  }
});

test("upload-henukit-artifacts-oss refuses tampered archives before uploading anything", async () => {
  const dir = mkdtempSync(join(tmpdir(), "henukit-oss-tamper-"));
  const { manifestPath } = writeArtifactSet(dir);
  writeFileSync(join(dir, `henukit-portal-${releaseSha}.docker.tar.gz`), "tampered-bytes\n");
  const mock = await startMockOssServer();

  try {
    const result = await runUploaderAsync(
      [
        "--artifact-dir",
        dir,
        "--sha",
        releaseSha,
        "--checksum-manifest",
        manifestPath,
      ],
      {
        ...process.env,
        HENUKIT_RELEASE_OSS_BUCKET: bucket,
        HENUKIT_RELEASE_OSS_ENDPOINT: mock.endpoint,
        HENUKIT_RELEASE_OSS_PREFIX: prefix,
        HENUKIT_RELEASE_OSS_ACCESS_KEY_ID: accessKeyId,
        HENUKIT_RELEASE_OSS_ACCESS_KEY_SECRET: accessKeySecret,
      },
    );

    assert.notEqual(result.status, 0);
    assert.match(result.stderr, /checksum mismatch before OSS upload/i);
    assert.equal(mock.stored.size, 0, "must abort before uploading any file");
  } finally {
    await mock.close();
  }
});

test("upload-henukit-artifacts-oss rejects plaintext non-loopback endpoints and mismatched OSS ETags", async () => {
  const dir = mkdtempSync(join(tmpdir(), "henukit-oss-guard-"));
  const { manifestPath } = writeArtifactSet(dir);

  const plaintext = await runUploaderAsync(
    [
      "--artifact-dir",
      dir,
      "--sha",
      releaseSha,
      "--checksum-manifest",
      manifestPath,
    ],
    {
      ...process.env,
      HENUKIT_RELEASE_OSS_BUCKET: bucket,
      HENUKIT_RELEASE_OSS_ENDPOINT: "http://oss-cn-beijing.aliyuncs.com",
      HENUKIT_RELEASE_OSS_ACCESS_KEY_ID: accessKeyId,
      HENUKIT_RELEASE_OSS_ACCESS_KEY_SECRET: accessKeySecret,
    },
  );
  assert.notEqual(plaintext.status, 0);
  assert.match(plaintext.stderr, /must use HTTPS for non-loopback hosts/i);

  const badEtagServer = await startMockOssServer({
    badEtagKey: `henukit-portal-${releaseSha}.docker.tar.gz`,
  });
  try {
    const etagResult = await runUploaderAsync(
      [
        "--artifact-dir",
        dir,
        "--sha",
        releaseSha,
        "--checksum-manifest",
        manifestPath,
        "--retries",
        "1",
      ],
      {
        ...process.env,
        HENUKIT_RELEASE_OSS_BUCKET: bucket,
        HENUKIT_RELEASE_OSS_ENDPOINT: badEtagServer.endpoint,
        HENUKIT_RELEASE_OSS_PREFIX: prefix,
        HENUKIT_RELEASE_OSS_ACCESS_KEY_ID: accessKeyId,
        HENUKIT_RELEASE_OSS_ACCESS_KEY_SECRET: accessKeySecret,
      },
    );
    assert.notEqual(etagResult.status, 0);
    assert.match(etagResult.stderr, /OSS ETag mismatch/i);
  } finally {
    await badEtagServer.close();
  }
});
