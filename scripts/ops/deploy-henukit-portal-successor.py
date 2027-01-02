#!/usr/bin/env python3
"""Replace only Portal over the active Practice cohort, preserving its rollback."""

import argparse
import contextlib
from datetime import datetime, timezone
import fcntl
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import re
import secrets
import shutil
import stat
import subprocess
import sys
import tarfile
import tempfile
import time

BASE = Path(__file__).with_name("deploy-henukit-food-scoped.py")
# Validate the import before executing it; bootstrap verifies the attestation
# before invoking either file. The inherited provenance gate binds both again.
owner = os.geteuid()
boundary = Path("/")
if "--test-root" in sys.argv:
    boundary = Path(sys.argv[sys.argv.index("--test-root") + 1]).resolve()
    if owner == 0 or boundary == Path(tempfile.gettempdir()).resolve() or not boundary.is_relative_to(Path(tempfile.gettempdir()).resolve()) or not BASE.resolve().is_relative_to(boundary):
        raise SystemExit("portal-successor: invalid test boundary")
for entry in (BASE, *BASE.absolute().parents):
    if entry == boundary:
        break
    info = entry.lstat()
    if entry.is_symlink() or info.st_uid != owner or info.st_mode & 0o022:
        raise SystemExit("portal-successor: untrusted engine path")
spec = importlib.util.spec_from_file_location("henukit_scoped_engine", BASE)
engine = importlib.util.module_from_spec(spec)
spec.loader.exec_module(engine)
require = engine.require

SERVICES = ("portal",)
PREDECESSOR_SCOPE = ("portal", "portal-gateway", "food", "console-gateway", "quizcraft")
MEMBERSHIP_SCOPE = ("account-portfolio", "nginx")
CHECKPOINT_FORMAT = "henukit-portal-successor-v3"
PORTAL_ONLY_FORMAT = "henukit-portal-only-v1"
APPROVAL_FORMAT = "henukit-portal-only-approval-v1"
OFFHOST_FORMAT = "henukit-offhost-running-digests-v1"
OFFHOST_NAMESPACE = "henukit-offhost-evidence-v1"
MANIFEST_NAMESPACE = "henukit-release-digest-manifest-v1"
MANIFEST_SCHEMA = "henukit-release-digest-manifest-v1"
OFFHOST_MAX_AGE_SECONDS = 3600
OFFHOST_MAX_FUTURE_SKEW_SECONDS = 60
APPROVAL_MAX_AGE_SECONDS = 86400
COMPARE_MAX_COMMITS = 250
SHA40_RE = re.compile(r"^[0-9a-f]{40}$")
SHA256_HEX_RE = re.compile(r"^[0-9a-f]{64}$")
DIGEST_RE = re.compile(r"^sha256:[0-9a-f]{64}$")
REGISTRY_RE = re.compile(r"^[a-z0-9][a-z0-9.-]*(?::[0-9]{1,5})?$")
NAMESPACE_RE = re.compile(r"^[a-z0-9][a-z0-9._-]{0,63}$")
ISO_UTC_RE = re.compile(r"^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z$")

INFRA_LOCAL_SERVICES = ("getwork-mcp-relay", "postgres", "redis", "nginx")
RUNTIME_INVARIANT_DIRS = ("migrations", "infra", "materials-runtime", "getwork-node-deploy")

# Parity-tested against scripts/ops/henukit-release-images.sh.
CANONICAL_SERVICES = (
    {"name": "console", "image": "henukit-console", "service": "console", "role": "baseline"},
    {"name": "console-gateway", "image": "henukit-console-gateway", "service": "console-gateway", "role": "baseline"},
    {"name": "platform-core", "image": "henukit-platform-core", "service": "platform-core", "role": "baseline"},
    {"name": "platform-mail-worker", "image": "henukit-platform-mail-worker", "service": "platform-mail-worker", "role": "baseline"},
    {"name": "platform-smtp-provider", "image": "henukit-platform-smtp-provider", "service": "platform-smtp-provider", "role": "baseline"},
    {"name": "portal", "image": "henukit-portal", "service": "portal", "role": "baseline"},
    {"name": "portal-summary", "image": "henukit-portal-summary", "service": "portal-summary", "role": "baseline"},
    {"name": "portal-api", "image": "henukit-portal-api", "service": "portal-api", "role": "baseline"},
    {"name": "account-portfolio", "image": "henukit-account-portfolio", "service": "account-portfolio", "role": "conditional"},
    {"name": "notice", "image": "henukit-notice", "service": "notice", "role": "conditional"},
    {"name": "notice-worker", "image": "henukit-notice-worker", "service": "notice-worker", "role": "conditional"},
    {"name": "food", "image": "henukit-food", "service": "food", "role": "conditional"},
    {"name": "food-mcp", "image": "henukit-food-mcp", "service": "food-mcp", "role": "conditional"},
    {"name": "library", "image": "henukit-library", "service": "library", "role": "conditional"},
    {"name": "library-mcp", "image": "henukit-library-mcp", "service": "library-mcp", "role": "conditional"},
    {"name": "career-opportunities", "image": "henukit-career-opportunities", "service": "career-opportunities", "role": "conditional"},
    {"name": "getwork-mcp", "image": "henukit-getwork-mcp", "service": "getwork-mcp", "role": "conditional"},
    {"name": "career-mcp", "image": "henukit-career-mcp", "service": "career-mcp", "role": "conditional"},
    {"name": "portal-gateway", "image": "henukit-portal-gateway", "service": "portal-gateway", "role": "baseline"},
    {"name": "quizcraft", "image": "henukit-quizcraft", "service": "quizcraft", "role": "conditional"},
)

# Parity-tested against scripts/ops/detect-changed-services.mjs.
JS_WORKSPACE_SHARED_FILES = (
    "package.json",
    "pnpm-lock.yaml",
    "pnpm-workspace.yaml",
    ".dockerignore",
    "apps/console/package.json",
    "apps/portal/package.json",
    "apps/web/package.json",
    "apps/study-legacy-admin/package.json",
    "products/quizcraft/web-app/package.json",
    "scripts/tests/oauth-continuation-e2e/package.json",
)
JS_WORKSPACE_SHARED_PREFIXES = ("packages/",)
GLOBAL_INVENTORY_FILES = ("scripts/ops/henukit-release-images.sh",)

SERVICE_DEPENDENCY_RULES = {
    "console": (("apps/console/", *JS_WORKSPACE_SHARED_PREFIXES), JS_WORKSPACE_SHARED_FILES),
    "console-gateway": (("services/console-gateway/",), ()),
    "platform-core": (("services/platform-core/",), ()),
    "platform-mail-worker": (("services/platform-core/",), ()),
    "platform-smtp-provider": (("services/platform-core/",), ()),
    "portal": (("apps/portal/", *JS_WORKSPACE_SHARED_PREFIXES), JS_WORKSPACE_SHARED_FILES),
    "portal-summary": (("services/portal-summary/",), ()),
    "portal-api": (("services/portal-api/",), ()),
    "account-portfolio": (("services/account-portfolio/",), ()),
    "notice": (("services/notice/",), ()),
    "notice-worker": (("services/notice/",), ()),
    "food": (("services/food/",), ()),
    "food-mcp": (("services/food-mcp/",), ()),
    "library": (("services/library/",), ()),
    "library-mcp": (("services/library-mcp/",), ()),
    "career-opportunities": (("services/career-opportunities/",), ()),
    "getwork-mcp": (("services/getwork-mcp/",), ()),
    "career-mcp": (("services/career-mcp/",), ()),
    "portal-gateway": (("services/portal-gateway/",), ()),
    "quizcraft": (("products/quizcraft/go-service/",), ()),
}


def normalize_repo_path(raw_path):
    value = str(raw_path or "").replace("\\", "/")
    while value.startswith("./"):
        value = value[2:]
    value = value.lstrip("/").strip()
    return value


def _path_matches_rule(file_path, rule):
    prefixes, files = rule
    if file_path in files:
        return True
    return any(file_path.startswith(prefix) for prefix in prefixes)


def affected_services_for_path(raw_path):
    normalized = normalize_repo_path(raw_path)
    if not normalized:
        return set()
    if normalized in GLOBAL_INVENTORY_FILES:
        return {item["name"] for item in CANONICAL_SERVICES}
    return {
        name for name, rule in SERVICE_DEPENDENCY_RULES.items()
        if _path_matches_rule(normalized, rule)
    }


def is_pure_portal_path(raw_path):
    raw = str(raw_path or "")
    if not raw or raw.startswith("/") or "\\" in raw or any(ord(ch) < 32 for ch in raw):
        return False
    parts = raw.split("/")
    if any(part in ("", ".", "..") for part in parts):
        return False
    if not raw.startswith("apps/portal/"):
        return False
    # Build-definition changes can alter runtime user, entrypoint, env, or exposed ports.
    if raw == "apps/portal/Dockerfile" or raw.startswith("apps/portal/Dockerfile."):
        return False
    return affected_services_for_path(raw) == {"portal"}


def parse_utc_iso(value):
    require(isinstance(value, str) and ISO_UTC_RE.fullmatch(value), "invalid UTC ISO-8601 timestamp")
    return datetime.strptime(value, "%Y-%m-%dT%H:%M:%SZ").replace(tzinfo=timezone.utc)


