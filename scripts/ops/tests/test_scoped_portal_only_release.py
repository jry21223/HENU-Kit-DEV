"""Tests for explicit full-baseline pure-Portal release validation and flow.

All tests execute in an isolated temporary directory with local git commits,
real ed25519 SSH test signatures, and fake docker/gh/systemctl/curl tools.
Zero production credentials, network calls, payment calls, or real deployments.
"""

import copy
import fcntl
import hashlib
import importlib.util
import io
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tarfile
import tempfile
import time
import unittest

OPS_DIR = Path(__file__).resolve().parents[1]
REPO_ROOT = OPS_DIR.parents[1]
SOURCE = OPS_DIR / "deploy-henukit-portal-successor.py"
INVENTORY_SCRIPT = OPS_DIR / "henukit-release-images.sh"
DETECT_SCRIPT = OPS_DIR / "detect-changed-services.mjs"

BASELINE_SHA = "a" * 40
CANDIDATE_SHA = "b" * 40
RUN_ID = "456"
ATTEMPT = 1
REGISTRY = "crpi-test.cn-hangzhou.personal.cr.aliyuncs.com"
NAMESPACE = "henukit-test"
DEPLOYED_AT = "2027-01-02T01:00:00Z"
PORTAL_ONLY_FORMAT = "henukit-portal-only-v1"
APPROVAL_FORMAT = "henukit-portal-only-approval-v1"
OFFHOST_FORMAT = "henukit-offhost-running-digests-v1"
OFFHOST_NAMESPACE = "henukit-offhost-evidence-v1"
MANIFEST_NAMESPACE = "henukit-release-digest-manifest-v1"
MANIFEST_SCHEMA = "henukit-release-digest-manifest-v1"

DEFERRED_SERVICES = ("career-opportunities", "career-mcp", "getwork-mcp-relay")
OFFHOST_ONLY_SERVICES = ("getwork-mcp",)


def sha256_bytes(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


def sha256_file(path: Path) -> str:
    return sha256_bytes(path.read_bytes())


def load_canonical_inventory():
    out = subprocess.check_output([str(INVENTORY_SCRIPT), "--records"], text=True)
    items = []
    for line in out.strip().splitlines():
        name, image, service, role = line.split("\t")
        items.append({"name": name, "image": image, "service": service, "role": role})
    return items


def load_module(module_path: Path, test_root: Path):
    spec = importlib.util.spec_from_file_location("portal_successor_mod", module_path)
    mod = importlib.util.module_from_spec(spec)
    saved_argv = sys.argv[:]
    sys.argv = [str(module_path), "--test-root", str(test_root)]
    try:
        spec.loader.exec_module(mod)
    finally:
        sys.argv = saved_argv
    return mod


def utc_now_iso(offset_seconds=0) -> str:
    return time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime(time.time() + offset_seconds))


def git_run(repo: Path, *args: str) -> str:
    return subprocess.check_output(
        ["git", "-C", str(repo), *args],
        text=True,
        stderr=subprocess.PIPE,
    ).strip()


def make_git_commit(repo: Path, files: dict, message: str) -> str:
    for rel, content in files.items():
        path = repo / rel
        path.parent.mkdir(parents=True, exist_ok=True)
        if content is None:
            path.unlink()
        else:
            path.write_text(content)
    git_run(repo, "add", "-A")
    subprocess.check_call(
        [
            "git",
            "-C",
            str(repo),
            "-c",
            "user.name=HENU Test",
            "-c",
            "user.email=test@henukit.invalid",
            "commit",
            "--allow-empty",
            "-m",
            message,
        ],
        stdout=subprocess.DEVNULL,
        stderr=subprocess.DEVNULL,
    )
    return git_run(repo, "rev-parse", "HEAD")


FAKE_TOOL = r"""#!/usr/bin/env python3
import json, os, pathlib, sys
root = pathlib.Path(os.environ["FIXTURE"])
state_path = root / "fake-state.json"
state = json.loads(state_path.read_text())
args = sys.argv[1:]
name = pathlib.Path(sys.argv[0]).name
with (root / "calls.jsonl").open("a") as f:
    f.write(json.dumps([name, args]) + "\n")

def save():
    state_path.write_text(json.dumps(state))

def out(v):
    print(json.dumps(v))

if name == "gh":
    if args[:2] == ["run", "list"]:
        if os.environ.get("NEWER_RUN"):
            out([{"databaseId": 999, "attempt": 1}])
        else:
            out([{"databaseId": int(state["run_id"]), "attempt": int(state["attempt"])}])
    elif args[:2] == ["run", "view"]:
        run_id = args[2]
        head_sha = os.environ.get("RUN_HEAD_SHA", state["candidate_sha"])
        if run_id == state["baseline_sha"] or run_id == "100":
            head_sha = state["baseline_sha"]
        out({
            "headSha": head_sha,
            "headBranch": "main",
            "event": "push",
            "status": "completed",
            "conclusion": "failure" if os.environ.get("FAILED_RUN") else "success",
            "workflowName": "Build HENU Kit release artifacts",
            "attempt": int(state["attempt"]),
        })
    elif args[0] == "api":
        endpoint = args[1]
        if endpoint.endswith("/git/ref/heads/main"):
            if os.environ.get("DRIFT_MAIN_ON_CALL"):
                call_num = int(state.get("main_calls", 0)) + 1
                state["main_calls"] = call_num
                save()
                if call_num >= int(os.environ["DRIFT_MAIN_ON_CALL"]):
                    print("f" * 40)
                    sys.exit(0)
            print(os.environ.get("MAIN_SHA", state["candidate_sha"]))
        elif "/compare/" in endpoint:
            out(state["compare"])
        else:
            sys.exit(91)
    elif args[:2] == ["attestation", "verify"]:
        if os.environ.get("BAD_PROVENANCE"):
            sys.exit(2)
        out([{"verified": True}])
    else:
        sys.exit(92)
elif name == "systemctl":
    if args[0] == "is-active":
        req = root / "var/lib/henukit-actions-watch/quiesce.request"
        if state.get("watcher") and req.exists():
            ack = root / "var/lib/henukit-actions-watch/quiesced"
            ack.write_text(req.read_text())
            ack.chmod(0o600)
            state["watcher"] = False
            save()
        sys.exit(0 if state.get("watcher") else 3)
    elif args[0] == "show":
        print("321")
    elif args[0] == "start":
        state["watcher"] = True
        save()
    else:
        sys.exit(0)
elif name == "curl":
    url = args[-1]
    if "epay" in url or "metaview" in url or "payment" in url:
        sys.exit(99)
    code = 200
    if "/quiz/" in url or url.endswith("/quiz") or "/study-api/" in url:
        code = 404
    elif "/api/v1/account/summary" in url:
        code = 401
    if os.environ.get("FAIL_SMOKE") and state.get("deployed"):
        code = 503
    output = args[args.index("--output") + 1]
    pathlib.Path(output).write_text("{}")
    print(f"{code} ", end="")
elif name == "docker":
    if args[:2] == ["ps", "-aq"]:
        print("\n".join(state["containers"]))
    elif args[0] == "inspect":
        out([state["containers"][n] for n in args[1:]])
    elif args[:2] == ["image", "inspect"]:
        ref = args[2]
        if ref in state["images"]:
            out([state["images"][ref]])
        else:
            matches = [v for v in state["images"].values() if v.get("Id") == ref]
            if not matches:
                sys.exit(1)
            out([matches[0]])
    elif args[:1] == ["load"]:
        if os.environ.get("FAIL_LOAD"):
            sys.exit(5)
        print("loaded")
    elif args[0] == "compose":
        if "config" in args and "--hash" in args:
            service = args[-1]
            print(f"{service} config-{service}")
        elif "config" in args:
            compose_path = pathlib.Path(args[args.index("-f") + 1])
            sha = os.environ["RELEASE_SHA"]
            data = json.loads(compose_path.read_text())
            services = {}
            for svc, cfg in data["services"].items():
                entry = json.loads(json.dumps(cfg))
                if entry.get("image") == "__RELEASE_SHA__":
                    entry["image"] = f"henukit-{svc}:{sha}"
                services[svc] = entry
            is_candidate_compose = state["candidate_sha"] in str(compose_path)
            if os.environ.get("BAD_PORTAL_CONFIG") and is_candidate_compose:
                services["portal"]["environment"]["NODE_ENV"] = "development"
            if os.environ.get("BAD_SHARED_NETWORK") and is_candidate_compose:
                data["networks"] = {"default": {"driver": "overlay"}}
            if os.environ.get("BAD_PAYMENT_CONFIG") and is_candidate_compose:
                services["account-portfolio"]["environment"]["ACCOUNT_PORTFOLIO_EASYPAY_KEY"] = "tampered-key-value-1234"
            out({
                "name": data.get("name", "henukit"),
                "networks": data.get("networks", {}),
                "volumes": data.get("volumes", {}),
                "configs": data.get("configs", {}),
                "secrets": data.get("secrets", {}),
                "services": services,
            })
        elif "up" in args:
            selected = args[args.index("--no-deps") + 1:]
            assert selected == ["portal"], selected
            sha = os.environ["RELEASE_SHA"]
            state["deployed"] = sha == state["candidate_sha"]
            c = state["containers"]["henukit-portal-1"]
            tag = f"henukit-portal:{sha}"
            c["Id"] = f"portal-{sha[:8]}-{state.get('up_count', 0)}"
            state["up_count"] = state.get("up_count", 0) + 1
            c["Image"] = state["images"][tag]["Id"]
            c["Config"]["Image"] = tag
            if os.environ.get("CHANGE_UNSELECTED") and sha == state["candidate_sha"]:
                state["containers"]["henukit-food-1"]["Id"] = "foreign-food-drift"
            save()
        else:
            sys.exit(93)
    else:
        sys.exit(94)
else:
    sys.exit(95)
"""


