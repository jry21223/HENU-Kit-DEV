---
status: accepted
amends: 0027, 0028, 0029, 0031, 0061
---

# Library may sign material downloads with a read-only RAM user AccessKey outside ECS

ADR-0027 through ADR-0031 give Library one OSS credential source: temporary
ECS RAM role credentials from the instance metadata service through IMDSv2.
Server-side HEAD requests use the Beijing internal endpoint. Both exist only
on Alibaba Cloud ECS. If Library runs anywhere else, every Download Start
fails with `503 DOWNLOAD_TEMPORARILY_UNAVAILABLE` and the Owner Catalog
Activation CLI cannot verify objects.

On 2026-12-12 the owner approved one exception to the "no long-lived
AccessKey" rule: material downloads may use a **read-only, least-privilege RAM
user AccessKey**. The approval covers read-only access only. This ADR records
that exception. It does not choose a new production host and does not change
the current production configuration.

## Decision

- Library supports exactly two OSS credential sources and the operator selects
  one explicitly:
  - `LIBRARY_OSS_ECS_RAM_ROLE`: ECS RAM role through IMDSv2. This remains the
    default and its behavior is unchanged.
  - `LIBRARY_OSS_ACCESS_KEY_FILE`: an absolute path to a file mounted read-only
    into the container, containing exactly the lines
    `access_key_id=<id>` and `access_key_secret=<secret>`.
- Library refuses to start when both sources are set, when neither is set,
  or when the key file is missing, is not a regular file (a symlink counts as
  not regular), has permissions other than `0400`, is larger than 1 KiB, or
  is malformed. There is no fallback from one source to the other. Error
  messages name the variable and the broken rule and never include key
  material. The key is read once at startup; rotating it means replacing the
  file and restarting Library.
- Key values never go into environment variables, env-file examples, Compose
  files, images, logs or test fixtures. The Library image contains only the
  two binaries. The OSS SDK log level is forced off so debug logging cannot
  dump signed requests. `ALIBABA_CLOUD_ACCESS_KEY_*` variables remain
  unsupported.
- `LIBRARY_OSS_INTERNAL_ENDPOINT` is the endpoint for server-side HEAD/GET. It
  accepts only `https://oss-cn-beijing-internal.aliyuncs.com` (default) or
  `https://oss-cn-beijing.aliyuncs.com` (outside Alibaba Cloud). The grant
  endpoint, the Bucket and the only accepted browser grant host
  `henukit.oss-cn-beijing.aliyuncs.com` stay fixed. The Owner Catalog
  Activation CLI still rejects caller-supplied endpoints: with the ECS role it
  HEADs through the internal endpoint, and with the key file it HEADs through
  the public endpoint.
- A grant signed with the key carries the RAM user's AccessKey ID in
  `x-oss-credential` and no `x-oss-security-token`. Library accepts that shape
  only for grants its store marks as AccessKey-signed. An ECS role grant still
  needs exactly one security token. Portal Gateway accepts at most one
  non-empty token. All other ADR-0027 checks are unchanged: HTTPS, fixed
  host, exact path and VersionId, `GET`, attachment disposition, `no-store`,
  60 seconds or less, and no unknown parameters.
- The RAM user gets only `oss:GetObject` and `oss:GetObjectVersion` on
  `henukit/releases/*` over HTTPS. It gets no List, Put, Delete, ACL, policy,
  Bucket-configuration, KMS or STS permission.
- With the key file, Library disables submission staging (ADR-0061) before any
  OSS call. Upload intents, finalize, Console review download grants and
  ingest payloads return `503 DEPENDENCY_UNAVAILABLE`, and Library logs this at
  startup. The read-only key is never extended with write access or with
  access to `submissions/pending/`. Whether to support submissions outside ECS
  is a separate owner decision.
- `docker-compose.henukit.library-oss-access-key.yml` is an opt-in overlay
  that mounts the file and selects the public endpoint. The generated release
  Compose file and the automated deploy do not include it, so the current
  production path does not change.

## Risks and controls

- A long-lived secret does not expire. Controls: read-only scope on one
  prefix, an HTTPS-only condition, a dedicated RAM user with no console login,
  file mode `0400` owned by the container user, mounted read-only, never
  copied through personal machines or chat, and rotated at least every 90
  days and immediately after any suspected exposure.
- If the key leaks, an attacker can read published material versions, which
  are already public-free content. They cannot list, write, delete or change
  the Bucket.
- The AccessKey ID, but never the secret, appears in browser-visible signed
  URLs and OSS access logs. It is an identifier, not a credential.
- An automated deploy on a host that relies on the overlay would recreate
  Library without it. Library would then start with the ECS role and every
  download would fail. Until the release path carries the overlay, such a host
  must not run unattended Library deploys.

## Rotation and revocation

- Rotate: create a second AccessKey for the same RAM user, replace the file
  atomically with the same owner and mode, restart Library, verify one real
  download, then disable and delete the old AccessKey.
- Revoke: disable the AccessKey in the RAM console first, then delete it,
  remove the file and restart Library with another approved credential or keep
  it stopped. Downloads fail until another approved credential is configured.
- Retire the exception by moving to temporary credentials: STS
  `AssumeRoleWithOIDC` from an OIDC identity provider registered in RAM (no
  stored secret at all), or at minimum STS `AssumeRole` so that only short-lived
  role sessions sign URLs. Once one of those works, withdraw this exception and
  delete the RAM user.

## Consequences

- Library can issue material downloads, and its activation CLI can verify
  objects, on a host outside Alibaba Cloud without the ECS metadata service.
- Unchanged and still ECS-only: the materials publisher and canary
  (`materials-oss-release`, `materials-oss-canary`) keep the fixed ECS role
  and internal endpoint and fail closed elsewhere. The root activation wrapper
  and `activate-henukit-materials.mjs` still pass only the ECS role to the
  Library CLI, so activation off ECS needs a follow-up change. Submission
  staging is disabled.
- A green local test proves configuration and signing behavior, not that a
  production host can download. Production acceptance still requires a real
  Portal download compared byte-for-byte with sealed evidence (ADR-0031).