def _safe_git_env():
    env = {
        k: v for k, v in os.environ.items()
        if not k.startswith("GIT_")
    }
    env["GIT_CONFIG_NOSYSTEM"] = "1"
    env["GIT_CONFIG_GLOBAL"] = "/dev/null"
    env["GIT_TERMINAL_PROMPT"] = "0"
    return env


def _git_checked(git_bin, repo, *args):
    cmd = [
        git_bin,
        "--no-replace-objects",
        "-c", "core.fsmonitor=false",
        "-c", "core.hooksPath=/dev/null",
        "-c", "core.pager=cat",
        "-c", "diff.external=",
        "-C", str(repo),
        *args,
    ]
    result = subprocess.run(
        cmd,
        env=_safe_git_env(),
        capture_output=True,
        timeout=60,
    )
    require(result.returncode == 0, "git command failed: " + args[0] + "; verify --git-repo contains exact commit objects")
    return result.stdout


def _parse_raw_diff_records(raw_bytes):
    tokens = [t.decode("utf-8", errors="strict") for t in raw_bytes.split(b"\0") if t]
    records = []
    index = 0
    while index < len(tokens):
        header = tokens[index]
        require(header.startswith(":"), "malformed git raw diff header")
        fields = header[1:].split(" ")
        require(len(fields) == 5, "unexpected git raw diff field count")
        old_mode, new_mode, _old_sha, _new_sha, status = fields
        index += 1
        require(index < len(tokens), "missing path in git raw diff")
        path = tokens[index]
        index += 1
        extra_path = None
        if status.startswith(("R", "C")):
            require(index < len(tokens), "missing target path in git raw diff")
            extra_path = tokens[index]
            index += 1
        records.append((old_mode, new_mode, status, path, extra_path))
    return records


def verify_pure_portal_git_range(git_bin, repo, baseline_sha, candidate_sha, expected_ahead_by=None):
    require(SHA40_RE.fullmatch(baseline_sha) and SHA40_RE.fullmatch(candidate_sha), "invalid git SHA")
    require(baseline_sha != candidate_sha, "baseline and candidate SHA must differ")
    for sha in (baseline_sha, candidate_sha):
        obj_type = _git_checked(git_bin, repo, "cat-file", "-t", sha).decode().strip()
        require(obj_type == "commit", "git object is not a commit: " + sha)
    anc = subprocess.run(
        [
            git_bin,
            "--no-replace-objects",
            "-c", "core.fsmonitor=false",
            "-c", "core.hooksPath=/dev/null",
            "-C", str(repo),
            "merge-base", "--is-ancestor", baseline_sha, candidate_sha,
        ],
        env=_safe_git_env(),
        capture_output=True,
        timeout=60,
    )
    require(anc.returncode == 0, "baseline SHA is not a strict ancestor of candidate SHA; select a verified ancestor baseline")

    commit_lines = _git_checked(
        git_bin, repo, "rev-list", "--parents", f"{baseline_sha}..{candidate_sha}"
    ).decode().splitlines()
    require(bool(commit_lines), "no commits between baseline and candidate")
    require(len(commit_lines) <= COMPARE_MAX_COMMITS, "commit range exceeds inspection cap")
    if expected_ahead_by is not None:
        require(expected_ahead_by <= COMPARE_MAX_COMMITS, "remote compare exceeds inspection cap (truncated)")
        require(len(commit_lines) == expected_ahead_by, "local git commit count differs from remote compare")

    commits = []
    for line in commit_lines:
        parts = line.split()
        commit_sha = parts[0]
        require(SHA40_RE.fullmatch(commit_sha), "invalid commit SHA in range")
        commits.append(commit_sha)

    def validate_records(records, label):
        paths = []
        for old_mode, new_mode, status, path, extra_path in records:
            for mode in (old_mode, new_mode):
                require(mode not in ("120000", "160000"), f"symlink or submodule change rejected in {label}: {path}")
            for item_path in [path] + ([extra_path] if extra_path is not None else []):
                require(
                    is_pure_portal_path(item_path),
                    f"non-Portal change rejected in {label}: {item_path} ({status})",
                )
                paths.append(item_path)
        return paths

    net_records = _parse_raw_diff_records(
        _git_checked(
            git_bin, repo,
            "diff", "--no-ext-diff", "--no-textconv", "--no-renames", "--raw", "-z",
            baseline_sha, candidate_sha,
        )
    )
    require(bool(net_records), "empty net diff between baseline and candidate; nothing Portal-only to release")
    net_files = sorted(set(validate_records(net_records, "net-diff")))

    all_touched = set(net_files)
    for commit_sha in commits:
        raw = _git_checked(
            git_bin, repo,
            "diff-tree", "--no-ext-diff", "--no-textconv", "--root", "-m", "--no-commit-id", "--no-renames", "-r", "-z",
            commit_sha,
        )
        records = _parse_raw_diff_records(raw)
        all_touched.update(validate_records(records, f"commit {commit_sha[:8]}"))

    return {
        "baseline_sha": baseline_sha,
        "candidate_sha": candidate_sha,
        "commit_count": len(commits),
        "commits": commits,
        "net_files": net_files,
        "all_touched_files": sorted(all_touched),
    }


def verify_digest_manifest(manifest, expected_sha="", expected_runtime_sha256=""):
    require(isinstance(manifest, dict), "digest manifest must be a JSON object")
    require(manifest.get("schema_version") == MANIFEST_SCHEMA, "unsupported digest manifest schema")
    release_sha = manifest.get("release_sha", "")
    require(isinstance(release_sha, str) and SHA40_RE.fullmatch(release_sha), "invalid manifest release_sha")
    if expected_sha:
        require(release_sha == expected_sha, "manifest release_sha mismatch")
    baseline_sha = manifest.get("baseline_sha")
    require(baseline_sha is None or (isinstance(baseline_sha, str) and SHA40_RE.fullmatch(baseline_sha)), "invalid manifest baseline_sha")
    registry = manifest.get("registry", "")
    namespace = manifest.get("namespace", "")
    require(isinstance(registry, str) and REGISTRY_RE.fullmatch(registry), "invalid manifest registry")
    require(isinstance(namespace, str) and NAMESPACE_RE.fullmatch(namespace), "invalid manifest namespace")
    runtime = manifest.get("runtime")
    require(isinstance(runtime, dict), "manifest runtime section missing")
    require(runtime.get("archive") == f"henukit-runtime-{release_sha}.tar.gz", "manifest runtime archive mismatch")
    runtime_sha = runtime.get("sha256", "")
    require(isinstance(runtime_sha, str) and SHA256_HEX_RE.fullmatch(runtime_sha), "invalid manifest runtime sha256")
    if expected_runtime_sha256:
        require(runtime_sha == expected_runtime_sha256, "manifest runtime sha256 mismatch")
    services = manifest.get("services")
    require(isinstance(services, dict), "manifest services missing")
    expected_names = {item["name"] for item in CANONICAL_SERVICES}
    require(set(services.keys()) == expected_names, "manifest services do not match canonical 20-service inventory")
    for item in CANONICAL_SERVICES:
        name = item["name"]
        entry = services[name]
        require(isinstance(entry, dict), "invalid manifest entry: " + name)
        require(entry.get("image") == item["image"] and entry.get("role") == item["role"], "manifest metadata mismatch: " + name)
        img_digest = entry.get("digest", "")
        require(isinstance(img_digest, str) and DIGEST_RE.fullmatch(img_digest), "invalid manifest digest: " + name)
        expected_ref = f"{registry}/{namespace}/{item['image']}@{img_digest}"
        require(entry.get("image_ref") == expected_ref, "manifest image_ref mismatch: " + name)
        require(isinstance(entry.get("source_hash"), str) and SHA256_HEX_RE.fullmatch(entry["source_hash"]), "invalid source_hash: " + name)
        require(isinstance(entry.get("built_sha"), str) and SHA40_RE.fullmatch(entry["built_sha"]), "invalid built_sha: " + name)
        require(isinstance(entry.get("rebuilt"), bool), "invalid rebuilt flag: " + name)
    return manifest


def verify_portal_only_digest_manifests(baseline_manifest, candidate_manifest, portal_candidates):
    require(
        candidate_manifest.get("baseline_sha") == baseline_manifest["release_sha"],
        "candidate manifest baseline_sha does not match selected baseline release_sha",
    )
    require(
        baseline_manifest["registry"] == candidate_manifest["registry"]
        and baseline_manifest["namespace"] == candidate_manifest["namespace"],
        "registry or namespace changed between baseline and candidate manifests",
    )
    for item in CANONICAL_SERVICES:
        name = item["name"]
        base_entry = baseline_manifest["services"][name]
        cand_entry = candidate_manifest["services"][name]
        if name == "portal":
            require(
                cand_entry["rebuilt"] is True
                and cand_entry["built_sha"] == candidate_manifest["release_sha"]
                and cand_entry["digest"] in portal_candidates,
                "candidate Portal manifest digest does not match attested Portal archive",
            )
        else:
            require(
                cand_entry["rebuilt"] is False
                and cand_entry["digest"] == base_entry["digest"]
                and cand_entry["image_ref"] == base_entry["image_ref"]
                and cand_entry["source_hash"] == base_entry["source_hash"]
                and cand_entry["built_sha"] == base_entry["built_sha"],
                f"non-Portal service digest or source changed in manifest: {name}",
            )


