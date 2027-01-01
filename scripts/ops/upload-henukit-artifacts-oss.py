#!/usr/bin/env python3
"""Upload verified fixed-SHA HENU Kit release artifacts to a private Aliyun OSS mirror.

GitHub Actions remains the sole cryptographic trust anchor for release checksums.
This helper uploads already-verified fixed-SHA archives and checksums from CI to
a private Aliyun OSS prefix using only the Python standard library, streaming
chunks with Content-MD5 integrity checks and AES256 server-side encryption.
Secrets are read strictly from environment variables and are never logged.
"""

from __future__ import annotations

import argparse
import base64
import concurrent.futures
import email.utils
import hashlib
import hmac
import http.client
import os
import pathlib
import re
import ssl
import sys
import time
import urllib.parse

SHA40_RE = re.compile(r"^[0-9a-f]{40}$")
SHA256_LINE_RE = re.compile(r"^([0-9a-f]{64})  ([A-Za-z0-9._-]+)$")
BUCKET_RE = re.compile(r"^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$")
PREFIX_RE = re.compile(r"^[A-Za-z0-9._/-]+$")
CHUNK_SIZE = 1024 * 1024


def die(message: str) -> None:
    print(f"upload-henukit-artifacts-oss: {message}", file=sys.stderr)
    raise SystemExit(1)


def parse_endpoint(raw: str) -> tuple[str, str, int | None, bool]:
    value = raw.strip()
    if not value:
        die("HENUKIT_RELEASE_OSS_ENDPOINT is required")
    if "://" not in value:
        value = f"https://{value}"
    parsed = urllib.parse.urlsplit(value)
    if parsed.scheme not in ("https", "http"):
        die(f"unsupported OSS endpoint scheme: {parsed.scheme}")
    if not parsed.hostname or parsed.path not in ("", "/") or parsed.query or parsed.fragment:
        die("HENUKIT_RELEASE_OSS_ENDPOINT must be a bare scheme://host[:port] endpoint")
    is_loopback = parsed.hostname in ("127.0.0.1", "localhost")
    if parsed.scheme == "http" and not is_loopback:
        die("HENUKIT_RELEASE_OSS_ENDPOINT must use HTTPS for non-loopback hosts")
    return parsed.scheme, parsed.hostname, parsed.port, is_loopback


def validate_prefix(raw: str) -> str:
    cleaned = raw.strip().strip("/")
    if not cleaned:
        return "henukit-releases"
    if not PREFIX_RE.match(cleaned) or ".." in cleaned.split("/") or "//" in cleaned:
        die("HENUKIT_RELEASE_OSS_PREFIX contains invalid path segments")
    return cleaned


def compute_digests(path: pathlib.Path) -> tuple[str, bytes, int]:
    if path.is_symlink() or not path.is_file():
        die(f"artifact must be a regular non-symlink file: {path.name}")
    sha256 = hashlib.sha256()
    md5 = hashlib.md5()
    size = 0
    with path.open("rb") as handle:
        while True:
            chunk = handle.read(CHUNK_SIZE)
            if not chunk:
                break
            sha256.update(chunk)
            md5.update(chunk)
            size += len(chunk)
    return sha256.hexdigest(), md5.digest(), size


def parse_checksum_manifest(manifest_path: pathlib.Path, release_sha: str) -> list[tuple[str, str]]:
    if manifest_path.is_symlink() or not manifest_path.is_file():
        die("checksum manifest must be a regular non-symlink file")
    entries: list[tuple[str, str]] = []
    seen: set[str] = set()
    for raw_line in manifest_path.read_text(encoding="utf-8").splitlines():
        line = raw_line.strip()
        if not line:
            continue
        match = SHA256_LINE_RE.match(line)
        if not match:
            die(f"invalid checksum manifest line: {line}")
        digest, name = match.group(1), match.group(2)
        if name in seen:
            die(f"duplicate checksum manifest entry: {name}")
        if not (
            name == f"henukit-runtime-{release_sha}.tar.gz"
            or (name.startswith("henukit-") and name.endswith(f"-{release_sha}.docker.tar.gz"))
        ):
            die(f"unexpected filename in checksum manifest: {name}")
        seen.add(name)
        entries.append((name, digest))
    if not entries:
        die("checksum manifest is empty")
    if f"henukit-runtime-{release_sha}.tar.gz" not in seen:
        die("checksum manifest is missing the fixed-SHA runtime archive")
    return entries


def verify_companion_checksum(path: pathlib.Path, archive_name: str, expected_digest: str) -> None:
    if path.is_symlink() or not path.is_file():
        die(f"missing companion checksum file: {path.name}")
    lines = path.read_text(encoding="utf-8").splitlines()
    if len(lines) != 1:
        die(f"companion checksum file must have exactly one line: {path.name}")
    match = SHA256_LINE_RE.match(lines[0].strip())
    if not match or match.group(1) != expected_digest or match.group(2) != archive_name:
        die(f"companion checksum file disagrees with trusted manifest: {path.name}")


