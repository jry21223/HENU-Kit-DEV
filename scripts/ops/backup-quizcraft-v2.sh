#!/bin/bash
# Host PostgreSQL, never the Compose quizcraft database.
set -euo pipefail
umask 077
export PATH=/usr/sbin:/usr/bin:/sbin:/bin
pg=/usr/lib/postgresql/16/bin
root=/var/backups/henukit-quizcraft
[[ $EUID == 0 && ! -L $root && $(stat -c '%u:%g:%a' "$root") == 0:0:700 ]]
cd "$root"
exec 9>.lock
flock -n 9
owner=(runuser -u postgres -- env -i PATH=/usr/bin:/bin PGHOST=/var/run/postgresql PGPORT=5432 PGCONNECT_TIMEOUT=5 PGOPTIONS=-cdefault_transaction_read_only=on)
identity=$("${owner[@]}" "$pg/psql" -XAtw -v ON_ERROR_STOP=1 -d quizcraft_v2 -c \
  "SELECT current_setting('server_version_num')::int / 10000, current_setting('transaction_read_only'), to_regclass('public.quizcraft_practice_attempts') IS NOT NULL")
[[ $identity == '16|on|t' ]]
tmp=$(mktemp -d .incoming.XXXXXXXX)
trap 'rm -rf -- "$tmp"' EXIT
"${owner[@]}" "$pg/pg_dump" -w -Fc --lock-wait-timeout=5s -d quizcraft_v2 > "$tmp/quizcraft_v2.dump"
(
  cd "$tmp"
  "$pg/pg_restore" --list quizcraft_v2.dump > contents
  grep -q ' TABLE DATA public quizcraft_practice_attempts ' contents
  "$pg/pg_restore" --exit-on-error --file=/dev/null quizcraft_v2.dump
  sha256sum quizcraft_v2.dump > SHA256SUMS
  sha256sum -c SHA256SUMS
)
target=$(date -u +pg16-%Y%m%dT%H%M%SZ)
mv -T "$tmp" "$target"
trap - EXIT
echo "Verified $target"
# Only verified runs trigger rotation. Never follow symlinks or remove unrelated directories.
find . -mindepth 1 -maxdepth 1 -regextype posix-extended -type d -regex './pg16-[0-9]{8}T[0-9]{6}Z' -mtime +13 -exec rm -rf -- {} +