def _read_trusted_bytes(path):
    with path.open("rb") as stream:
        info = os.fstat(stream.fileno())
        content = stream.read()
    after = path.lstat()
    require(
        (info.st_dev, info.st_ino, info.st_uid, info.st_gid, info.st_mode, info.st_size)
        == (after.st_dev, after.st_ino, after.st_uid, after.st_gid, after.st_mode, after.st_size),
        "file changed while reading: " + path.name,
    )
    meta = {
        "dev": info.st_dev,
        "ino": info.st_ino,
        "uid": info.st_uid,
        "gid": info.st_gid,
        "mode": stat.S_IMODE(info.st_mode),
        "size": info.st_size,
        "sha256": hashlib.sha256(content).hexdigest(),
    }
    return content, meta


def _file_identity_meta(path):
    _, meta = _read_trusted_bytes(path)
    return meta


class Release(engine.Release):
    services = SERVICES
    helper_file = Path(__file__)
    state_scope = "portal-successor"
    receipt_format = "henukit-portal-successor-v2"
    predecessor_rollbacks = ()

    def database_target(self, containers):
        # Portal has no database; reuse only the engine's configuration checks.
        pass

    def full_baseline(self):
        current = self.path("/opt/henukit/current")
        legacy = self.path("/opt/henukit-current")
        require(all(p.is_symlink() and p.lstat().st_uid == self.uid for p in (current, legacy)), "full aliases must be trusted symlinks")
        runtime = current.resolve()
        require(legacy.resolve() == runtime, "full release aliases disagree")
        for path in (runtime / "RELEASE_SHA", runtime / "docker-compose.henukit.release.yml", self.watch / "last-activated-sha"):
            self.trusted(path)
        sha = (runtime / "RELEASE_SHA").read_text().strip()
        require(re.fullmatch(r"[0-9a-f]{40}", sha) and (self.watch / "last-activated-sha").read_text().strip() == sha, "full baseline marker mismatch")
        return runtime, sha

    def pending(self):
        for folder in (self.watch / "approvals", self.watch / "rollback-contracts/pending"):
            self.trusted_directory(folder)
        pending = []
        for path in (self.watch / "approvals").iterdir():
            if path.name in ("consumed", "revoked"):
                self.trusted_directory(path)
            else:
                pending.append(path)
        require(not pending and not any((self.watch / "rollback-contracts/pending").iterdir()), "pending full release must be reconciled first")

    def membership_checkpoint(self, anchor):
        require(set(anchor) == {"record", "sha256"}, "invalid membership checkpoint binding")
        record = Path(anchor["record"])
        self.trusted(record, private=True)
        require(engine.digest(record) == anchor["sha256"], "membership checkpoint receipt changed")
        data = json.loads(record.read_text())
        sha = data["sha"]
        require(
            re.fullmatch(r"[0-9a-f]{40}", sha)
            and record == self.path("/var/lib/henukit-scoped-releases/account-membership") / sha / "receipt.json"
            and data["format"] == "henukit-account-membership-v1"
            and data["status"] == "active"
            and data["scope"] == list(MEMBERSHIP_SCOPE),
            "unsupported membership checkpoint",
        )
        runtime = Path(data["runtime"])
        for name, key in {
            "bin/deploy-henukit-account-membership.py": "helper_sha256",
            "bin/deploy-henukit-food-scoped.py": "engine_sha256",
            "bin/deploy-henukit-portal-successor.py": "portal_helper_sha256",
            "docker-compose.henukit.release.yml": "candidate_compose_sha256",
        }.items():
            self.trusted(runtime / name)
            require(engine.digest(runtime / name) == data[key], "membership runtime identity changed: " + name)
        self.trusted(runtime / "RELEASE_SHA")
        require((runtime / "RELEASE_SHA").read_text().strip() == sha, "membership runtime SHA mismatch")
        require(set(data["configuration_hashes"]) == {"before.compose.json", "after.compose.json", "nginx.conf"}, "membership configuration inventory differs")
        for name, checksum in data["configuration_hashes"].items():
            path = record.parent / name
            self.trusted(path, private=True)
            require(engine.digest(path) == checksum, "membership configuration changed")
        backup = record.parent / "configuration.backup"
        self.trusted(backup, private=True)
        self.trusted(self.envfile, private=True)
        require(engine.digest(backup) == data["environment_sha256"] == engine.digest(self.envfile), "membership environment changed")
        source = Path(data["nginx_source"])
        self.trusted(source)
        require(source.read_text() == data["nginx_before"], "retained membership Nginx source changed")

        # Reuse only the retained, hash-bound helper's read-only configuration
        # check. Its old whole-cohort check would reject the newer Portal.
        path = runtime / "bin/deploy-henukit-account-membership.py"
        spec = importlib.util.spec_from_file_location("henukit_retained_membership", path)
        module = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(module)
        options = argparse.Namespace(**vars(self.o))
        options.sha, options.run_id, options.rollback = sha, data["run_id"], True
        try:
            retained = module.Release(options)
            containers = self.containers()
            require(all(containers["henukit-" + s + "-1"]["State"]["Running"] and containers["henukit-" + s + "-1"]["State"].get("Health", {}).get("Status", "healthy") == "healthy" for s in MEMBERSHIP_SCOPE), "membership checkpoint service unhealthy")
            checkpoint = retained.snapshot(containers, True)
            retained.selected_configuration(data, True)
        except module.engine.ReleaseError as error:
            raise engine.ReleaseError("retained membership configuration failed: " + str(error)) from error
        require(set(checkpoint) == {"henukit-" + s + "-1" for s in MEMBERSHIP_SCOPE} and self.live_checkpoint_matches(checkpoint, data["selected_checkpoint"]), "membership checkpoint containers changed")
        images = data["images"]
        require(set(images) == set(MEMBERSHIP_SCOPE) and all(checkpoint["henukit-" + s + "-1"]["image"] == images[s] for s in MEMBERSHIP_SCOPE), "membership checkpoint image differs")
        return data

    @staticmethod
    def live_checkpoint_matches(actual, expected):
        return actual == expected

    @staticmethod
    def membership_projection(data):
        return {**{n: v for n, v in data["unselected"].items() if n != "henukit-portal-1"}, **data["selected_checkpoint"]}

    def membership_predecessor(self, anchor, record, previous):
        data = self.membership_checkpoint(anchor)
        require(
            data["predecessor_record"] == str(record)
            and data["predecessor_receipt_sha256"] == engine.digest(record)
            and data["baseline"] == previous["baseline"]
            and data["baseline_runtime"] == previous["baseline_runtime"]
            and data["baseline_compose_sha256"] == previous["baseline_compose_sha256"]
            and previous["scope"] == list(SERVICES),
            "membership predecessor binding changed",
        )
        selected = data["unselected"]["henukit-portal-1"]
        require(selected["tag"] == "henukit-portal:" + previous["sha"] and selected["image"] == previous["images"]["portal"], "membership predecessor Portal differs")
        excluded = {"henukit-" + s + "-1" for s in MEMBERSHIP_SCOPE}
        require(
            {n: v for n, v in data["unselected"].items() if n != "henukit-portal-1"}
            == {n: v for n, v in previous["unselected"].items() if n not in excluded},
            "membership changed unrelated predecessor containers",
        )
        return data

    def predecessor_link(self, data, record, previous):
        require(
            data["predecessor_record"] == str(record)
            and data["predecessor_receipt_sha256"] == engine.digest(record)
            and data["predecessor_runtime"] == previous["runtime"]
            and data["predecessor_sha"] == data["old_version"] == previous["sha"]
            and data["old_deployed_at"] == previous["deployed_at"]
            and data["predecessor_compose_sha256"] == previous["candidate_compose_sha256"],
            "retained predecessor binding changed",
        )
        require(set(data["selected"]) == {"henukit-portal-1"}, "predecessor selection differs")
        selected = data["selected"]["henukit-portal-1"]
        require(selected["tag"] == "henukit-portal:" + previous["sha"] and selected["image"] == previous["images"]["portal"], "retained predecessor Portal image differs")
        if data["format"] == CHECKPOINT_FORMAT:
            anchor = data["membership_checkpoint"]
            if previous.get("membership_checkpoint"):
                require(anchor == previous["membership_checkpoint"] and data["marker_before"] == str(record.parent), "retained membership checkpoint binding changed")
                expected = previous["unselected"]
            else:
                checkpoint = self.membership_predecessor(anchor, record, previous)
                require(data["marker_before"] == str(Path(anchor["record"]).parent), "membership marker binding changed")
                require(data["selected"]["henukit-portal-1"] == checkpoint["unselected"]["henukit-portal-1"], "retained Portal checkpoint changed")
                expected = self.membership_projection(checkpoint)
            require(data["unselected"] == expected, "retained non-Portal containers changed")
        elif previous["scope"] == list(SERVICES):
            require(not previous.get("membership_checkpoint") and not data.get("membership_checkpoint"), "membership checkpoint cannot be discarded")
            require(data["unselected"] == previous["unselected"], "retained non-Portal containers changed")

    def predecessor_chain(self, record):
        chain, seen = [], set()
        for _ in range(64):
            self.trusted(record, private=True)
            data = json.loads(record.read_text())
            practice = data.get("format") == "henukit-practice-scoped-v1"
            portal = data.get("format") in ("henukit-portal-successor-v1", self.receipt_format, CHECKPOINT_FORMAT)
            scope = PREDECESSOR_SCOPE if practice else SERVICES
            require((practice or portal) and data.get("status") == "active" and data.get("scope") == list(scope), "unsupported predecessor scope/state")
            sha = data["sha"]
            require(re.fullmatch(r"[0-9a-f]{40}", sha) and sha != self.o.sha and record not in seen, "invalid or cyclic predecessor SHA")
            folder = "practice-console" if practice else "portal-successor"
            require(record == self.path("/var/lib/henukit-scoped-releases/" + folder) / sha / "receipt.json", "unexpected predecessor receipt path")
            seen.add(record)
            runtime = Path(data["runtime"])
            helper = "deploy-henukit-practice-scoped.py" if practice else self.helper_file.name
            for name, key in {
                "bin/" + helper: "helper_sha256",
                "bin/deploy-henukit-food-scoped.py": "engine_sha256",
                "docker-compose.henukit.release.yml": "candidate_compose_sha256",
            }.items():
                self.trusted(runtime / name)
                require(engine.digest(runtime / name) == data[key], "predecessor runtime identity changed: " + name)
            self.trusted(runtime / "RELEASE_SHA")
            require((runtime / "RELEASE_SHA").read_text().strip() == sha, "predecessor runtime SHA mismatch")
            require(set(data["images"]) == set(scope), "predecessor image scope mismatch")
            chain.append((record, data))
            checkpoint = bool(getattr(self, "checkpoint_anchor", None)) or any(item.get("membership_checkpoint") for _, item in chain)
            require(len(chain) + int(checkpoint) <= 64, "Portal predecessor chain exceeds 64 receipts")
            if practice:
                break
            if data["format"] == CHECKPOINT_FORMAT:
                self.membership_checkpoint(data["membership_checkpoint"])
            backup = record.parent / "configuration.backup"
            self.trusted(backup, private=True)
            require(engine.digest(backup) == data["configuration_backup_sha256"] == data["environment_sha256"], "retained configuration backup changed")
            previous_sha = data["predecessor_sha"]
            require(re.fullmatch(r"[0-9a-f]{40}", previous_sha), "invalid retained predecessor SHA")
            record = Path(data["predecessor_record"])
            require(record in {self.path("/var/lib/henukit-scoped-releases/" + kind) / previous_sha / "receipt.json" for kind in ("practice-console", "portal-successor")}, "unexpected retained predecessor path")
        else:
            raise engine.ReleaseError("Portal predecessor chain exceeds 64 receipts")
        root = chain[-1][1]
        baseline_compose = Path(root["baseline_runtime"]) / "docker-compose.henukit.release.yml"
        self.trusted(baseline_compose)
        baseline_digest = engine.digest(baseline_compose)
        for _, data in chain:
            require(data["baseline_compose_sha256"] == baseline_digest, "retained full baseline Compose changed")
            self.rollback_images({service: {
                "tag": "henukit-" + service + ":" + data["sha"], "image": image,
            } for service, image in data["images"].items()})
            require(data["baseline"] == root["baseline"] and data["baseline_runtime"] == root["baseline_runtime"], "retained full baseline differs")
        for (_, data), (record, previous) in zip(chain, chain[1:]):
            self.predecessor_link(data, record, previous)
        return chain

    def predecessor(self, containers):
        require(self.marker.is_symlink() and self.marker.lstat().st_uid == self.uid, "active scoped marker required")
        marker = self.marker.resolve()
        record = marker / "receipt.json"
        self.trusted(record, private=True)
        current = json.loads(record.read_text())
        membership = current.get("format") == "henukit-account-membership-v1"
        if membership:
            self.checkpoint_anchor = {"record": str(record), "sha256": engine.digest(record)}
            self.membership_checkpoint(self.checkpoint_anchor)
            record = Path(current["predecessor_record"])
        chain = self.predecessor_chain(record)
        record, data = chain[0]
        practice = chain[-1][1]
        for service in PREDECESSOR_SCOPE:
            previous = data if service == "portal" else practice
            item = containers["henukit-" + service + "-1"]
            require(item["Config"]["Image"] == "henukit-" + service + ":" + previous["sha"] and item["Image"] == previous["images"][service], "active predecessor image mismatch: " + service)
        if data["scope"] == list(SERVICES):
            expected = data["unselected"]
            if membership:
                checkpoint = self.membership_predecessor(self.checkpoint_anchor, record, data)
                expected = self.membership_projection(checkpoint)
                require(self.live_checkpoint_matches(self.snapshot(containers, True), {"henukit-portal-1": checkpoint["unselected"]["henukit-portal-1"]}), "membership Portal checkpoint changed")
            require(self.live_checkpoint_matches(self.snapshot(containers), expected), "active non-Portal containers changed")
        if data.get("membership_checkpoint"):
            self.checkpoint_anchor = data["membership_checkpoint"]
        self.marker_before = str(marker)
        return record, data

    @staticmethod
    def projection(rendered):
        result = {k: rendered.get(k) for k in ("name", "networks", "volumes", "configs", "secrets")}
        result["services"] = {"portal": dict(rendered["services"]["portal"])}
        result["services"]["portal"].pop("image", None)
        return result

    def preflight(self):
        attempt = self.source()
        images = self.provenance()
        baseline, full_sha = self.full_baseline()
        self.pending()
        require(not self.record.parent.exists(), "prior attempt requires explicit rollback or inspection")
        self.trusted(self.envfile, private=True)
        containers = self.containers()
        record, previous = self.predecessor(containers)
        require(previous["baseline"] == full_sha and Path(previous["baseline_runtime"]) == baseline, "predecessor full baseline differs")
        for name, item in containers.items():
            if name in {"henukit-" + s + "-1" for s in engine.DEFERRED}:
                require(not item["State"]["Running"], "deferred dependency must remain stopped")
            else:
                require(item["State"]["Running"] and item["State"].get("Health", {}).get("Status", "healthy") == "healthy", "non-deferred baseline service unhealthy: " + name)
        runtime = Path(previous["runtime"])
        old_sha, deployed = previous["sha"], previous["deployed_at"]
        require(re.fullmatch(r"\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ", deployed), "invalid predecessor timestamp")
        before = json.loads(self.compose(runtime, old_sha, old_sha, deployed, "config", "--format", "json"))
        after = json.loads(self.compose(self.runtime, self.o.sha, old_sha, deployed, "config", "--format", "json"))
        require(self.projection(before) == self.projection(after), "Portal or shared resource configuration is incompatible")
        self.running_configuration(containers, runtime, old_sha, old_sha, deployed, before)
        self.rollback_images(self.snapshot(containers, True))
        require(shutil.disk_usage(self.artifacts).free >= 4096 * 1024 * 1024, "less than 4096 MiB free")
        data = {
            "format": self.receipt_format, "scope": list(SERVICES), "sha": self.o.sha,
            "run_id": self.o.run_id, "attempt": attempt, "baseline": full_sha,
            "baseline_runtime": str(baseline), "runtime": str(self.runtime),
            "predecessor_record": str(record), "predecessor_receipt_sha256": engine.digest(record),
            "predecessor_runtime": str(runtime), "predecessor_sha": old_sha,
            "predecessor_compose_sha256": engine.digest(runtime / "docker-compose.henukit.release.yml"),
            "old_version": old_sha, "old_deployed_at": deployed,
            "baseline_compose_sha256": engine.digest(baseline / "docker-compose.henukit.release.yml"),
            "candidate_compose_sha256": engine.digest(self.runtime / "docker-compose.henukit.release.yml"),
            "helper_sha256": engine.digest(self.helper_file), "engine_sha256": engine.digest(BASE),
            "selected": self.snapshot(containers, True), "unselected": self.snapshot(containers),
            "image_candidates": images, "images": {}, "environment_sha256": engine.digest(self.envfile),
            "getwork_acceptance": "deferred", "whole_application_release": False,
        }
        if getattr(self, "checkpoint_anchor", None):
            data.update(format=CHECKPOINT_FORMAT, membership_checkpoint=self.checkpoint_anchor, marker_before=self.marker_before)
        return data

    @staticmethod
    def previous_marker(data):
        return Path(data["marker_before"]) if data["format"] == CHECKPOINT_FORMAT else Path(data["predecessor_record"]).parent

    def validate(self, data):
        require(data.get("format") in (self.receipt_format, CHECKPOINT_FORMAT) and data.get("scope") == list(SERVICES) and data.get("sha") == self.o.sha and data.get("run_id") == self.o.run_id, "successor receipt identity mismatch")
        require(data["helper_sha256"] == engine.digest(self.helper_file) and data["engine_sha256"] == engine.digest(BASE), "successor helper identity changed")
        for path, checksum in (
            (self.runtime / "docker-compose.henukit.release.yml", data["candidate_compose_sha256"]),
            (Path(data["baseline_runtime"]) / "docker-compose.henukit.release.yml", data["baseline_compose_sha256"]),
            (Path(data["predecessor_runtime"]) / "docker-compose.henukit.release.yml", data["predecessor_compose_sha256"]),
            (Path(data["predecessor_record"]), data["predecessor_receipt_sha256"]),
        ):
            self.trusted(path)
            require(engine.digest(path) == checksum, "retained release identity changed: " + path.name)
        self.checkpoint_anchor = data.get("membership_checkpoint") if data["format"] == CHECKPOINT_FORMAT else None
        expected, previous = self.predecessor_chain(Path(data["predecessor_record"]))[0]
        self.predecessor_link(data, expected, previous)
        require(self.marker.is_symlink() and self.marker.lstat().st_uid == self.uid and self.marker.resolve() in (self.previous_marker(data), self.record.parent), "foreign scoped marker")
        baseline, sha = self.full_baseline()
        require(str(baseline) == data["baseline_runtime"] and sha == data["baseline"], "full release baseline changed")

    def unchanged(self, data):
        self.validate(data)
        self.trusted(self.envfile, private=True)
        super().unchanged(data)
        self.pending()

    def backup(self, data):
        backup = self.record.parent / "configuration.backup"
        with self.envfile.open("rb") as source, backup.open("xb") as target:
            shutil.copyfileobj(source, target)
            target.flush()
            os.fsync(target.fileno())
        backup.chmod(0o600)
        self.trusted(backup, private=True)
        require(engine.digest(backup) == data["environment_sha256"], "configuration changed during backup")
        self.durable_directory(self.record.parent)
        data["configuration_backup_sha256"] = engine.digest(backup)

    def scope_acceptance(self, data, candidate):
        runtime = self.runtime if candidate else Path(data["predecessor_runtime"])
        sha = data["sha"] if candidate else data["predecessor_sha"]
        deployed = data["deployed_at"] if candidate else data["old_deployed_at"]
        rendered = json.loads(self.compose(runtime, sha, sha, deployed, "config", "--format", "json"))
        self.running_configuration(self.containers(), runtime, sha, sha, deployed, rendered)
        self.http("/api/v1/practice/catalog", (200,))

    def healthy(self, data, candidate):
        sha = data["sha"] if candidate else data["predecessor_sha"]
        expected = data["images"]["portal"] if candidate else data["selected"]["henukit-portal-1"]["image"]
        for _ in range(30):
            portal = self.containers()["henukit-portal-1"]
            if portal["State"]["Running"] and portal["Image"] == expected and portal["Config"]["Image"] == "henukit-portal:" + sha and portal["State"].get("Health", {}).get("Status", "healthy") == "healthy":
                break
            if not self.testing:
                time.sleep(2)
        else:
            raise engine.ReleaseError("Portal did not become ready")
        self.unchanged(data)
        for path in ("/", "/food", "/library", "/practice", "/api/v1/healthz", "/api/v1/library/materials"):
            self.http(path, (200,))
        self.http("/api/v1/account/summary", (200, 401, 403))
        self.http("/quiz/", (404,))
        self.http("/study-api/healthz", (404,))
        self.scope_acceptance(data, candidate)

    def restore(self, data):
        self.unchanged(data)
        self.rollback_images(data["selected"])
        backup = self.record.parent / "configuration.backup"
        self.trusted(backup, private=True)
        require(engine.digest(backup) == data["environment_sha256"] == data["configuration_backup_sha256"], "current configuration backup changed")
        self.compose(Path(data["predecessor_runtime"]), data["predecessor_sha"], data["old_version"], data["old_deployed_at"], "up", "-d", "--no-deps", "portal")
        self.healthy(data, False)
        if data["format"] == CHECKPOINT_FORMAT:
            # The old membership receipt binds the original Portal container ID.
            # A rollback recreates that container; retain our own blocking record
            # instead of making the immutable membership checkpoint claim it.
            data["rollback_portal_checkpoint"] = self.snapshot(self.containers(), True)
            self.write_receipt(data, "rolled_back")
            return
        temporary = self.watch / (".portal-successor-rollback-" + secrets.token_hex(8))
        temporary.symlink_to(self.previous_marker(data))
        os.replace(temporary, self.marker)
        self.durable_directory(self.watch)
        self.write_receipt(data, "rolled_back")

    def rollback(self):
        self.trusted(self.record, private=True)
        data = json.loads(self.record.read_text())
        require(data.get("status") in ("preparing", "prepared", "applying", "active", "rollback_failed", "rolled_back"), "unsupported successor state")
        with self.lock_watcher():
            self.unchanged(data)
            if data["status"] in ("preparing", "prepared"):
                require(self.marker.resolve() == self.previous_marker(data) and self.snapshot(self.containers(), True) == data["selected"], "pre-activation intent no longer matches original Portal")
                self.healthy(data, False)
                self.write_receipt(data, "rolled_back")
                return "rolled_back"
            if data["status"] == "rolled_back":
                if data.get("rollback_portal_checkpoint"):
                    require(self.marker.resolve() == self.record.parent and self.snapshot(self.containers(), True) == data["rollback_portal_checkpoint"], "rolled-back Portal checkpoint changed")
                else:
                    require(self.marker.resolve() == self.previous_marker(data), "rolled-back marker differs")
                self.healthy(data, False)
                return "already_rolled_back"
            try:
                self.restore(data)
            except Exception:
                self.write_receipt(data, "rollback_failed")
                raise
        return "rolled_back"