def oss_v1_signature(
    method: str,
    content_md5: str,
    content_type: str,
    date_header: str,
    canonical_oss_headers: str,
    canonical_resource: str,
    access_key_secret: str,
) -> str:
    string_to_sign = (
        f"{method}\n"
        f"{content_md5}\n"
        f"{content_type}\n"
        f"{date_header}\n"
        f"{canonical_oss_headers}"
        f"{canonical_resource}"
    )
    digest = hmac.new(
        access_key_secret.encode("utf-8"),
        string_to_sign.encode("utf-8"),
        hashlib.sha1,
    ).digest()
    return base64.b64encode(digest).decode("ascii")


def upload_one_object(
    *,
    file_path: pathlib.Path,
    object_key: str,
    content_type: str,
    md5_bytes: bytes,
    size: int,
    scheme: str,
    host: str,
    port: int | None,
    is_loopback: bool,
    bucket: str,
    access_key_id: str,
    access_key_secret: str,
    retries: int,
    timeout: int,
) -> None:
    content_md5 = base64.b64encode(md5_bytes).decode("ascii")
    md5_hex = md5_bytes.hex()
    encoded_key = urllib.parse.quote(object_key, safe="/-_.~")
    if is_loopback:
        connect_host = host
        request_path = f"/{bucket}/{encoded_key}"
        host_header = f"{host}:{port}" if port else host
    else:
        connect_host = f"{bucket}.{host}"
        request_path = f"/{encoded_key}"
        host_header = f"{connect_host}:{port}" if port else connect_host

    canonical_resource = f"/{bucket}/{object_key}"
    canonical_oss_headers = "x-oss-server-side-encryption:AES256\n"

    last_error = "unknown upload error"
    for attempt in range(1, retries + 1):
        conn: http.client.HTTPConnection | None = None
        try:
            date_header = email.utils.formatdate(usegmt=True)
            signature = oss_v1_signature(
                method="PUT",
                content_md5=content_md5,
                content_type=content_type,
                date_header=date_header,
                canonical_oss_headers=canonical_oss_headers,
                canonical_resource=canonical_resource,
                access_key_secret=access_key_secret,
            )
            headers = {
                "Host": host_header,
                "Date": date_header,
                "Content-Length": str(size),
                "Content-Type": content_type,
                "Content-MD5": content_md5,
                "x-oss-server-side-encryption": "AES256",
                "Authorization": f"OSS {access_key_id}:{signature}",
            }
            if scheme == "https":
                conn = http.client.HTTPSConnection(
                    connect_host,
                    port=port,
                    timeout=timeout,
                    context=ssl.create_default_context(),
                )
            else:
                conn = http.client.HTTPConnection(connect_host, port=port, timeout=timeout)

            conn.putrequest("PUT", request_path, skip_host=True)
            for header_name, header_value in headers.items():
                conn.putheader(header_name, header_value)
            conn.endheaders()

            with file_path.open("rb") as handle:
                while True:
                    chunk = handle.read(CHUNK_SIZE)
                    if not chunk:
                        break
                    conn.send(chunk)

            response = conn.getresponse()
            body = response.read(4096)
            if response.status in (200, 201):
                etag = (response.getheader("ETag") or "").strip().strip('"').lower()
                if etag and re.fullmatch(r"[0-9a-f]{32}", etag) and etag != md5_hex:
                    raise RuntimeError(
                        f"OSS ETag mismatch for {file_path.name}: expected {md5_hex}, got {etag}"
                    )
                return

            snippet = body.decode("utf-8", errors="replace").strip().replace("\n", " ")[:200]
            last_error = f"HTTP {response.status} uploading {file_path.name}: {snippet}"
            if response.status < 500 and response.status != 429:
                raise RuntimeError(last_error)
        except Exception as exc:
            last_error = f"{type(exc).__name__}: {exc}"
            if isinstance(exc, RuntimeError) and "HTTP 4" in str(exc) and "HTTP 429" not in str(exc):
                raise
        finally:
            if conn is not None:
                try:
                    conn.close()
                except Exception:
                    pass

        if attempt < retries:
            time.sleep(min(2 ** (attempt - 1), 8))

    raise RuntimeError(f"failed uploading {file_path.name} after {retries} attempts: {last_error}")