def write_exec_wrapper(dest: Path, target_name: str):
    real = shutil.which(target_name)
    assert real, f"missing host binary: {target_name}"
    dest.write_text(f"#!/bin/sh\nexec '{real}' \"$@\"\n")
    dest.chmod(0o755)


class PortalOnlyBase(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.inventory = load_canonical_inventory()
        cls.key_tmp = tempfile.TemporaryDirectory(prefix="henukit-keys-")
        cls.key_dir = Path(cls.key_tmp.name)
        cls.signer_key = cls.key_dir / "test_ed25519"
        cls.other_key = cls.key_dir / "other_ed25519"
        for key in (cls.signer_key, cls.other_key):
            subprocess.check_call(
                ["ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", key.name, "-f", str(key)]
            )
        cls.allowed_signers = cls.key_dir / "allowed_signers"
        pub = Path(str(cls.signer_key) + ".pub").read_text().strip()
        cls.allowed_signers.write_text(f"henukit-test-signer {pub}\n")

    @classmethod
    def tearDownClass(cls):
        cls.key_tmp.cleanup()

    def sign_file(self, path: Path, namespace: str, key: Path = None):
        key = key or self.signer_key
        subprocess.check_call(
            ["ssh-keygen", "-q", "-Y", "sign", "-f", str(key), "-n", namespace, str(path)]
        )
        sig = Path(str(path) + ".sig")
        sig.chmod(0o400)
        return sig

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory(prefix="henukit-portal-only-")
        self.root = Path(self.tmp.name).resolve()
        self.addCleanup(self.tmp.cleanup)

        # Build isolated real git repository with baseline -> candidate pure Portal commits.
        self.repo = self.root / "repo"
        self.repo.mkdir()
        subprocess.check_call(["git", "-C", str(self.repo), "init", "-b", "main"], stdout=subprocess.DEVNULL)
        self.baseline_sha = make_git_commit(
            self.repo,
            {
                "apps/portal/src/app/page.tsx": "export default function Home() { return 'v1'; }\n",
                "apps/portal/package.json": '{"name":"portal"}\n',
                "services/account-portfolio/main.go": "package main\n",
                "infra/epay-gateway/patches/0001.patch": "patch\n",
                "docker-compose.henukit.yml": "services: {}\n",
                "pnpm-lock.yaml": "lockfileVersion: '9.0'\n",
                "packages/ui/index.ts": "export const x = 1;\n",
            },
            "baseline release",
        )
        make_git_commit(
            self.repo,
            {"apps/portal/src/app/page.tsx": "export default function Home() { return 'v2-step1'; }\n"},
            "portal step 1",
        )
        self.candidate_sha = make_git_commit(
            self.repo,
            {
                "apps/portal/src/app/page.tsx": "export default function Home() { return 'v2-final'; }\n",
                "apps/portal/src/components/Card.tsx": "export const Card = () => null;\n",
            },
            "portal step 2",
        )
        self.commits_count = int(git_run(self.repo, "rev-list", "--count", f"{self.baseline_sha}..{self.candidate_sha}"))

        # Prepare fixture directories and trusted binaries.
        bin_dir = self.root / "bin"
        bin_dir.mkdir()
        for name in ("docker", "gh", "systemctl", "curl"):
            f = bin_dir / name
            f.write_text(FAKE_TOOL)
            f.chmod(0o755)
        for name in ("git", "ssh-keygen"):
            write_exec_wrapper(bin_dir / name, name)

        # Trust allowed_signers inside fixture (mirrors /etc/henukit/release-signers).
        self.signers_file = self.root / "etc/henukit/release-signers"
        self.signers_file.parent.mkdir(parents=True)
        shutil.copy(self.allowed_signers, self.signers_file)
        self.signers_file.chmod(0o400)

        # Token & env file (synthetic only).
        token = self.root / "etc/henukit/github-actions-read.token"
        token.parent.mkdir(parents=True, exist_ok=True)
        token.write_text("synthetic-test-token-only")
        token.chmod(0o600)

        self.envfile = self.root / "opt/henukit/.env.henukit"
        self.envfile.parent.mkdir(parents=True)
        self.envfile.write_text("SYNTHETIC_SECRET=not-real\n")
        self.envfile.chmod(0o600)

        # Watcher state & installed guards.
        self.watch = self.root / "var/lib/henukit-actions-watch"
        (self.watch / "approvals/consumed").mkdir(parents=True)
        (self.watch / "approvals/revoked").mkdir(parents=True)
        (self.watch / "portal-only-approvals/consumed").mkdir(parents=True)
        (self.watch / "portal-only-approvals/revoked").mkdir(parents=True)
        (self.watch / "rollback-contracts/pending").mkdir(parents=True)
        (self.watch / "last-activated-sha").write_text(self.baseline_sha + "\n")
        self.marker = self.watch / "scoped-food-release"

        installed = self.root / "usr/local/sbin"
        installed.mkdir(parents=True)

        # Build Compose JSON template covering all non-offhost services.
        self.compose_template = self._build_compose_template()

        # Baseline and candidate runtimes.
        self.baseline_runtime = self.root / "opt/henukit-releases" / self.baseline_sha
        self.candidate_runtime = self.root / "opt/henukit-releases" / self.candidate_sha
        for runtime, sha in ((self.baseline_runtime, self.baseline_sha), (self.candidate_runtime, self.candidate_sha)):
            (runtime / "bin").mkdir(parents=True)
            for script in ("deploy-henukit-food-scoped.py", "deploy-henukit-portal-successor.py"):
                shutil.copy(OPS_DIR / script, runtime / "bin" / script)
            for src, dst in (("watch-henukit-actions.sh", "watch-henukit-actions"), ("activate-henukit-release.sh", "activate-henukit-release")):
                shutil.copy(OPS_DIR / src, runtime / "bin" / src)
                if sha == self.candidate_sha:
                    shutil.copy(OPS_DIR / src, installed / dst)
                    (installed / dst).chmod(0o755)
            (runtime / "RELEASE_SHA").write_text(sha + "\n")
            (runtime / "docker-compose.henukit.release.yml").write_text(json.dumps(self.compose_template))
            for sub, fname, body in (
                ("migrations/food", "001.up.sql", "-- food schema\n"),
                ("migrations/account-portfolio", "001.up.sql", "-- account schema\n"),
                ("infra/epay-gateway/patches", "0001.patch", "unchanged patch\n"),
                ("infra/nginx", "henukit.conf.example", "server {}\n"),
                ("materials-runtime", "SHA256SUMS", "abc  install.sh\n"),
                ("getwork-node-deploy", "README.md", "node deploy\n"),
            ):
                p = runtime / sub / fname
                p.parent.mkdir(parents=True, exist_ok=True)
                p.write_text(body)

        # Full aliases point to baseline.
        (self.root / "opt/henukit/current").symlink_to(self.baseline_runtime)
        (self.root / "opt/henukit-current").symlink_to(self.baseline_runtime)

        # Staging & proof directories.
        self.artifacts = self.root / "opt/henukit-staging" / self.candidate_sha
        self.artifacts.mkdir(parents=True)
        self.proof = self.root / "proof"
        self.proof.mkdir()

        # Package candidate runtime archive.
        self.runtime_tar = self.artifacts / f"henukit-runtime-{self.candidate_sha}.tar.gz"
        self._pack_runtime(self.candidate_runtime, self.runtime_tar)
        self.baseline_runtime_sha256 = "1" * 64

        # Build Portal candidate image archive (OCI manifest bound to config digest).
        portal_config = json.dumps({"os": "linux", "architecture": "amd64", "service": "portal", "sha": self.candidate_sha}).encode()
        self.portal_config_id = "sha256:" + sha256_bytes(portal_config)
        portal_manifest = {
            "schemaVersion": 2,
            "mediaType": "application/vnd.oci.image.manifest.v1+json",
            "config": {
                "mediaType": "application/vnd.oci.image.config.v1+json",
                "digest": self.portal_config_id,
                "size": len(portal_config),
            },
            "layers": [],
        }
        portal_manifest_raw = json.dumps(portal_manifest).encode()
        self.portal_candidate_digest = "sha256:" + sha256_bytes(portal_manifest_raw)
        portal_tar = self.artifacts / f"henukit-portal-{self.candidate_sha}.docker.tar.gz"
        index = {
            "schemaVersion": 2,
            "manifests": [{
                "mediaType": portal_manifest["mediaType"],
                "digest": self.portal_candidate_digest,
                "size": len(portal_manifest_raw),
            }],
        }
        entry = {
            "Config": "blobs/sha256/" + self.portal_config_id.removeprefix("sha256:"),
            "RepoTags": [f"henukit-portal:{self.candidate_sha}"],
            "Layers": [],
        }
        with tarfile.open(portal_tar, "w:gz") as archive:
            for name, content in (
                ("manifest.json", json.dumps([entry]).encode()),
                (entry["Config"], portal_config),
                ("index.json", json.dumps(index).encode()),
                ("blobs/sha256/" + self.portal_candidate_digest.removeprefix("sha256:"), portal_manifest_raw),
            ):
                info = tarfile.TarInfo(name)
                info.size = len(content)
                archive.addfile(info, io.BytesIO(content))
        Path(str(portal_tar) + ".sha256").write_text(f"{sha256_file(portal_tar)}  {portal_tar.name}\n")

        # Build baseline & candidate digest manifests (all 20 canonical services).
        self.baseline_manifest = self._make_digest_manifest(self.baseline_sha, None, self.baseline_runtime_sha256, {})
        self.candidate_manifest = self._make_digest_manifest(
            self.candidate_sha,
            self.baseline_sha,
            sha256_file(self.runtime_tar),
            {"portal": self.portal_candidate_digest},
        )
        self.baseline_manifest_path = self.proof / f"henukit-release-digest-manifest-{self.baseline_sha}.json"
        self.candidate_manifest_path = self.proof / f"henukit-release-digest-manifest-{self.candidate_sha}.json"
        self.baseline_manifest_path.write_text(json.dumps(self.baseline_manifest, indent=2) + "\n")
        self.candidate_manifest_path.write_text(json.dumps(self.candidate_manifest, indent=2) + "\n")
        self.sign_file(self.baseline_manifest_path, MANIFEST_NAMESPACE)

        # Write candidate getWork attestation manifest binding runtime & candidate digest manifest.
        for name in ("trusted_root.jsonl", f"henukit-getwork-actions-{self.candidate_sha}.attestation.json"):
            (self.proof / name).write_text("{}")
        self.getwork_manifest = self.proof / f"henukit-getwork-actions-{self.candidate_sha}.manifest"
        self.getwork_manifest.write_text(
            f"artifact_sha256={sha256_file(self.runtime_tar)}  {self.runtime_tar.name}\n"
            f"artifact_sha256={sha256_file(self.candidate_manifest_path)}  {self.candidate_manifest_path.name}\n"
        )

        # Write signed off-host evidence accounting for getwork-mcp.
        self.offhost_path = self.proof / "offhost-evidence.json"
        self._write_offhost_evidence({
            "getwork-mcp": {"state": "disabled"},
        })

        # Write single-use Portal-only approval.
        self.approval_path = self.watch / "portal-only-approvals" / self.candidate_sha
        self._write_approval()

        # Populate fake docker state with all local containers matching baseline + candidate portal image.
        self._write_fake_state()

        self.env = {
            **os.environ,
            "PATH": f"{bin_dir}:{os.environ['PATH']}",
            "FIXTURE": str(self.root),
        }

    def _build_compose_template(self):
        services = {}
        for item in self.inventory:
            svc = item["service"]
            if svc in OFFHOST_ONLY_SERVICES:
                continue
            env = {"SYNTHETIC_SECRET": "not-real"}
            if svc == "portal":
                env = {"NODE_ENV": "production", "PORT": "3001", "HOSTNAME": "0.0.0.0"}
            elif svc == "portal-summary":
                env = {"PORTAL_VERSION": self.baseline_sha, "PORTAL_DEPLOYED_AT": DEPLOYED_AT}
            elif svc == "account-portfolio":
                env = {"ACCOUNT_PORTFOLIO_EASYPAY_ENABLED": "1", "ACCOUNT_PORTFOLIO_EASYPAY_KEY": "synthetic-key-123456"}
            services[svc] = {"image": "__RELEASE_SHA__", "environment": env}
        services["getwork-mcp-relay"] = {"image": "__RELEASE_SHA__", "environment": {"SYNTHETIC_SECRET": "not-real"}}
        services["postgres"] = {"image": "postgres:16", "environment": {"POSTGRES_USER": "henukit"}}
        services["redis"] = {"image": "redis:7", "environment": {}}
        services["nginx"] = {"image": "nginx:1.27", "environment": {}}
        return {
            "name": "henukit",
            "networks": {"default": {"driver": "bridge"}},
            "volumes": {"pgdata": {}},
            "configs": {},
            "secrets": {},
            "services": services,
        }

    def _pack_runtime(self, runtime_dir: Path, tar_path: Path):
        with tarfile.open(tar_path, "w:gz") as archive:
            for entry in sorted(runtime_dir.rglob("*")):
                if entry.is_file():
                    archive.add(entry, arcname="./" + str(entry.relative_to(runtime_dir)))
        Path(str(tar_path) + ".sha256").write_text(f"{sha256_file(tar_path)}  {tar_path.name}\n")

    def _make_digest_manifest(self, release_sha, baseline_sha, runtime_sha256, overrides):
        services = {}
        for item in self.inventory:
            name = item["name"]
            if name in overrides:
                digest = overrides[name]
                built_sha = release_sha
                rebuilt = True
                source_hash = sha256_bytes(f"{name}:{release_sha}".encode())
            elif baseline_sha is not None:
                prev = self.baseline_manifest["services"][name]
                digest = prev["digest"]
                built_sha = prev["built_sha"]
                rebuilt = False
                source_hash = prev["source_hash"]
            else:
                digest = "sha256:" + sha256_bytes(f"baseline:{name}:{item['image']}".encode())
                built_sha = release_sha
                rebuilt = True
                source_hash = sha256_bytes(f"{name}:{release_sha}".encode())
            repo = f"{REGISTRY}/{NAMESPACE}/{item['image']}"
            services[name] = {
                "image": item["image"],
                "role": item["role"],
                "digest": digest,
                "image_ref": f"{repo}@{digest}",
                "source_hash": source_hash,
                "built_sha": built_sha,
                "rebuilt": rebuilt,
            }
        return {
            "schema_version": MANIFEST_SCHEMA,
            "release_sha": release_sha,
            "baseline_sha": baseline_sha,
            "created_at": DEPLOYED_AT,
            "registry": REGISTRY,
            "namespace": NAMESPACE,
            "runtime": {
                "archive": f"henukit-runtime-{release_sha}.tar.gz",
                "sha256": runtime_sha256,
            },
            "services": services,
        }

    def _write_offhost_evidence(self, services: dict, *, baseline_sha=None, observed_at=None, key=None, namespace=OFFHOST_NAMESPACE):
        payload = {
            "format": OFFHOST_FORMAT,
            "baseline_sha": baseline_sha or self.baseline_sha,
            "observed_at": observed_at or utc_now_iso(-10),
            "hosts": {
                "wsl-getwork-node": {
                    "services": services,
                }
            },
        }
        if self.offhost_path.exists() or self.offhost_path.is_symlink():
            self.offhost_path.unlink()
        self.offhost_path.write_text(json.dumps(payload, indent=2) + "\n")
        self.offhost_path.chmod(0o400)
        sig = Path(str(self.offhost_path) + ".sig")
        if sig.exists():
            sig.unlink()
        self.sign_file(self.offhost_path, namespace, key=key)

    def _write_approval(self, **overrides):
        values = {
            "format": APPROVAL_FORMAT,
            "scope": "portal",
            "baseline_sha": self.baseline_sha,
            "candidate_sha": self.candidate_sha,
            "run_id": RUN_ID,
            "attempt": str(ATTEMPT),
            "portal_image_digest": self.portal_candidate_digest,
            "approved_by": "test-operator",
            "approved_at": utc_now_iso(-30),
        }
        values.update(overrides)
        text = "".join(f"{k}={v}\n" for k, v in values.items())
        self.approval_path.write_text(text)
        self.approval_path.chmod(0o600)

    def _write_fake_state(self):
        containers = {}
        images = {}
        for item in self.inventory:
            svc = item["service"]
            if svc in OFFHOST_ONLY_SERVICES:
                continue
            digest = self.baseline_manifest["services"][item["name"]]["digest"]
            image_ref = self.baseline_manifest["services"][item["name"]]["image_ref"]
            tag = f"{item['image']}:{self.baseline_sha}"
            deferred = svc in DEFERRED_SERVICES
            env_map = self.compose_template["services"][svc]["environment"]
            containers[f"henukit-{svc}-1"] = {
                "Id": f"baseline-{svc}",
                "Name": f"/henukit-{svc}-1",
                "Image": digest,
                "Config": {
                    "Image": tag,
                    "Env": [f"{k}={v}" for k, v in env_map.items()],
                    "Labels": {"com.docker.compose.config-hash": f"config-{svc}"},
                },
                "State": {
                    "Status": "exited" if deferred else "running",
                    "Running": not deferred,
                    "Health": {"Status": "unhealthy" if deferred else "healthy"},
                },
                "RestartCount": 0,
            }
            images[tag] = {"Id": digest, "Os": "linux", "Architecture": "amd64", "RepoDigests": [image_ref]}
        for svc, default_img in (("getwork-mcp-relay", f"henukit-getwork-mcp-relay:{self.baseline_sha}"), ("postgres", "postgres:16"), ("redis", "redis:7"), ("nginx", "nginx:1.27")):
            deferred = svc in DEFERRED_SERVICES
            containers[f"henukit-{svc}-1"] = {
                "Id": f"baseline-{svc}",
                "Name": f"/henukit-{svc}-1",
                "Image": "sha256:" + sha256_bytes(default_img.encode()),
                "Config": {
                    "Image": default_img,
                    "Env": [f"{k}={v}" for k, v in self.compose_template["services"][svc]["environment"].items()],
                    "Labels": {"com.docker.compose.config-hash": f"config-{svc}"},
                },
                "State": {
                    "Status": "exited" if deferred else "running",
                    "Running": not deferred,
                    "Health": {"Status": "unhealthy" if deferred else "healthy"},
                },
                "RestartCount": 0,
            }
            images[default_img] = {"Id": containers[f"henukit-{svc}-1"]["Image"], "Os": "linux", "Architecture": "amd64", "RepoDigests": []}
        # Candidate portal image ready to load.
        portal_ref = self.candidate_manifest["services"]["portal"]["image_ref"]
        images[f"henukit-portal:{self.candidate_sha}"] = {
            "Id": self.portal_candidate_digest,
            "Os": "linux",
            "Architecture": "amd64",
            "RepoDigests": [portal_ref],
        }
        state = {
            "baseline_sha": self.baseline_sha,
            "candidate_sha": self.candidate_sha,
            "run_id": RUN_ID,
            "attempt": ATTEMPT,
            "watcher": False,
            "deployed": False,
            "containers": containers,
            "images": images,
            "compare": {
                "status": "ahead",
                "ahead_by": self.commits_count,
                "behind_by": 0,
                "merge_base_commit": {"sha": self.baseline_sha},
            },
        }
        self.state_path = self.root / "fake-state.json"
        self.state_path.write_text(json.dumps(state))

    def run_cli(self, mode="--preflight", extra_args=None, extra_env=None, include_full_baseline=True):
        cmd = [
            "python3",
            str(self.candidate_runtime / "bin" / SOURCE.name),
            "--sha",
            self.candidate_sha,
            "--run-id",
            RUN_ID,
            "--proof-dir",
            str(self.proof),
            "--test-root",
            str(self.root),
            "--acknowledge-getwork-deferred",
        ]
        if include_full_baseline:
            cmd.extend([
                "--full-baseline-sha", self.baseline_sha,
                "--baseline-manifest", str(self.baseline_manifest_path),
                "--candidate-manifest", str(self.candidate_manifest_path),
                "--offhost-evidence", str(self.offhost_path),
                "--allowed-signers", str(self.signers_file),
                "--git-repo", str(self.repo),
            ])
        if extra_args:
            cmd.extend(extra_args)
        cmd.append(mode)
        return subprocess.run(cmd, env={**self.env, **(extra_env or {})}, capture_output=True, text=True)

    def calls(self):
        p = self.root / "calls.jsonl"
        return [json.loads(line) for line in p.read_text().splitlines()] if p.exists() else []

    def assert_no_mutation_calls(self):
        calls = self.calls()
        self.assertFalse(
            any(c[0] == "docker" and any(a in c[1] for a in ("load", "up", "exec", "restart", "stop", "rm")) for c in calls),
            f"unexpected docker mutation calls: {calls}",
        )
        self.assertFalse(
            any(c[0] == "curl" and any(k in " ".join(c[1]) for k in ("epay", "metaview", "payment", "PUT", "POST", "DELETE")) for c in calls),
            f"unexpected payment/write curl calls: {calls}",
        )

    @property
    def record_path(self):
        return self.root / "var/lib/henukit-scoped-releases/portal-only" / self.candidate_sha / "receipt.json"

    def refresh_getwork_manifest(self):
        self.getwork_manifest.write_text(
            f"artifact_sha256={sha256_file(self.runtime_tar)}  {self.runtime_tar.name}\n"
            f"artifact_sha256={sha256_file(self.candidate_manifest_path)}  {self.candidate_manifest_path.name}\n"
        )

    def update_compare(self, sha_new):
        count = int(git_run(self.repo, "rev-list", "--count", f"{self.baseline_sha}..{sha_new}"))
        state = json.loads(self.state_path.read_text())
        state["candidate_sha"] = sha_new
        state["compare"] = {
            "status": "ahead",
            "ahead_by": count,
            "behind_by": 0,
            "merge_base_commit": {"sha": self.baseline_sha},
        }
        self.state_path.write_text(json.dumps(state))


class PortalOnlyParityAndContractTests(PortalOnlyBase):
    def test_canonical_inventory_and_classifier_match_repo_sources(self):
        mod = load_module(self.candidate_runtime / "bin" / SOURCE.name, self.root)
        expected_inv = load_canonical_inventory()
        self.assertEqual(list(mod.CANONICAL_SERVICES), expected_inv)

        test_paths = [
            "apps/portal/src/app/page.tsx",
            "apps/portal/Dockerfile",
            "apps/portal/package.json",
            "packages/ui/button.tsx",
            "package.json",
            "pnpm-lock.yaml",
            "pnpm-workspace.yaml",
            ".dockerignore",
            "apps/console/src/main.tsx",
            "services/portal-gateway/main.go",
            "services/account-portfolio/main.go",
            "services/library/main.go",
            "infra/epay-gateway/patches/0001.patch",
            "docker-compose.henukit.yml",
            "scripts/ops/henukit-release-images.sh",
            ".github/workflows/deploy-henukit.yml",
            "docs/operations/henukit-portal-only-release.md",
            ".env.henukit",
        ]
        node_code = (
            f"import {{ affectedServicesForFiles, SERVICE_DEPENDENCY_RULES }} from {json.dumps(str(DETECT_SCRIPT))};"
            f"const inv = {json.dumps(expected_inv)};"
            f"const paths = {json.dumps(test_paths)};"
            "const out = {};"
            "for (const p of paths) { out[p] = [...affectedServicesForFiles([p], inv).affected].sort(); }"
            "console.log(JSON.stringify(out));"
        )
        node_affected = json.loads(subprocess.check_output(["node", "--input-type=module", "-e", node_code], text=True))
        for path in test_paths:
            py_affected = sorted(mod.affected_services_for_path(path))
            self.assertEqual(py_affected, node_affected[path], f"mismatch for {path}")
            expected_pure = (py_affected == ["portal"]) and path != "apps/portal/Dockerfile"
            self.assertEqual(
                mod.is_pure_portal_path(path),
                expected_pure,
                f"pure-portal verdict mismatch for {path}",
            )

    def test_existing_entrypoint_unchanged_without_full_baseline_flag(self):
        result = self.run_cli("--preflight", include_full_baseline=False)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("active scoped marker required", result.stderr)
        self.assert_no_mutation_calls()

    def test_no_bypass_flags_accepted(self):
        for flag in ("--skip-approval", "--skip-signature", "--skip-offhost", "--allow-non-portal", "--force", "--exempt"):
            with self.subTest(flag=flag):
                result = self.run_cli("--preflight", extra_args=[flag])
                self.assertNotEqual(result.returncode, 0)
                self.assert_no_mutation_calls()

    def test_full_baseline_requires_all_mandatory_evidence_flags(self):
        result = subprocess.run(
            [
                "python3",
                str(self.candidate_runtime / "bin" / SOURCE.name),
                "--sha", self.candidate_sha,
                "--run-id", RUN_ID,
                "--proof-dir", str(self.proof),
                "--test-root", str(self.root),
                "--acknowledge-getwork-deferred",
                "--full-baseline-sha", self.baseline_sha,
                "--preflight",
            ],
            env=self.env,
            capture_output=True,
            text=True,
        )
        self.assertNotEqual(result.returncode, 0)
        self.assert_no_mutation_calls()


class PortalOnlyFlowTests(PortalOnlyBase):
    def test_preflight_passes_with_zero_mutation_and_keeps_approval(self):
        env_before = self.envfile.read_bytes()
        approval_before = self.approval_path.read_bytes()
        result = self.run_cli("--preflight")
        self.assertEqual(result.returncode, 0, result.stderr)
        payload = json.loads(result.stdout)
        self.assertEqual(payload["status"], "preflight_passed")
        self.assertEqual(payload["scope"], ["portal"])
        self.assertFalse(self.record_path.exists())
        self.assertFalse(self.marker.exists() or self.marker.is_symlink())
        self.assertEqual(self.envfile.read_bytes(), env_before)
        self.assertEqual(self.approval_path.read_bytes(), approval_before)
        self.assert_no_mutation_calls()

    def test_execute_pure_portal_succeeds_and_repeat_is_idempotent(self):
        state_before = json.loads(self.state_path.read_text())["containers"]
        env_before = self.envfile.read_bytes()
        for expected in ("active", "already_active"):
            result = self.run_cli("--execute")
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual(json.loads(result.stdout)["status"], expected)
        receipt = json.loads(self.record_path.read_text())
        self.assertEqual(receipt["format"], PORTAL_ONLY_FORMAT)
        self.assertEqual(receipt["status"], "active")
        self.assertEqual(receipt["baseline"], self.baseline_sha)
        self.assertEqual(receipt["sha"], self.candidate_sha)
        self.assertEqual(receipt["scope"], ["portal"])
        self.assertFalse(receipt["whole_application_release"])
        self.assertEqual(self.marker.resolve(), self.record_path.parent)
        self.assertFalse(self.approval_path.exists())
        consumed = list((self.watch / "portal-only-approvals/consumed").glob(f"{self.candidate_sha}.*"))
        self.assertEqual(len(consumed), 1)
        self.assertEqual((self.record_path.parent / "configuration.backup").read_bytes(), env_before)
        self.assertTrue((self.record_path.parent / "change-classification.json").is_file())
        self.assertTrue((self.record_path.parent / "offhost-evidence.json").is_file())
        self.assertTrue(list(self.record_path.parent.glob("active-*.json")))
        self.assertEqual(self.envfile.read_bytes(), env_before)
        self.assertEqual((self.root / "opt/henukit/current").resolve(), self.baseline_runtime)
        self.assertEqual((self.root / "opt/henukit-current").resolve(), self.baseline_runtime)
        self.assertEqual((self.watch / "last-activated-sha").read_text().strip(), self.baseline_sha)
        state_after = json.loads(self.state_path.read_text())["containers"]
        for name, original in state_before.items():
            if name != "henukit-portal-1":
                self.assertEqual(state_after[name], original, name)
        self.assertEqual(state_after["henukit-portal-1"]["Config"]["Image"], f"henukit-portal:{self.candidate_sha}")
        calls = self.calls()
        self.assertEqual(sum(c[0] == "docker" and "up" in c[1] for c in calls), 1)
        self.assertEqual(sum(c[0] == "docker" and "load" in c[1] for c in calls), 1)
        self.assertFalse(any(c[0] == "docker" and "exec" in c[1] for c in calls))
        self.assertFalse(any(c[0] == "curl" and any(k in " ".join(c[1]) for k in ("epay", "metaview", "payment")) for c in calls))

    def test_execute_accepts_running_offhost_getwork_with_matching_digest(self):
        gw_digest = self.baseline_manifest["services"]["getwork-mcp"]["digest"]
        self._write_offhost_evidence({"getwork-mcp": {"state": "running", "image_digest": gw_digest}})
        result = self.run_cli("--preflight")
        self.assertEqual(result.returncode, 0, result.stderr)

    def test_execute_accepts_candidate_manifest_with_ssh_signature_without_getwork_entry(self):
        self.getwork_manifest.write_text(f"artifact_sha256={sha256_file(self.runtime_tar)}  {self.runtime_tar.name}\n")
        self.sign_file(self.candidate_manifest_path, MANIFEST_NAMESPACE)
        result = self.run_cli("--preflight")
        self.assertEqual(result.returncode, 0, result.stderr)

    def test_execute_handles_watcher_quiescence_and_restart(self):
        state = json.loads(self.state_path.read_text())
        state["watcher"] = True
        self.state_path.write_text(json.dumps(state))
        instance = self.watch / "watcher.instance"
        instance.write_text("321\n")
        instance.chmod(0o600)
        result = self.run_cli("--execute")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertTrue(json.loads(self.state_path.read_text())["watcher"])
        self.assertFalse((self.watch / "quiesce.request").exists())


class PortalOnlyNegativeTests(PortalOnlyBase):
    def test_rejects_reverted_intermediate_non_portal_or_payment_commit(self):
        for bad_path in (
            "services/account-portfolio/main.go",
            "infra/epay-gateway/patches/0001.patch",
            "apps/portal/package.json",
            "pnpm-lock.yaml",
        ):
            with self.subTest(bad_path=bad_path):
                bad_sha = make_git_commit(self.repo, {bad_path: "temporary bad edit\n"}, f"bad {bad_path}")
                orig = git_run(self.repo, "show", f"{self.baseline_sha}:{bad_path}") + "\n"
                revert_sha = make_git_commit(self.repo, {bad_path: orig}, f"revert {bad_path}")
                # Reset candidate_sha pointer in state without touching old objects.
                self.candidate_sha_orig = self.candidate_sha
                git_run(self.repo, "update-ref", "refs/heads/main", revert_sha)
                self.update_compare(revert_sha)
                mod = load_module(self.candidate_runtime / "bin" / SOURCE.name, self.root)
                with self.assertRaises(mod.engine.ReleaseError) as ctx:
                    mod.verify_pure_portal_git_range(
                        str(shutil.which("git")),
                        self.repo,
                        self.baseline_sha,
                        revert_sha,
                        expected_ahead_by=int(git_run(self.repo, "rev-list", "--count", f"{self.baseline_sha}..{revert_sha}")),
                    )
                self.assertIn(bad_path, str(ctx.exception))
                self.assertTrue(
                    bad_sha[:8] in str(ctx.exception) or revert_sha[:8] in str(ctx.exception),
                    f"expected offending commit SHA in: {ctx.exception}",
                )
                # Restore main ref for next subtest.
                git_run(self.repo, "update-ref", "refs/heads/main", self.candidate_sha_orig)
                self.update_compare(self.candidate_sha_orig)
                self.assert_no_mutation_calls()

    def test_rejects_mixed_stack_existing_scoped_marker(self):
        other = self.root / "var/lib/henukit-scoped-releases/portal-successor/other"
        other.mkdir(parents=True)
        self.marker.symlink_to(other)
        result = self.run_cli("--execute")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("scoped release marker already exists", result.stderr)
        self.assert_no_mutation_calls()

    def test_rejects_bad_offhost_evidence_signature_freshness_or_digest(self):
        sig = Path(str(self.offhost_path) + ".sig")
        for case in ("missing_sig", "wrong_key", "wrong_namespace", "stale", "future", "wrong_baseline", "missing_service", "mismatched_digest"):
            with self.subTest(case=case):
                if case == "missing_sig":
                    self._write_offhost_evidence({"getwork-mcp": {"state": "disabled"}})
                    sig.unlink()
                elif case == "wrong_key":
                    self._write_offhost_evidence({"getwork-mcp": {"state": "disabled"}}, key=self.other_key)
                elif case == "wrong_namespace":
                    self._write_offhost_evidence({"getwork-mcp": {"state": "disabled"}}, namespace="wrong-namespace")
                elif case == "stale":
                    self._write_offhost_evidence({"getwork-mcp": {"state": "disabled"}}, observed_at=utc_now_iso(-7200))
                elif case == "future":
                    self._write_offhost_evidence({"getwork-mcp": {"state": "disabled"}}, observed_at=utc_now_iso(600))
                elif case == "wrong_baseline":
                    self._write_offhost_evidence({"getwork-mcp": {"state": "disabled"}}, baseline_sha="c" * 40)
                elif case == "missing_service":
                    self._write_offhost_evidence({})
                elif case == "mismatched_digest":
                    self._write_offhost_evidence({"getwork-mcp": {"state": "running", "image_digest": "sha256:" + "0" * 64}})
                result = self.run_cli("--execute")
                self.assertNotEqual(result.returncode, 0, case)
                self.assertFalse(self.record_path.exists())
                self.assert_no_mutation_calls()

    def test_rejects_unbound_or_tampered_digest_manifests(self):
        # Remove candidate manifest binding from getwork manifest without SSH sig.
        self.getwork_manifest.write_text(f"artifact_sha256={sha256_file(self.runtime_tar)}  {self.runtime_tar.name}\n")
        result = self.run_cli("--execute")
        self.assertNotEqual(result.returncode, 0)
        self.assert_no_mutation_calls()

        # Wrong baseline_sha in candidate manifest rejected.
        bad_base = copy.deepcopy(self.candidate_manifest)
        bad_base["baseline_sha"] = "c" * 40
        self.candidate_manifest_path.write_text(json.dumps(bad_base))
        self.refresh_getwork_manifest()
        result = self.run_cli("--execute")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("baseline_sha", result.stderr)
        self.assert_no_mutation_calls()

        # Rebind with a non-Portal service changed in candidate manifest.
        self.candidate_manifest["services"]["food"]["rebuilt"] = True
        self.candidate_manifest["services"]["food"]["digest"] = "sha256:" + "9" * 64
        self.candidate_manifest["services"]["food"]["image_ref"] = f"{REGISTRY}/{NAMESPACE}/henukit-food@sha256:{'9' * 64}"
        self.candidate_manifest_path.write_text(json.dumps(self.candidate_manifest))
        self.refresh_getwork_manifest()
        result = self.run_cli("--execute")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("non-Portal", result.stderr)
        self.assert_no_mutation_calls()

    def test_rejects_baseline_manifest_missing_signature(self):
        Path(str(self.baseline_manifest_path) + ".sig").unlink()
        result = self.run_cli("--execute")
        self.assertNotEqual(result.returncode, 0)
        self.assert_no_mutation_calls()

    def test_rejects_non_ancestor_and_compare_mismatch_and_truncation(self):
        # Same SHA rejected.
        result = self.run_cli("--preflight", extra_args=["--full-baseline-sha", self.candidate_sha])
        self.assertNotEqual(result.returncode, 0)

        # Compare behind_by > 0 rejected.
        state = json.loads(self.state_path.read_text())
        state["compare"]["behind_by"] = 1
        self.state_path.write_text(json.dumps(state))
        result = self.run_cli("--preflight")
        self.assertNotEqual(result.returncode, 0)

        # Compare ahead_by mismatch rejected.
        state["compare"]["behind_by"] = 0
        state["compare"]["ahead_by"] = 99
        self.state_path.write_text(json.dumps(state))
        result = self.run_cli("--preflight")
        self.assertNotEqual(result.returncode, 0)
        self.assert_no_mutation_calls()

        # Compare > 250 commits (GitHub API truncation boundary) rejected.
        state["compare"]["ahead_by"] = 251
        self.state_path.write_text(json.dumps(state))
        result = self.run_cli("--preflight")
        self.assertNotEqual(result.returncode, 0)
        self.assert_no_mutation_calls()

    def test_rejects_shared_config_payment_config_and_portal_env_changes(self):
        for flag in ("BAD_PORTAL_CONFIG", "BAD_SHARED_NETWORK", "BAD_PAYMENT_CONFIG"):
            with self.subTest(flag=flag):
                result = self.run_cli("--execute", extra_env={flag: "1"})
                self.assertNotEqual(result.returncode, 0, flag)
                self.assert_no_mutation_calls()

    def test_rejects_runtime_non_code_directory_drift(self):
        for rel in (
            "migrations/food/002.up.sql",
            "infra/epay-gateway/patches/0002.patch",
            "materials-runtime/SHA256SUMS",
            "getwork-node-deploy/README.md",
        ):
            with self.subTest(rel=rel):
                target = self.candidate_runtime / rel
                orig = target.read_bytes() if target.exists() else None
                target.write_text("changed\n")
                self._pack_runtime(self.candidate_runtime, self.runtime_tar)
                self.candidate_manifest["runtime"]["sha256"] = sha256_file(self.runtime_tar)
                self.candidate_manifest_path.write_text(json.dumps(self.candidate_manifest))
                self.refresh_getwork_manifest()
                result = self.run_cli("--execute")
                self.assertNotEqual(result.returncode, 0, rel)
                self.assert_no_mutation_calls()
                if orig is None:
                    target.unlink()
                else:
                    target.write_bytes(orig)

    def test_rejects_local_mixed_container_and_unknown_container(self):
        orig = self.state_path.read_bytes()
        # Wrong image digest on food container.
        state = json.loads(orig)
        state["containers"]["henukit-food-1"]["Image"] = "sha256:" + "0" * 64
        self.state_path.write_text(json.dumps(state))
        result = self.run_cli("--execute")
        self.assertNotEqual(result.returncode, 0)
        self.assert_no_mutation_calls()

        # Unknown extra container.
        state = json.loads(orig)
        state["containers"]["henukit-rogue-1"] = copy.deepcopy(state["containers"]["henukit-portal-1"])
        state["containers"]["henukit-rogue-1"]["Name"] = "/henukit-rogue-1"
        self.state_path.write_text(json.dumps(state))
        result = self.run_cli("--execute")
        self.assertNotEqual(result.returncode, 0)
        self.assert_no_mutation_calls()

        # Missing required core container yields ReleaseError (no raw KeyError).
        state = json.loads(orig)
        state["containers"].pop("henukit-portal-summary-1")
        self.state_path.write_text(json.dumps(state))
        result = self.run_cli("--execute")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("henukit-portal-summary-1", result.stderr)
        self.assertNotIn("KeyError", result.stderr)
        self.assert_no_mutation_calls()

    def test_rejects_invalid_missing_or_insecure_approval(self):
        # Missing approval.
        self.approval_path.unlink()
        result = self.run_cli("--execute")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("approval", result.stderr.lower())

        # Wrong digest.
        self._write_approval(portal_image_digest="sha256:" + "0" * 64)
        self.assertNotEqual(self.run_cli("--execute").returncode, 0)

        # Insecure mode.
        self._write_approval()
        self.approval_path.chmod(0o644)
        self.assertNotEqual(self.run_cli("--execute").returncode, 0)

        # Stale and future approved_at timestamps rejected.
        for offset, expected_msg in ((-90000, "older than"), (600, "in the future")):
            self._write_approval(approved_at=utc_now_iso(offset))
            res = self.run_cli("--execute")
            self.assertNotEqual(res.returncode, 0, offset)
            self.assertIn(expected_msg, res.stderr)

        # Extra foreign pending approval.
        self._write_approval()
        foreign = self.approval_path.parent / ("c" * 40)
        foreign.write_text("foreign\n")
        foreign.chmod(0o600)
        self.assertNotEqual(self.run_cli("--execute").returncode, 0)
        self.assert_no_mutation_calls()

    def test_rejects_lock_contention_and_main_drift_race(self):
        # Held portal-only lock -> fail immediately with zero side effects.
        lock_path = self.watch / "portal-only.lock"
        fd = os.open(lock_path, os.O_CREAT | os.O_RDWR | os.O_NOFOLLOW, 0o600)
        with os.fdopen(fd, "a+") as fh:
            lock_path.chmod(0o600)
            fcntl.flock(fh, fcntl.LOCK_EX | fcntl.LOCK_NB)
            result = self.run_cli("--execute")
            self.assertNotEqual(result.returncode, 0)
            self.assertNotIn("private file mode", result.stderr)
        self.assert_no_mutation_calls()

        # Origin/main drifts between preflight and switch inside lock.
        result = self.run_cli("--execute", extra_env={"DRIFT_MAIN_ON_CALL": "2"})
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("current main", result.stderr)
        self.assertTrue(self.approval_path.exists())
        self.assertFalse(self.marker.exists() or self.marker.is_symlink())
        self.assert_no_mutation_calls()


class PortalOnlyRollbackTests(PortalOnlyBase):
    def test_failed_acceptance_rolls_back_portal_and_removes_marker(self):
        state_before = json.loads(self.state_path.read_text())["containers"]
        env_before = self.envfile.read_bytes()
        result = self.run_cli("--execute", extra_env={"FAIL_SMOKE": "1"})
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("public acceptance failed", result.stderr)
        receipt = json.loads(self.record_path.read_text())
        self.assertEqual(receipt["status"], "rolled_back")
        self.assertFalse(self.marker.exists() or self.marker.is_symlink())
        self.assertEqual(self.envfile.read_bytes(), env_before)
        state_after = json.loads(self.state_path.read_text())["containers"]
        self.assertEqual(state_after["henukit-portal-1"]["Config"]["Image"], f"henukit-portal:{self.baseline_sha}")
        for name, original in state_before.items():
            if name != "henukit-portal-1":
                self.assertEqual(state_after[name], original, name)

    def test_explicit_rollback_after_interrupted_applying_and_repeat(self):
        result = self.run_cli("--execute")
        self.assertEqual(result.returncode, 0, result.stderr)
        receipt = json.loads(self.record_path.read_text())
        receipt["status"] = "applying"
        self.record_path.write_text(json.dumps(receipt))
        for expected in ("rolled_back", "already_rolled_back"):
            r = self.run_cli("--rollback")
            self.assertEqual(r.returncode, 0, r.stderr)
            self.assertEqual(json.loads(r.stdout)["status"], expected)
        self.assertFalse(self.marker.exists() or self.marker.is_symlink())
        state = json.loads(self.state_path.read_text())["containers"]
        self.assertEqual(state["henukit-portal-1"]["Config"]["Image"], f"henukit-portal:{self.baseline_sha}")
        self.assertEqual(sum(c[0] == "docker" and "up" in c[1] for c in self.calls()), 2)

    def test_unselected_drift_during_rollback_keeps_blocking_marker(self):
        result = self.run_cli("--execute", extra_env={"CHANGE_UNSELECTED": "1"})
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(json.loads(self.record_path.read_text())["status"], "rollback_failed")
        self.assertEqual(self.marker.resolve(), self.record_path.parent)
        self.assertEqual(sum(c[0] == "docker" and "up" in c[1] for c in self.calls()), 1)

    def test_rollback_refuses_foreign_marker_or_env_drift(self):
        self.assertEqual(self.run_cli("--execute").returncode, 0)
        env_orig = self.envfile.read_bytes()
        self.envfile.write_bytes(env_orig + b"DRIFT=1\n")
        self.assertNotEqual(self.run_cli("--rollback").returncode, 0)
        self.envfile.write_bytes(env_orig)
        self.marker.unlink()
        self.marker.symlink_to(self.root / "foreign")
        self.assertNotEqual(self.run_cli("--rollback").returncode, 0)
        # Non-symlink regular file at marker path is also rejected.
        self.marker.unlink()
        self.marker.write_text("foreign regular file\n")
        self.assertNotEqual(self.run_cli("--rollback").returncode, 0)
        self.assertEqual(sum(c[0] == "docker" and "up" in c[1] for c in self.calls()), 1)

    def test_already_active_rejects_mismatched_baseline(self):
        self.assertEqual(self.run_cli("--execute").returncode, 0)
        data = json.loads(self.record_path.read_text())
        data["baseline"] = "d" * 40
        self.record_path.write_text(json.dumps(data))
        result = self.run_cli("--execute")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("identity mismatch", result.stderr)


if __name__ == "__main__":
    unittest.main()