class FullBaselinePortalRelease(engine.Release):
    services = SERVICES
    helper_file = Path(__file__)
    state_scope = "portal-only"
    receipt_format = PORTAL_ONLY_FORMAT
    predecessor_rollbacks = ()

    def __init__(self, options):
        super().__init__(options)
        self.baseline_sha = options.full_baseline_sha
        require(SHA40_RE.fullmatch(self.baseline_sha), "invalid full baseline SHA")
        require(self.baseline_sha != self.o.sha, "baseline and candidate SHA must differ")
        self.baseline_manifest_path = Path(options.baseline_manifest)
        self.candidate_manifest_path = Path(options.candidate_manifest)
        self.offhost_path = Path(options.offhost_evidence)
        self.git_repo = Path(options.git_repo)
        if options.allowed_signers:
            require(self.testing, "--allowed-signers override is forbidden outside --test-root")
            self.allowed_signers = Path(options.allowed_signers)
        else:
            self.allowed_signers = self.path("/etc/henukit/release-signers")
        self.approval_dir = self.watch / "portal-only-approvals"
        self.approval_path = self.approval_dir / self.o.sha
        self.portal_lock_path = self.watch / "portal-only.lock"
        for name in ("git", "ssh-keygen"):
            tool = Path(shutil.which(name) or "/missing") if self.testing else Path("/usr/bin") / name
            self.trusted(tool)
            if self.testing:
                require(tool.parent == self.prefix / "bin", "test commands must be fixture executables")
            self.tools[name] = str(tool)
        self._consumed_approval = None

    def database_target(self, containers):
        # Portal has no database authority; zero database commands run in this flow.
        pass

    def full_baseline(self):
        current = self.path("/opt/henukit/current")
        legacy = self.path("/opt/henukit-current")
        require(
            all(p.is_symlink() and p.lstat().st_uid == self.uid for p in (current, legacy)),
            "full aliases must be trusted symlinks",
        )
        runtime = current.resolve()
        require(legacy.resolve() == runtime, "full release aliases disagree")
        expected_runtime = self.path("/opt/henukit-releases") / self.baseline_sha
        require(runtime == expected_runtime, "active full baseline does not match explicitly selected --full-baseline-sha")
        for path in (runtime / "RELEASE_SHA", runtime / "docker-compose.henukit.release.yml", self.watch / "last-activated-sha"):
            self.trusted(path)
        sha = (runtime / "RELEASE_SHA").read_text().strip()
        require(
            sha == self.baseline_sha and (self.watch / "last-activated-sha").read_text().strip() == self.baseline_sha,
            "full baseline marker mismatch",
        )
        return runtime, sha

    def compose(self, runtime, sha, version, deployed_at, *args):
        # Allowlist only minimal non-Compose process variables so ambient shell
        # variables cannot override --env-file or Compose defaults.
        saved_env = self.env
        minimal = {
            k: v for k, v in self.env.items()
            if k in (
                "PATH", "HOME", "TMPDIR", "LANG", "LC_ALL", "LC_CTYPE",
                "DOCKER_HOST", "DOCKER_CONFIG", "SSL_CERT_FILE", "SSL_CERT_DIR",
            )
            or (self.testing and k in (
                "FIXTURE", "BAD_PORTAL_CONFIG", "BAD_SHARED_NETWORK", "BAD_PAYMENT_CONFIG",
                "CHANGE_UNSELECTED", "FAIL_SMOKE", "FAIL_LOAD",
            ))
        }
        self.env = minimal
        try:
            return super().compose(runtime, sha, version, deployed_at, *args)
        finally:
            self.env = saved_env

    def pending(self):
        for folder in (self.watch / "approvals", self.watch / "rollback-contracts/pending"):
            self.trusted_directory(folder)
        pending = []
        for path in (self.watch / "approvals").iterdir():
            if path.name in ("consumed", "revoked"):
                self.trusted_directory(path)
            else:
                pending.append(path)
        require(
            not pending and not any((self.watch / "rollback-contracts/pending").iterdir()),
            "pending full release must be reconciled first before running a Portal-only release",
        )
        require(
            not self.marker.exists() and not self.marker.is_symlink(),
            "a scoped release marker already exists; roll back or reconcile it before starting a full-baseline Portal-only release",
        )

    def verify_ssh_signature(self, target_file, namespace, private=False):
        self.trusted(self.allowed_signers)
        self.trusted(target_file, private=private)
        sig_path = Path(str(target_file) + ".sig")
        self.trusted(sig_path)
        sig_bytes, sig_meta = _read_trusted_bytes(sig_path)
        content, content_meta = _read_trusted_bytes(target_file)
        with tempfile.NamedTemporaryFile(delete=True) as sig_tmp:
            sig_tmp.write(sig_bytes)
            sig_tmp.flush()
            find_res = subprocess.run(
                [self.tools["ssh-keygen"], "-Y", "find-principals", "-f", str(self.allowed_signers), "-s", sig_tmp.name],
                capture_output=True,
                timeout=30,
            )
            require(find_res.returncode == 0, "signature signer not in allowed_signers: " + target_file.name)
            principals = [line.strip() for line in find_res.stdout.decode().splitlines() if line.strip()]
            require(bool(principals), "no matching principal for signature: " + target_file.name)
            for principal in principals:
                verify_res = subprocess.run(
                    [
                        self.tools["ssh-keygen"], "-Y", "verify",
                        "-f", str(self.allowed_signers),
                        "-I", principal,
                        "-n", namespace,
                        "-s", sig_tmp.name,
                    ],
                    input=content,
                    capture_output=True,
                    timeout=30,
                )
                if verify_res.returncode == 0:
                    return (
                        {
                            "principal": principal,
                            "namespace": namespace,
                            "sig_sha256": sig_meta["sha256"],
                            "content_sha256": content_meta["sha256"],
                        },
                        content,
                    )
        raise engine.ReleaseError("SSH signature verification failed: " + target_file.name + "; provide a valid signature from /etc/henukit/release-signers")

    def verify_manifest_binding(self, manifest_path, attested_lines=None):
        self.trusted(manifest_path)
        content, content_meta = _read_trusted_bytes(manifest_path)
        expected_entry = f"artifact_sha256={content_meta['sha256']}  {manifest_path.name}"
        if attested_lines is not None and expected_entry in attested_lines:
            return {"kind": "actions_attestation", "sha256": content_meta["sha256"]}, content
        sig_path = Path(str(manifest_path) + ".sig")
        if sig_path.exists() or sig_path.is_symlink():
            proof, verified_content = self.verify_ssh_signature(manifest_path, MANIFEST_NAMESPACE)
            return {"kind": "ssh_signature", "sha256": proof["content_sha256"], **proof}, verified_content
        raise engine.ReleaseError(
            "digest manifest lacks trusted cryptographic binding: " + manifest_path.name
            + "; attach a valid .sig file or include its artifact_sha256 in the verified Actions manifest"
        )

    def verify_offhost_evidence(self, required_services, baseline_manifest):
        sig_info, content = self.verify_ssh_signature(self.offhost_path, OFFHOST_NAMESPACE, private=True)
        payload = json.loads(content.decode("utf-8"))
        require(isinstance(payload, dict) and payload.get("format") == OFFHOST_FORMAT, "unsupported off-host evidence format")
        require(payload.get("baseline_sha") == self.baseline_sha, "off-host evidence baseline_sha mismatch")
        observed_at = parse_utc_iso(payload.get("observed_at"))
        age = (datetime.now(timezone.utc) - observed_at).total_seconds()
        require(
            age >= -OFFHOST_MAX_FUTURE_SKEW_SECONDS,
            f"off-host evidence timestamp is more than {OFFHOST_MAX_FUTURE_SKEW_SECONDS}s in the future; regenerate signed evidence with synced UTC clock",
        )
        require(
            age <= OFFHOST_MAX_AGE_SECONDS,
            f"off-host evidence is older than {OFFHOST_MAX_AGE_SECONDS}s; collect and sign fresh off-host digest evidence",
        )
        hosts = payload.get("hosts")
        require(isinstance(hosts, dict) and bool(hosts), "off-host evidence hosts missing")
        seen = {}
        for host_name, host_data in hosts.items():
            require(isinstance(host_name, str) and host_name and isinstance(host_data, dict), "invalid off-host host entry")
            services = host_data.get("services")
            require(isinstance(services, dict), "invalid off-host services map")
            for svc_name, entry in services.items():
                require(isinstance(entry, dict), "invalid off-host service entry: " + svc_name)
                if svc_name in seen:
                    require(seen[svc_name] == entry, "conflicting off-host evidence for service: " + svc_name)
                seen[svc_name] = entry
        for svc_name in sorted(required_services):
            require(svc_name in seen, "missing off-host running digest evidence for service: " + svc_name)
            entry = seen[svc_name]
            state = entry.get("state")
            if state in ("disabled", "absent"):
                continue
            require(state == "running", "unsupported off-host service state: " + svc_name)
            actual_digest = entry.get("image_digest", "")
            expected_digest = baseline_manifest["services"][svc_name]["digest"]
            require(
                isinstance(actual_digest, str) and DIGEST_RE.fullmatch(actual_digest) and actual_digest == expected_digest,
                "off-host running image digest mismatch: " + svc_name,
            )
        return {
            "sha256": sig_info["content_sha256"],
            "observed_at": payload["observed_at"],
            "verified_services": sorted(required_services),
            "signature": sig_info,
        }

    def source(self):
        attempt = super().source()
        compare = json.loads(
            self.run("gh", "api", f"repos/{engine.REPO}/compare/{self.baseline_sha}...{self.o.sha}")
        )
        require(isinstance(compare, dict), "invalid remote compare response")
        require(
            compare.get("status") == "ahead"
            and compare.get("behind_by") == 0
            and compare.get("merge_base_commit", {}).get("sha") == self.baseline_sha,
            "baseline SHA is not a strict ancestor of candidate SHA on remote main",
        )
        ahead_by = compare.get("ahead_by")
        require(isinstance(ahead_by, int) and ahead_by >= 1, "invalid remote compare ahead_by")
        require(ahead_by <= COMPARE_MAX_COMMITS, "remote compare exceeds inspection cap (truncated)")
        self._remote_ahead_by = ahead_by
        return attempt

    def provenance(self):
        images = super().provenance()
        manifest = self.proof / ("henukit-getwork-actions-" + self.o.sha + ".manifest")
        attested_lines = set(manifest.read_text().splitlines())
        runtime_tar = self.artifacts / ("henukit-runtime-" + self.o.sha + ".tar.gz")
        runtime_sha256 = engine.digest(runtime_tar)

        baseline_binding, baseline_bytes = self.verify_manifest_binding(self.baseline_manifest_path)
        candidate_binding, candidate_bytes = self.verify_manifest_binding(self.candidate_manifest_path, attested_lines=attested_lines)
        baseline_manifest = verify_digest_manifest(
            json.loads(baseline_bytes.decode("utf-8")),
            expected_sha=self.baseline_sha,
        )
        candidate_manifest = verify_digest_manifest(
            json.loads(candidate_bytes.decode("utf-8")),
            expected_sha=self.o.sha,
            expected_runtime_sha256=runtime_sha256,
        )
        verify_portal_only_digest_manifests(baseline_manifest, candidate_manifest, images["portal"])
        self._baseline_manifest = baseline_manifest
        self._candidate_manifest = candidate_manifest
        self._manifest_bindings = {"baseline": baseline_binding, "candidate": candidate_binding}
        return images

    def _hash_runtime_subtree(self, runtime_root, subdir):
        target = runtime_root / subdir
        if not target.exists():
            return None
        self.trusted_directory(target)
        hashes = {}
        for entry in sorted(target.rglob("*")):
            rel = str(entry.relative_to(target))
            if entry.is_symlink():
                raise engine.ReleaseError("symlink rejected in runtime subtree: " + subdir + "/" + rel)
            if entry.is_dir():
                self.trusted_directory(entry)
                continue
            self.trusted(entry)
            hashes[rel] = engine.digest(entry)
        return hashes

    def verify_runtime_non_code_unchanged(self, baseline_runtime):
        for subdir in RUNTIME_INVARIANT_DIRS:
            base_hashes = self._hash_runtime_subtree(baseline_runtime, subdir)
            cand_hashes = self._hash_runtime_subtree(self.runtime, subdir)
            require(
                base_hashes == cand_hashes,
                f"runtime non-Portal directory changed between baseline and candidate: {subdir}",
            )

    def verify_local_containers(self, containers, baseline_manifest):
        canonical_by_container = {"henukit-" + item["service"] + "-1": item for item in CANONICAL_SERVICES}
        allowed_containers = set(canonical_by_container.keys()) | {"henukit-" + s + "-1" for s in INFRA_LOCAL_SERVICES}
        unknown = set(containers.keys()) - allowed_containers
        require(not unknown, "unknown container present in runtime cohort: " + ",".join(sorted(unknown)))

        deferred_containers = {"henukit-" + s + "-1" for s in engine.DEFERRED}
        for name, item in containers.items():
            if name in deferred_containers:
                require(not item["State"]["Running"], "deferred dependency must remain stopped: " + name)
            else:
                require(
                    item["State"]["Running"] and item["State"].get("Health", {}).get("Status", "healthy") == "healthy",
                    "non-deferred baseline service unhealthy: " + name,
                )

        require(
            "henukit-portal-1" in containers and "henukit-portal-summary-1" in containers,
            "required baseline containers missing locally (henukit-portal-1 and henukit-portal-summary-1)",
        )
        local_canonical = set()
        for name, meta in canonical_by_container.items():
            if name not in containers:
                continue
            svc_name = meta["name"]
            item = containers[name]
            expected = baseline_manifest["services"][svc_name]
            configured_image = item["Config"]["Image"]
            expected_tag = f"{meta['image']}:{self.baseline_sha}"
            require(
                configured_image in (expected_tag, expected["image_ref"]),
                f"local container version mismatch (mixed stack): {svc_name}",
            )
            inspected = json.loads(self.run("docker", "image", "inspect", item["Image"]))
            require(len(inspected) == 1, "missing local image metadata for running container: " + svc_name)
            img = inspected[0]
            require(
                (img.get("Os"), img.get("Architecture")) == ("linux", "amd64"),
                "local container image platform mismatch: " + svc_name,
            )
            repo_digests = img.get("RepoDigests") or []
            matches_inspected_image = item["Image"] == img.get("Id")
            require(
                item["Image"] == expected["digest"]
                or (matches_inspected_image and expected["image_ref"] in repo_digests),
                f"local container image digest mismatch: {svc_name}",
            )
            local_canonical.add(svc_name)
        return {item["name"] for item in CANONICAL_SERVICES} - local_canonical

    @staticmethod
    def full_projection(rendered):
        result = {k: rendered.get(k) for k in ("name", "networks", "volumes", "configs", "secrets")}
        services = {}
        for svc_name, svc_cfg in rendered.get("services", {}).items():
            copy_cfg = dict(svc_cfg)
            if svc_name == "portal":
                copy_cfg.pop("image", None)
            services[svc_name] = copy_cfg
        result["services"] = services
        return result

    def read_approval(self, attempt, portal_candidates):
        self.trusted_directory(self.approval_dir)
        for entry in self.approval_dir.iterdir():
            if entry.name in ("consumed", "revoked"):
                self.trusted_directory(entry)
                continue
            require(entry == self.approval_path, "foreign pending portal-only approval exists")
        require(self.approval_path.exists() or self.approval_path.is_symlink(), "missing portal-only approval")
        self.trusted(self.approval_path, private=True)
        content, meta = _read_trusted_bytes(self.approval_path)
        values = {}
        for raw_line in content.decode("utf-8").splitlines():
            line = raw_line.strip()
            if not line:
                continue
            require("=" in line, "malformed approval entry")
            key, val = line.split("=", 1)
            require(key not in values and val, "duplicate or empty approval key: " + key)
            values[key] = val
        required_keys = {
            "format", "scope", "baseline_sha", "candidate_sha",
            "run_id", "attempt", "portal_image_digest", "approved_by", "approved_at",
        }
        missing_keys = sorted(required_keys - set(values.keys()))
        extra_keys = sorted(set(values.keys()) - required_keys)
        require(
            not missing_keys and not extra_keys,
            f"portal-only approval fields mismatch (missing={missing_keys}, extra={extra_keys})",
        )
        require(values["format"] == APPROVAL_FORMAT, "unsupported approval format")
        require(values["scope"] == "portal", "approval scope must be portal")
        require(values["baseline_sha"] == self.baseline_sha, "approval baseline_sha mismatch")
        require(values["candidate_sha"] == self.o.sha, "approval candidate_sha mismatch")
        require(values["run_id"] == self.o.run_id and values["attempt"] == str(attempt), "approval run/attempt mismatch")
        require(values["portal_image_digest"] in portal_candidates, "approval portal_image_digest mismatch")
        approved_at = parse_utc_iso(values["approved_at"])
        approval_age = (datetime.now(timezone.utc) - approved_at).total_seconds()
        require(
            approval_age >= -OFFHOST_MAX_FUTURE_SKEW_SECONDS,
            f"portal-only approval approved_at is more than {OFFHOST_MAX_FUTURE_SKEW_SECONDS}s in the future",
        )
        require(
            approval_age <= APPROVAL_MAX_AGE_SECONDS,
            f"portal-only approval is older than {APPROVAL_MAX_AGE_SECONDS}s; issue a fresh approval for this release window",
        )
        return {"values": values, "identity": meta}

    def consume_approval(self, expected_identity, attempt, portal_candidates):
        self.trusted_directory(self.approval_dir / "consumed")
        refreshed = self.read_approval(attempt, portal_candidates)
        require(refreshed["identity"] == expected_identity, "portal-only approval changed before consumption")
        target = self.approval_dir / "consumed" / f"{self.o.sha}.{secrets.token_hex(8)}"
        os.replace(self.approval_path, target)
        target.chmod(0o400)
        self.durable_directory(self.approval_dir / "consumed")
        self.durable_directory(self.approval_dir)
        self._consumed_approval = str(target)

    @contextlib.contextmanager
    def lock_portal_and_watcher(self):
        self.trusted_directory(self.watch)
        descriptor = os.open(self.portal_lock_path, os.O_CREAT | os.O_RDWR | os.O_NOFOLLOW, 0o600)
        with os.fdopen(descriptor, "a+") as portal_lock:
            self.trusted(self.portal_lock_path, private=True)
            fcntl.flock(portal_lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
            with self.lock_watcher():
                yield

    def preflight(self):
        attempt = self.source()
        images = self.provenance()
        baseline_runtime, full_sha = self.full_baseline()
        self.pending()
        require(not self.record.parent.exists(), "prior attempt requires explicit rollback or inspection")
        self.trusted_directory(self.git_repo)
        self.trusted(self.envfile, private=True)
        self.verify_runtime_non_code_unchanged(baseline_runtime)

        change_report = verify_pure_portal_git_range(
            self.tools["git"],
            self.git_repo,
            self.baseline_sha,
            self.o.sha,
            expected_ahead_by=self._remote_ahead_by,
        )

        containers = self.containers()
        offhost_required = self.verify_local_containers(containers, self._baseline_manifest)
        offhost_report = self.verify_offhost_evidence(offhost_required, self._baseline_manifest)

        summary_env = self.container_environment(containers["henukit-portal-summary-1"])
        old_version = summary_env["PORTAL_VERSION"]
        old_deployed_at = summary_env["PORTAL_DEPLOYED_AT"]
        require(ISO_UTC_RE.fullmatch(old_deployed_at), "invalid baseline PORTAL_DEPLOYED_AT")

        before = json.loads(self.compose(baseline_runtime, self.baseline_sha, old_version, old_deployed_at, "config", "--format", "json"))
        # Render the candidate Compose with the baseline RELEASE_SHA so all
        # unchanged non-Portal image references compare identically, while any
        # template, env, payment, or shared-resource drift fails closed.
        after = json.loads(self.compose(self.runtime, self.baseline_sha, old_version, old_deployed_at, "config", "--format", "json"))
        require(
            self.full_projection(before) == self.full_projection(after),
            "Portal, non-Portal, payment, or shared Compose configuration changed",
        )
        candidate_rendered = json.loads(self.compose(self.runtime, self.o.sha, old_version, old_deployed_at, "config", "--format", "json"))
        require(
            candidate_rendered.get("services", {}).get("portal", {}).get("image") == "henukit-portal:" + self.o.sha,
            "candidate Compose Portal image does not resolve to henukit-portal:<candidate_sha>",
        )
        self.running_configuration(containers, baseline_runtime, self.baseline_sha, old_version, old_deployed_at, before)
        self.rollback_images(self.snapshot(containers, True))
        approval = self.read_approval(attempt, images["portal"])
        require(shutil.disk_usage(self.artifacts).free >= 4096 * 1024 * 1024, "less than 4096 MiB free")

        return {
            "format": self.receipt_format,
            "scope": list(SERVICES),
            "sha": self.o.sha,
            "run_id": self.o.run_id,
            "attempt": attempt,
            "baseline": full_sha,
            "baseline_runtime": str(baseline_runtime),
            "runtime": str(self.runtime),
            "old_version": old_version,
            "old_deployed_at": old_deployed_at,
            "baseline_compose_sha256": engine.digest(baseline_runtime / "docker-compose.henukit.release.yml"),
            "candidate_compose_sha256": engine.digest(self.runtime / "docker-compose.henukit.release.yml"),
            "helper_sha256": engine.digest(self.helper_file),
            "engine_sha256": engine.digest(BASE),
            "selected": self.snapshot(containers, True),
            "unselected": self.snapshot(containers),
            "image_candidates": images,
            "images": {},
            "environment_sha256": engine.digest(self.envfile),
            "manifest_bindings": self._manifest_bindings,
            "change_classification": change_report,
            "offhost_evidence": offhost_report,
            "offhost_required_services": sorted(offhost_required),
            "approval": approval,
            "getwork_acceptance": "deferred",
            "whole_application_release": False,
        }

    def backup(self, data):
        backup = self.record.parent / "configuration.backup"
        with self.envfile.open("rb") as source, backup.open("xb") as target:
            shutil.copyfileobj(source, target)
            target.flush()
            os.fsync(target.fileno())
        backup.chmod(0o600)
        self.trusted(backup, private=True)
        require(engine.digest(backup) == data["environment_sha256"], "configuration changed during backup")
        data["configuration_backup_sha256"] = engine.digest(backup)
        for name, content in (
            ("change-classification.json", data["change_classification"]),
            ("offhost-evidence.json", data["offhost_evidence"]),
        ):
            out = self.record.parent / name
            with out.open("x") as stream:
                json.dump(content, stream, sort_keys=True, indent=2)
                stream.write("\n")
                stream.flush()
                os.fsync(stream.fileno())
            out.chmod(0o400)
        self.durable_directory(self.record.parent)

    def unchanged(self, data):
        require(data.get("format") == self.receipt_format and data.get("scope") == list(SERVICES), "portal-only receipt mismatch")
        require(data["helper_sha256"] == engine.digest(self.helper_file) and data["engine_sha256"] == engine.digest(BASE), "helper identity changed")
        for path, checksum in (
            (self.runtime / "docker-compose.henukit.release.yml", data["candidate_compose_sha256"]),
            (Path(data["baseline_runtime"]) / "docker-compose.henukit.release.yml", data["baseline_compose_sha256"]),
        ):
            self.trusted(path)
            require(engine.digest(path) == checksum, "retained Compose changed: " + path.name)
        super().unchanged(data)

    def healthy(self, data, candidate):
        sha = data["sha"] if candidate else data["baseline"]
        expected = data["images"]["portal"] if candidate else data["selected"]["henukit-portal-1"]["image"]
        expected_tags = (
            ("henukit-portal:" + sha,)
            if candidate
            else ("henukit-portal:" + sha, data["selected"]["henukit-portal-1"]["tag"])
        )
        for _ in range(30):
            portal = self.containers()["henukit-portal-1"]
            if (
                portal["State"]["Running"]
                and portal["Image"] == expected
                and portal["Config"]["Image"] in expected_tags
                and portal["State"].get("Health", {}).get("Status", "healthy") == "healthy"
            ):
                break
            if not self.testing:
                time.sleep(2)
        else:
            raise engine.ReleaseError("Portal did not become ready")
        self.unchanged(data)
        for path in ("/", "/food", "/library", "/practice", "/api/v1/healthz", "/api/v1/library/materials", "/api/v1/practice/catalog"):
            self.http(path, (200,))
        self.http("/api/v1/account/summary", (200, 401, 403))
        self.http("/quiz/", (404,))
        self.http("/study-api/healthz", (404,))
        runtime = self.runtime if candidate else Path(data["baseline_runtime"])
        # Keep portal-summary on the baseline old_version; Portal itself has no PORTAL_VERSION env.
        version = data["old_version"]
        deployed = data["deployed_at"] if candidate else data["old_deployed_at"]
        rendered = json.loads(self.compose(runtime, sha, version, deployed, "config", "--format", "json"))
        self.running_configuration(self.containers(), runtime, sha, version, deployed, rendered)

    def restore(self, data):
        self.unchanged(data)
        self.rollback_images(data["selected"])
        backup = self.record.parent / "configuration.backup"
        self.trusted(backup, private=True)
        require(
            engine.digest(backup) == data["environment_sha256"] == data["configuration_backup_sha256"],
            "configuration backup changed",
        )
        self.compose(
            Path(data["baseline_runtime"]),
            data["baseline"],
            data["old_version"],
            data["old_deployed_at"],
            "up",
            "-d",
            "--no-deps",
            "portal",
        )
        self.healthy(data, False)
        self.write_receipt(data, "rolled_back")
        self.remove_owned_marker()

    def execute(self):
        if self.marker.exists() or self.marker.is_symlink():
            require(
                self.marker.is_symlink() and self.marker.lstat().st_uid == self.uid,
                "foreign scoped marker owns release state; inspect before retrying",
            )
            if self.marker.resolve() == self.record.parent:
                with self.lock_portal_and_watcher():
                    require(
                        self.marker.is_symlink()
                        and self.marker.lstat().st_uid == self.uid
                        and self.marker.resolve() == self.record.parent,
                        "scoped marker changed while acquiring lock",
                    )
                    self.trusted(self.record, private=True)
                    data = json.loads(self.record.read_text())
                    require(
                        data.get("format") == self.receipt_format
                        and data["sha"] == self.o.sha
                        and data["baseline"] == self.baseline_sha
                        and data["run_id"] == self.o.run_id
                        and data["helper_sha256"] == engine.digest(self.helper_file),
                        "active receipt identity mismatch",
                    )
                    require(data["status"] == "active", "interrupted attempt requires explicit rollback")
                    self.source()
                    self.healthy(data, True)
                    return "already_active"
        data = self.preflight()
        with self.lock_portal_and_watcher():
            self.unchanged(data)
            self.pending()
            require(self.snapshot(self.containers(), True) == data["selected"], "selected baseline changed")
            self.source()
            data["offhost_evidence"] = self.verify_offhost_evidence(
                set(data["offhost_required_services"]), self._baseline_manifest
            )
            self.record.parent.mkdir(parents=True, mode=0o700)
            self.write_receipt(data, "preparing")
            self.backup(data)
            self.write_receipt(data, "prepared")
            archive = self.archive("henukit-portal-" + self.o.sha + ".docker.tar.gz")
            self.run("docker", "load", "--input", archive, timeout=180)
            image = json.loads(self.run("docker", "image", "inspect", "henukit-portal:" + self.o.sha))[0]
            require(
                image["Id"] in data["image_candidates"]["portal"]
                and (image["Os"], image["Architecture"]) == ("linux", "amd64"),
                "loaded Portal image identity/platform differs from archive",
            )
            data["images"]["portal"] = image["Id"]
            self.source()
            self.unchanged(data)
            refreshed_offhost = self.verify_offhost_evidence(
                set(data["offhost_required_services"]), self._baseline_manifest
            )
            require(
                refreshed_offhost["sha256"] == data["offhost_evidence"]["sha256"],
                "off-host evidence changed during execution; retry with stable signed evidence",
            )
            require(
                shutil.disk_usage(self.artifacts).free >= 4096 * 1024 * 1024,
                "less than 4096 MiB free before activation",
            )
            self.consume_approval(data["approval"]["identity"], data["attempt"], data["image_candidates"]["portal"])
            data["approval_consumed_path"] = self._consumed_approval
            data["deployed_at"] = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())
            self.write_receipt(data, "applying")
            temporary = self.watch / (".scoped-portal-only-" + secrets.token_hex(8))
            temporary.symlink_to(self.record.parent)
            os.replace(temporary, self.marker)
            self.durable_directory(self.watch)
            try:
                self.compose(
                    self.runtime,
                    self.o.sha,
                    data["old_version"],
                    data["deployed_at"],
                    "up",
                    "-d",
                    "--no-deps",
                    "portal",
                )
                self.healthy(data, True)
                self.source()
                self.write_receipt(data, "active")
            except Exception:
                try:
                    self.restore(data)
                except Exception as error:
                    self.write_receipt(data, "rollback_failed")
                    raise engine.ReleaseError(
                        "activation failed and Portal-only rollback failed: " + str(error)
                    ) from error
                raise
        return "active"

    def rollback(self):
        self.trusted(self.record, private=True)
        data = json.loads(self.record.read_text())
        require(
            data.get("format") == self.receipt_format
            and data.get("scope") == list(SERVICES)
            and data.get("sha") == self.o.sha
            and data.get("baseline") == self.baseline_sha
            and data.get("run_id") == self.o.run_id,
            "portal-only rollback receipt identity mismatch",
        )
        require(
            data.get("status") in ("preparing", "prepared", "applying", "active", "rollback_failed", "rolled_back"),
            "unsupported portal-only state",
        )
        with self.lock_portal_and_watcher():
            if self.marker.exists() or self.marker.is_symlink():
                require(
                    self.marker.is_symlink()
                    and self.marker.lstat().st_uid == self.uid
                    and self.marker.resolve() == self.record.parent,
                    "foreign scoped marker owns release state; inspect before rolling back",
                )
            if data["status"] in ("preparing", "prepared"):
                self.unchanged(data)
                require(
                    not self.marker.exists() and not self.marker.is_symlink()
                    and self.snapshot(self.containers(), True) == data["selected"],
                    "pre-switch state no longer matches original Portal",
                )
                self.healthy(data, False)
                self.write_receipt(data, "rolled_back")
                return "rolled_back"
            if data["status"] == "rolled_back":
                self.unchanged(data)
                self.healthy(data, False)
                self.remove_owned_marker()
                return "already_rolled_back"
            try:
                self.restore(data)
            except Exception:
                self.write_receipt(data, "rollback_failed")
                raise
        return "rolled_back"


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    for name in ("sha", "run-id", "proof-dir"):
        parser.add_argument("--" + name, required=True)
    parser.add_argument("--test-root")
    parser.add_argument("--acknowledge-getwork-deferred", action="store_true", required=True)
    full_group = parser.add_argument_group("full-baseline pure-Portal mode")
    for name in (
        "full-baseline-sha",
        "baseline-manifest",
        "candidate-manifest",
        "offhost-evidence",
        "allowed-signers",
        "git-repo",
    ):
        full_group.add_argument("--" + name)
    modes = parser.add_mutually_exclusive_group(required=True)
    for name in ("preflight", "execute", "rollback"):
        modes.add_argument("--" + name, action="store_true")
    options = parser.parse_args()
    os.umask(0o077)
    require(re.fullmatch(r"[0-9a-f]{40}", options.sha) and options.run_id.isdigit(), "invalid release identity")
    full_flags = (
        options.full_baseline_sha,
        options.baseline_manifest,
        options.candidate_manifest,
        options.offhost_evidence,
        options.git_repo,
    )
    if any(full_flags) or options.allowed_signers:
        require(all(full_flags), "full-baseline pure-Portal mode requires --full-baseline-sha, --baseline-manifest, --candidate-manifest, --offhost-evidence, and --git-repo")
        release = FullBaselinePortalRelease(options)
    else:
        release = Release(options)
    if options.preflight:
        release.preflight()
        status = "preflight_passed"
    else:
        status = release.execute() if options.execute else release.rollback()
    print(json.dumps({"status": status, "scope": list(SERVICES), "getwork_acceptance": "deferred"}))


if __name__ == "__main__":
    try:
        main()
    except (engine.ReleaseError, KeyError, OSError, ValueError, subprocess.TimeoutExpired, tarfile.TarError) as error:
        print("portal-successor: " + str(error), file=sys.stderr)
        sys.exit(1)