def main() -> int:
    parser = argparse.ArgumentParser(description="Upload verified HENU Kit artifacts to Aliyun OSS.")
    parser.add_argument("--artifact-dir", required=True)
    parser.add_argument("--sha", required=True)
    parser.add_argument("--checksum-manifest", required=True)
    parser.add_argument("--jobs", type=int, default=6)
    parser.add_argument("--retries", type=int, default=3)
    parser.add_argument("--timeout", type=int, default=300)
    args = parser.parse_args()

    if not SHA40_RE.match(args.sha):
        die("--sha must be a 40-character lowercase Git SHA")
    if not (1 <= args.jobs <= 16):
        die("--jobs must be between 1 and 16")
    if not (1 <= args.retries <= 10):
        die("--retries must be between 1 and 10")
    if args.timeout < 5:
        die("--timeout must be at least 5 seconds")

    bucket = os.environ.get("HENUKIT_RELEASE_OSS_BUCKET", "").strip()
    endpoint_raw = os.environ.get("HENUKIT_RELEASE_OSS_ENDPOINT", "").strip()
    prefix = validate_prefix(os.environ.get("HENUKIT_RELEASE_OSS_PREFIX", "henukit-releases"))
    access_key_id = os.environ.get("HENUKIT_RELEASE_OSS_ACCESS_KEY_ID", "").strip()
    access_key_secret = os.environ.get("HENUKIT_RELEASE_OSS_ACCESS_KEY_SECRET", "").strip()

    if not BUCKET_RE.match(bucket):
        die("HENUKIT_RELEASE_OSS_BUCKET is missing or invalid")
    scheme, host, port, is_loopback = parse_endpoint(endpoint_raw)
    if not access_key_id or any(ch.isspace() for ch in access_key_id):
        die("HENUKIT_RELEASE_OSS_ACCESS_KEY_ID is missing or invalid")
    if not access_key_secret or any(ch.isspace() for ch in access_key_secret):
        die("HENUKIT_RELEASE_OSS_ACCESS_KEY_SECRET is missing or invalid")

    artifact_dir = pathlib.Path(args.artifact_dir)
    if artifact_dir.is_symlink() or not artifact_dir.is_dir():
        die("--artifact-dir must be a non-symlink directory")
    manifest_path = pathlib.Path(args.checksum_manifest)
    entries = parse_checksum_manifest(manifest_path, args.sha)

    upload_plan: list[tuple[pathlib.Path, str, str, bytes, int]] = []
    for archive_name, expected_digest in entries:
        archive_path = artifact_dir / archive_name
        actual_sha256, md5_bytes, size = compute_digests(archive_path)
        if actual_sha256 != expected_digest:
            die(
                f"checksum mismatch before OSS upload for {archive_name}: "
                f"expected {expected_digest}, got {actual_sha256}"
            )
        companion_path = artifact_dir / f"{archive_name}.sha256"
        verify_companion_checksum(companion_path, archive_name, expected_digest)
        _, companion_md5, companion_size = compute_digests(companion_path)

        upload_plan.append(
            (archive_path, f"{prefix}/{args.sha}/{archive_name}", "application/gzip", md5_bytes, size)
        )
        upload_plan.append(
            (
                companion_path,
                f"{prefix}/{args.sha}/{archive_name}.sha256",
                "text/plain; charset=utf-8",
                companion_md5,
                companion_size,
            )
        )

    manifest_sha, manifest_md5, manifest_size = compute_digests(manifest_path)
    if not manifest_sha:
        die("could not hash checksum manifest")

    print(
        f"upload-henukit-artifacts-oss: uploading {len(upload_plan) + 1} verified objects "
        f"for {args.sha} to oss://{bucket}/{prefix}/{args.sha}/ (jobs={args.jobs})"
    )

    with concurrent.futures.ThreadPoolExecutor(max_workers=args.jobs) as executor:
        futures = {
            executor.submit(
                upload_one_object,
                file_path=file_path,
                object_key=object_key,
                content_type=content_type,
                md5_bytes=md5_bytes,
                size=size,
                scheme=scheme,
                host=host,
                port=port,
                is_loopback=is_loopback,
                bucket=bucket,
                access_key_id=access_key_id,
                access_key_secret=access_key_secret,
                retries=args.retries,
                timeout=args.timeout,
            ): file_path.name
            for file_path, object_key, content_type, md5_bytes, size in upload_plan
        }
        errors: list[str] = []
        for future in concurrent.futures.as_completed(futures):
            name = futures[future]
            try:
                future.result()
                print(f"upload-henukit-artifacts-oss: uploaded {name}")
            except Exception as exc:
                errors.append(f"{name}: {exc}")

    if errors:
        for error in sorted(errors):
            print(f"upload-henukit-artifacts-oss: ERROR {error}", file=sys.stderr)
        return 1

    manifest_object_key = f"{prefix}/{args.sha}/{manifest_path.name}"
    upload_one_object(
        file_path=manifest_path,
        object_key=manifest_object_key,
        content_type="text/plain; charset=utf-8",
        md5_bytes=manifest_md5,
        size=manifest_size,
        scheme=scheme,
        host=host,
        port=port,
        is_loopback=is_loopback,
        bucket=bucket,
        access_key_id=access_key_id,
        access_key_secret=access_key_secret,
        retries=args.retries,
        timeout=args.timeout,
    )
    print(f"upload-henukit-artifacts-oss: uploaded {manifest_path.name}")
    print(
        f"upload-henukit-artifacts-oss: completed mirror upload for {args.sha} "
        f"({len(upload_plan) + 1} objects)"
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
