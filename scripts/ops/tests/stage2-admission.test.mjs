import assert from "node:assert/strict";
import {readFileSync} from "node:fs";
import test from "node:test";

const read = path => readFileSync(new URL("../../../"+path, import.meta.url), "utf8");

test("host backup pins PG16 and verifies before publication and retention", () => {
  const script = read("scripts/ops/backup-quizcraft-v2.sh");
  assert.match(script, /\/usr\/lib\/postgresql\/16\/bin/);
  assert.match(script, /umask 077/);
  assert.match(script, /PGOPTIONS=.*default_transaction_read_only=on/);
  assert.match(script, /pg_dump[\s\S]*quizcraft_v2[\s\S]*pg_restore[\s\S]*sha256sum -c[\s\S]*mv -T[\s\S]*-mtime/);
  assert.match(read("scripts/ops/systemd/henukit-quizcraft-backup.timer"), /Persistent=true/);
  assert.match(read("scripts/ops/systemd/henukit-quizcraft-backup.service"), /RestrictAddressFamilies=AF_UNIX/);
});

test("only the sanitized projection directory is passed read-only to Library", () => {
  const runner = read("services/deploy-webhook/deploy/systemd/henukit-materials-runner.service");
  assert.match(runner, /Environment=HENUKIT_MATERIALS_EVIDENCE_PROJECTION_FILE=\/opt\/henukit-materials\/evidence\/projection.json/);
  assert.match(read("services/deploy-webhook/deploy/install-materials-runtime.sh"), /materials_root\/evidence/);
  const library = read("docker-compose.henukit.prebuilt.yml").split("\n  library:\n")[1].split(/\n  [\w-]+:\n/)[0];
  assert.match(library, /source: \/opt\/henukit-materials\/evidence\n +target: \/run\/materials-evidence\n +read_only: true\n +bind:\n +create_host_path: false/);
  assert.match(library, /LIBRARY_RELEASE_EVIDENCE_PROJECTION_PATH: \/run\/materials-evidence\/projection.json/);
  assert.doesNotMatch(library, /source: .*\/(sealed|oss-audit|henukit-materials-webhook)\b/);
});

test("activation requests a fresh host backup before using a prepared marker", () => {
  const watcher = read("scripts/ops/watch-henukit-actions.sh").split("prepare_backup() {")[1];
  assert.match(watcher, /QUIZCRAFT_V2_DATABASE_URL[\s\S]*systemctl start henukit-quizcraft-backup.service[\s\S]*prepared backup marker/);
});
