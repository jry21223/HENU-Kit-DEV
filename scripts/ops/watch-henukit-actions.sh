#!/usr/bin/env bash
# Watch successful main-branch GitHub Actions builds and deploy their fixed-SHA
# artifacts directly on the production host. This script never compiles source.
set -Eeuo pipefail

program="watch-henukit-actions"
mode=""

usage() {
  cat >&2 <<'EOF'
usage: watch-henukit-actions.sh --once [--sha <full-main-sha>] [--recover-degraded-baseline <full-current-sha>]
       watch-henukit-actions.sh --watch
       watch-henukit-actions.sh --notice-url <apply|reconcile|restore|accept> --sha <active-sha> --plan <private-plan> [--evidence <private-evidence>]
       watch-henukit-actions.sh --local-artifacts <artifact-dir> --sha <full-main-sha>
       watch-henukit-actions.sh --local-artifacts <artifact-dir> --sha <full-main-sha> \
         --recover-degraded-baseline <full-current-sha>

Required configuration:
  HENUKIT_ENV_FILE       Existing production Compose environment file
  GH_TOKEN_FILE          Root-only GitHub token file (Actions: Read, Contents: Read)

Optional configuration:
  HENUKIT_REPO           GitHub repository (default: jry21223/HENU-Kit-DEV)
  HENUKIT_WORKFLOW       Workflow file (default: deploy-henukit.yml)
  HENUKIT_BRANCH         Watched branch (default: main)
  HENUKIT_TARGET_RELEASE_SHA Optional explicit 40-character lowercase Git SHA
                         to prepare or activate in --once mode even after
                         HENUKIT_BRANCH has moved ahead; must be identical to
                         or a strict ancestor of HENUKIT_BRANCH with a
                         completed successful workflow run. Refused in --watch
                         and --notice-url modes.
  HENUKIT_STAGING_ROOT   Verified artifact cache (default: /opt/henukit-staging)
  HENUKIT_RELEASE_ROOT   Extracted releases (default: /opt/henukit-releases)
  HENUKIT_BACKUP_ROOT    Platform and Account Portfolio backups (default: /opt/henukit-backups)
  HENUKIT_STATE_ROOT     Watcher state and lock (default: /var/lib/henukit-actions-watch)
  HENUKIT_MATERIALS_ROOT Materials state, including the runtime records the
                         release helper writes (default: /opt/henukit-materials).
                         Any other value is a test override and is refused
                         alongside the production state or release roots
  HENUKIT_MATERIALS_RUNTIME_PREFIX Prefix for the runtime paths a rollback
                         restores (tests only; refused the same way)
  HENUKIT_POLL_SECONDS   Watch interval (default: 60)
  HENUKIT_ACTIVE_RELEASE_ATTEMPTS Readiness attempts per activation (default: 30)
  HENUKIT_MIN_ACTIVATION_FREE_MIB Minimum free space before approval consumption (default: 4096)
  HENUKIT_PUBLIC_BASE_URL Public smoke-test base URL
  HENUKIT_ACCOUNT_OPERATOR_ROLE_CODE Active role receiving Account Console permissions
  HENUKIT_PLATFORM_MIGRATIONS Additional comma-separated reviewed Platform Core migrations
  HENUKIT_PLATFORM_CORE_CONTAINER Platform Core container name
  HENUKIT_IMAGE_INVENTORY Trusted canonical image inventory beside this script
  HENUKIT_SKIP_OPTIONAL_IMAGES Optional comma-separated list of inventory-approved
                         skippable images (for example, henukit-getwork-mcp) to
                         omit when not enabled on this host (default: empty,
                         downloading every image in the inventory)
  HENUKIT_ARTIFACT_DOWNLOAD_JOBS Concurrent artifact download workers for OSS
                         mirror and GitHub Actions downloads (default: 4, 1-16)
  HENUKIT_ARTIFACT_DOWNLOAD_RETRIES Per-artifact download retry attempts (default: 3, 1-10)
  HENUKIT_ARTIFACT_MIRROR_TYPE Optional untrusted high-speed artifact mirror
                         ("oss" or empty/none; GitHub Actions checksums stay the
                         sole trust anchor)
  HENUKIT_ARTIFACT_MIRROR_ENDPOINT Aliyun OSS endpoint (HTTPS required in production)
  HENUKIT_ARTIFACT_MIRROR_BUCKET Private Aliyun OSS bucket name
  HENUKIT_ARTIFACT_MIRROR_PREFIX OSS object key prefix (default: henukit-releases)
  HENUKIT_ARTIFACT_MIRROR_ACCESS_KEY_FILE Root-only 0400/0600 file containing
                         OSS_ACCESS_KEY_ID and OSS_ACCESS_KEY_SECRET
                         (default: /etc/henukit/artifact-mirror-oss.env)
  HENUKIT_ARTIFACT_MIRROR_FALLBACK Fallback policy on mirror miss/error/mismatch
                         ("github" default, or "never" for strict fail-closed)
  HENUKIT_ARTIFACT_CACHE_DIR Optional local read-only directory scanned for
                         exact-filename, double-SHA-256-verified archive reuse
  HENUKIT_ARTIFACT_REUSE_STAGING_CACHE Whether to reuse verified local archives
                         from HENUKIT_STAGING_ROOT/.cache or sibling staging
                         directories when GitHub checksums match (default: 1)
  HENUKIT_ARTIFACT_DELIVERY_MODE Release image transport mode: empty/"tar"
                         (default legacy tarball/OSS path), "acr-digest"
                         (strict fail-closed GitHub-trusted digest manifest +
                         Aliyun ACR @sha256: pull), or "auto" (use ACR digest
                         manifest when configured and present, else tar/OSS)
  HENUKIT_ACR_REGISTRY   Aliyun ACR registry host (e.g.
                         registry.cn-shanghai.aliyuncs.com) for acr-digest/auto
  HENUKIT_ACR_NAMESPACE  Aliyun ACR namespace (e.g. henukit) for acr-digest/auto
  HENUKIT_ACR_AUTH_FILE  Root-only 0400/0600 file containing ACR_USERNAME and
                         ACR_PASSWORD (default: /etc/henukit/acr-pull.env)
  HENUKIT_IMAGE_PULL_JOBS Concurrent docker pull workers in acr-digest mode
                         (default: 6, 1-16)
  HENUKIT_LOCAL_ARTIFACT_VERIFIER Trusted signed-artifact verifier beside this script
  HENUKIT_RELEASE_SIGNERS_FILE Root-managed allowed-signers file for local artifacts
  HENUKIT_CURRENT_LINK    Fixed outer alias (default: /opt/henukit-current)
  HENUKIT_COMPAT_CURRENT_LINK Mutable inner alias (default: /opt/henukit/current)
  HENUKIT_SOURCE_DEPLOY_LOCK Original source protocol lock (default: /run/lock/henukit-deploy.lock)
  HENUKIT_SOURCE_DEPLOY_CONFIG Original private source config (default: /etc/henukit-deploy/deploy.env)
                         Overrides require a completely isolated private root;
                         production paths cannot be mixed with test overrides.
                         An operator-installed active-alias-forwarder-v1
                         contract is mandatory; this command never migrates links
EOF
}

log() {
  printf '%s: %s\n' "$program" "$*"
}

die() {
  printf '%s: %s\n' "$program" "$*" >&2
  exit 1
}

local_artifact_dir=""
local_release_sha=""
cli_target_release_sha=""
env_target_release_sha="${HENUKIT_TARGET_RELEASE_SHA:-}"
target_release_sha=""
recovery_baseline_sha=""
notice_url_action=""
notice_url_sha=""
notice_url_plan="${HENUKIT_NOTICE_URL_PLAN:-}"
notice_url_evidence=""
if [[ $# -eq 1 && ( "$1" == "--once" || "$1" == "--watch" ) ]]; then
  mode="$1"
elif [[ ( $# -eq 6 || $# -eq 8 ) && "$1" == "--notice-url" && "$3" == "--sha" && "$5" == "--plan" ]]; then
  mode="--notice-url"
  notice_url_action="$2"; notice_url_sha="$4"; notice_url_plan="$6"
  [[ "$notice_url_sha" =~ ^[0-9a-f]{40}$ && ( "$notice_url_action" == "apply" ||
      "$notice_url_action" == "reconcile" || "$notice_url_action" == "restore" || "$notice_url_action" == "accept" ) ]] ||
    die "invalid Notice URL mode or SHA"
  if [[ $# -eq 8 ]]; then
    [[ "$notice_url_action" == "accept" && "$7" == "--evidence" ]] || { usage; exit 64; }
    notice_url_evidence="$8"
  else
    [[ "$notice_url_action" != "accept" ]] || { usage; exit 64; }
  fi
elif [[ $# -eq 3 && "$1" == "--once" && "$2" == "--sha" ]]; then
  mode="--once"
  cli_target_release_sha="$3"
elif [[ $# -eq 3 && "$1" == "--once" &&
        "$2" == "--recover-degraded-baseline" ]]; then
  mode="--once"
  recovery_baseline_sha="$3"
elif [[ $# -eq 5 && "$1" == "--once" && "$2" == "--sha" &&
        "$4" == "--recover-degraded-baseline" ]]; then
  mode="--once"
  cli_target_release_sha="$3"
  recovery_baseline_sha="$5"
elif [[ $# -eq 5 && "$1" == "--once" && "$2" == "--recover-degraded-baseline" &&
        "$4" == "--sha" ]]; then
  mode="--once"
  recovery_baseline_sha="$3"
  cli_target_release_sha="$5"
elif [[ $# -eq 4 && "$1" == "--local-artifacts" && "$3" == "--sha" ]]; then
  mode="--local-artifacts"
  local_artifact_dir="$2"
  local_release_sha="$4"
elif [[ $# -eq 6 && "$1" == "--local-artifacts" && "$3" == "--sha" &&
        "$5" == "--recover-degraded-baseline" ]]; then
  mode="--local-artifacts"
  local_artifact_dir="$2"
  local_release_sha="$4"
  recovery_baseline_sha="$6"
else
  usage
  exit 64
fi

repo="${HENUKIT_REPO:-jry21223/HENU-Kit-DEV}"
workflow="${HENUKIT_WORKFLOW:-deploy-henukit.yml}"
branch="${HENUKIT_BRANCH:-main}"
env_file="${HENUKIT_ENV_FILE:-}"
rollback_env_file="${HENUKIT_ROLLBACK_ENV_FILE:-$env_file}"
token_file="${GH_TOKEN_FILE:-/etc/henukit/github-actions-read.token}"
staging_root="${HENUKIT_STAGING_ROOT:-/opt/henukit-staging}"
release_root="${HENUKIT_RELEASE_ROOT:-/opt/henukit-releases}"
backup_root="${HENUKIT_BACKUP_ROOT:-/opt/henukit-backups}"
state_root="${HENUKIT_STATE_ROOT:-/var/lib/henukit-actions-watch}"
materials_root="${HENUKIT_MATERIALS_ROOT:-/opt/henukit-materials}"
# Empty in production, so a rollback writes to the real install destinations.
materials_runtime_prefix="${HENUKIT_MATERIALS_RUNTIME_PREFIX:-}"
poll_seconds="${HENUKIT_POLL_SECONDS:-60}"
active_release_attempts="${HENUKIT_ACTIVE_RELEASE_ATTEMPTS:-30}"
minimum_activation_free_mib="${HENUKIT_MIN_ACTIVATION_FREE_MIB:-4096}"
public_base_url="${HENUKIT_PUBLIC_BASE_URL:-https://henukit.cn}"
account_public_origin="https://henukit.cn"
postgres_container="${HENUKIT_POSTGRES_CONTAINER:-henukit-postgres-1}"
account_portfolio_container="${HENUKIT_ACCOUNT_PORTFOLIO_CONTAINER:-henukit-account-portfolio-1}"
platform_core_container="${HENUKIT_PLATFORM_CORE_CONTAINER:-henukit-platform-core-1}"
notice_container="${HENUKIT_NOTICE_CONTAINER:-henukit-notice-1}"
food_container="${HENUKIT_FOOD_CONTAINER:-henukit-food-1}"
library_container="${HENUKIT_LIBRARY_CONTAINER:-henukit-library-1}"
migration="${HENUKIT_PLATFORM_MIGRATIONS:-${HENUKIT_PLATFORM_MIGRATION:-}}"
required_platform_migrations=(
  000019_career_digest_mail.up.sql
  000020_mail_outbox_allow_bulk_priority.up.sql
)
migration_candidates=()
if [[ -n "$migration" ]]; then
  IFS=',' read -r -a migration_candidates <<<"$migration"
fi
migration_candidates+=("${required_platform_migrations[@]}")
sorted_migration_candidates=()
while IFS= read -r migration_name; do
  sorted_migration_candidates+=("$migration_name")
done < <(printf '%s\n' "${migration_candidates[@]}" | LC_ALL=C sort -u)
migration_candidates=("${sorted_migration_candidates[@]}")
migration="$(IFS=,; printf '%s' "${migration_candidates[*]}")"
account_operator_role="${HENUKIT_ACCOUNT_OPERATOR_ROLE_CODE:-}"
script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)"
image_inventory="${HENUKIT_IMAGE_INVENTORY:-$script_dir/henukit-release-images.sh}"
local_artifact_verifier="${HENUKIT_LOCAL_ARTIFACT_VERIFIER:-$script_dir/verify-henukit-local-release.sh}"
release_signers_file="${HENUKIT_RELEASE_SIGNERS_FILE:-/etc/henukit/release-signers}"
current_release_link="${HENUKIT_CURRENT_LINK:-/opt/henukit-current}"
compatibility_release_link="${HENUKIT_COMPAT_CURRENT_LINK:-/opt/henukit/current}"
source_deploy_lock="${HENUKIT_SOURCE_DEPLOY_LOCK:-/run/lock/henukit-deploy.lock}"
source_deploy_config="${HENUKIT_SOURCE_DEPLOY_CONFIG:-/etc/henukit-deploy/deploy.env}"
source_deploy_identity=""
notice_url_helper="${HENUKIT_NOTICE_URL_HELPER:-$script_dir/henukit-notice-url-transaction.py}"
[[ -z "$notice_url_plan" || -z "$recovery_baseline_sha" ]] ||
  die "Notice URL change cannot be combined with degraded-baseline recovery"

skip_optional_images_raw="${HENUKIT_SKIP_OPTIONAL_IMAGES:-}"
artifact_download_jobs="${HENUKIT_ARTIFACT_DOWNLOAD_JOBS:-4}"
artifact_download_retries="${HENUKIT_ARTIFACT_DOWNLOAD_RETRIES:-3}"
artifact_mirror_type="${HENUKIT_ARTIFACT_MIRROR_TYPE:-}"
artifact_mirror_endpoint="${HENUKIT_ARTIFACT_MIRROR_ENDPOINT:-}"
artifact_mirror_bucket="${HENUKIT_ARTIFACT_MIRROR_BUCKET:-}"
artifact_mirror_prefix="${HENUKIT_ARTIFACT_MIRROR_PREFIX:-henukit-releases}"
artifact_mirror_access_key_file="${HENUKIT_ARTIFACT_MIRROR_ACCESS_KEY_FILE:-/etc/henukit/artifact-mirror-oss.env}"
artifact_mirror_fallback="${HENUKIT_ARTIFACT_MIRROR_FALLBACK:-github}"
artifact_cache_dir="${HENUKIT_ARTIFACT_CACHE_DIR:-}"
artifact_reuse_staging_cache="${HENUKIT_ARTIFACT_REUSE_STAGING_CACHE:-1}"
artifact_delivery_mode="${HENUKIT_ARTIFACT_DELIVERY_MODE:-}"
acr_registry="${HENUKIT_ACR_REGISTRY:-}"
acr_namespace="${HENUKIT_ACR_NAMESPACE:-}"
acr_auth_file="${HENUKIT_ACR_AUTH_FILE:-/etc/henukit/acr-pull.env}"
image_pull_jobs="${HENUKIT_IMAGE_PULL_JOBS:-6}"
images=()
load_images=()
base_images=()
conditional_services=()
conditional_images=()
skippable_services=()
skippable_images=()
skipped_images=()
skipped_services=()
selected_images=()

[[ -n "$env_file" && -r "$env_file" ]] || die "HENUKIT_ENV_FILE must point to a readable production environment file"
[[ -n "$rollback_env_file" && -r "$rollback_env_file" && ! -L "$rollback_env_file" ]] ||
  die "HENUKIT_ROLLBACK_ENV_FILE must point to a readable, non-symlink environment file"
[[ -r "$token_file" && -f "$token_file" ]] || die "GH_TOKEN_FILE must point to a readable regular file"
[[ "$poll_seconds" =~ ^[1-9][0-9]*$ ]] || die "HENUKIT_POLL_SECONDS must be a positive integer"
[[ "$active_release_attempts" =~ ^[1-9][0-9]*$ ]] ||
  die "HENUKIT_ACTIVE_RELEASE_ATTEMPTS must be a positive integer"
[[ "$minimum_activation_free_mib" =~ ^[1-9][0-9]*$ ]] ||
  die "HENUKIT_MIN_ACTIVATION_FREE_MIB must be a positive integer"
((minimum_activation_free_mib >= 4096)) ||
  die "HENUKIT_MIN_ACTIVATION_FREE_MIB cannot lower the 4096 MiB production floor"
[[ "$artifact_download_jobs" =~ ^[1-9][0-9]*$ ]] && ((artifact_download_jobs >= 1 && artifact_download_jobs <= 16)) ||
  die "HENUKIT_ARTIFACT_DOWNLOAD_JOBS must be an integer between 1 and 16"
[[ "$artifact_download_retries" =~ ^[1-9][0-9]*$ ]] && ((artifact_download_retries >= 1 && artifact_download_retries <= 10)) ||
  die "HENUKIT_ARTIFACT_DOWNLOAD_RETRIES must be an integer between 1 and 10"
[[ "$artifact_reuse_staging_cache" == "0" || "$artifact_reuse_staging_cache" == "1" ]] ||
  die "HENUKIT_ARTIFACT_REUSE_STAGING_CACHE must be 0 or 1"
[[ -z "$artifact_delivery_mode" || "$artifact_delivery_mode" == "tar" ||
   "$artifact_delivery_mode" == "acr-digest" || "$artifact_delivery_mode" == "auto" ]] ||
  die "HENUKIT_ARTIFACT_DELIVERY_MODE must be empty, tar, acr-digest, or auto"
[[ "$image_pull_jobs" =~ ^[1-9][0-9]*$ ]] && ((image_pull_jobs >= 1 && image_pull_jobs <= 16)) ||
  die "HENUKIT_IMAGE_PULL_JOBS must be an integer between 1 and 16"
if [[ "$artifact_delivery_mode" == "acr-digest" || ( "$artifact_delivery_mode" == "auto" && ( -n "$acr_registry" || -n "$acr_namespace" ) ) ]]; then
  [[ "$acr_registry" =~ ^[a-z0-9][a-z0-9.-]*(:[0-9]{1,5})?$ ]] ||
    die "HENUKIT_ACR_REGISTRY must be a valid registry hostname when ACR digest delivery is enabled"
  [[ "$acr_namespace" =~ ^[a-z0-9][a-z0-9._-]{0,63}$ ]] ||
    die "HENUKIT_ACR_NAMESPACE must be a valid namespace when ACR digest delivery is enabled"
fi
[[ -z "$artifact_mirror_type" || "$artifact_mirror_type" == "none" || "$artifact_mirror_type" == "oss" ]] ||
  die "HENUKIT_ARTIFACT_MIRROR_TYPE must be empty, none, or oss"
[[ "$artifact_mirror_fallback" == "github" || "$artifact_mirror_fallback" == "never" ]] ||
  die "HENUKIT_ARTIFACT_MIRROR_FALLBACK must be github or never"
if [[ "$artifact_mirror_type" == "oss" ]]; then
  [[ "$artifact_mirror_bucket" =~ ^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$ ]] ||
    die "HENUKIT_ARTIFACT_MIRROR_BUCKET must be a valid OSS bucket name when HENUKIT_ARTIFACT_MIRROR_TYPE=oss"
  [[ -n "$artifact_mirror_endpoint" && "$artifact_mirror_endpoint" != *[[:space:]]* ]] ||
    die "HENUKIT_ARTIFACT_MIRROR_ENDPOINT is required when HENUKIT_ARTIFACT_MIRROR_TYPE=oss"
  if [[ "$artifact_mirror_endpoint" == http://* ]]; then
    if [[ ! "$artifact_mirror_endpoint" =~ ^http://(127\.0\.0\.1|localhost)(:[0-9]+)?/?$ ]]; then
      die "HENUKIT_ARTIFACT_MIRROR_ENDPOINT must use HTTPS for non-loopback hosts"
    fi
    [[ "$state_root" != "/var/lib/henukit-actions-watch" &&
       "$release_root" != "/opt/henukit-releases" ]] ||
      die "plaintext loopback HENUKIT_ARTIFACT_MIRROR_ENDPOINT cannot be combined with production roots"
  elif [[ "$artifact_mirror_endpoint" == *://* && "$artifact_mirror_endpoint" != https://* ]]; then
    die "HENUKIT_ARTIFACT_MIRROR_ENDPOINT must use HTTPS"
  fi
  artifact_mirror_prefix="${artifact_mirror_prefix#/}"
  artifact_mirror_prefix="${artifact_mirror_prefix%/}"
  [[ -n "$artifact_mirror_prefix" && "$artifact_mirror_prefix" =~ ^[A-Za-z0-9._/-]+$ &&
     "/$artifact_mirror_prefix/" != *"/../"* && "$artifact_mirror_prefix" != *"//"* ]] ||
    die "HENUKIT_ARTIFACT_MIRROR_PREFIX contains invalid path segments"
fi
# A wrong materials root does not fail loudly -- it makes the rollback restore
# find no record and quietly do nothing -- so it is refused alongside the
# production roots exactly like the runtime prefix it is paired with.
for materials_knob in HENUKIT_MATERIALS_ROOT:"${HENUKIT_MATERIALS_ROOT:-}" \
                      HENUKIT_MATERIALS_RUNTIME_PREFIX:"$materials_runtime_prefix"; do
  materials_knob_name="${materials_knob%%:*}"
  materials_knob_value="${materials_knob#*:}"
  [[ -n "$materials_knob_value" ]] || continue
  # Spelling out the production default is documentation, not a test setup. Only
  # the root has a production default to spell out; a prefix pointed there is a
  # test override aimed at production, which is the thing this loop refuses.
  [[ "$materials_knob_name" != "HENUKIT_MATERIALS_ROOT" ||
     "$materials_knob_value" != "/opt/henukit-materials" ]] || continue
  [[ "$materials_knob_value" == /* ]] ||
    die "$materials_knob_name must use an absolute path: $materials_knob_value"
  [[ "$state_root" != "/var/lib/henukit-actions-watch" &&
     "$release_root" != "/opt/henukit-releases" ]] ||
    die "$materials_knob_name cannot be combined with the production roots"
done
[[ "$repo" =~ ^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$ ]] || die "HENUKIT_REPO must be an owner/name pair"
[[ "$branch" =~ ^[A-Za-z0-9_.-]+$ ]] || die "HENUKIT_BRANCH contains unsupported characters"
[[ "$account_operator_role" =~ ^[a-z0-9][a-z0-9-]{0,63}$ ]] ||
  die "HENUKIT_ACCOUNT_OPERATOR_ROLE_CODE must name an explicit role using lowercase letters, digits, or hyphens"
command -v gh >/dev/null 2>&1 || die "gh CLI is required"
command -v cmp >/dev/null 2>&1 || die "cmp is required"
command -v docker >/dev/null 2>&1 || die "docker is required"
command -v df >/dev/null 2>&1 || die "df is required"
command -v flock >/dev/null 2>&1 || die "flock is required"
command -v jq >/dev/null 2>&1 || die "jq is required"
command -v sha256sum >/dev/null 2>&1 || die "sha256sum is required"
command -v systemctl >/dev/null 2>&1 || die "systemctl is required"
command -v tar >/dev/null 2>&1 || die "tar is required"
command -v python3 >/dev/null 2>&1 || die "python3 is required for durable active-alias transactions"

file_mode() {
  stat -c '%a' "$1" 2>/dev/null || stat -f '%Lp' "$1"
}

file_owner() {
  stat -c '%u' "$1" 2>/dev/null || stat -f '%u' "$1"
}

trusted_root_parent_chain() {
  local path="$1"
  local label="$2"
  local directory mode owner
  directory="$(dirname "$path")"
  while [[ "$directory" != "/" ]]; do
    [[ -d "$directory" && ! -L "$directory" ]] ||
      die "$label parent must be a real directory: $directory"
    mode="$(file_mode "$directory")"
    owner="$(file_owner "$directory")"
    [[ "$mode" =~ ^[0-7]{3,4}$ ]] || die "could not determine $label parent mode: $directory"
    [[ "$owner" == "0" ]] || die "$label parent must be owned by root: $directory"
    (( (8#$mode & 8#022) == 0 )) ||
      die "$label parent must not be group- or world-writable: $directory"
    directory="$(dirname "$directory")"
  done
}

trusted_root_file() {
  local file="$1"
  local label="$2"
  local mode owner
  [[ "$file" == /* ]] || die "$label must use an absolute path: $file"
  [[ -f "$file" && ! -L "$file" ]] ||
    die "$label must be a regular non-symlink file: $file"
  mode="$(file_mode "$file")"
  owner="$(file_owner "$file")"
  [[ "$mode" =~ ^[0-7]{3,4}$ ]] || die "could not determine $label mode: $file"
  [[ "$owner" == "0" ]] || die "$label must be owned by root: $file"
  (( (8#$mode & 8#022) == 0 )) || die "$label must not be group- or world-writable: $file"

  trusted_root_parent_chain "$file" "$label"
}

trusted_helper() {
  local file="$1"
  trusted_root_file "$file" "trusted helper"
  [[ -x "$file" ]] ||
    die "trusted helper must be executable: $file"
}

trusted_helper "$image_inventory"
"$image_inventory" --check
while IFS= read -r image; do
  [[ "$image" =~ ^henukit-[a-z0-9][a-z0-9-]*$ ]] || die "image inventory emitted an invalid artifact image"
  images+=("$image")
done < <("$image_inventory" --artifact-images)
while IFS= read -r image; do
  [[ "$image" =~ ^henukit-[a-z0-9][a-z0-9-]*$ ]] || die "image inventory emitted an invalid load image"
  load_images+=("$image")
done < <("$image_inventory" --load-images)
while IFS= read -r image; do
  [[ "$image" =~ ^henukit-[a-z0-9][a-z0-9-]*$ ]] || die "image inventory emitted an invalid baseline image"
  base_images+=("$image")
done < <("$image_inventory" --baseline-images)
while IFS=$'\t' read -r service image; do
  [[ "$service" =~ ^[a-z0-9][a-z0-9-]*$ && "$image" =~ ^henukit-[a-z0-9][a-z0-9-]*$ ]] ||
    die "image inventory emitted an invalid conditional service record"
  conditional_services+=("$service")
  conditional_images+=("$image")
done < <("$image_inventory" --conditional-services)
[[ "${#images[@]}" -gt 0 && "${#load_images[@]}" -gt 0 && "${#base_images[@]}" -gt 0 ]] ||
  die "image inventory is incomplete"

image_is_skipped() {
  local needle="$1"
  local item
  if ((${#skipped_images[@]} == 0)); then
    return 1
  fi
  for item in "${skipped_images[@]}"; do
    if [[ "$item" == "$needle" ]]; then
      return 0
    fi
  done
  return 1
}

if [[ -n "$skip_optional_images_raw" ]]; then
  [[ "$skip_optional_images_raw" =~ ^henukit-[a-z0-9][a-z0-9-]*(,henukit-[a-z0-9][a-z0-9-]*)*$ ]] ||
    die "HENUKIT_SKIP_OPTIONAL_IMAGES must be a comma-separated list of valid henukit-* image names"
  skippable_output="$("$image_inventory" --skippable-services)" ||
    die "trusted image inventory does not support --skippable-services"
  while IFS=$'\t' read -r service image; do
    [[ -n "${service:-}" || -n "${image:-}" ]] || continue
    [[ "$service" =~ ^[a-z0-9][a-z0-9-]*$ && "$image" =~ ^henukit-[a-z0-9][a-z0-9-]*$ ]] ||
      die "image inventory emitted an invalid skippable service record"
    skippable_services+=("$service")
    skippable_images+=("$image")
  done <<<"$skippable_output"
  [[ "${#skippable_images[@]}" -gt 0 ]] ||
    die "image inventory declares no skippable optional images"
  IFS=',' read -r -a requested_skips <<<"$skip_optional_images_raw"
  for candidate in "${requested_skips[@]}"; do
    if image_is_skipped "$candidate"; then
      die "HENUKIT_SKIP_OPTIONAL_IMAGES contains duplicate image: $candidate"
    fi
    matched_service=""
    for ((index = 0; index < ${#skippable_images[@]}; index++)); do
      if [[ "${skippable_images[$index]}" == "$candidate" ]]; then
        matched_service="${skippable_services[$index]}"
        break
      fi
    done
    [[ -n "$matched_service" ]] ||
      die "cannot skip non-optional or unknown image: $candidate"
    skipped_images+=("$candidate")
    skipped_services+=("$matched_service")
  done
fi
for image in "${images[@]}"; do
  if ! image_is_skipped "$image"; then
    selected_images+=("$image")
  fi
done
[[ "${#selected_images[@]}" -gt 0 ]] ||
  die "at least one release image must remain selected"
if [[ -n "$env_target_release_sha" ]]; then
  [[ "$env_target_release_sha" =~ ^[0-9a-f]{40}$ ]] ||
    die "HENUKIT_TARGET_RELEASE_SHA must be a full lowercase Git SHA"
  if [[ "$mode" == "--watch" ]]; then
    die "HENUKIT_TARGET_RELEASE_SHA cannot be used with --watch"
  fi
  if [[ "$mode" == "--notice-url" ]]; then
    die "HENUKIT_TARGET_RELEASE_SHA cannot be used with --notice-url"
  fi
fi
if [[ -n "$cli_target_release_sha" ]]; then
  [[ "$cli_target_release_sha" =~ ^[0-9a-f]{40}$ ]] ||
    die "--sha must be a full lowercase Git SHA"
  if [[ -n "$env_target_release_sha" && "$env_target_release_sha" != "$cli_target_release_sha" ]]; then
    die "--sha conflicts with HENUKIT_TARGET_RELEASE_SHA"
  fi
  target_release_sha="$cli_target_release_sha"
elif [[ "$mode" == "--once" && -n "$env_target_release_sha" ]]; then
  target_release_sha="$env_target_release_sha"
fi
if [[ -n "$recovery_baseline_sha" ]]; then
  [[ "$recovery_baseline_sha" =~ ^[0-9a-f]{40}$ ]] ||
    die "--recover-degraded-baseline must be a full lowercase Git SHA"
  [[ "$branch" == "main" ]] || die "degraded-baseline recovery may only activate main"
  if [[ -n "$target_release_sha" ]]; then
    [[ "$recovery_baseline_sha" != "$target_release_sha" ]] ||
      die "recovery baseline and candidate SHA must differ"
  fi
fi
if [[ "$mode" == "--local-artifacts" ]]; then
  [[ "$local_release_sha" =~ ^[0-9a-f]{40}$ ]] || die "--sha must be a full lowercase Git SHA"
  if [[ -n "$env_target_release_sha" && "$env_target_release_sha" != "$local_release_sha" ]]; then
    die "HENUKIT_TARGET_RELEASE_SHA conflicts with --sha"
  fi
  if [[ -n "$recovery_baseline_sha" ]]; then
    [[ "$recovery_baseline_sha" != "$local_release_sha" ]] ||
      die "recovery baseline and candidate SHA must differ"
  fi
  [[ "$branch" == "main" ]] || die "local artifacts may only be activated from main"
  [[ -d "$local_artifact_dir" && ! -L "$local_artifact_dir" ]] ||
    die "--local-artifacts must name a non-symlink directory"
  trusted_helper "$local_artifact_verifier"
  trusted_root_file "$release_signers_file" "HENUKIT_RELEASE_SIGNERS_FILE"
  [[ -r "$release_signers_file" ]] || die "HENUKIT_RELEASE_SIGNERS_FILE must be readable"
fi

environment_value() {
  local key="$1"
  local count value
  count="$(grep -Ec "^[[:space:]]*${key}[[:space:]]*=" "$env_file" || true)"
  [[ "$count" -le 1 ]] || die "$key is assigned more than once in HENUKIT_ENV_FILE"
  if [[ "$count" -eq 0 ]]; then
    return 0
  fi
  value="$(grep -E "^[[:space:]]*${key}[[:space:]]*=" "$env_file")"
  value="${value#*=}"
  value="${value#"${value%%[![:space:]]*}"}"
  value="${value%"${value##*[![:space:]]}"}"
  if [[ "$value" == \"*\" && "$value" == *\" ]]; then
    value="${value:1:${#value}-2}"
  elif [[ "$value" == \'*\' && "$value" == *\' ]]; then
    value="${value:1:${#value}-2}"
  fi
  printf '%s' "$value"
}

verify_production_data_boundary() {
  local portal_api_mode portal_allow_mock easypay_enabled easypay_pid easypay_key
  local easypay_base_url easypay_notify_url easypay_return_url
  local career_ai_base career_ai_key career_ai_model career_ai_insecure career_suify_ai_insecure career_digest_secret
  local career_digest_client career_digest_key normalized_secret normalized_ai
  local getwork_token normalized_getwork_token getwork_enabled
  portal_api_mode="$(environment_value PORTAL_API_MODE)"
  portal_allow_mock="$(environment_value NEXT_PUBLIC_PORTAL_ALLOW_MOCK)"
  [[ "$portal_api_mode" == "live" ]] ||
    die "PORTAL_API_MODE must be explicitly live before production deployment"
  [[ -z "$portal_allow_mock" || "$portal_allow_mock" == "0" ]] ||
    die "NEXT_PUBLIC_PORTAL_ALLOW_MOCK must be 0 or absent before production deployment"
  easypay_enabled="$(environment_value ACCOUNT_PORTFOLIO_EASYPAY_ENABLED)"
  easypay_pid="$(environment_value ACCOUNT_PORTFOLIO_EASYPAY_PID)"
  easypay_key="$(environment_value ACCOUNT_PORTFOLIO_EASYPAY_KEY)"
  easypay_base_url="$(environment_value ACCOUNT_PORTFOLIO_EASYPAY_BASE_URL)"
  easypay_notify_url="$(environment_value ACCOUNT_PORTFOLIO_EASYPAY_NOTIFY_URL)"
  easypay_return_url="$(environment_value ACCOUNT_PORTFOLIO_EASYPAY_RETURN_URL)"
  [[ "$easypay_enabled" == "1" ]] || die "ACCOUNT_PORTFOLIO_EASYPAY_ENABLED must be 1 for the Account payment release"
  [[ "$easypay_pid" =~ ^[A-Za-z0-9_-]{1,64}$ ]] || die "ACCOUNT_PORTFOLIO_EASYPAY_PID is missing or invalid"
  [[ ${#easypay_key} -ge 16 && "$easypay_key" != *[[:space:]]* ]] || die "ACCOUNT_PORTFOLIO_EASYPAY_KEY is missing or invalid"
  [[ ! "$easypay_key" =~ (replace|example|changeme|test-secret) ]] || die "ACCOUNT_PORTFOLIO_EASYPAY_KEY is a deployment placeholder"
  [[ "$easypay_base_url" == "https://metaview.top/epay" ]] || die "ACCOUNT_PORTFOLIO_EASYPAY_BASE_URL must use the production MetaView EasyPay gateway"
  [[ "$easypay_notify_url" == "https://henukit.cn/api/v1/payment-providers/easypay/notifications" ]] || die "ACCOUNT_PORTFOLIO_EASYPAY_NOTIFY_URL must use the exact public callback ingress"
  [[ "$easypay_return_url" == "https://henukit.cn/account/membership" ]] || die "ACCOUNT_PORTFOLIO_EASYPAY_RETURN_URL must use the public membership route"
  career_ai_base="$(environment_value CAREER_AI_BASE_URL)"
  career_ai_key="$(environment_value CAREER_AI_API_KEY)"
  career_ai_model="$(environment_value CAREER_AI_MODEL)"
  career_ai_insecure="$(environment_value CAREER_ALLOW_INSECURE_AI_HTTP)"
  career_suify_ai_insecure="$(environment_value CAREER_SUIFY_ALLOW_INSECURE_AI_HTTP)"
  career_digest_client="$(environment_value PLATFORM_CORE_CAREER_DIGEST_CLIENT_ID)"
  career_digest_key="$(environment_value PLATFORM_CORE_CAREER_DIGEST_KEY_ID)"
  career_digest_secret="$(environment_value PLATFORM_CORE_CAREER_DIGEST_SECRET)"
  getwork_token="$(environment_value GETWORK_MCP_ACCESS_TOKEN)"
  getwork_enabled="$(environment_value CAREER_GETWORK_ENABLED)"
  [[ "$getwork_enabled" == 0 || "$getwork_enabled" == 1 ]] ||
    die "CAREER_GETWORK_ENABLED must explicitly be 0 (disabled) or 1 (enabled)"
  if [[ "$career_ai_base" == "http://125.46.96.207:30000/v1" ]]; then
    [[ "$career_ai_insecure" == "1" ]] || die "the approved plaintext Career LLM requires CAREER_ALLOW_INSECURE_AI_HTTP=1"
    [[ -z "$career_suify_ai_insecure" || "$career_suify_ai_insecure" == "0" || "$career_suify_ai_insecure" == "1" ]] ||
      die "CAREER_SUIFY_ALLOW_INSECURE_AI_HTTP must be 0 or 1"
  else
    [[ "$career_ai_base" == https://* || "$career_ai_base" == http://127.0.0.1* || "$career_ai_base" == http://localhost* ]] ||
      die "CAREER_AI_BASE_URL must use HTTPS, loopback, or the exact approved HTTP endpoint"
    [[ -z "$career_ai_insecure" || "$career_ai_insecure" == "0" ]] ||
      die "CAREER_ALLOW_INSECURE_AI_HTTP=1 is valid only for the exact approved HTTP endpoint"
    [[ -z "$career_suify_ai_insecure" || "$career_suify_ai_insecure" == "0" ]] ||
      die "CAREER_SUIFY_ALLOW_INSECURE_AI_HTTP=1 is valid only for the exact approved HTTP endpoint"
  fi
  [[ ${#career_ai_key} -ge 16 && "$career_ai_key" != *[[:space:]]* && -n "$career_ai_model" ]] ||
    die "Career extraction LLM credentials are missing or invalid"
  normalized_ai="$(printf '%s\n%s\n%s' "$career_ai_base" "$career_ai_key" "$career_ai_model" | tr '[:upper:]' '[:lower:]')"
  [[ ! "$normalized_ai" =~ (replace|example|change-me|changeme|test-secret|test-only) ]] ||
    die "Career extraction LLM configuration contains a deployment placeholder"
  [[ -n "$career_digest_client" && -n "$career_digest_key" && ${#career_digest_secret} -ge 32 && "$career_digest_secret" != *[[:space:]]* ]] ||
    die "Career digest credentials are missing or invalid"
  normalized_secret="$(printf '%s' "$career_digest_secret" | tr '[:upper:]' '[:lower:]')"
  [[ "$normalized_secret" != "local-career-digest-secret-32bytes-only!" ]] ||
    die "Career digest secret contains a deployment placeholder"
  [[ ! "$normalized_secret" =~ (replace|example|change-me|changeme|test-secret|for-test|test-only) ]] ||
    die "Career digest secret contains a deployment placeholder"
  [[ "$getwork_enabled" != 0 ]] || return 0
  [[ ${#getwork_token} -ge 32 && "$getwork_token" != *[[:space:]]* ]] ||
    die "getWork MCP access token is missing or invalid"
  normalized_getwork_token="$(printf '%s' "$getwork_token" | tr '[:upper:]' '[:lower:]')"
  [[ ! "$normalized_getwork_token" =~ (replace|example|change-me|changeme|test-secret|for-test|test-only) ]] ||
    die "getWork MCP access token contains a deployment placeholder"
}

verify_account_boundary_manifest() {
  local release_dir="$1"
  local release_sha="$2"
  local manifest="$release_dir/release-gates/account-production-boundary.env"
  local expected actual
  [[ -f "$manifest" && -r "$manifest" && ! -L "$manifest" ]] ||
    die "Account production-boundary manifest is missing"
  expected="$(printf '%s\n' \
    "release_sha=$release_sha" \
    "status=pass" \
    "account_console_mock_sources=absent" \
    "account_transitive_mock_sources=absent" \
    "account_payment_provider=easypay_or_disabled" \
    "portal_require_gateway=1" \
    "portal_allow_mock=0" \
    "portal_api_default_mode=live")"
  actual="$(tr -d '\r' < "$manifest")"
  [[ "$actual" == "$expected" ]] ||
    die "Account production-boundary manifest did not pass for release $release_sha"
}

verify_production_data_boundary

token_mode="$(file_mode "$token_file")"
token_owner="$(file_owner "$token_file")"
[[ "$token_mode" == "600" || "$token_mode" == "400" ]] || die "GitHub token file mode must be 0600 or 0400"
[[ "$token_owner" == "$(id -u)" ]] || die "GitHub token file must be owned by the watcher user"
GH_TOKEN="$(tr -d '\r\n' < "$token_file")"
[[ -n "$GH_TOKEN" ]] || die "GitHub token file is empty"
export GH_TOKEN

if [[ "$artifact_mirror_type" == "oss" ]]; then
  [[ "$artifact_mirror_access_key_file" == /* ]] ||
    die "HENUKIT_ARTIFACT_MIRROR_ACCESS_KEY_FILE must use an absolute path"
  [[ -f "$artifact_mirror_access_key_file" && -r "$artifact_mirror_access_key_file" &&
     ! -L "$artifact_mirror_access_key_file" ]] ||
    die "HENUKIT_ARTIFACT_MIRROR_ACCESS_KEY_FILE must point to a readable regular non-symlink file"
  mirror_key_mode="$(file_mode "$artifact_mirror_access_key_file")"
  mirror_key_owner="$(file_owner "$artifact_mirror_access_key_file")"
  [[ "$mirror_key_mode" == "400" || "$mirror_key_mode" == "600" ]] ||
    die "OSS mirror access key file mode must be 0400 or 0600"
  [[ "$mirror_key_owner" == "$(id -u)" ]] ||
    die "OSS mirror access key file must be owned by the watcher user"
fi
if [[ "$artifact_delivery_mode" == "acr-digest" || ( "$artifact_delivery_mode" == "auto" && -n "$acr_registry" ) ]]; then
  [[ "$acr_auth_file" == /* ]] ||
    die "HENUKIT_ACR_AUTH_FILE must use an absolute path"
  [[ -f "$acr_auth_file" && -r "$acr_auth_file" && ! -L "$acr_auth_file" ]] ||
    die "HENUKIT_ACR_AUTH_FILE must point to a readable regular non-symlink file"
  acr_auth_mode="$(file_mode "$acr_auth_file")"
  acr_auth_owner="$(file_owner "$acr_auth_file")"
  [[ "$acr_auth_mode" == "400" || "$acr_auth_mode" == "600" ]] ||
    die "HENUKIT_ACR_AUTH_FILE mode must be 0400 or 0600"
  [[ "$acr_auth_owner" == "$(id -u)" ]] ||
    die "HENUKIT_ACR_AUTH_FILE must be owned by the watcher user"
fi
if [[ -n "$artifact_cache_dir" ]]; then
  [[ "$artifact_cache_dir" == /* ]] ||
    die "HENUKIT_ARTIFACT_CACHE_DIR must use an absolute path"
  [[ -d "$artifact_cache_dir" && -r "$artifact_cache_dir" && ! -L "$artifact_cache_dir" ]] ||
    die "HENUKIT_ARTIFACT_CACHE_DIR must point to a readable regular non-symlink directory"
  cache_dir_mode="$(file_mode "$artifact_cache_dir")"
  [[ "$cache_dir_mode" =~ ^[0-7]{3,4}$ ]] ||
    die "could not determine HENUKIT_ARTIFACT_CACHE_DIR mode"
  (( (8#$cache_dir_mode & 8#022) == 0 )) ||
    die "HENUKIT_ARTIFACT_CACHE_DIR must not be group- or world-writable"
fi

install -d -m 0700 \
  "$staging_root" "$release_root" "$backup_root" "$state_root" \
  "$state_root/approvals" "$state_root/approvals/consumed" "$state_root/prepared" \
  "$state_root/degraded-recoveries" \
  "$state_root/rollback-contracts/pending" "$state_root/rollback-contracts/completed"
scratch_dirs=()
restore_database=""
restore_account_database=""
watcher_instance_file="$state_root/watcher.instance"
watcher_instance_owned=0
exec 9>"$state_root/watcher.lock"
flock -n 9 || die "another watcher process holds $state_root/watcher.lock"
cleanup() {
  local scratch
  if [[ "$restore_database" =~ ^henukit_verify_[0-9a-f]{8}_[0-9]+$ ]]; then
    docker exec "$postgres_container" sh -ceu \
      'dropdb --if-exists -U "$POSTGRES_USER" "$1"' sh "$restore_database" \
      >/dev/null 2>&1 || true
  fi
  if [[ "$restore_account_database" =~ ^henukit_account_verify_[0-9a-f]{8}_[0-9]+$ ]]; then
    docker exec "$postgres_container" sh -ceu \
      'dropdb --if-exists -U "$POSTGRES_USER" "$1"' sh "$restore_account_database" \
      >/dev/null 2>&1 || true
  fi
  for scratch in "${scratch_dirs[@]-}"; do
    if [[ "$scratch" == "$staging_root/."*.incoming.* ||
          "$scratch" == "$release_root/."*.incoming.* ]]; then
      rm -rf -- "$scratch"
    fi
  done
  if [[ "$watcher_instance_owned" == "1" && -f "$watcher_instance_file" &&
        "$(tr -d '\r\n' < "$watcher_instance_file")" == "$$" ]]; then
    rm -f -- "$watcher_instance_file"
  fi
}
trap cleanup EXIT

expected_name() {
  local candidate="$1"
  local release_sha="$2"
  local signature_policy="${3:-unsigned}"
  local image
  local -a expected_images=()
  if [[ "$signature_policy" == "signed" ]]; then
    expected_images=("${images[@]}")
  else
    expected_images=("${selected_images[@]}")
  fi
  for image in "${expected_images[@]}"; do
    if [[ "$candidate" == "${image}-${release_sha}.docker.tar.gz" ||
          "$candidate" == "${image}-${release_sha}.docker.tar.gz.sha256" ]]; then
      return 0
    fi
  done
  if [[ "$candidate" == "henukit-runtime-${release_sha}.tar.gz" ||
        "$candidate" == "henukit-runtime-${release_sha}.tar.gz.sha256" ]]; then
    return 0
  fi
  if [[ "$signature_policy" == "unsigned" &&
        "$candidate" == "oauth-continuation-${release_sha}.env" ]]; then
    return 0
  fi
  [[ "$signature_policy" == "signed" &&
     ( "$candidate" == "henukit-release-${release_sha}.manifest" ||
       "$candidate" == "henukit-release-${release_sha}.manifest.sig" ) ]]
}

is_getwork_provenance_file() {
  local candidate="$1"
  local release_sha="$2"
  [[ "$candidate" == "henukit-getwork-actions-${release_sha}.manifest" ||
     "$candidate" == "henukit-getwork-actions-${release_sha}.attestation.json" ]]
}

is_release_checksums_file() {
  local candidate="$1"
  local release_sha="$2"
  [[ "$candidate" == "henukit-release-checksums-${release_sha}.sha256" ]]
}

is_release_digest_manifest_file() {
  local candidate="$1"
  local release_sha="$2"
  [[ "$candidate" == "henukit-release-digest-manifest-${release_sha}.json" ]]
}

validate_trusted_digest_manifest() {
  local manifest_file="$1"
  local release_sha="$2"
  local expected_runtime_digest="$3"
  [[ -f "$manifest_file" && -r "$manifest_file" && -s "$manifest_file" && ! -L "$manifest_file" ]] || return 1
  python3 -I - \
    "$manifest_file" "$release_sha" "$expected_runtime_digest" \
    "$acr_registry" "$acr_namespace" "${selected_images[@]}" <<'PY'
import json, re, sys

manifest_path, release_sha, expected_runtime_sha, expected_registry, expected_namespace = sys.argv[1:6]
selected_images = sys.argv[6:]
sha40 = re.compile(r"^[0-9a-f]{40}$")
sha64 = re.compile(r"^[0-9a-f]{64}$")
digest_re = re.compile(r"^sha256:[0-9a-f]{64}$")
reg_re = re.compile(r"^[a-z0-9][a-z0-9.-]*(?::[0-9]{1,5})?$")
ns_re = re.compile(r"^[a-z0-9][a-z0-9._-]{0,63}$")

try:
    with open(manifest_path, "r", encoding="utf-8") as fh:
        data = json.load(fh)
    assert isinstance(data, dict)
    assert data.get("schema_version") == "henukit-release-digest-manifest-v1"
    assert data.get("release_sha") == release_sha
    reg = data.get("registry", "")
    ns = data.get("namespace", "")
    assert isinstance(reg, str) and reg_re.fullmatch(reg)
    assert isinstance(ns, str) and ns_re.fullmatch(ns)
    if expected_registry:
        assert reg == expected_registry
    if expected_namespace:
        assert ns == expected_namespace
    runtime = data.get("runtime")
    assert isinstance(runtime, dict)
    assert runtime.get("archive") == f"henukit-runtime-{release_sha}.tar.gz"
    assert runtime.get("sha256") == expected_runtime_sha and sha64.fullmatch(expected_runtime_sha)
    services = data.get("services")
    assert isinstance(services, dict) and len(services) > 0
    by_image = {}
    for svc_name, entry in services.items():
        assert isinstance(entry, dict)
        img = entry.get("image", "")
        dg = entry.get("digest", "")
        ref = entry.get("image_ref", "")
        built = entry.get("built_sha", "")
        src_hash = entry.get("source_hash", "")
        assert isinstance(img, str) and img.startswith("henukit-")
        assert isinstance(dg, str) and digest_re.fullmatch(dg)
        assert ref == f"{reg}/{ns}/{img}@{dg}"
        assert isinstance(built, str) and sha40.fullmatch(built)
        assert isinstance(src_hash, str) and sha64.fullmatch(src_hash)
        assert img not in by_image
        by_image[img] = entry
    for img in selected_images:
        assert img in by_image
except Exception:
    sys.exit(1)
PY
}

render_digest_artifact_inventory() {
  local artifact_dir="$1"
  local release_sha="$2"
  local manifest_file="$artifact_dir/henukit-release-digest-manifest-${release_sha}.json"
  local image digest image_ref archive runtime_digest
  printf 'format=henukit-artifact-inventory-v2-digest\n'
  printf 'release_sha=%s\n' "$release_sha"
  for image in "${images[@]}"; do
    if image_is_skipped "$image"; then
      printf 'image\t%s\tskipped (not enabled on target host)\t-\t-\n' "$image"
    else
      image_ref="$(jq -r --arg img "$image" 'first(.services[] | select(.image == $img) | .image_ref) // empty' "$manifest_file")"
      digest="$(jq -r --arg img "$image" 'first(.services[] | select(.image == $img) | .digest) // empty' "$manifest_file")"
      [[ -n "$image_ref" && "$digest" =~ ^sha256:[0-9a-f]{64}$ ]] || return 1
      printf 'image\t%s\tdigest\t%s\t%s\n' "$image" "$image_ref" "$digest"
    fi
  done
  archive="henukit-runtime-${release_sha}.tar.gz"
  runtime_digest="$(checksum_file_digest "$artifact_dir" "$archive")" || return 1
  printf 'runtime\thenukit-runtime\tincluded\t%s\t%s\n' "$archive" "$runtime_digest"
}

verify_digest_artifact_dir() {
  local artifact_dir="$1"
  local release_sha="$2"
  local file base directory runtime_archive runtime_digest manifest_file inventory_file expected

  [[ -s "$artifact_dir/RELEASE_SHA" ]] || die "digest artifact set has no RELEASE_SHA marker"
  while IFS= read -r -d '' file; do
    die "digest artifact set contains symbolic link $(basename "$file")"
  done < <(find "$artifact_dir" -type l -print0)
  while IFS= read -r -d '' directory; do
    die "digest artifact set contains unexpected directory $(basename "$directory")"
  done < <(find "$artifact_dir" -mindepth 1 -type d -print0)
  while IFS= read -r -d '' file; do
    base="$(basename "$file")"
    if [[ "$base" == "RELEASE_SHA" ]]; then
      [[ "$(tr -d '[:space:]' < "$file")" == "$release_sha" ]] ||
        die "digest artifact cache RELEASE_SHA does not match"
    elif [[ "$base" == "ARTIFACT_INVENTORY" ]]; then
      [[ -f "$file" && -r "$file" && ! -L "$file" ]] ||
        die "ARTIFACT_INVENTORY must be a readable regular non-symlink file"
    elif [[ "$base" == "henukit-runtime-${release_sha}.tar.gz" ||
            "$base" == "henukit-runtime-${release_sha}.tar.gz.sha256" ||
            "$base" == "oauth-continuation-${release_sha}.env" ||
            "$base" == "henukit-release-digest-manifest-${release_sha}.json" ]]; then
      :
    else
      die "unexpected digest artifact file $base"
    fi
  done < <(find "$artifact_dir" -type f -print0)

  runtime_archive="henukit-runtime-${release_sha}.tar.gz"
  manifest_file="$artifact_dir/henukit-release-digest-manifest-${release_sha}.json"
  [[ -s "$artifact_dir/$runtime_archive" && -s "$artifact_dir/${runtime_archive}.sha256" ]] ||
    die "digest artifact set is missing $runtime_archive"
  [[ -s "$manifest_file" ]] ||
    die "digest artifact set is missing henukit-release-digest-manifest-${release_sha}.json"
  (cd "$artifact_dir" && sha256sum -c "${runtime_archive}.sha256") >&2 ||
    die "digest artifact runtime checksum verification failed"
  runtime_digest="$(checksum_file_digest "$artifact_dir" "$runtime_archive")" ||
    die "could not read digest artifact runtime checksum"
  validate_trusted_digest_manifest "$manifest_file" "$release_sha" "$runtime_digest" ||
    die "GitHub-trusted release digest manifest failed validation"

  inventory_file="$artifact_dir/ARTIFACT_INVENTORY"
  [[ -f "$inventory_file" && -r "$inventory_file" && ! -L "$inventory_file" ]] ||
    die "digest artifact set is missing ARTIFACT_INVENTORY"
  expected="$(render_digest_artifact_inventory "$artifact_dir" "$release_sha")" ||
    die "could not compute expected digest artifact inventory"
  printf '%s\n' "$expected" | cmp -s - "$inventory_file" ||
    die "ARTIFACT_INVENTORY does not match the verified digest artifact set"
}

render_digest_compose_override() {
  local release_dir="$1"
  local manifest_file="$2"
  local compose_file="$release_dir/docker-compose.henukit.release.yml"
  local target="$release_dir/docker-compose.henukit.digests.yml"
  local incoming="$release_dir/.docker-compose.henukit.digests.yml.$$"
  python3 -I - "$compose_file" "$manifest_file" "$incoming" <<'PY'
import json, re, sys

compose_path, manifest_path, out_path = sys.argv[1:4]
with open(compose_path, "r", encoding="utf-8") as fh:
    compose_text = fh.read()
with open(manifest_path, "r", encoding="utf-8") as fh:
    manifest = json.load(fh)

present_services = set(re.findall(r"^  ([a-z0-9][a-z0-9-]*):\s*$", compose_text, flags=re.M))
services = manifest.get("services", {})
lines = ["services:"]
for svc_name in sorted(services.keys()):
    if svc_name in present_services:
        ref = services[svc_name]["image_ref"]
        lines.append(f"  {svc_name}:")
        lines.append(f"    image: {ref}")
        lines.append("    pull_policy: never")
if "getwork-mcp-relay" in present_services and "career-opportunities" in services:
    ref = services["career-opportunities"]["image_ref"]
    lines.append("  getwork-mcp-relay:")
    lines.append(f"    image: {ref}")
    lines.append("    pull_policy: never")

with open(out_path, "w", encoding="utf-8") as out:
    out.write("\n".join(lines) + "\n")
PY
  chmod 0400 "$incoming"
  if [[ -f "$target" ]]; then
    cmp -s "$incoming" "$target" || {
      rm -f -- "$incoming"
      die "existing release digest Compose override disagrees with verified digest manifest"
    }
    rm -f -- "$incoming"
  else
    mv "$incoming" "$target"
  fi
}

pull_and_verify_acr_images() {
  local manifest_file="$1"
  local release_sha="$2"
  local -a active_load_images=()
  local image
  for image in "${load_images[@]}"; do
    if image_is_skipped "$image"; then
      log "pulling ${image} (${release_sha}): skipped (not enabled on target host)"
      continue
    fi
    active_load_images+=("$image")
  done

  python3 -I - \
    "$manifest_file" "$acr_auth_file" "$image_pull_jobs" "$artifact_download_retries" \
    "${active_load_images[@]}" <<'PY'
import concurrent.futures
import json
import re
import subprocess
import sys

manifest_path = sys.argv[1]
auth_file = sys.argv[2]
jobs = int(sys.argv[3])
retries = int(sys.argv[4])
target_images = sys.argv[5:]

digest_re = re.compile(r"^sha256:[0-9a-f]{64}$")

with open(manifest_path, "r", encoding="utf-8") as fh:
    manifest = json.load(fh)

registry = manifest["registry"]
namespace = manifest["namespace"]
by_image = {entry["image"]: entry for entry in manifest["services"].values()}

def inspect_local_image(ref):
    proc = subprocess.run(
        [
            "docker", "image", "inspect", ref,
            "--format", "{{.Os}}/{{.Architecture}}\n{{range .RepoDigests}}{{println .}}{{end}}",
        ],
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        text=True,
    )
    if proc.returncode != 0:
        return None, []
    lines = [line.strip() for line in proc.stdout.splitlines() if line.strip()]
    if not lines:
        return None, []
    return lines[0], lines[1:]

def verify_local_digest(image_name, expected_ref, expected_digest):
    platform, repo_digests = inspect_local_image(expected_ref)
    if platform is None:
        return False, "image not present locally"
    if platform != "linux/amd64":
        return False, f"unexpected image platform {platform} (expected linux/amd64)"
    if expected_ref not in repo_digests:
        return False, f"RepoDigests {repo_digests!r} do not contain trusted {expected_ref}"
    return True, "ok"

plan = []
to_pull = []
for image_name in target_images:
    entry = by_image.get(image_name)
    if not entry:
        print(f"watch-henukit-actions: manifest missing selected image {image_name}", file=sys.stderr)
        sys.exit(1)
    expected_digest = entry["digest"]
    expected_ref = entry["image_ref"]
    expected_repo = f"{registry}/{namespace}/{image_name}"
    if not digest_re.fullmatch(expected_digest) or expected_ref != f"{expected_repo}@{expected_digest}":
        print(f"watch-henukit-actions: invalid digest entry for {image_name}", file=sys.stderr)
        sys.exit(1)
    plan.append((image_name, expected_ref, expected_digest))
    ok, _ = verify_local_digest(image_name, expected_ref, expected_digest)
    if ok:
        print(f"watch-henukit-actions: image {image_name}: verified locally ({expected_digest}); 0 pull")
    else:
        to_pull.append((image_name, expected_ref, expected_digest))

if to_pull:
    creds = {}
    with open(auth_file, "r", encoding="utf-8") as fh:
        for raw in fh:
            line = raw.strip()
            if not line or line.startswith("#") or "=" not in line:
                continue
            k, v = line.split("=", 1)
            k = k.strip()
            v = v.strip()
            if len(v) >= 2 and v[0] == v[-1] and v[0] in ("'", '"'):
                v = v[1:-1]
            creds[k] = v
    username = (creds.get("ACR_USERNAME") or creds.get("HENUKIT_ACR_USERNAME") or "").strip()
    password = (creds.get("ACR_PASSWORD") or creds.get("HENUKIT_ACR_PASSWORD") or "").strip()
    if not username or not password or any(c.isspace() for c in username):
        print("watch-henukit-actions: HENUKIT_ACR_AUTH_FILE is missing valid ACR_USERNAME/ACR_PASSWORD", file=sys.stderr)
        sys.exit(1)
    login = subprocess.run(
        ["docker", "login", registry, "--username", username, "--password-stdin"],
        input=password + "\n",
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        text=True,
    )
    if login.returncode != 0:
        print(f"watch-henukit-actions: docker login failed for {registry}", file=sys.stderr)
        sys.exit(1)

    def pull_one(item):
        image_name, expected_ref, expected_digest = item
        last_err = ""
        for attempt in range(1, retries + 1):
            proc = subprocess.run(
                ["docker", "pull", expected_ref],
                stdout=subprocess.PIPE,
                stderr=subprocess.PIPE,
                text=True,
            )
            if proc.returncode == 0:
                ok, detail = verify_local_digest(image_name, expected_ref, expected_digest)
                if not ok:
                    return (
                        image_name,
                        f"SECURITY: ACR RepoDigest mismatch for {image_name}: {detail}",
                    )
                print(f"watch-henukit-actions: image {image_name}: pulled and verified {expected_digest}")
                return (image_name, None)
            last_err = (proc.stderr or proc.stdout or f"exit {proc.returncode}").strip()
            if attempt < retries:
                subprocess.run(["sleep", str(min(2 ** (attempt - 1), 8))], check=False)
        return (image_name, f"docker pull failed for {expected_ref}: {last_err}")

    failures = []
    try:
        with concurrent.futures.ThreadPoolExecutor(max_workers=min(jobs, len(to_pull))) as pool:
            for image_name, err in pool.map(pull_one, to_pull):
                if err is not None:
                    failures.append(err)
    finally:
        subprocess.run(
            ["docker", "logout", registry],
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
            check=False,
        )
    if failures:
        for err in failures:
            print(f"watch-henukit-actions: {err}", file=sys.stderr)
        sys.exit(1)

# Final fail-closed re-verification across every selected image before activation.
for image_name, expected_ref, expected_digest in plan:
    ok, detail = verify_local_digest(image_name, expected_ref, expected_digest)
    if not ok:
        print(
            f"watch-henukit-actions: SECURITY: post-pull RepoDigest verification failed for {image_name}: {detail}",
            file=sys.stderr,
        )
        sys.exit(1)
PY
}

checksum_file_digest() {
  local artifact_dir="$1"
  local archive="$2"
  local checksum_file="$artifact_dir/${archive}.sha256"
  local recorded_digest recorded_name extra
  [[ -f "$checksum_file" && -r "$checksum_file" && ! -L "$checksum_file" ]] || return 1
  [[ "$(wc -l < "$checksum_file" | tr -d '[:space:]')" == "1" ]] || return 1
  read -r recorded_digest recorded_name extra < "$checksum_file"
  recorded_name="${recorded_name#\*}"
  [[ -z "${extra:-}" && "$recorded_digest" =~ ^[0-9a-f]{64}$ && "$recorded_name" == "$archive" ]] || return 1
  printf '%s' "$recorded_digest"
}

render_artifact_inventory() {
  local artifact_dir="$1"
  local release_sha="$2"
  local image archive digest
  printf 'format=henukit-artifact-inventory-v1\n'
  printf 'release_sha=%s\n' "$release_sha"
  for image in "${images[@]}"; do
    if image_is_skipped "$image"; then
      printf 'image\t%s\tskipped (not enabled on target host)\t-\t-\n' "$image"
    else
      archive="${image}-${release_sha}.docker.tar.gz"
      digest="$(checksum_file_digest "$artifact_dir" "$archive")" || return 1
      printf 'image\t%s\tincluded\t%s\t%s\n' "$image" "$archive" "$digest"
    fi
  done
  archive="henukit-runtime-${release_sha}.tar.gz"
  digest="$(checksum_file_digest "$artifact_dir" "$archive")" || return 1
  printf 'runtime\thenukit-runtime\tincluded\t%s\t%s\n' "$archive" "$digest"
}

verify_artifact_inventory() {
  local artifact_dir="$1"
  local release_sha="$2"
  local signature_policy="${3:-unsigned}"
  local inventory_file="$artifact_dir/ARTIFACT_INVENTORY"
  local expected
  [[ "$signature_policy" == "unsigned" ]] || return 0
  if [[ ! -e "$inventory_file" && ! -L "$inventory_file" ]]; then
    if ((${#skipped_images[@]} == 0)); then
      return 0
    fi
    die "artifact set is missing ARTIFACT_INVENTORY for skipped optional images"
  fi
  [[ -f "$inventory_file" && -r "$inventory_file" && ! -L "$inventory_file" ]] ||
    die "ARTIFACT_INVENTORY must be a readable regular non-symlink file"
  expected="$(render_artifact_inventory "$artifact_dir" "$release_sha")" ||
    die "could not compute expected artifact inventory"
  printf '%s\n' "$expected" | cmp -s - "$inventory_file" ||
    die "ARTIFACT_INVENTORY does not match the verified artifact set"
}

verify_artifact_dir_contents() {
  local artifact_dir="$1"
  local release_sha="$2"
  local signature_policy="${3:-unsigned}"
  local image name file base directory manifest
  local -a verify_images=()

  [[ "$signature_policy" == "unsigned" || "$signature_policy" == "signed" ]] ||
    die "unknown artifact signature policy"
  if [[ "$signature_policy" == "signed" ]]; then
    verify_images=("${images[@]}")
  else
    verify_images=("${selected_images[@]}")
  fi

  [[ -s "$artifact_dir/RELEASE_SHA" ]] || die "artifact set has no RELEASE_SHA marker"
  while IFS= read -r -d '' file; do
    die "artifact set contains symbolic link $(basename "$file")"
  done < <(find "$artifact_dir" -type l -print0)
  while IFS= read -r -d '' directory; do
    die "artifact set contains unexpected directory $(basename "$directory")"
  done < <(find "$artifact_dir" -mindepth 1 -type d -print0)
  while IFS= read -r -d '' file; do
    base="$(basename "$file")"
    if [[ "$base" == "RELEASE_SHA" ]]; then
      [[ "$(tr -d '[:space:]' < "$file")" == "$release_sha" ]] ||
        die "artifact cache RELEASE_SHA does not match"
    elif [[ "$signature_policy" == "unsigned" && "$base" == "ARTIFACT_INVENTORY" ]]; then
      [[ -f "$file" && -r "$file" && ! -L "$file" ]] ||
        die "ARTIFACT_INVENTORY must be a readable regular non-symlink file"
    else
      expected_name "$base" "$release_sha" "$signature_policy" || die "unexpected artifact file $base"
    fi
  done < <(find "$artifact_dir" -type f -print0)

  for image in "${verify_images[@]}"; do
    name="${image}-${release_sha}.docker.tar.gz"
    [[ -s "$artifact_dir/$name" ]] || die "artifact set is missing $name"
    [[ -s "$artifact_dir/$name.sha256" ]] || die "artifact set is missing $name.sha256"
  done
  name="henukit-runtime-${release_sha}.tar.gz"
  [[ -s "$artifact_dir/$name" ]] || die "artifact set is missing $name"
  [[ -s "$artifact_dir/$name.sha256" ]] || die "artifact set is missing $name.sha256"
  if [[ "$signature_policy" == "signed" ]]; then
    manifest="henukit-release-${release_sha}.manifest"
    [[ -s "$artifact_dir/$manifest" && -s "$artifact_dir/${manifest}.sig" ]] ||
      die "signed artifact set is missing its manifest or signature"
  fi

  (
    cd "$artifact_dir"
    for image in "${verify_images[@]}"; do
      sha256sum -c "${image}-${release_sha}.docker.tar.gz.sha256" || exit 1
    done
    sha256sum -c "henukit-runtime-${release_sha}.tar.gz.sha256" || exit 1
  ) >&2 || die "artifact checksum verification failed"
}

verify_artifact_dir() {
  local artifact_dir="$1"
  local release_sha="$2"
  local signature_policy="${3:-unsigned}"
  verify_artifact_dir_contents "$artifact_dir" "$release_sha" "$signature_policy"
  verify_artifact_inventory "$artifact_dir" "$release_sha" "$signature_policy"
}

# Return the configured image reference (tag or full repo@sha256:digest) for
# every running container. Real Docker truncates untagged @sha256: references
# to a 12-hex-char image ID in ps .Image output, whereas inspecting
# .Config.Image preserves the exact reference.
list_running_images() {
  local ids
  ids="$(docker ps -q)" || return 1
  [[ -n "$ids" ]] || return 0
  # shellcheck disable=SC2086
  docker inspect --format '{{.Config.Image}}' $ids
}

verify_skipped_images_not_enabled_on_target_host() {
  local release_sha="$1"
  local index image service state running
  if ((${#skipped_images[@]} == 0)); then
    return 0
  fi
  running="$(list_running_images)" ||
    die "could not inspect running containers while verifying skipped optional images"
  for ((index = 0; index < ${#skipped_images[@]}; index++)); do
    image="${skipped_images[$index]}"
    service="${skipped_services[$index]}"
    if release_has_service "$release_sha" "$service"; then
      state=0
    else
      state=$?
    fi
    case "$state" in
      0) die "cannot skip optional image $image: release $release_sha Compose contract requires service $service" ;;
      1) ;;
      *) die "cannot verify whether release $release_sha Compose contract requires service $service" ;;
    esac
    if grep -Eq "(^|/)${image}(:|@sha256:)" <<<"$running"; then
      die "cannot skip optional image $image: target host is running a local $image container"
    fi
    log "verified optional image $image: skipped (not enabled on target host)"
  done
}

verify_workflow_continuation_gate_receipt() {
  local artifact_dir="$1"
  local release_dir="$2"
  local release_sha="$3"
  local receipt="$artifact_dir/oauth-continuation-${release_sha}.env"
  local packaged_receipt="$release_dir/release-gates/oauth-continuation.env"

  [[ -e "$receipt" || -L "$receipt" ]] ||
    die "workflow continuation gate receipt is missing"
  [[ -f "$receipt" && -r "$receipt" && -s "$receipt" && ! -L "$receipt" ]] ||
    die "workflow continuation gate receipt must be a readable regular non-symlink file"
  [[ -f "$packaged_receipt" && -r "$packaged_receipt" && -s "$packaged_receipt" &&
     ! -L "$packaged_receipt" ]] ||
    die "packaged runtime has no continuation gate receipt"
  cmp -s "$receipt" "$packaged_receipt" ||
    die "continuation gate receipt does not match the packaged runtime"
}

local_cache_search_dirs() {
  local entry
  if [[ -n "$artifact_cache_dir" && -d "$artifact_cache_dir" && ! -L "$artifact_cache_dir" ]]; then
    printf '%s\n' "$artifact_cache_dir"
  fi
  if [[ "$artifact_reuse_staging_cache" == "1" ]]; then
    if [[ -d "$staging_root/.cache" && ! -L "$staging_root/.cache" ]]; then
      printf '%s\n' "$staging_root/.cache"
    fi
    printf '%s\n' "$staging_root"
    for entry in "$staging_root"/*; do
      [[ -d "$entry" && ! -L "$entry" ]] || continue
      printf '%s\n' "$entry"
    done
  fi
}

local_cache_has_any_candidate() {
  local release_sha="$1"
  local dir image candidate
  while IFS= read -r dir; do
    [[ -n "$dir" ]] || continue
    for image in "${selected_images[@]}"; do
      candidate="$dir/${image}-${release_sha}.docker.tar.gz"
      if [[ -f "$candidate" && -r "$candidate" && ! -L "$candidate" ]]; then
        return 0
      fi
    done
  done < <(local_cache_search_dirs)
  return 1
}

validate_trusted_checksum_manifest() {
  local manifest_file="$1"
  local release_sha="$2"
  local expected_runtime_digest="$3"
  local line digest filename runtime_found=0 image archive matched
  local -a seen_names=()

  [[ -f "$manifest_file" && -r "$manifest_file" && -s "$manifest_file" && ! -L "$manifest_file" ]] || return 1
  while IFS= read -r line; do
    [[ -n "$line" ]] || continue
    [[ "$line" =~ ^([0-9a-f]{64})[[:space:]][[:space:]]([A-Za-z0-9._-]+)$ ]] || return 1
    digest="${BASH_REMATCH[1]}"
    filename="${BASH_REMATCH[2]}"
    for matched in "${seen_names[@]-}"; do
      [[ "$matched" != "$filename" ]] || return 1
    done
    seen_names+=("$filename")
    if [[ "$filename" == "henukit-runtime-${release_sha}.tar.gz" ]]; then
      [[ "$digest" == "$expected_runtime_digest" ]] || return 1
      runtime_found=1
    elif [[ "$filename" == henukit-*-"${release_sha}.docker.tar.gz" ]]; then
      :
    else
      return 1
    fi
  done < "$manifest_file"
  [[ "$runtime_found" == "1" ]] || return 1

  for image in "${selected_images[@]}"; do
    archive="${image}-${release_sha}.docker.tar.gz"
    matched=0
    for filename in "${seen_names[@]}"; do
      if [[ "$filename" == "$archive" ]]; then
        matched=1
        break
      fi
    done
    [[ "$matched" == "1" ]] || return 1
  done
  return 0
}

trusted_manifest_digest() {
  local manifest_file="$1"
  local archive="$2"
  awk -v target="$archive" '$2 == target { print $1; exit }' "$manifest_file"
}

try_reuse_local_cached_archive() {
  local archive="$1"
  local expected_digest="$2"
  local incoming="$3"
  local final_dir="$4"
  local dir candidate actual actual_second dest cand_mode cand_owner

  dest="$incoming/$archive"
  while IFS= read -r dir; do
    [[ -n "$dir" && "$dir" != "$final_dir" && "$dir" != "$incoming" ]] || continue
    candidate="$dir/$archive"
    [[ -f "$candidate" && -r "$candidate" && ! -L "$candidate" ]] || continue
    actual="$(sha256sum "$candidate" | awk '{print $1}')" || continue
    if [[ "$actual" != "$expected_digest" ]]; then
      log "artifact $archive: local cache candidate at $candidate failed SHA-256 check (expected $expected_digest, got $actual); rejecting reuse"
      continue
    fi
    cand_mode="$(file_mode "$candidate" 2>/dev/null || true)"
    cand_owner="$(file_owner "$candidate" 2>/dev/null || true)"
    if [[ "$cand_owner" == "$(id -u)" && ( "$cand_mode" == "400" || "$cand_mode" == "444" ) ]]; then
      ln "$candidate" "$dest" 2>/dev/null || { cp "$candidate" "$dest" && chmod 0400 "$dest"; }
    else
      cp "$candidate" "$dest"
      chmod 0400 "$dest"
    fi
    actual_second="$(sha256sum "$dest" | awk '{print $1}')" || {
      rm -f -- "$dest"
      continue
    }
    if [[ "$actual_second" != "$expected_digest" ]]; then
      rm -f -- "$dest"
      log "artifact $archive: local cache copy failed secondary SHA-256 check; rejecting reuse"
      continue
    fi
    printf '%s  %s\n' "$expected_digest" "$archive" > "$incoming/${archive}.sha256"
    chmod 0400 "$incoming/${archive}.sha256"
    log "artifact $archive: reused from verified local cache"
    return 0
  done < <(local_cache_search_dirs)
  return 1
}

download_github_artifacts_concurrent() {
  local run_id="$1"
  local work_root="$2"
  shift 2
  local -a names=("$@")
  ((${#names[@]} > 0)) || return 0

  python3 -I - \
    "$run_id" "$repo" "$work_root" "$artifact_download_jobs" "$artifact_download_retries" \
    "${names[@]}" <<'PY' >&2
import concurrent.futures
import os
import shutil
import subprocess
import sys

run_id = sys.argv[1]
repo = sys.argv[2]
work_root = sys.argv[3]
jobs = int(sys.argv[4])
retries = int(sys.argv[5])
names = sys.argv[6:]

def fetch_one(index_and_name):
    idx, name = index_and_name
    part_dir = os.path.join(work_root, f".gh-part-{idx}")
    last_stderr = ""
    for attempt in range(1, retries + 1):
        shutil.rmtree(part_dir, ignore_errors=True)
        os.makedirs(part_dir, mode=0o700, exist_ok=True)
        proc = subprocess.run(
            ["gh", "run", "download", run_id, "--repo", repo, "--dir", part_dir, "--name", name],
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            text=True,
        )
        if proc.returncode == 0:
            return None
        last_stderr = (proc.stderr or proc.stdout or f"exit {proc.returncode}").strip()
        if attempt < retries:
            subprocess.run(["sleep", str(min(2 ** (attempt - 1), 8))], check=False)
    return f"{name}: {last_stderr}"

failures = []
with concurrent.futures.ThreadPoolExecutor(max_workers=min(jobs, len(names))) as pool:
    for err in pool.map(fetch_one, enumerate(names)):
        if err is not None:
            failures.append(err)

if failures:
    for err in failures:
        print(f"watch-henukit-actions: GitHub artifact download failed for {err}", file=sys.stderr)
    sys.exit(1)
PY
}

download_oss_mirror_artifacts_concurrent() {
  local release_sha="$1"
  local incoming="$2"
  local plan_file="$3"
  local result_file="$4"

  python3 -I - \
    "$artifact_mirror_endpoint" \
    "$artifact_mirror_bucket" \
    "$artifact_mirror_prefix" \
    "$release_sha" \
    "$artifact_mirror_access_key_file" \
    "$incoming" \
    "$plan_file" \
    "$result_file" \
    "$artifact_download_jobs" \
    "$artifact_download_retries" <<'PY' >&2
import base64
import concurrent.futures
import email.utils
import hashlib
import hmac
import http.client
import os
import ssl
import subprocess
import sys
import urllib.parse

endpoint_raw = sys.argv[1].strip()
bucket = sys.argv[2].strip()
prefix = sys.argv[3].strip().strip("/")
release_sha = sys.argv[4].strip()
key_file = sys.argv[5]
incoming = sys.argv[6]
plan_file = sys.argv[7]
result_file = sys.argv[8]
jobs = int(sys.argv[9])
retries = int(sys.argv[10])

if "://" not in endpoint_raw:
    endpoint_raw = f"https://{endpoint_raw}"
parsed = urllib.parse.urlsplit(endpoint_raw)
scheme = parsed.scheme
host = parsed.hostname
port = parsed.port
is_loopback = host in ("127.0.0.1", "localhost")
if (
    scheme not in ("https", "http")
    or not host
    or parsed.username
    or parsed.password
    or parsed.path not in ("", "/")
    or parsed.query
    or parsed.fragment
    or (scheme == "http" and not is_loopback)
):
    print("watch-henukit-actions: invalid OSS mirror endpoint", file=sys.stderr)
    sys.exit(1)

creds = {}
with open(key_file, "r", encoding="utf-8") as handle:
    for raw in handle:
        line = raw.strip()
        if not line or line.startswith("#") or "=" not in line:
            continue
        k, v = line.split("=", 1)
        k = k.strip()
        v = v.strip()
        if (len(v) >= 2 and v[0] == v[-1] and v[0] in ("'", '"')):
            v = v[1:-1]
        creds[k] = v

access_key_id = (
    creds.get("OSS_ACCESS_KEY_ID")
    or creds.get("HENUKIT_ARTIFACT_MIRROR_ACCESS_KEY_ID")
    or ""
).strip()
access_key_secret = (
    creds.get("OSS_ACCESS_KEY_SECRET")
    or creds.get("HENUKIT_ARTIFACT_MIRROR_ACCESS_KEY_SECRET")
    or ""
).strip()
if (
    not access_key_id
    or not access_key_secret
    or any(ch.isspace() for ch in access_key_id)
    or any(ch.isspace() for ch in access_key_secret)
):
    print("watch-henukit-actions: OSS mirror access key file is missing valid credentials", file=sys.stderr)
    sys.exit(1)

plan = []
with open(plan_file, "r", encoding="utf-8") as handle:
    for raw in handle:
        line = raw.rstrip("\n")
        if not line:
            continue
        image, archive, expected = line.split("\t")
        plan.append((image, archive, expected))

def sign_get(date_header, canonical_resource):
    sts = f"GET\n\n\n{date_header}\n{canonical_resource}"
    digest = hmac.new(access_key_secret.encode("utf-8"), sts.encode("utf-8"), hashlib.sha1).digest()
    return base64.b64encode(digest).decode("ascii")

def download_one(item):
    image, archive, expected_sha = item
    object_key = f"{prefix}/{release_sha}/{archive}"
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
    tmp_path = os.path.join(incoming, f".oss-part-{archive}")
    final_path = os.path.join(incoming, archive)
    checksum_path = os.path.join(incoming, f"{archive}.sha256")

    last_status = "error"
    last_detail = "unknown"
    for attempt in range(1, retries + 1):
        conn = None
        try:
            if os.path.exists(tmp_path):
                os.unlink(tmp_path)
            date_header = email.utils.formatdate(usegmt=True)
            signature = sign_get(date_header, canonical_resource)
            headers = {
                "Host": host_header,
                "Date": date_header,
                "Authorization": f"OSS {access_key_id}:{signature}",
            }
            if scheme == "https":
                conn = http.client.HTTPSConnection(
                    connect_host, port=port, timeout=180, context=ssl.create_default_context()
                )
            else:
                conn = http.client.HTTPConnection(connect_host, port=port, timeout=180)
            conn.request("GET", request_path, headers=headers)
            resp = conn.getresponse()
            if resp.status == 404:
                resp.read(1024)
                return ("missing", image, archive, "http-404")
            if resp.status != 200:
                resp.read(1024)
                last_status = "error"
                last_detail = f"http-{resp.status}"
                if resp.status < 500 and resp.status != 429:
                    return (last_status, image, archive, last_detail)
            else:
                expected_len_raw = resp.getheader("Content-Length")
                expected_len = int(expected_len_raw) if (expected_len_raw and expected_len_raw.isdigit()) else None
                bytes_read = 0
                hasher = hashlib.sha256()
                fd = os.open(tmp_path, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o400)
                try:
                    with os.fdopen(fd, "wb") as out:
                        while True:
                            chunk = resp.read(1024 * 1024)
                            if not chunk:
                                break
                            bytes_read += len(chunk)
                            hasher.update(chunk)
                            out.write(chunk)
                except Exception:
                    if os.path.exists(tmp_path):
                        os.unlink(tmp_path)
                    raise
                if expected_len is not None and bytes_read != expected_len:
                    os.unlink(tmp_path)
                    raise RuntimeError("truncated-response")
                actual_sha = hasher.hexdigest()
                if actual_sha != expected_sha:
                    os.unlink(tmp_path)
                    return ("checksum_mismatch", image, archive, actual_sha)
                os.replace(tmp_path, final_path)
                chk_fd = os.open(checksum_path, os.O_CREAT | os.O_TRUNC | os.O_WRONLY, 0o400)
                with os.fdopen(chk_fd, "w", encoding="utf-8") as chk:
                    chk.write(f"{expected_sha}  {archive}\n")
                return ("ok", image, archive, expected_sha)
        except Exception as exc:
            if os.path.exists(tmp_path):
                try:
                    os.unlink(tmp_path)
                except OSError:
                    pass
            last_status = "error"
            last_detail = type(exc).__name__
        finally:
            if conn is not None:
                try:
                    conn.close()
                except Exception:
                    pass
        if attempt < retries:
            subprocess.run(["sleep", str(min(2 ** (attempt - 1), 8))], check=False)
    return (last_status, image, archive, last_detail)

results = []
if plan:
    with concurrent.futures.ThreadPoolExecutor(max_workers=min(jobs, len(plan))) as pool:
        results = list(pool.map(download_one, plan))

with open(result_file, "w", encoding="utf-8") as out:
    for status, image, archive, detail in results:
        out.write(f"{status}\t{image}\t{archive}\t{detail}\n")
PY
}

flatten_github_download_tree() {
  local source_root="$1"
  local incoming="$2"
  local release_sha="$3"
  local file base target
  while IFS= read -r -d '' file; do
    base="$(basename "$file")"
    if ((${#skipped_images[@]} == 0)) && is_getwork_provenance_file "$base" "$release_sha"; then
      rm -f -- "$file"
      continue
    fi
    if is_release_checksums_file "$base" "$release_sha"; then
      rm -f -- "$file"
      continue
    fi
    expected_name "$base" "$release_sha" || die "unexpected artifact file $base"
    target="$incoming/$base"
    if [[ "$file" != "$target" ]]; then
      [[ ! -e "$target" ]] || die "duplicate artifact file $base"
      mv "$file" "$target"
    fi
  done < <(find "$source_root" -type f -print0)
}

download_artifacts() {
  local run_id="$1"
  local release_sha="$2"
  local final_dir="$staging_root/$release_sha"
  local incoming image archive expected_digest runtime_digest
  local trust_dir manifest_file oss_plan_file oss_result_file gh_work_dir
  local status res_image res_archive res_detail fallback_digest
  local use_trusted_manifest=0
  local -a gh_anchor_names=()
  local -a unresolved_images=()
  local -a gh_image_names=()

  [[ ! -L "$final_dir" ]] ||
    die "artifact staging directory must not be a symlink: $final_dir"
  if [[ -d "$final_dir" ]]; then
    if [[ -f "$final_dir/henukit-release-digest-manifest-${release_sha}.json" ]]; then
      verify_digest_artifact_dir "$final_dir" "$release_sha"
    else
      verify_artifact_dir "$final_dir" "$release_sha"
    fi
    log "reusing verified staging artifact set at $final_dir"
    if ((${#skipped_images[@]} > 0)); then
      for image in "${skipped_images[@]}"; do
        log "artifact ${image}-${release_sha}.docker.tar.gz: skipped (not enabled on target host)"
      done
    fi
    downloaded_artifact_dir="$final_dir"
    return
  fi

  incoming="$(mktemp -d "$staging_root/.${release_sha}.incoming.XXXXXX")"
  scratch_dirs+=("$incoming")
  if ((${#skipped_images[@]} > 0)); then
    for image in "${skipped_images[@]}"; do
      log "artifact ${image}-${release_sha}.docker.tar.gz: skipped (not enabled on target host)"
    done
  fi

  if [[ "$artifact_delivery_mode" == "acr-digest" ||
        ( "$artifact_delivery_mode" == "auto" && -n "$acr_registry" ) ]]; then
    trust_dir="$incoming/.trust-digest"
    mkdir -m 0700 "$trust_dir"
    if gh run download "$run_id" --repo "$repo" --dir "$trust_dir" \
        --name "henukit-release-digest-manifest-${release_sha}" >/dev/null 2>&1; then
      manifest_file="$(find "$trust_dir" -type f -name "henukit-release-digest-manifest-${release_sha}.json" -print -quit)"
      [[ -n "$manifest_file" && -s "$manifest_file" ]] ||
        die "GitHub Actions digest manifest artifact is empty for $release_sha"
      mv "$manifest_file" "$incoming/henukit-release-digest-manifest-${release_sha}.json"
      chmod 0400 "$incoming/henukit-release-digest-manifest-${release_sha}.json"
      rm -rf -- "$trust_dir"

      trust_dir="$incoming/.trust"
      mkdir -m 0700 "$trust_dir"
      gh_anchor_names=(
        "henukit-runtime-${release_sha}"
        "henukit-oauth-continuation-gate-${release_sha}"
      )
      download_github_artifacts_concurrent "$run_id" "$trust_dir" "${gh_anchor_names[@]}"
      flatten_github_download_tree "$trust_dir" "$incoming" "$release_sha"
      rm -rf -- "$trust_dir"

      [[ -s "$incoming/henukit-runtime-${release_sha}.tar.gz" &&
         -s "$incoming/henukit-runtime-${release_sha}.tar.gz.sha256" ]] ||
        die "digest artifact set is missing henukit-runtime-${release_sha}.tar.gz"
      (
        cd "$incoming"
        sha256sum -c "henukit-runtime-${release_sha}.tar.gz.sha256"
      ) >&2 || die "runtime artifact checksum verification failed"
      runtime_digest="$(checksum_file_digest "$incoming" "henukit-runtime-${release_sha}.tar.gz")" ||
        die "could not read verified runtime checksum digest"
      validate_trusted_digest_manifest \
        "$incoming/henukit-release-digest-manifest-${release_sha}.json" \
        "$release_sha" \
        "$runtime_digest" ||
        die "GitHub-trusted release digest manifest failed validation for $release_sha"

      printf '%s\n' "$release_sha" > "$incoming/RELEASE_SHA"
      render_digest_artifact_inventory "$incoming" "$release_sha" > "$incoming/ARTIFACT_INVENTORY" ||
        die "could not write digest ARTIFACT_INVENTORY"
      chmod 0400 "$incoming/ARTIFACT_INVENTORY"
      verify_digest_artifact_dir "$incoming" "$release_sha"
      mv "$incoming" "$final_dir"
      downloaded_artifact_dir="$final_dir"
      log "staged GitHub-trusted ACR digest manifest for $release_sha (0 image tarballs downloaded)"
      return
    else
      rm -rf -- "$trust_dir"
      if [[ "$artifact_delivery_mode" == "acr-digest" ]]; then
        die "GitHub Actions run $run_id has no trusted henukit-release-digest-manifest-${release_sha} artifact and acr-digest mode is fail-closed"
      fi
      log "GitHub Actions run $run_id has no henukit-release-digest-manifest-${release_sha} artifact; falling back to tarball/OSS delivery"
    fi
  fi

  if [[ "$artifact_mirror_type" == "oss" ]] || local_cache_has_any_candidate "$release_sha"; then
    trust_dir="$incoming/.trust"
    mkdir -m 0700 "$trust_dir"
    gh_anchor_names=(
      "henukit-runtime-${release_sha}"
      "henukit-oauth-continuation-gate-${release_sha}"
    )
    download_github_artifacts_concurrent "$run_id" "$trust_dir" "${gh_anchor_names[@]}"
    flatten_github_download_tree "$trust_dir" "$incoming" "$release_sha"
    rm -rf -- "$trust_dir"

    [[ -s "$incoming/henukit-runtime-${release_sha}.tar.gz" &&
       -s "$incoming/henukit-runtime-${release_sha}.tar.gz.sha256" ]] ||
      die "artifact set is missing henukit-runtime-${release_sha}.tar.gz"
    (
      cd "$incoming"
      sha256sum -c "henukit-runtime-${release_sha}.tar.gz.sha256"
    ) >&2 || die "runtime artifact checksum verification failed"
    runtime_digest="$(checksum_file_digest "$incoming" "henukit-runtime-${release_sha}.tar.gz")" ||
      die "could not read verified runtime checksum digest"

    trust_dir="$incoming/.trust-manifest"
    mkdir -m 0700 "$trust_dir"
    if gh run download "$run_id" --repo "$repo" --dir "$trust_dir" \
        --name "henukit-release-checksums-${release_sha}" >/dev/null 2>&1; then
      manifest_file="$(find "$trust_dir" -type f -name "henukit-release-checksums-${release_sha}.sha256" -print -quit)"
      if [[ -n "$manifest_file" ]] &&
         validate_trusted_checksum_manifest "$manifest_file" "$release_sha" "$runtime_digest"; then
        use_trusted_manifest=1
      else
        log "GitHub Actions checksum manifest henukit-release-checksums-${release_sha}.sha256 failed validation; ignoring mirror/cache acceleration"
      fi
    else
      log "GitHub Actions run $run_id has no trusted henukit-release-checksums-${release_sha} artifact; falling back to direct concurrent GitHub Actions download"
    fi

    if [[ "$use_trusted_manifest" == "0" ]]; then
      rm -rf -- "$trust_dir"
      if [[ "$artifact_mirror_type" == "oss" && "$artifact_mirror_fallback" == "never" ]]; then
        die "trusted GitHub Actions checksum manifest henukit-release-checksums-${release_sha} is unavailable and mirror fallback is disabled"
      fi
      gh_work_dir="$incoming/.gh-download"
      mkdir -m 0700 "$gh_work_dir"
      for image in "${selected_images[@]}"; do
        gh_image_names+=("${image}-${release_sha}")
      done
      download_github_artifacts_concurrent "$run_id" "$gh_work_dir" "${gh_image_names[@]}"
      flatten_github_download_tree "$gh_work_dir" "$incoming" "$release_sha"
      rm -rf -- "$gh_work_dir"
    else
      for image in "${selected_images[@]}"; do
        archive="${image}-${release_sha}.docker.tar.gz"
        expected_digest="$(trusted_manifest_digest "$manifest_file" "$archive")"
        if ! try_reuse_local_cached_archive "$archive" "$expected_digest" "$incoming" "$final_dir"; then
          unresolved_images+=("$image")
        fi
      done

      if [[ "$artifact_mirror_type" == "oss" && "${#unresolved_images[@]}" -gt 0 ]]; then
        oss_plan_file="$trust_dir/oss.plan"
        oss_result_file="$trust_dir/oss.result"
        : > "$oss_plan_file"
        for image in "${unresolved_images[@]}"; do
          archive="${image}-${release_sha}.docker.tar.gz"
          expected_digest="$(trusted_manifest_digest "$manifest_file" "$archive")"
          printf '%s\t%s\t%s\n' "$image" "$archive" "$expected_digest" >> "$oss_plan_file"
        done
        download_oss_mirror_artifacts_concurrent "$release_sha" "$incoming" "$oss_plan_file" "$oss_result_file"
        unresolved_images=()
        while IFS=$'\t' read -r status res_image res_archive res_detail; do
          case "$status" in
            ok)
              log "artifact $res_archive: downloaded from OSS mirror and verified against GitHub checksum"
              ;;
            checksum_mismatch)
              log "SECURITY: artifact $res_archive: OSS mirror checksum mismatch (got $res_detail); rejecting tampered mirror file"
              if [[ "$artifact_mirror_fallback" == "never" ]]; then
                die "OSS mirror checksum mismatch for $res_archive; refusing tampered artifact"
              fi
              log "artifact $res_archive: falling back to GitHub Actions after OSS checksum mismatch"
              unresolved_images+=("$res_image")
              ;;
            missing|error)
              log "artifact $res_archive: OSS mirror unavailable ($res_detail); falling back to GitHub Actions"
              if [[ "$artifact_mirror_fallback" == "never" ]]; then
                die "OSS mirror download failed for $res_archive ($res_detail) and fallback is disabled"
              fi
              unresolved_images+=("$res_image")
              ;;
            *)
              die "unexpected OSS mirror download status for $res_archive: $status"
              ;;
          esac
        done < "$oss_result_file"
      fi

      if ((${#unresolved_images[@]} > 0)); then
        gh_work_dir="$incoming/.gh-download"
        mkdir -m 0700 "$gh_work_dir"
        for image in "${unresolved_images[@]}"; do
          gh_image_names+=("${image}-${release_sha}")
        done
        download_github_artifacts_concurrent "$run_id" "$gh_work_dir" "${gh_image_names[@]}"
        flatten_github_download_tree "$gh_work_dir" "$incoming" "$release_sha"
        rm -rf -- "$gh_work_dir"
        for image in "${unresolved_images[@]}"; do
          archive="${image}-${release_sha}.docker.tar.gz"
          expected_digest="$(trusted_manifest_digest "$manifest_file" "$archive")"
          fallback_digest="$(checksum_file_digest "$incoming" "$archive")" ||
            die "GitHub fallback artifact is missing a valid checksum file for $archive"
          [[ "$fallback_digest" == "$expected_digest" ]] ||
            die "GitHub fallback checksum for $archive disagrees with trusted release checksum manifest"
        done
      fi
      rm -rf -- "$trust_dir"
    fi
  else
    gh_work_dir="$incoming/.gh-download"
    mkdir -m 0700 "$gh_work_dir"
    for image in "${selected_images[@]}"; do
      gh_image_names+=("${image}-${release_sha}")
    done
    gh_image_names+=(
      "henukit-runtime-${release_sha}"
      "henukit-oauth-continuation-gate-${release_sha}"
    )
    download_github_artifacts_concurrent "$run_id" "$gh_work_dir" "${gh_image_names[@]}"
    flatten_github_download_tree "$gh_work_dir" "$incoming" "$release_sha"
    rm -rf -- "$gh_work_dir"
  fi

  printf '%s\n' "$release_sha" > "$incoming/RELEASE_SHA"
  verify_artifact_dir_contents "$incoming" "$release_sha" unsigned
  render_artifact_inventory "$incoming" "$release_sha" > "$incoming/ARTIFACT_INVENTORY" ||
    die "could not write ARTIFACT_INVENTORY"
  chmod 0400 "$incoming/ARTIFACT_INVENTORY"
  verify_artifact_inventory "$incoming" "$release_sha" unsigned
  mv "$incoming" "$final_dir"
  downloaded_artifact_dir="$final_dir"
}

stage_local_artifacts() {
  local source_dir="$1"
  local release_sha="$2"
  local final_dir="$staging_root/$release_sha"
  local incoming image archive manifest

  if [[ -d "$final_dir" ]]; then
    "$local_artifact_verifier" \
      --artifact-dir "$final_dir" \
      --sha "$release_sha" \
      --inventory "$image_inventory" \
      --allowed-signers "$release_signers_file" >&2
    verify_artifact_dir "$final_dir" "$release_sha" signed
    downloaded_artifact_dir="$final_dir"
    return
  fi

  "$local_artifact_verifier" \
    --artifact-dir "$source_dir" \
    --sha "$release_sha" \
    --inventory "$image_inventory" \
    --allowed-signers "$release_signers_file" >&2
  incoming="$(mktemp -d "$staging_root/.${release_sha}.incoming.XXXXXX")"
  scratch_dirs+=("$incoming")
  install -m 0400 "$source_dir/RELEASE_SHA" "$incoming/RELEASE_SHA"
  for image in "${images[@]}"; do
    archive="${image}-${release_sha}.docker.tar.gz"
    install -m 0400 "$source_dir/$archive" "$incoming/$archive"
    install -m 0400 "$source_dir/${archive}.sha256" "$incoming/${archive}.sha256"
  done
  archive="henukit-runtime-${release_sha}.tar.gz"
  install -m 0400 "$source_dir/$archive" "$incoming/$archive"
  install -m 0400 "$source_dir/${archive}.sha256" "$incoming/${archive}.sha256"
  manifest="henukit-release-${release_sha}.manifest"
  install -m 0400 "$source_dir/$manifest" "$incoming/$manifest"
  install -m 0400 "$source_dir/${manifest}.sig" "$incoming/${manifest}.sig"
  # Re-verify after the copy. The source directory is outside the root-owned
  # staging cache, so validating it only before copying would leave a TOCTOU
  # window in which the archive, checksums, and manifest could be replaced.
  "$local_artifact_verifier" \
    --artifact-dir "$incoming" \
    --sha "$release_sha" \
    --inventory "$image_inventory" \
    --allowed-signers "$release_signers_file" >&2
  verify_artifact_dir "$incoming" "$release_sha" signed
  mv "$incoming" "$final_dir"
  downloaded_artifact_dir="$final_dir"
}

release_expected_image_ref() {
  local release_sha="$1"
  local image="$2"
  local manifest_file="$release_root/$release_sha/release-digest-manifest.json"
  local resolved
  if [[ -f "$manifest_file" && -r "$manifest_file" && ! -L "$manifest_file" ]]; then
    resolved="$(jq -r --arg img "$image" 'first(.services[] | select(.image == $img) | .image_ref) // empty' "$manifest_file" 2>/dev/null)"
    [[ -n "$resolved" ]] || return 1
    printf '%s\n' "$resolved"
    return 0
  fi
  printf '%s:%s\n' "$image" "$release_sha"
}

active_release_matches() {
  local release_sha="$1"
  local running image index service tagged_image expected_ref manifest_file
  local -a allowed_refs=()
  running="$(list_running_images)" || return 1
  manifest_file="$release_root/$release_sha/release-digest-manifest.json"
  for image in "${base_images[@]}"; do
    if [[ "$image" == "henukit-portal-summary" ]]; then
      if release_has_service "$release_sha" "portal-summary"; then
        :
      elif [[ $? -eq 1 ]]; then
        continue
      else
        return 1
      fi
    fi
    expected_ref="$(release_expected_image_ref "$release_sha" "$image")" || return 1
    allowed_refs+=("$expected_ref")
    grep -Fqx "$expected_ref" <<<"$running" || return 1
  done
  # Conditional owners are asserted only when the extracted fixed-SHA Compose
  # contract includes them. That preserves rollback to older runtimes while
  # requiring every owner (including Library) in a current release to run.
  for ((index = 0; index < ${#conditional_services[@]}; index++)); do
    service="${conditional_services[$index]}"
    if release_has_service "$release_sha" "$service"; then
      expected_ref="$(release_expected_image_ref "$release_sha" "${conditional_images[$index]}")" || return 1
      allowed_refs+=("$expected_ref")
      grep -Fqx "$expected_ref" <<<"$running" || return 1
    fi
  done
  getwork_relay_matches "$release_sha" || return 1
  if release_has_service "$release_sha" "getwork-mcp-relay"; then
    expected_ref="$(release_expected_image_ref "$release_sha" "henukit-career-opportunities")" || return 1
    allowed_refs+=("$expected_ref")
  fi
  # A previous release is not exact when a partial candidate switch left any
  # additional HENU image on a different SHA or digest. This prevents rollback
  # from treating a mixed runtime as an already-healthy previous release.
  if [[ -f "$manifest_file" && -r "$manifest_file" && ! -L "$manifest_file" ]]; then
    while IFS= read -r tagged_image; do
      local matched=0 ref
      for ref in "${allowed_refs[@]}"; do
        if [[ "$tagged_image" == "$ref" ]]; then
          matched=1
          break
        fi
      done
      [[ "$matched" == "1" ]] || return 1
    done < <(grep -E '(^|/)henukit-[a-z0-9-]+(:[0-9a-f]{40}|@sha256:[0-9a-f]{64})$' <<<"$running" || true)
  else
    while IFS= read -r tagged_image; do
      [[ "${tagged_image##*:}" == "$release_sha" ]] || return 1
    done < <(grep -E '^henukit-[a-z0-9-]+:[0-9a-f]{40}$' <<<"$running" || true)
  fi
}

degraded_baseline_matches() {
  local release_sha="$1"
  local expected_target actual_target image index service container actual_image
  [[ "$release_sha" =~ ^[0-9a-f]{40}$ ]] || return 1
  [[ -L "$current_release_link" ]] || return 1
  expected_target="$(cd "$release_root/$release_sha" 2>/dev/null && pwd -P)" || return 1
  actual_target="$(readlink -f "$current_release_link" 2>/dev/null)" || return 1
  [[ "$actual_target" == "$expected_target" ]] || return 1
  degraded_baseline_images_match "$release_sha"
}

degraded_baseline_images_match() {
  local release_sha="$1" image index service container actual_image expected_ref
  for image in "${base_images[@]}"; do
    if [[ "$image" == "henukit-portal-summary" ]]; then
      if release_has_service "$release_sha" "portal-summary"; then
        :
      elif [[ $? -eq 1 ]]; then
        continue
      else
        return 1
      fi
    fi
    container="henukit-${image#henukit-}-1"
    expected_ref="$(release_expected_image_ref "$release_sha" "$image")" || return 1
    actual_image="$(docker inspect --format '{{.Config.Image}}' "$container" 2>/dev/null)" || return 1
    [[ "$actual_image" == "$expected_ref" ]] || return 1
  done
  for ((index = 0; index < ${#conditional_services[@]}; index++)); do
    service="${conditional_services[$index]}"
    if release_has_service "$release_sha" "$service"; then
      container="henukit-${service}-1"
      expected_ref="$(release_expected_image_ref "$release_sha" "${conditional_images[$index]}")" || return 1
      actual_image="$(docker inspect --format '{{.Config.Image}}' "$container" 2>/dev/null)" || return 1
      [[ "$actual_image" == "$expected_ref" ]] || return 1
    fi
  done
  getwork_relay_matches "$release_sha" || return 1
}

validate_degraded_baseline_authority() {
  local release_sha="$1"
  local previous_dir="$release_root/$release_sha"
  local marker="$previous_dir/RELEASE_SHA"
  local compose="$previous_dir/docker-compose.henukit.release.yml"
  local helper="$previous_dir/bin/deploy-henukit-artifact.sh"
  local link_owner
  [[ "$release_sha" =~ ^[0-9a-f]{40}$ ]] ||
    die "declared degraded baseline SHA is invalid"
  [[ "$current_release_link" == /* && -L "$current_release_link" ]] ||
    die "degraded baseline current link must be an absolute symlink"
  link_owner="$(file_owner "$current_release_link")"
  [[ "$link_owner" == "0" ]] || die "degraded baseline current link must be owned by root"
  trusted_root_parent_chain "$current_release_link" "degraded baseline current link"
  trusted_root_file "$marker" "degraded baseline RELEASE_SHA"
  [[ "$(tr -d '[:space:]' < "$marker")" == "$release_sha" ]] ||
    die "degraded baseline RELEASE_SHA does not match the declared SHA"
  trusted_root_file "$compose" "degraded baseline Compose contract"
  trusted_root_file "$helper" "degraded baseline deployment helper"
  [[ -x "$helper" ]] || die "degraded baseline deployment helper must be executable"
}

release_has_service() {
  local release_sha="$1"
  local service_name="$2"
  local compose_file="$release_root/$release_sha/docker-compose.henukit.release.yml"
  [[ -r "$compose_file" ]] || return 2
  grep -Eq "^[[:space:]]{2}${service_name}:[[:space:]]*$" "$compose_file"
}

getwork_relay_matches() {
  local release_sha="$1"
  local state actual_image network_mode expected_bridge relay_environment
  if release_has_service "$release_sha" "getwork-mcp-relay"; then
    state=0
  else
    state=$?
  fi
  case "$state" in
    0)
      actual_image="$(docker inspect --format '{{.Config.Image}}' henukit-getwork-mcp-relay-1 2>/dev/null)" || return 1
      local expected_relay_image
      expected_relay_image="$(release_expected_image_ref "$release_sha" "henukit-career-opportunities")" || return 1
      [[ "$actual_image" == "$expected_relay_image" ]] || return 1
      network_mode="$(docker inspect --format '{{.HostConfig.NetworkMode}}' henukit-getwork-mcp-relay-1 2>/dev/null)" ||
        return 1
      [[ "$network_mode" == host ]] || return 1
      expected_bridge="$(docker network inspect bridge --format '{{(index .IPAM.Config 0).Gateway}}' 2>/dev/null)" ||
        return 1
      [[ "$expected_bridge" =~ ^([0-9]{1,3}\.){3}[0-9]{1,3}$ ]] || return 1
      relay_environment="$(docker inspect --format '{{range .Config.Env}}{{println .}}{{end}}' henukit-getwork-mcp-relay-1 2>/dev/null)" ||
        return 1
      [[ "$(grep -Fxc "GETWORK_RELAY_ADDR=${expected_bridge}:18101" <<<"$relay_environment")" -eq 1 ]] ||
        return 1
      [[ "$(grep -Fxc 'GETWORK_RELAY_UPSTREAM_URL=http://127.0.0.1:18100' <<<"$relay_environment")" -eq 1 ]] ||
        return 1
      ! docker ps -a --filter 'name=^/henukit-getwork-mcp-1$' --format '{{.Names}}' |
        grep -q . || return 1
      ss -ltnH | awk -v endpoint="${expected_bridge}:18101" '$4 == endpoint { found = 1 } END { exit !found }'
      getwork_relay_ingress_is_restricted || return 1
      ;;
    1) return 0 ;;
    *) return 1 ;;
  esac
}

configure_getwork_relay_ingress() {
  if preservation_enabled "$1"; then
    if release_has_service "$1" "getwork-mcp-relay"; then
      getwork_relay_ingress_is_restricted
    else
      [[ "$?" == 1 ]]
    fi
    return
  fi
  local release_sha="$1"
  local state bridge_address henu_subnet input_chain output_chain iptables_bin
  if release_has_service "$release_sha" "getwork-mcp-relay"; then
    state=0
  else
    state=$?
  fi
  [[ "$state" -eq 0 ]] || {
    [[ "$state" -eq 1 || "$state" -eq 2 ]]
    return
  }
  iptables_bin="$(command -v iptables)" || return 1
  bridge_address="$(docker network inspect bridge --format '{{(index .IPAM.Config 0).Gateway}}')" ||
    return 1
  henu_subnet="$(docker network inspect henukit_default --format '{{(index .IPAM.Config 0).Subnet}}')" ||
    return 1
  [[ "$bridge_address" =~ ^([0-9]{1,3}\.){3}[0-9]{1,3}$ &&
     "$henu_subnet" =~ ^([0-9]{1,3}\.){3}[0-9]{1,3}/[0-9]{1,2}$ ]] || return 1
  input_chain=HENUKIT-GETWORK-INGRESS
  output_chain=HENUKIT-GETWORK-OUTPUT
  "$iptables_bin" -N "$input_chain" 2>/dev/null || true
  "$iptables_bin" -F "$input_chain"
  "$iptables_bin" -A "$input_chain" -s "$henu_subnet" -j ACCEPT
  # A host connection to its own Docker bridge traverses lo but may retain the
  # primary host address as its source. OUTPUT still limits this path to root.
  "$iptables_bin" -A "$input_chain" -i lo -j ACCEPT
  "$iptables_bin" -A "$input_chain" -j REJECT
  while "$iptables_bin" -C INPUT -d "${bridge_address}/32" -p tcp --dport 18101 -j "$input_chain" 2>/dev/null; do
    "$iptables_bin" -D INPUT -d "${bridge_address}/32" -p tcp --dport 18101 -j "$input_chain"
  done
  "$iptables_bin" -I INPUT 1 -d "${bridge_address}/32" -p tcp --dport 18101 -j "$input_chain"

  "$iptables_bin" -N "$output_chain" 2>/dev/null || true
  "$iptables_bin" -F "$output_chain"
  "$iptables_bin" -A "$output_chain" -m owner --uid-owner 0 -j ACCEPT
  "$iptables_bin" -A "$output_chain" -j REJECT
  while "$iptables_bin" -C OUTPUT -d "${bridge_address}/32" -p tcp --dport 18101 -j "$output_chain" 2>/dev/null; do
    "$iptables_bin" -D OUTPUT -d "${bridge_address}/32" -p tcp --dport 18101 -j "$output_chain"
  done
  "$iptables_bin" -I OUTPUT 1 -d "${bridge_address}/32" -p tcp --dport 18101 -j "$output_chain"
  getwork_relay_ingress_is_restricted
}

getwork_relay_ingress_is_restricted() {
  local bridge_address henu_subnet input_jump output_jump
  bridge_address="$(docker network inspect bridge --format '{{(index .IPAM.Config 0).Gateway}}' 2>/dev/null)" ||
    return 1
  henu_subnet="$(docker network inspect henukit_default --format '{{(index .IPAM.Config 0).Subnet}}' 2>/dev/null)" ||
    return 1
  input_jump="-A INPUT -d ${bridge_address}/32 -p tcp -m tcp --dport 18101 -j HENUKIT-GETWORK-INGRESS"
  output_jump="-A OUTPUT -d ${bridge_address}/32 -p tcp -m tcp --dport 18101 -j HENUKIT-GETWORK-OUTPUT"
  [[ "$(iptables -S INPUT | awk '/^-A / { print; exit }')" == "$input_jump" ]] || return 1
  [[ "$(iptables -S OUTPUT | awk '/^-A / { print; exit }')" == "$output_jump" ]] || return 1
  [[ "$(iptables -S HENUKIT-GETWORK-INGRESS | grep -c '^-A ')" -eq 3 ]] || return 1
  iptables -C HENUKIT-GETWORK-INGRESS -s "$henu_subnet" -j ACCEPT || return 1
  iptables -C HENUKIT-GETWORK-INGRESS -i lo -j ACCEPT || return 1
  iptables -C HENUKIT-GETWORK-INGRESS -j REJECT || return 1
  [[ "$(iptables -S HENUKIT-GETWORK-OUTPUT | grep -c '^-A ')" -eq 2 ]] || return 1
  iptables -C HENUKIT-GETWORK-OUTPUT -m owner --uid-owner 0 -j ACCEPT || return 1
  iptables -C HENUKIT-GETWORK-OUTPUT -j REJECT
}

getwork_relay_contract_is_live() (
  local release_sha="$1"
  local state expected_bridge token unauthorized tools_response_file sources_response_file
  if release_has_service "$release_sha" "getwork-mcp-relay"; then
    state=0
  else
    state=$?
  fi
  case "$state" in
    1) return 0 ;;
    0) ;;
    *) return 1 ;;
  esac
  expected_bridge="$(docker network inspect bridge --format '{{(index .IPAM.Config 0).Gateway}}' 2>/dev/null)" ||
    return 1
  token="$(environment_value GETWORK_MCP_ACCESS_TOKEN)"
  [[ ${#token} -ge 32 && "$token" != *[[:space:]]* ]] || return 1
  unauthorized="$(curl --max-time 5 --noproxy '*' --silent --show-error --output /dev/null --write-out '%{http_code}' \
    --request POST --header 'Content-Type: application/json' \
    --data '{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}' \
    "http://${expected_bridge}:18101/mcp")" || return 1
  [[ "$unauthorized" == 401 ]] || return 1
  tools_response_file="$(mktemp "$state_root/.getwork-tools.XXXXXX")"
  sources_response_file="$(mktemp "$state_root/.getwork-sources.XXXXXX")"
  chmod 0600 "$tools_response_file" "$sources_response_file"
  trap 'rm -f -- "$tools_response_file" "$sources_response_file"' EXIT
  printf 'Authorization: Bearer %s\n' "$token" |
    curl --header @- --max-time 15 --max-filesize 1048576 --noproxy '*' \
    --fail --silent --show-error --output "$tools_response_file" \
    --request POST --header 'Content-Type: application/json' \
    --data '{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}' \
    "http://${expected_bridge}:18101/mcp" || return 1
  jq -e '.result.tools | map(.name) | sort == ["crawl_jobs","list_sources"]' \
    "$tools_response_file" >/dev/null || return 1
  printf 'Authorization: Bearer %s\n' "$token" |
    curl --header @- --max-time 15 --max-filesize 1048576 --noproxy '*' \
    --fail --silent --show-error --output "$sources_response_file" \
    --request POST --header 'Content-Type: application/json' \
    --data '{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"list_sources","arguments":{}}}' \
    "http://${expected_bridge}:18101/mcp" || return 1
  jq -e '
    [.result.content[] | select(.type == "text") | .text | fromjson | .sources[].key] | sort
    == ["alibaba","baidu","beike","bytedance","ctrip","dewu","didi","jd","kuaishou","meituan","netease","pdd","tencent","tencentmusic","tongcheng","vipshop","xfusion","xiaohongshu"]
  ' "$sources_response_file" >/dev/null
)

getwork_relay_is_healthy() {
  local release_sha="$1"
  local state
  if release_has_service "$release_sha" "getwork-mcp-relay"; then
    state=0
  else
    state=$?
  fi
  case "$state" in
    0) container_is_healthy henukit-getwork-mcp-relay-1 ;;
    1) return 0 ;;
    *) return 1 ;;
  esac
}

release_uses_account_portfolio() {
  release_has_service "$1" "account-portfolio"
}

container_is_healthy() {
  [[ "$(docker inspect --format '{{if .State.Health}}{{.State.Health.Status}}{{else}}none{{end}}' "$1" 2>/dev/null)" == "healthy" ]]
}

account_portfolio_is_healthy() {
  container_is_healthy "$account_portfolio_container"
}

legacy_runtime_is_absent() {
  local legacy_names
  legacy_names='^(henukit-)?(study-api|study-worker|quizcraft-api|quizcraft-web)(-|$)'
  ! docker ps -a --format '{{.Names}}' | grep -E "$legacy_names" >/dev/null
}

current_release_sha() {
  local running image line found_sha image_sha recorded_sha
  if [[ -f "$state_root/last-activated-sha" && -r "$state_root/last-activated-sha" && ! -L "$state_root/last-activated-sha" ]]; then
    recorded_sha="$(tr -d '[:space:]' < "$state_root/last-activated-sha")"
    if [[ "$recorded_sha" =~ ^[0-9a-f]{40}$ &&
          -f "$release_root/$recorded_sha/release-digest-manifest.json" &&
          ! -L "$release_root/$recorded_sha/release-digest-manifest.json" ]]; then
      if active_release_matches "$recorded_sha"; then
        printf '%s\n' "$recorded_sha"
        return 0
      fi
    fi
  fi
  running="$(list_running_images)" || return 1
  found_sha=""
  # The first Account Portfolio release must be able to roll back to the
  # preceding eight-image runtime, and a Notice/Food release must be able to
  # roll back to a runtime without those owners. Their presence is verified
  # separately from the stable base image set using each release's extracted
  # Compose contract.
  for image in "${base_images[@]}"; do
    [[ "$image" == "henukit-portal-summary" ]] && continue
    line="$(grep -m 1 -E "^${image}:[0-9a-f]{40}$" <<<"$running")" || return 1
    image_sha="${line##*:}"
    if [[ -z "$found_sha" ]]; then
      found_sha="$image_sha"
    elif [[ "$image_sha" != "$found_sha" ]]; then
      return 1
    fi
  done
  if release_has_service "$found_sha" "portal-summary"; then
    line="$(grep -m 1 -E '^henukit-portal-summary:[0-9a-f]{40}$' <<<"$running")" || return 1
    [[ "${line##*:}" == "$found_sha" ]] || return 1
  elif [[ $? -ne 1 ]]; then
    return 1
  fi
  printf '%s\n' "$found_sha"
}

verify_practice_flow() {
  local release_sha="$1"
  local catalog bank_id bank_version_id session_status answer_status probe_id
  catalog="$(curl --fail --silent --show-error "$public_base_url/api/v1/practice/catalog")" || return 1
  bank_id="$(jq -r '[.banks[] | select(.available == true and .question_count > 0)][0].bank_id // empty' <<<"$catalog")" || return 1
  bank_version_id="$(jq -r '[.banks[] | select(.available == true and .question_count > 0)][0].bank_version_id // empty' <<<"$catalog")" || return 1
  [[ "$bank_id" =~ ^[0-9a-f-]{36}$ && "$bank_version_id" =~ ^[0-9a-f-]{36}$ ]] || return 1
  # These malformed/nonexistent-resource probes cannot persist facts, but they
  # prove that both public command routes are present and reachable rather
  # than being stale 404s. The container probe below exercises real selection,
  # scoring, attempt, and statistics statements inside an explicit rollback.
  probe_id="11111111-1111-4111-8111-111111111111"
  session_status="$(curl --silent --show-error --output /dev/null --write-out '%{http_code}' \
    --request POST --header 'Content-Type: application/json' \
    --header "Idempotency-Key: release-practice-route-session-${release_sha}" \
    --data "{\"bank_id\":\"$probe_id\",\"bank_version_id\":\"$probe_id\",\"mode\":\"random\",\"question_count\":1}" \
    "$public_base_url/api/v1/practice/sessions")" || return 1
  [[ "$session_status" == "400" ]] || return 1
  answer_status="$(curl --silent --show-error --output /dev/null --write-out '%{http_code}' \
    --request POST --header 'Content-Type: application/json' \
    --header "Idempotency-Key: release-practice-route-answer-${release_sha}" \
    --data "{\"question_id\":\"$probe_id\",\"question_version_id\":\"$probe_id\",\"answer\":false}" \
    "$public_base_url/api/v1/practice/sessions/$probe_id/answers")" || return 1
  [[ "$answer_status" == "404" ]] || return 1
  docker exec henukit-quizcraft-1 /quizcraft verify-practice >/dev/null
}

verify_active_release() {
  local release_sha="$1"
  local account_portfolio_state account_status callback_status practice_state service index
  active_release_matches "$release_sha" || return 1
  legacy_runtime_is_absent || return 1
  if release_uses_account_portfolio "$release_sha"; then
    account_portfolio_state=0
  else
    account_portfolio_state=$?
  fi
  case "$account_portfolio_state" in
    0) account_portfolio_is_healthy || return 1 ;;
    1) ;;
    *) return 1 ;;
  esac
  for ((index = 0; index < ${#conditional_services[@]}; index++)); do
    service="${conditional_services[$index]}"
    if release_has_service "$release_sha" "$service"; then
      case "$service" in
        notice) container_is_healthy "$notice_container" || return 1 ;;
        food) container_is_healthy "$food_container" || return 1 ;;
        library) container_is_healthy "$library_container" || return 1 ;;
      esac
    fi
  done
  getwork_relay_is_healthy "$release_sha" || return 1
  getwork_relay_contract_is_live "$release_sha" || return 1
  if release_has_service "$release_sha" "portal-summary"; then
    container_is_healthy "henukit-portal-summary-1" || return 1
    docker exec henukit-portal-summary-1 /usr/local/bin/portal-summary verify-summary >/dev/null || return 1
  elif [[ $? -ne 1 ]]; then
    return 1
  fi
  curl --fail --silent --show-error "$public_base_url/api/v1/healthz" >/dev/null || return 1
  curl --fail --silent --show-error "$public_base_url/" >/dev/null || return 1
  curl --fail --silent --show-error "$public_base_url/practice" >/dev/null || return 1
  if release_has_service "$release_sha" "quizcraft"; then
    practice_state=0
  else
    practice_state=$?
  fi
  case "$practice_state" in
    0) verify_practice_flow "$release_sha" || return 1 ;;
    1) ;;
    *) return 1 ;;
  esac
  curl --fail --silent --show-error "$public_base_url/library" >/dev/null || return 1
  if [[ "$account_portfolio_state" -eq 0 ]]; then
    account_status="$(curl --silent --show-error --output /dev/null --write-out '%{http_code}' "$account_public_origin/api/v1/account/summary")" || return 1
    [[ "$account_status" =~ ^[234][0-9]{2}$ && "$account_status" != "404" ]] || return 1
    callback_status="$(curl --silent --show-error --output /dev/null --write-out '%{http_code}' \
      --request POST --header 'Content-Type: application/json' --data '{}' \
      "$account_public_origin/api/v1/payment-providers/easypay/notifications")" || return 1
    [[ "$callback_status" =~ ^4[0-9]{2}$ && "$callback_status" != "404" ]] || return 1
  fi
  [[ "$(curl --location --max-redirs 3 --silent --show-error --output /dev/null --write-out '%{http_code}' "$public_base_url/quiz/")" == "404" ]] ||
    return 1
  [[ "$(curl --location --max-redirs 3 --silent --show-error --output /dev/null --write-out '%{http_code}' "$public_base_url/study-api/healthz")" == "404" ]] ||
    return 1
}

wait_for_active_release() {
  local release_sha="$1"
  local attempt
  for ((attempt = 1; attempt <= active_release_attempts; attempt++)); do
    if verify_active_release "$release_sha"; then
      return 0
    fi
    if ((attempt < active_release_attempts)); then
      log "release $release_sha is not ready yet (attempt $attempt/$active_release_attempts)"
      sleep 2
    fi
  done
  return 1
}

preservation_contract_modes() {
  local sha="$1" contract prepared_backup
  for contract in "$state_root/rollback-contracts/pending/$sha" "$state_root/rollback-contracts/completed/$sha".*; do
    [[ -f "$contract" && ! -L "$contract" ]] || continue
    sed -n 's/^rollback_mode=\(preserve-existing.*\)$/\1/p' "$contract"
  done
  if [[ -f "$state_root/prepared/$sha" && ! -L "$state_root/prepared/$sha" ]]; then
    prepared_backup="$(tr -d '\r\n' < "$state_root/prepared/$sha")"
    if [[ "$prepared_backup" == "$backup_root/"* && "$prepared_backup" =~ ^/[A-Za-z0-9_./-]+$ &&
          -f "$prepared_backup.meta" && ! -L "$prepared_backup.meta" ]]; then
      sed -n 's/^preservation_mode=\(preserve-existing.*\)$/\1/p' "$prepared_backup.meta"
    fi
  fi
}

preservation_binding() {
  python3 -I - "$state_root/prepared/${1}.preserve-existing.json" <<'PRESERVATION_BINDING'
import hashlib,json,os,pathlib,stat,sys
p=pathlib.Path(sys.argv[1]);info=p.lstat()
assert stat.S_ISREG(info.st_mode) and info.st_uid==os.geteuid() and stat.S_IMODE(info.st_mode)==0o400
value={k:getattr(info,'st_'+k) for k in ('dev','ino','uid','gid','mode')}
value['sha256']=hashlib.sha256(p.read_bytes()).hexdigest()
print('preserve-existing:'+hashlib.sha256(json.dumps(value,sort_keys=True).encode()).hexdigest())
PRESERVATION_BINDING
}

preservation_enabled() {
  local receipt="$state_root/prepared/${1}.preserve-existing.json"
  [[ -e "$receipt" || -L "$receipt" || "${HENUKIT_PRESERVE_EXISTING_SHA:-}" == "$1" ||
     -n "$(preservation_contract_modes "$1")" ]]
}

verify_preservation() {
  local sha="$1" phase="${2:-check}" runtime_sha="${3:-$1}"
  preservation_enabled "$sha" || return 0
  [[ -z "$notice_url_plan" && -z "$recovery_baseline_sha" && "$env_file" == "$rollback_env_file" ]] || return 1
  local verifier="$script_dir/henukit-preserve-existing.py" binding expected
  trusted_helper "$verifier"
  python3 -I "$verifier" "$phase" --sha "$sha" --env-file "$env_file" \
    --receipt "$state_root/prepared/${sha}.preserve-existing.json" \
    --release-dir "$release_root/$runtime_sha" --role "$account_operator_role" || return 1
  binding="$(preservation_binding "$sha")" || return 1
  while IFS= read -r expected; do
    [[ -z "$expected" || "$expected" == "$binding" ]] || return 1
  done <<< "$(preservation_contract_modes "$sha")"
}

grant_account_operator_permissions() {
  if preservation_enabled "$1"; then
    verify_preservation "$1" runtime
    return
  fi
  local release_sha="$1"
  docker exec "$platform_core_container" grant-account-operator-role \
    --role-code "$account_operator_role" \
    --request-id "req_release_${release_sha}" \
    --reason "Account Portfolio production release $release_sha" || return 1
  log "Platform Core audited the Account Console permission grant for role $account_operator_role"
}

active_alias_transaction() {
  python3 -I - "$1" "${2:-}" "${3:-}" "$state_root" "$release_root" \
    "$compatibility_release_link" "$current_release_link" "$source_deploy_lock" \
    "$source_deploy_config" "$source_deploy_identity" "${BASH_SOURCE[0]}" <<'ACTIVE_ALIAS_TRANSACTION'
import fcntl, hashlib, json, os, pathlib, pwd, re, secrets, shlex, stat, sys

mode, candidate, previous, state, releases, primary, secondary, source, config, source_identity, program = sys.argv[1:]
state, releases, source, config = map(pathlib.Path, (state, releases, source, config))
inner, outer = map(pathlib.Path, (primary, secondary))
aliases = (inner,)
uid = os.geteuid()
anchor = pathlib.Path(os.path.commonpath([str(state), str(releases), str(inner.parent), str(outer.parent)]))

def require(value, message):
    if not value: raise RuntimeError(message)
def digest(value):
    return hashlib.sha256(json.dumps(value, sort_keys=True, separators=(",", ":")).encode()).hexdigest()
def metadata(info):
    return {"dev": info.st_dev, "ino": info.st_ino, "uid": info.st_uid, "gid": info.st_gid, "mode": stat.S_IMODE(info.st_mode)}
def sync(directory):
    fd = os.open(directory, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
    try: os.fsync(fd)
    finally: os.close(fd)
def sync_file(path):
    expected = metadata(trusted(path))
    fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW)
    try:
        require(metadata(os.fstat(fd)) == expected, "durable authority file changed before sync")
        os.fsync(fd)
        require(metadata(path.lstat()) == expected, "durable authority file changed during sync")
    finally: os.close(fd)
paths = (state, releases, inner, outer, source, config)
require(all(path.is_absolute() and ".." not in path.parts for path in paths) and inner != outer, "alias roots must be absolute and distinct")
production = tuple(map(pathlib.Path, ("/var/lib/henukit-actions-watch", "/opt/henukit-releases", "/opt/henukit/current",
    "/opt/henukit-current", "/run/lock/henukit-deploy.lock", "/etc/henukit-deploy/deploy.env")))
if any(path == expected for path, expected in zip(paths, production)):
    require(paths == production and uid == 0, "production aliases cannot be mixed with isolated overrides")
else:
    require(anchor != pathlib.Path("/") and anchor.lstat().st_uid == uid and stat.S_IMODE(anchor.lstat().st_mode) == 0o700,
            "isolated alias roots require a private deployment root")
def trusted(path, directory=False):
    info = path.lstat()
    require(info.st_uid == uid and not info.st_mode & 0o022 and
            (stat.S_ISDIR(info.st_mode) if directory else stat.S_ISREG(info.st_mode)), "untrusted alias authority path")
    if path == anchor: return info
    for parent in path.parents:
        if parent == anchor: break
        require(parent.is_relative_to(anchor), "alias authority escaped its root")
        entry = parent.lstat()
        require(stat.S_ISDIR(entry.st_mode) and entry.st_uid == uid and not entry.st_mode & 0o022, "untrusted alias parent")
    return info
def hashed(path):
    trusted(path)
    fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW)
    with os.fdopen(fd, "rb") as stream:
        before = os.fstat(stream.fileno())
        result = hashlib.sha256(stream.read()).hexdigest()
        after = os.fstat(stream.fileno())
        require((before.st_dev, before.st_ino, before.st_size, before.st_mtime_ns) ==
                (after.st_dev, after.st_ino, after.st_size, after.st_mtime_ns), "alias authority changed while reading")
    return result
def snapshot(path):
    trusted(path.parent, True)
    info = path.lstat()
    require(stat.S_ISLNK(info.st_mode) and info.st_uid == uid, "active alias must be an owned symlink")
    return {**metadata(info), "text": os.readlink(path), "mtime_ns": info.st_mtime_ns}
def alias_contract():
    path = state / "active-alias-contract.json"
    info = trusted(path)
    require(stat.S_IMODE(info.st_mode) == 0o400, "active alias contract must be immutable")
    value = json.loads(path.read_bytes())
    require(set(value) == {"format", "release_root", "inner", "outer", "outer_snapshot", "parents"} and
            value["format"] == "henukit-active-alias-forwarder-v1" and value["release_root"] == str(releases) and
            value["inner"] == str(inner) and value["outer"] == str(outer), "active alias topology requires an explicit versioned bootstrap")
    require(value["outer_snapshot"] == {**metadata(outer.lstat()), "text": os.readlink(outer)} and
            snapshot(outer)["text"] == str(inner), "fixed outer alias identity changed")
    require(set(value["parents"]) == {str(inner.parent), str(outer.parent)} and
            all(metadata(trusted(pathlib.Path(parent), True)) == expected for parent, expected in value["parents"].items()),
            "active alias topology parent changed")
    return {"identity": metadata(info), "sha256": hashed(path)}
def source_proof():
    require(config.is_relative_to(anchor) and source.is_relative_to(anchor), "source coordination escaped its root")
    info = trusted(config)
    config_group = pwd.getpwnam("henukit-deploy").pw_gid if anchor == pathlib.Path("/") else os.getegid()
    require(stat.S_IMODE(info.st_mode) in (0o400, 0o600) or
            (stat.S_IMODE(info.st_mode) == 0o640 and info.st_gid == config_group),
            "source deploy config differs from its protected authority profile")
    configured = "/run/lock/henukit-deploy.lock"
    for line in config.read_text().splitlines():
        match = re.match(r"\s*(?:export\s+)?HENUKIT_DEPLOY_LOCK_FILE\s*=(.*)$", line)
        if match:
            values = shlex.split(match.group(1), comments=True)
            require(len(values) == 1, "source lock configuration is not literal")
            configured = values[0]
    require(configured == str(source), "source protocol lock differs from its original config")
    parent = source.parent.lstat()
    if anchor == pathlib.Path("/"):
        account = pwd.getpwnam("henukit-deploy")
        owner, group = account.pw_uid, account.pw_gid
        require(source == pathlib.Path("/run/lock/henukit-deploy.lock") and stat.S_ISDIR(parent.st_mode)
                and parent.st_uid == 0 and stat.S_IMODE(parent.st_mode) == 0o1777, "original source lock parent changed")
    else:
        trusted(source.parent, True)
        owner, group = uid, os.getegid()
    info = source.lstat()
    require(stat.S_ISREG(info.st_mode) and info.st_uid == owner and info.st_gid == group
            and stat.S_IMODE(info.st_mode) == 0o640 and info.st_size == 0, "original source protocol lock is unavailable")
    return {"file": metadata(info), "parent": metadata(parent), "config_metadata": metadata(config.lstat()), "config_sha256": hashed(config),
            "alias_contract": alias_contract()}

trusted(state, True)
trusted(releases, True)
if mode == "source":
    print(json.dumps(source_proof(), sort_keys=True)); sys.exit(0)
frozen_source = json.loads(source_identity)
def locks():
    require(source_proof() == frozen_source, "source coordination identity changed")
    for fd, path in ((9, state / "watcher.lock"), (6, state), (7, source)):
        held, current = os.fstat(fd), path.lstat()
        require(metadata(held) == metadata(current), "inherited deployment lock inode changed")
        fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
locks()
if mode == "locks": sys.exit(0)
if mode == "sync":
    for path in (state, state / "rollback-contracts/pending", state / "rollback-contracts/completed"):
        trusted(path, True); sync(path)
    sys.exit(0)
require(re.fullmatch(r"[0-9a-f]{40}", candidate), "invalid active-alias release SHA")
target = releases / candidate
def release_proof(sha):
    directory = releases / sha
    trusted(directory, True)
    marker, compose = directory / "RELEASE_SHA", directory / "docker-compose.henukit.release.yml"
    result = {"directory": metadata(directory.lstat()), "marker_sha256": hashed(marker), "compose_sha256": hashed(compose)}
    require(marker.read_text().strip() == sha, "active-alias target RELEASE_SHA differs")
    return result
release_proof(candidate)
if mode == "check":
    for path in aliases: require(snapshot(path)["text"] == str(target), "active aliases disagree with the accepted runtime")
    sys.exit(0)
base_namespace = state / "active-aliases" / candidate
pending_contract = state / "rollback-contracts/pending" / candidate
if mode == "sync-contract":
    require(stat.S_IMODE(trusted(pending_contract).st_mode) == 0o400, "rollback contract must remain immutable")
    require(f"candidate_sha={candidate}" in pending_contract.read_text().splitlines(), "durable rollback contract differs")
    sync_file(pending_contract)
    sync(pending_contract.parent)
    sync(pending_contract.parent.parent)
    sync(state)
    sys.exit(0)
if pending_contract.exists() or pending_contract.is_symlink():
    contract_identity = metadata(trusted(pending_contract))
    namespace = base_namespace / digest({"identity": contract_identity, "sha256": hashed(pending_contract)})
else:
    require(base_namespace.exists(), "active alias attempt evidence is missing")
    trusted(base_namespace, True)
    attempts = []
    for path in base_namespace.iterdir():
        trusted(path, True)
        if not (path / "rolled-back.json").exists(): attempts.append(path)
    require(len(attempts) == 1, "active alias attempt is ambiguous or already rolled back")
    namespace = attempts[0]
def read(name):
    path = namespace / name
    if not path.exists():
        require(not path.is_symlink(), "alias audit is a dangling symlink"); return None
    info = trusted(path)
    require(stat.S_IMODE(info.st_mode) == 0o400, "alias audit lost its immutable mode")
    return json.loads(path.read_bytes())
def publish(name, value):
    require(not (namespace / name).exists() and not (namespace / name).is_symlink(), "alias audit already exists")
    temporary = namespace / (".audit-" + secrets.token_hex(12))
    fd = os.open(temporary, os.O_CREAT | os.O_EXCL | os.O_WRONLY | os.O_NOFOLLOW, 0o400)
    with os.fdopen(fd, "wb") as stream:
        stream.write((json.dumps(value, sort_keys=True, indent=2) + "\n").encode()); stream.flush(); os.fsync(stream.fileno())
    os.link(temporary, namespace / name, follow_symlinks=False); sync(namespace)
    temporary.unlink(); sync(namespace)
def approval_proof(path):
    info = trusted(path)
    require(stat.S_IMODE(info.st_mode) in (0o400, 0o600) and path.read_text().strip() == candidate,
            "alias attempt has no exact private approval")
    return {**metadata(info), "sha256": hashed(path)}

intent = read("intent.json") if namespace.exists() else None
if intent is None:
    require(mode in ("prepare", "links") and re.fullmatch(r"[0-9a-f]{40}", previous or ""), "active alias publication has no persisted baseline")
    before = {str(path): snapshot(path) for path in aliases}
    require(all(value["text"] == str(releases / previous) for value in before.values()), "active aliases do not own the declared previous release")
    contract = pending_contract
    contract_sha = hashed(contract)
    require(f"candidate_sha={candidate}" in contract.read_text().splitlines() and
            f"previous_sha={previous}" in contract.read_text().splitlines(), "alias baseline differs from rollback contract")
    for path in (namespace.parent.parent, namespace.parent, namespace):
        if not path.exists(): path.mkdir(mode=0o700); sync(path.parent)
        require(stat.S_IMODE(trusted(path, True).st_mode) == 0o700, "alias audit directory is not private")
    intent = {"format": "henukit-active-alias-v2", "candidate": candidate, "previous": previous,
        "writer_sha256": hashlib.sha256(pathlib.Path(program).read_bytes()).hexdigest(), "source": frozen_source,
        "rollback_contract_sha256": contract_sha, "rollback_contract_identity": metadata(contract.lstat()), "before": before,
        "approval": approval_proof(state / "approvals" / candidate),
        "parents": {str(path.parent): metadata(path.parent.lstat()) for path in aliases},
        "candidate_proof": release_proof(candidate), "previous_proof": release_proof(previous)}
    publish("intent.json", intent)
def verify():
    locks()
    require(intent.get("format") == "henukit-active-alias-v2" and re.fullmatch(r"[0-9a-f]{40}", intent.get("previous", ""))
            and set(intent.get("before", {})) == {str(path) for path in aliases}, "unsupported active alias journal")
    require(all(value["text"] == str(releases / intent["previous"]) for value in intent["before"].values()), "journal previous target escaped its release authority")
    require(intent["candidate"] == candidate and intent["source"] == frozen_source and
            intent["writer_sha256"] == hashlib.sha256(pathlib.Path(program).read_bytes()).hexdigest(), "active alias transaction identity changed")
    require(not previous or previous == intent["previous"], "active alias baseline changed")
    contracts = [pending_contract] if pending_contract.exists() or pending_contract.is_symlink() else list((state / "rollback-contracts/completed").glob(candidate + ".*"))
    matches = [path for path in contracts if metadata(trusted(path)) == intent["rollback_contract_identity"]
               and hashed(path) == intent["rollback_contract_sha256"]]
    require(len(matches) == 1, "active alias attempt lost its exact rollback contract")
    for parent, value in intent["parents"].items(): require(metadata(trusted(pathlib.Path(parent), True)) == value, "active alias parent changed")
    require(release_proof(candidate) == intent["candidate_proof"] and release_proof(intent["previous"]) == intent["previous_proof"], "active alias release authority changed")
def known(index, current):
    candidates = [intent["before"][str(aliases[index])]]
    for prefix in ("prepared", "restore-prepared"):
        record = read(f"{prefix}-{index}.json")
        if record: candidates.append(record["link"])
    return current in candidates
def change(index, destination, restoring=False):
    path = aliases[index]
    before = snapshot(path)
    require(known(index, before), "foreign active alias inode; refusing replacement")
    prefix = "restore-prepared" if restoring else "prepared"
    record = read(f"{prefix}-{index}.json")
    if record is None:
        temporary = path.parent / (".henukit-active-" + secrets.token_hex(12))
        temporary.symlink_to(destination)
        original = intent["before"][str(path)]
        if temporary.lstat().st_gid != original["gid"]: os.lchown(temporary, uid, original["gid"])
        sync(path.parent)
        record = {"path": str(temporary), "link": snapshot(temporary)}
        publish(f"{prefix}-{index}.json", record)
    temporary = pathlib.Path(record["path"])
    require(temporary.parent == path.parent and temporary.name.startswith(".henukit-active-") and record["link"]["text"] == destination, "prepared active alias identity differs")
    if before != record["link"]:
        require(temporary.is_symlink() and snapshot(temporary) == record["link"], "prepared active alias inode unavailable")
        verify(); require(snapshot(path) == before, "active alias changed before replacement")
        os.replace(temporary, path)
    sync(path.parent)
    require(snapshot(path) == record["link"], "active alias replacement ownership unproved")
    name = f"{'restored' if restoring else 'applied'}-{index}.json"
    if read(name) is None: publish(name, {"link": snapshot(path)})
verify()
if mode == "unconsumed":
    require(read("activation-started.json") is None and
            approval_proof(state / "approvals" / candidate) == intent["approval"],
            "pending approval is not the original unconsumed approval")
    sys.exit(0)
if mode == "consumed":
    require(read("activation-started.json") is None, "consumed activation attempt cannot be replayed")
    expected = {key: value for key, value in intent["approval"].items() if key != "mode"}
    consumed = []
    for path in (state / "approvals/consumed").glob(candidate + ".*"):
        proof = approval_proof(path)
        if {key: value for key, value in proof.items() if key != "mode"} == expected:
            require(proof["mode"] == 0o400, "consumed approval lost its immutable mode")
            consumed.append((path, proof))
    require(len(consumed) == 1, "activation lost its exact original consumed approval")
    path, proof = consumed[0]
    sync_file(path)
    sync(path.parent)
    sync(path.parent.parent)
    sync(state)
    publish("activation-started.json", {"intent_sha256": digest(intent), "approval_path": str(path), "approval": proof})
    sys.exit(0)
if mode == "prepare":
    require(not any(read(name) is not None for name in ("completed.json", "rolled-back.json", "prepared-0.json", "prepared-1.json",
                "restore-prepared-0.json", "restore-prepared-1.json")), "published active alias attempt requires reconciliation before any new activation")
    require(read("activation-started.json") is None and approval_proof(state / "approvals" / candidate) == intent["approval"],
            "activation requires its original unconsumed approval")
    require(all(snapshot(path) == intent["before"][str(path)] for path in aliases), "alias baseline changed before activation")
    sys.exit(0)
if read("rolled-back.json"):
    require(mode in ("restore", "restore-aliases"), "rolled-back active alias attempt cannot be replayed")
if mode in ("links", "marker"):
    require(not read("rolled-back.json"), "rolled-back alias transaction cannot activate")
    if mode == "links":
        for index, path in enumerate(aliases): change(index, str(target))
    for index, path in enumerate(aliases):
        require(snapshot(path)["text"] == str(target) and known(index, snapshot(path)), "active alias pair is incomplete or foreign")
elif mode in ("restore", "restore-aliases"):
    require(all(known(index, snapshot(path)) for index, path in enumerate(aliases)), "foreign alias prevents all rollback writes")
    for index in reversed(range(len(aliases))):
        path = aliases[index]
        if snapshot(path)["text"] != intent["before"][str(path)]["text"]:
            change(index, intent["before"][str(path)]["text"], True)
    target = releases / intent["previous"]
    require(all(snapshot(path)["text"] == str(target) and known(index, snapshot(path)) for index, path in enumerate(aliases)), "rollback alias pair did not converge")
else: require(mode == "prepare", "unknown active alias transaction action")
if mode in ("marker", "restore", "restore-aliases"):
    verify()
    marker = state / "last-activated-sha"
    if mode != "restore-aliases" and (not marker.exists() or marker.read_text().strip() != target.name):
        temporary = state / (".active-marker-" + secrets.token_hex(12))
        fd = os.open(temporary, os.O_CREAT | os.O_EXCL | os.O_WRONLY | os.O_NOFOLLOW, 0o600)
        with os.fdopen(fd, "wb") as stream:
            stream.write((target.name + "\n").encode()); stream.flush(); os.fsync(stream.fileno())
        os.replace(temporary, marker)
    sync(state)
    name = "completed.json" if mode == "marker" else "rolled-back.json"
    if read(name) is None: publish(name, {"intent_sha256": digest(intent), "active": target.name,
        "full_marker_preserved": mode == "restore-aliases", "after": {str(path): snapshot(path) for path in aliases}})
ACTIVE_ALIAS_TRANSACTION
}

record_activation() {
  local release_sha="$1"
  if [[ -e "$state_root/rollback-contracts/pending/$release_sha" ]]; then
    quizcraft_gate accept "$release_sha" || die "Core schema/consumer health could not be accepted"
  fi
  verify_active_release "$release_sha" || die "active-alias publication requires a verified running release"
  if [[ ! -e "$state_root/active-aliases/$release_sha" &&
        ! -e "$state_root/rollback-contracts/pending/$release_sha" &&
        -f "$state_root/last-activated-sha" &&
        "$(tr -d '\r\n' < "$state_root/last-activated-sha")" == "$release_sha" ]]; then
    trusted_root_file "$state_root/last-activated-sha" "activation marker"
    [[ "$(file_mode "$state_root/last-activated-sha")" == 600 || "$(file_mode "$state_root/last-activated-sha")" == 400 ]] ||
      die "activation marker must remain private"
    active_alias_transaction check "$release_sha" || die "recorded active aliases require reconciliation"
    return 0
  fi
  active_alias_transaction links "$release_sha" "${rollback_contract_previous_sha:-}" || die "active-alias publication requires reconciliation"
  verify_active_release "$release_sha" || die "runtime changed before the durable activation marker"
  active_alias_transaction marker "$release_sha" "${rollback_contract_previous_sha:-}" || die "durable active-alias marker did not converge"
  complete_rollback_state_contract "$release_sha" ||
    die "could not complete rollback state contract for activated release $release_sha"
}

ensure_account_portfolio_database() {
  # A long-lived PostgreSQL volume skips docker-entrypoint init scripts on
  # later releases. Creating this empty owner database before its backup makes
  # the first Account Portfolio cutover recoverable without deleting it on a
  # rollback to the preceding runtime.
  docker exec "$postgres_container" sh -ceu '
    if ! psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -Atqc \
      "SELECT 1 FROM pg_database WHERE datname = '\''account_portfolio'\''" | grep -qx 1; then
      createdb -U "$POSTGRES_USER" account_portfolio
    fi
  '
}

account_portfolio_schema_is_present() {
  docker exec "$postgres_container" sh -ceu \
    'psql -U "$POSTGRES_USER" -d account_portfolio -Atqc "$1"' sh \
    "SELECT to_regclass('public.account_portfolio_accounts') IS NOT NULL AND to_regclass('public.account_portfolio_points') IS NOT NULL AND to_regclass('public.account_portfolio_memberships') IS NOT NULL AND to_regclass('public.account_portfolio_point_ledger') IS NOT NULL AND to_regclass('public.account_portfolio_notifications') IS NOT NULL AND to_regclass('public.account_portfolio_tickets') IS NOT NULL AND to_regclass('public.account_portfolio_ticket_messages') IS NOT NULL AND to_regclass('public.account_portfolio_membership_orders') IS NOT NULL AND to_regclass('public.account_portfolio_service_nonces') IS NOT NULL AND to_regclass('public.account_portfolio_schema_migrations') IS NOT NULL"
}

# This companion owns only native Core DB gates; this watcher retains approval,
# artifacts, images, aliases, source lease and all existing rollback selection.
quizcraft_gate() {
  local action="$1" candidate="$2" previous="${3:-${rollback_contract_previous_sha:-}}"
  local runtime="$release_root/$candidate" archive="${runtime_archive:-}"
  local owner="${HENUKIT_QUIZCRAFT_RELEASE_OWNER:-$script_dir/henukit-quizcraft-release.py}"
  release_has_service "$candidate" quizcraft || { [[ "$?" == 1 ]]; return; }
  trusted_root_file "$owner" "QuizCraft release owner"
  trusted_root_parent_chain "$owner" "QuizCraft release owner"
  if [[ -z "$archive" ]]; then
    local receipt="$state_root/quizcraft-releases/$candidate/identity.json"
    trusted_root_file "$receipt" "QuizCraft original release identity"
    archive="$(python3 -I -c 'import json,sys;print(json.load(open(sys.argv[1]))["archive_path"])' "$receipt")" || return 1
  fi
  [[ -n "$previous" ]] || previous="$(current_release_sha)"
  export HENUKIT_QUIZCRAFT_RELEASE_OWNER="$owner"
  export HENUKIT_QUIZCRAFT_CANDIDATE_SHA="$candidate"
  export HENUKIT_QUIZCRAFT_PREVIOUS_SHA="$previous"
  export HENUKIT_QUIZCRAFT_RUNTIME="$runtime"
  export HENUKIT_QUIZCRAFT_ARCHIVE="$archive"
  export HENUKIT_QUIZCRAFT_STATE_ROOT="$state_root"
  export HENUKIT_QUIZCRAFT_BACKUP_ROOT="$backup_root"
  export HENUKIT_QUIZCRAFT_ENV_FILE="$env_file"
  python3 -I "$owner" "$action" --sha "$candidate" --previous-sha "$previous" \
    --release-dir "$runtime" --archive "$archive" --state-root "$state_root" \
    --env-file "$env_file" --backup-root "$backup_root"
}

prepare_backup() {
  local release_sha="$1"
  local refresh="${2:-no}"
  local marker="$state_root/prepared/$release_sha"
  local timestamp backup_file backup_sha backup_size database_version restored_counts
  local account_backup_file account_backup_sha account_backup_size account_schema_present account_restored_counts
  local marker_incoming expected_preservation_binding meta_preservation_count meta_preservation_modes preservation_mode=""

  # The host PG16 owner is not covered by either Compose dump. Run its
  # installed oneshot even on recovery paths that reuse a prepared marker.
  if [[ -n "$(environment_value QUIZCRAFT_V2_DATABASE_URL)" ]]; then
    systemctl start henukit-quizcraft-backup.service ||
      die "host QuizCraft PostgreSQL 16 backup verification failed"
  fi

  if [[ "$refresh" != "yes" && ( -e "$marker" || -L "$marker" ) ]]; then
    trusted_root_file "$marker" "prepared backup marker"
    [[ -s "$marker" ]] || die "prepared backup marker is empty"
    [[ "$(file_mode "$marker")" == "600" || "$(file_mode "$marker")" == "400" ]] ||
      die "prepared backup marker must have mode 600 or 400"
    backup_file="$(tr -d '\r\n' < "$marker")"
    [[ "$backup_file" == "$backup_root/"* ]] || die "prepared backup path is outside HENUKIT_BACKUP_ROOT"
    [[ -s "$backup_file" && -s "$backup_file.sha256" && -s "$backup_file.meta" ]] ||
      die "prepared backup evidence is incomplete"
    trusted_root_file "$backup_file" "prepared Platform backup"
    trusted_root_file "$backup_file.sha256" "prepared Platform backup checksum"
    trusted_root_file "$backup_file.meta" "prepared backup metadata"
    account_backup_file="$(awk -F= '$1 == "account_portfolio_backup" { print substr($0, index($0, "=") + 1); exit }' "$backup_file.meta")"
    [[ "$account_backup_file" == "$backup_root/"* ]] || die "prepared Account Portfolio backup evidence is incomplete"
    [[ -s "$account_backup_file" && -s "$account_backup_file.sha256" ]] ||
      die "prepared Account Portfolio backup evidence is incomplete"
    trusted_root_file "$account_backup_file" "prepared Account Portfolio backup"
    trusted_root_file "$account_backup_file.sha256" "prepared Account Portfolio backup checksum"
    (cd "$backup_root" && sha256sum -c "$(basename "$backup_file").sha256") >&2 ||
      die "prepared backup checksum verification failed"
    (cd "$backup_root" && sha256sum -c "$(basename "$account_backup_file").sha256") >&2 ||
      die "prepared Account Portfolio backup checksum verification failed"
    if preservation_enabled "$release_sha"; then
      expected_preservation_binding="$(preservation_binding "$release_sha")" ||
        die "could not calculate preservation binding for prepared backup reuse"
      [[ "$expected_preservation_binding" =~ ^preserve-existing:[0-9a-f]{64}$ ]] ||
        die "could not calculate preservation binding for prepared backup reuse"
      meta_preservation_count="$(grep -c '^preservation_mode=' "$backup_file.meta" || true)"
      meta_preservation_modes="$(sed -n 's/^preservation_mode=\(.*\)$/\1/p' "$backup_file.meta")"
      if [[ "$meta_preservation_count" != "1" || "$meta_preservation_modes" != "$expected_preservation_binding" ]]; then
        log "prepared backup does not match the current preservation binding; refreshing it"
      else
        prepared_backup_file="$backup_file"
        prepared_account_portfolio_backup_file="$account_backup_file"
        return
      fi
    else
      prepared_backup_file="$backup_file"
      prepared_account_portfolio_backup_file="$account_backup_file"
      return
    fi
  fi

  timestamp="$(date -u +%Y%m%dT%H%M%SZ)"
  backup_file="$backup_root/platform-${timestamp}-${release_sha:0:12}-$$.dump"
  account_backup_file="$backup_root/account-portfolio-${timestamp}-${release_sha:0:12}-$$.dump"
  log "creating Platform database backup $backup_file"
  docker exec "$postgres_container" sh -ceu \
    'pg_dump -U "$POSTGRES_USER" -d platform -Fc' > "$backup_file"
  [[ -s "$backup_file" ]] || die "Platform database backup is empty"
  chmod 0600 "$backup_file"
  (
    cd "$backup_root"
    sha256sum "$(basename "$backup_file")" > "$(basename "$backup_file").sha256"
  )
  backup_sha="$(awk '{print $1}' "$backup_file.sha256")"
  backup_size="$(wc -c < "$backup_file" | tr -d '[:space:]')"
  database_version="$(
    docker exec "$postgres_container" sh -ceu \
      'psql -U "$POSTGRES_USER" -d platform -Atqc "SHOW server_version"'
  )"

  ensure_account_portfolio_database
  account_schema_present="$(account_portfolio_schema_is_present)"
  [[ "$account_schema_present" == "t" || "$account_schema_present" == "f" ]] ||
    die "Account Portfolio schema presence check returned an invalid value"
  log "creating Account Portfolio database backup $account_backup_file"
  docker exec "$postgres_container" sh -ceu \
    'pg_dump -U "$POSTGRES_USER" -d account_portfolio -Fc' > "$account_backup_file"
  [[ -s "$account_backup_file" ]] || die "Account Portfolio database backup is empty"
  chmod 0600 "$account_backup_file"
  (
    cd "$backup_root"
    sha256sum "$(basename "$account_backup_file")" > "$(basename "$account_backup_file").sha256"
  )
  account_backup_sha="$(awk '{print $1}' "$account_backup_file.sha256")"
  account_backup_size="$(wc -c < "$account_backup_file" | tr -d '[:space:]')"

  restore_database="henukit_verify_${release_sha:0:8}_$$"
  docker exec "$postgres_container" sh -ceu \
    'createdb -U "$POSTGRES_USER" -T template0 "$1"' sh "$restore_database"
  docker exec -i "$postgres_container" sh -ceu \
    'pg_restore --exit-on-error --no-owner --no-privileges -U "$POSTGRES_USER" -d "$1"' \
    sh "$restore_database" < "$backup_file"
  restored_counts="$(
    docker exec "$postgres_container" sh -ceu \
      'psql -U "$POSTGRES_USER" -d "$1" -Atqc "$2"' \
      sh "$restore_database" \
      "SELECT (SELECT count(*) FROM users)::text || ',' || (SELECT count(*) FROM oauth_clients)::text || ',' || (SELECT count(*) FROM sessions)::text"
  )"
  [[ "$restored_counts" =~ ^[0-9]+,[0-9]+,[0-9]+$ ]] ||
    die "isolated restore key-table count check failed"
  docker exec "$postgres_container" sh -ceu \
    'dropdb -U "$POSTGRES_USER" "$1"' sh "$restore_database"
  restore_database=""

  restore_account_database="henukit_account_verify_${release_sha:0:8}_$$"
  docker exec "$postgres_container" sh -ceu \
    'createdb -U "$POSTGRES_USER" -T template0 "$1"' sh "$restore_account_database"
  docker exec -i "$postgres_container" sh -ceu \
    'pg_restore --exit-on-error --no-owner --no-privileges -U "$POSTGRES_USER" -d "$1"' \
    sh "$restore_account_database" < "$account_backup_file"
  if [[ "$account_schema_present" == "t" ]]; then
    account_restored_counts="$(
      docker exec "$postgres_container" sh -ceu \
        'psql -U "$POSTGRES_USER" -d "$1" -Atqc "$2"' \
        sh "$restore_account_database" \
        "SELECT (SELECT count(*) FROM account_portfolio_accounts)::text || ',' || (SELECT count(*) FROM account_portfolio_points)::text || ',' || (SELECT count(*) FROM account_portfolio_memberships)::text || ',' || (SELECT count(*) FROM account_portfolio_point_ledger)::text || ',' || (SELECT count(*) FROM account_portfolio_notifications)::text || ',' || (SELECT count(*) FROM account_portfolio_tickets)::text || ',' || (SELECT count(*) FROM account_portfolio_ticket_messages)::text || ',' || (SELECT count(*) FROM account_portfolio_membership_orders)::text || ',' || (SELECT count(*) FROM account_portfolio_service_nonces)::text || ',' || (SELECT count(*) FROM account_portfolio_schema_migrations)::text"
    )"
    [[ "$account_restored_counts" =~ ^[0-9]+,[0-9]+,[0-9]+,[0-9]+,[0-9]+,[0-9]+,[0-9]+,[0-9]+,[0-9]+,[0-9]+$ ]] ||
      die "isolated Account Portfolio restore count check failed"
  else
    account_restored_counts="$(
      docker exec "$postgres_container" sh -ceu \
        'psql -U "$POSTGRES_USER" -d "$1" -Atqc "$2"' \
        sh "$restore_account_database" \
        "SELECT to_regclass('public.account_portfolio_accounts') IS NOT NULL"
    )"
    [[ "$account_restored_counts" == "f" ]] ||
      die "isolated empty Account Portfolio database restore check failed"
  fi
  docker exec "$postgres_container" sh -ceu \
    'dropdb -U "$POSTGRES_USER" "$1"' sh "$restore_account_database"
  restore_account_database=""

  if preservation_enabled "$release_sha"; then
    preservation_mode="$(preservation_binding "$release_sha")" ||
      die "could not calculate preservation binding for refreshed backup"
    [[ "$preservation_mode" =~ ^preserve-existing:[0-9a-f]{64}$ ]] ||
      die "could not calculate preservation binding for refreshed backup"
  fi
  {
    printf 'release_sha=%s\n' "$release_sha"
    if [[ -n "$preservation_mode" ]]; then
      printf 'preservation_mode=%s\n' "$preservation_mode"
    fi
    printf 'created_at_utc=%s\n' "$timestamp"
    printf 'sha256=%s\n' "$backup_sha"
    printf 'size_bytes=%s\n' "$backup_size"
    printf 'postgres_version=%s\n' "$database_version"
    printf 'restored_counts_users_oauth_clients_sessions=%s\n' "$restored_counts"
    printf 'account_portfolio_backup=%s\n' "$account_backup_file"
    printf 'account_portfolio_sha256=%s\n' "$account_backup_sha"
    printf 'account_portfolio_size_bytes=%s\n' "$account_backup_size"
    printf 'account_portfolio_schema_before_release=%s\n' "$account_schema_present"
    printf 'account_portfolio_restored_counts=%s\n' "$account_restored_counts"
  } > "$backup_file.meta"
  chmod 0600 "$backup_file.sha256" "$account_backup_file.sha256" "$backup_file.meta"

  marker_incoming="$state_root/prepared/.${release_sha}.$$"
  printf '%s\n' "$backup_file" > "$marker_incoming"
  chmod 0600 "$marker_incoming"
  mv "$marker_incoming" "$marker"
  prepared_backup_file="$backup_file"
  prepared_account_portfolio_backup_file="$account_backup_file"
}

release_is_approved() {
  local release_sha="$1"
  local approval="$state_root/approvals/$release_sha"
  local approval_mode approval_owner
  [[ -e "$approval" || -L "$approval" ]] || return 1
  trusted_root_file "$approval" "exact-SHA approval"
  approval_mode="$(file_mode "$approval")"
  approval_owner="$(file_owner "$approval")"
  [[ "$approval_mode" == "600" || "$approval_mode" == "400" ]] || return 1
  [[ "$approval_owner" == "0" ]] || return 1
  [[ "$(tr -d '\r\n' < "$approval")" == "$release_sha" ]]
}

validate_recovery_source_binding() {
  local release_sha="$1"
  local expected_identity="$2"
  local binding="$state_root/prepared/${release_sha}.artifact-source"
  local binding_mode
  trusted_root_file "$binding" "recovery artifact source binding"
  binding_mode="$(file_mode "$binding")"
  [[ "$binding_mode" == "600" || "$binding_mode" == "400" ]] ||
    die "recovery artifact source binding must have mode 600 or 400"
  [[ "$(tr -d '\r\n' < "$binding")" == "$expected_identity" ]] ||
    die "recovery approval is not bound to the selected artifact identity"
}

validate_recovery_baseline_binding() {
  local release_sha="$1"
  local expected_baseline="$2"
  local binding="$state_root/prepared/${release_sha}.recovery-baseline"
  local binding_mode
  trusted_root_file "$binding" "recovery baseline binding"
  binding_mode="$(file_mode "$binding")"
  [[ "$binding_mode" == "600" || "$binding_mode" == "400" ]] ||
    die "recovery baseline binding must have mode 600 or 400"
  [[ "$(tr -d '\r\n' < "$binding")" == "$expected_baseline" ]] ||
    die "recovery approval is not bound to baseline $expected_baseline"
}

consume_approval() {
  local release_sha="$1"
  local approval="$state_root/approvals/$release_sha"
  local consumed="$state_root/approvals/consumed/${release_sha}.$(date -u +%Y%m%dT%H%M%SZ).$$"
  release_is_approved "$release_sha" || die "exact-SHA approval disappeared before activation"
  mv "$approval" "$consumed"
  chmod 0400 "$consumed"
  active_alias_transaction consumed "$release_sha" ||
    die "original approval consumption requires reconciliation before activation"
}

require_activation_disk_headroom() {
  local available_kib required_kib
  available_kib="$(df -Pk "$staging_root" | awk 'NR == 2 { print $4 }')"
  [[ "$available_kib" =~ ^[0-9]+$ ]] ||
    die "could not determine activation disk headroom for $staging_root"
  required_kib=$((minimum_activation_free_mib * 1024))
  ((available_kib >= required_kib)) ||
    die "activation requires at least ${minimum_activation_free_mib} MiB free on the artifact filesystem; approval remains unconsumed"
  log "activation disk headroom verified: $((available_kib / 1024)) MiB free"
}

github_branch_head() {
  gh api "repos/$repo/branches/$branch" --jq '.commit.sha'
}

verify_release_is_branch_ancestor() {
  local candidate_sha="$1"
  local branch_head compare_row compare_status behind_by base_sha merge_base_sha
  [[ "$candidate_sha" =~ ^[0-9a-f]{40}$ ]] ||
    die "target release SHA must be a full lowercase Git SHA"
  branch_head="$(github_branch_head)" ||
    die "could not determine current $branch head SHA from GitHub"
  [[ "$branch_head" =~ ^[0-9a-f]{40}$ ]] ||
    die "GitHub returned an invalid $branch head SHA"
  if [[ "$branch_head" == "$candidate_sha" ]]; then
    return 0
  fi
  compare_row="$(
    gh api "repos/$repo/compare/${candidate_sha}...${branch}?per_page=1" \
      --jq '[(.status // ""), ((.behind_by // -1) | tostring), (.base_commit.sha // ""), (.merge_base_commit.sha // "")] | @tsv'
  )" || die "requested release $candidate_sha could not be verified as an ancestor of $branch"
  IFS=$'\t' read -r compare_status behind_by base_sha merge_base_sha <<< "$compare_row"
  if [[ ( "$compare_status" == "identical" || "$compare_status" == "ahead" ) &&
        "$behind_by" == "0" &&
        "$base_sha" == "$candidate_sha" &&
        "$merge_base_sha" == "$candidate_sha" ]]; then
    return 0
  fi
  die "requested release $candidate_sha is not an ancestor of $branch (compare status: ${compare_status:-unknown})"
}

rollback_contract_previous_sha=""
rollback_contract_candidate_sha=""
rollback_contract_compose_sha=""
rollback_contract_env_sha=""
rollback_contract_materials_sha=""
rollback_contract_materials_path_state=""
rollback_contract_deploy_webhook_state=""
rollback_contract_mode=""
pending_approved_release_sha=""
rollback_reconciliation_handled="0"

rollback_state_contract_matches() {
  local target="$1"
  local candidate_sha="$2"
  local previous_sha="$3"
  local path_state="$4"
  local deploy_state="$5"
  local contract_mode="$6"
  local compose_sha="$7"
  local env_sha="$8"
  local materials_sha="$9"
  [[ -f "$target" && ! -L "$target" ]] || return 1
  [[ "$(file_owner "$target")" == "$(id -u)" ]] || return 1
  [[ "$(file_mode "$target")" == "400" ]] || return 1
  [[ "$(grep -Fxc "candidate_sha=$candidate_sha" "$target" || true)" == "1" ]] || return 1
  [[ "$(grep -Fxc "previous_sha=$previous_sha" "$target" || true)" == "1" ]] || return 1
  [[ "$(grep -Fxc "materials_path_state=$path_state" "$target" || true)" == "1" ]] || return 1
  [[ "$(grep -Fxc "deploy_webhook_state=$deploy_state" "$target" || true)" == "1" ]] || return 1
  [[ "$(grep -Fxc "rollback_mode=$contract_mode" "$target" || true)" == "1" ]] || return 1
  [[ "$(grep -Fxc "previous_compose_sha256=$compose_sha" "$target" || true)" == "1" ]] || return 1
  [[ "$(grep -Fxc "rollback_env_sha256=$env_sha" "$target" || true)" == "1" ]] || return 1
  [[ "$(grep -Fxc "materials_manifest_sha256=$materials_sha" "$target" || true)" == "1" ]] || return 1
  [[ "$(wc -l < "$target" | tr -d '[:space:]')" == "8" ]]
}

persist_rollback_state_contract() {
  local candidate_sha="$1"
  local previous_sha="$2"
  local path_state="$3"
  local deploy_state="$4"
  local contract_mode="$5"
  local compose_sha="$6"
  local env_sha="$7"
  local materials_sha="$8"
  local target="$state_root/rollback-contracts/pending/$candidate_sha"
  local incoming="$state_root/rollback-contracts/pending/.${candidate_sha}.$$"
  if [[ -e "$target" ]]; then
    rollback_state_contract_matches \
      "$target" "$candidate_sha" "$previous_sha" "$path_state" "$deploy_state" \
      "$contract_mode" "$compose_sha" "$env_sha" "$materials_sha" || return 1
    active_alias_transaction sync-contract "$candidate_sha"
    return
  fi
  umask 077
  {
    printf 'candidate_sha=%s\n' "$candidate_sha"
    printf 'previous_sha=%s\n' "$previous_sha"
    printf 'materials_path_state=%s\n' "$path_state"
    printf 'deploy_webhook_state=%s\n' "$deploy_state"
    printf 'rollback_mode=%s\n' "$contract_mode"
    printf 'previous_compose_sha256=%s\n' "$compose_sha"
    printf 'rollback_env_sha256=%s\n' "$env_sha"
    printf 'materials_manifest_sha256=%s\n' "$materials_sha"
  } > "$incoming"
  chmod 0400 "$incoming"
  mv "$incoming" "$target"
  active_alias_transaction sync-contract "$candidate_sha"
}

load_rollback_state_contract() {
  local candidate_sha="$1"
  local target="$state_root/rollback-contracts/pending/$candidate_sha"
  local previous_sha path_state deploy_state contract_mode compose_sha env_sha materials_sha
  previous_sha="$(awk -F= '$1 == "previous_sha" {print $2}' "$target" 2>/dev/null)"
  path_state="$(awk -F= '$1 == "materials_path_state" {print $2}' "$target" 2>/dev/null)"
  deploy_state="$(awk -F= '$1 == "deploy_webhook_state" {print $2}' "$target" 2>/dev/null)"
  contract_mode="$(awk -F= '$1 == "rollback_mode" {print $2}' "$target" 2>/dev/null)"
  compose_sha="$(awk -F= '$1 == "previous_compose_sha256" {print $2}' "$target" 2>/dev/null)"
  env_sha="$(awk -F= '$1 == "rollback_env_sha256" {print $2}' "$target" 2>/dev/null)"
  materials_sha="$(awk -F= '$1 == "materials_manifest_sha256" {print $2}' "$target" 2>/dev/null)"
  [[ "$previous_sha" =~ ^[0-9a-f]{40}$ ]] || return 1
  [[ "$path_state" == "enabled" || "$path_state" == "disabled" ]] || return 1
  [[ "$deploy_state" == "active" || "$deploy_state" == "absent" ]] || return 1
  [[ "$contract_mode" == "normal" || "$contract_mode" == "degraded" || "$contract_mode" =~ ^preserve-existing:[0-9a-f]{64}$ ]] || return 1
  [[ "$compose_sha" =~ ^[0-9a-f]{64}$ && "$env_sha" =~ ^[0-9a-f]{64}$ &&
     "$materials_sha" =~ ^[0-9a-f]{64}$ ]] || return 1
  rollback_state_contract_matches \
    "$target" "$candidate_sha" "$previous_sha" "$path_state" "$deploy_state" \
    "$contract_mode" "$compose_sha" "$env_sha" "$materials_sha" || return 1
  rollback_contract_candidate_sha="$candidate_sha"
  rollback_contract_previous_sha="$previous_sha"
  rollback_contract_materials_path_state="$path_state"
  rollback_contract_deploy_webhook_state="$deploy_state"
  rollback_contract_mode="$contract_mode"
  rollback_contract_compose_sha="$compose_sha"
  rollback_contract_env_sha="$env_sha"
  rollback_contract_materials_sha="$materials_sha"
}

complete_rollback_state_contract() {
  local candidate_sha="$1"
  local pending="$state_root/rollback-contracts/pending/$candidate_sha"
  local completed timestamp sequence
  [[ -e "$pending" ]] || return 0
  timestamp="$(date -u +%Y%m%dT%H%M%SZ)"
  sequence=0
  while :; do
    completed="$state_root/rollback-contracts/completed/${candidate_sha}.${timestamp}.$$.$sequence"
    [[ -e "$completed" ]] || break
    sequence=$((sequence + 1))
  done
  mv "$pending" "$completed" || return 1
  active_alias_transaction sync || return 1
  if [[ "$pending_approved_release_sha" == "$candidate_sha" ]]; then
    pending_approved_release_sha=""
  fi
}

trusted_rollback_file() {
  local path="$1"
  [[ -f "$path" && -r "$path" && ! -L "$path" ]] || return 1
  [[ "$(file_owner "$path")" == "0" ]] || return 1
  (( (8#$(file_mode "$path") & 8#022) == 0 )) || return 1
  trusted_root_parent_chain "$path" "rollback file"
}

systemd_unit_load_state() {
  systemctl show -p LoadState --value "$1" 2>/dev/null
}

systemd_unit_active_state() {
  systemctl show -p ActiveState --value "$1" 2>/dev/null
}

materials_path_state() {
  systemctl is-enabled henukit-materials-webhook.path 2>/dev/null || true
}

deploy_webhook_state() {
  local load_state
  load_state="$(systemd_unit_load_state henukit-deploy-webhook.service)" || return 1
  if [[ "$load_state" == "not-found" ]]; then
    printf 'absent\n'
  elif [[ "$load_state" == "loaded" &&
          "$(systemd_unit_active_state henukit-deploy-webhook.service)" == "active" ]]; then
    printf 'active\n'
  else
    return 1
  fi
}

materials_control_plane_matches() {
  local expected_path_state="$1"
  local expected_deploy_webhook_state="$2"
  local unit load_state actual_path_state actual_deploy_webhook_state
  for unit in \
    henukit-materials-webhook.service \
    henukit-materials-runner.service \
    henukit-materials-webhook.path; do
    load_state="$(systemd_unit_load_state "$unit")" || return 1
    [[ "$load_state" == "loaded" ]] || return 1
  done
  [[ "$(systemd_unit_active_state henukit-materials-webhook.service)" == "active" ]] || return 1
  [[ "$(systemd_unit_active_state henukit-materials-runner.service)" == "inactive" ]] || return 1
  actual_path_state="$(materials_path_state)"
  [[ "$actual_path_state" == "$expected_path_state" ]] || return 1
  actual_deploy_webhook_state="$(deploy_webhook_state)" || return 1
  [[ "$actual_deploy_webhook_state" == "$expected_deploy_webhook_state" ]]
}

quiesce_materials_control_plane() {
  systemctl disable --now henukit-materials-webhook.path >/dev/null 2>&1 || return 1
  wait_for_materials_runner_inactive || return 1
  materials_control_plane_matches disabled "$rollback_contract_deploy_webhook_state"
}

wait_for_materials_runner_inactive() {
  local attempt
  for ((attempt = 1; attempt <= 30; attempt++)); do
    if [[ "$(systemd_unit_active_state henukit-materials-runner.service)" == "inactive" ]]; then
      return 0
    fi
    ((attempt < 30)) && sleep 2
  done
  return 1
}

restore_materials_control_plane() {
  systemctl daemon-reload || return 1
  wait_for_materials_runner_inactive || return 1
  systemctl restart henukit-materials-webhook.service || return 1
  if [[ "$rollback_contract_deploy_webhook_state" == "active" ]]; then
    [[ "$(systemd_unit_load_state henukit-deploy-webhook.service)" == "loaded" ]] || return 1
    systemctl restart henukit-deploy-webhook.service || return 1
  fi
  case "$rollback_contract_materials_path_state" in
    enabled) systemctl enable --now henukit-materials-webhook.path >/dev/null 2>&1 || return 1 ;;
    disabled) systemctl disable --now henukit-materials-webhook.path >/dev/null 2>&1 || return 1 ;;
    *) return 1 ;;
  esac
  wait_for_materials_runner_inactive || return 1
  materials_control_plane_matches \
    "$rollback_contract_materials_path_state" \
    "$rollback_contract_deploy_webhook_state"
}

capture_materials_operational_state() {
  local materials_path deploy_state
  materials_path="$(materials_path_state)"
  [[ "$materials_path" == "enabled" || "$materials_path" == "disabled" ]] || return 1
  deploy_state="$(deploy_webhook_state)" || return 1
  materials_control_plane_matches "$materials_path" "$deploy_state" || return 1
  rollback_contract_materials_path_state="$materials_path"
  rollback_contract_deploy_webhook_state="$deploy_state"
}

# The materials runtime is installed into fixed system paths, outside any release
# directory, so rolling the containers back does not undo it. materials-runtime/
# install.sh copies each target it is about to overwrite into this root first,
# and refuses to continue unless the copy is root-owned, so the root holds
# exactly the files the candidate replaced -- including when the install died
# partway through its target list. An empty root means it replaced nothing; a
# root that is not there at all means something removed it, because the watcher
# creates it before the helper runs.
#
# Reading that record rather than snapshotting the paths ourselves keeps the two
# in step: the record is written from install.sh's own target list, at the moment
# each target is replaced, so it describes what was actually replaced rather than
# what a second copy of that list here would guess. install.sh keeps a target's
# first backup and skips it afterwards, so a record left by an earlier activation
# of the same SHA would describe a different previous release; the record is
# cleared before the helper runs for exactly that reason.
#
# This does trust the candidate's own helper to have written the record. That
# widens nothing: the watcher already runs that helper, and that install.sh, as
# root. Reading data written by code it has already executed adds no new trust.
materials_runtime_backup_root() {
  printf '%s/runtime-backups/%s\n' "$materials_root" "$1"
}

# The three trees install.sh installs into. It writes two others: the record
# root itself, which is not an install target, and /etc/henukit-deploy, which
# this unit's ReadWritePaths deliberately withhold. A record naming anything
# else is one this watcher cannot replay, so it fails the rollback rather than
# being quietly skipped.
materials_runtime_target_is_restorable() {
  local target="$1"
  # A record is built from install.sh's own target paths, so a traversal
  # component can only mean the record was tampered with.
  case "$target" in
    */../* | */..) return 1 ;;
  esac
  case "$target" in
    /usr/local/bin/henukit-* | /usr/local/libexec/henukit/* | /etc/systemd/system/henukit-*) ;;
    *) return 1 ;;
  esac
  [[ ! -d "$materials_runtime_prefix$target" ]]
}

# Clear whatever an earlier attempt at this SHA left behind and create the root
# the helper will fill. install.sh keeps a target's first backup and skips it
# afterwards, so a record carried over from an earlier attempt would describe
# whatever release preceded that one. Creating it here rather than letting
# install.sh create it is what makes a missing record meaningful: every
# persisted normal contract has one, so its absence at rollback time means it
# was removed, not that the install never got that far.
reset_materials_runtime_record() {
  local root
  root="$(materials_runtime_backup_root "$1")"
  rm -rf -- "$root" || return 1
  # -m applies to the leaf only, so the shared parent is created explicitly
  # rather than being left at whatever the default mode gives it.
  install -d -m 0700 "$(dirname "$root")" || return 1
  install -d -m 0700 "$root" || return 1
  # Checked here rather than at rollback time: trusted_root_parent_chain dies,
  # and dying partway through a rollback would skip both the staging cleanup and
  # the caller's report of why the rollback failed. It runs after the directory
  # exists, because the chain it walks includes the parent just created.
  trusted_root_parent_chain "$root" "materials runtime record"
}

# Put back whatever the candidate's runtime install overwrote. An empty record
# is the normal outcome for a release that overwrote nothing; a record that is
# missing, untrusted, or cannot be replayed fails the rollback.
restore_materials_runtime_backup() {
  local candidate_sha="$1"
  local root listing mode backup target destination staged
  local -a backups=() staged_paths=() destinations=()
  root="$(materials_runtime_backup_root "$candidate_sha")"
  if [[ ! -e "$root" && ! -L "$root" ]]; then
    log "materials runtime record $root is missing; it is created before the release helper runs"
    return 1
  fi
  [[ -d "$root" && ! -L "$root" ]] ||
    { log "materials runtime record $root is not a directory"; return 1; }
  [[ "$(file_owner "$root")" == "0" ]] ||
    { log "materials runtime record $root is not owned by root"; return 1; }
  mode="$(file_mode "$root")"
  [[ "$mode" =~ ^[0-7]{3,4}$ ]] ||
    { log "could not determine the mode of materials runtime record $root"; return 1; }
  (( (8#$mode & 8#022) == 0 )) ||
    { log "materials runtime record $root is group- or world-writable"; return 1; }

  # Everything the record holds, directories included, so that a subdirectory
  # anyone could write to is refused rather than trusted implicitly. The listing
  # goes through a file in the watcher's own state, because a pipeline or process
  # substitution would hide find's exit status, and because a sibling of the
  # record root would outlive a kill and litter the directory the runbook sends
  # operators into. Sorted so the order a partial restore stops at is the same
  # every time.
  listing="$state_root/materials-restore-list.$$"
  rm -f -- "$listing" || return 1
  if ! find "$root" -mindepth 1 -print0 > "$listing" || ! LC_ALL=C sort -z -o "$listing" "$listing"; then
    log "materials runtime record $root could not be listed"
    rm -f -- "$listing"
    return 1
  fi
  while IFS= read -r -d '' backup; do
    materials_record_entry_is_trusted "$backup" ||
      { log "materials runtime record entry $backup is not a trusted root-owned path"
        rm -f -- "$listing"; return 1; }
    [[ -d "$backup" ]] || backups+=("$backup")
  done < "$listing"
  rm -f -- "$listing" || return 1

  # Staged in full before anything is replaced, so a record that cannot be
  # replayed leaves the host as it was rather than half rolled back.
  local index=0
  while ((index < ${#backups[@]})); do
    backup="${backups[index]}"
    index=$((index + 1))
    [[ -f "$backup" && -r "$backup" && ! -L "$backup" ]] ||
      { log "materials runtime record $backup is not a regular readable file"
        clear_materials_runtime_staging "${staged_paths[@]+"${staged_paths[@]}"}"; return 1; }
    target="${backup#"$root"}"
    materials_runtime_target_is_restorable "$target" ||
      { log "materials runtime record names $target, which this unit may not write"
        clear_materials_runtime_staging "${staged_paths[@]+"${staged_paths[@]}"}"; return 1; }
    destination="$materials_runtime_prefix$target"
    # A sibling, so the rename below is atomic, and dot-prefixed to stay in the
    # namespace install.sh uses for its own temporaries and cleans up.
    staged="$(dirname "$destination")/.henukit-rollback-$(basename "$destination")"
    if ! { rm -f -- "$staged" && cp -a -- "$backup" "$staged"; }; then
      log "could not stage $target from the materials runtime record"
      clear_materials_runtime_staging "${staged_paths[@]+"${staged_paths[@]}"}" "$staged"
      return 1
    fi
    staged_paths+=("$staged")
    destinations+=("$destination")
  done

  # Past this point the host is being changed. A rename that fails leaves it
  # partly restored -- there is nothing better to do than say so loudly -- but
  # the staging that never landed is still cleaned up.
  index=0
  while ((index < ${#staged_paths[@]})); do
    if ! mv -f -- "${staged_paths[index]}" "${destinations[index]}"; then
      log "could not put ${destinations[index]} back; the materials runtime is partly restored"
      clear_materials_runtime_staging "${staged_paths[@]:index}"
      return 1
    fi
    index=$((index + 1))
  done
  log "restored ${#destinations[@]} materials runtime file(s) overwritten by release $candidate_sha"
}

# Owner and mode only. The record root's own parent chain was checked when the
# record was created, and every entry here is below it.
materials_record_entry_is_trusted() {
  local path="$1" mode
  [[ ! -L "$path" ]] || return 1
  [[ "$(file_owner "$path")" == "0" ]] || return 1
  mode="$(file_mode "$path")" || return 1
  [[ "$mode" =~ ^[0-7]{3,4}$ ]] || return 1
  (( (8#$mode & 8#022) == 0 ))
}

clear_materials_runtime_staging() {
  local staged
  for staged in "$@"; do
    rm -f -- "$staged" || true
  done
}

materials_manifest_is_valid() {
  local materials_dir="$1"
  (
    cd "$materials_dir"
    sha256sum --check --strict SHA256SUMS >/dev/null
  )
}

rollback_contract_is_ready() {
  local previous_sha="$1"
  local candidate_sha="$2"
  local previous_dir="$release_root/$previous_sha"
  local candidate_dir="$release_root/$candidate_sha"
  local previous_compose="$previous_dir/docker-compose.henukit.release.yml"
  local previous_materials="$previous_dir/materials-runtime/SHA256SUMS"
  local candidate_materials="$candidate_dir/materials-runtime/SHA256SUMS"
  trusted_rollback_file "$rollback_env_file" || return 1
  trusted_rollback_file "$previous_dir/RELEASE_SHA" || return 1
  trusted_rollback_file "$previous_compose" || return 1
  trusted_rollback_file "$previous_materials" || return 1
  trusted_rollback_file "$candidate_materials" || return 1
  if [[ -e "$previous_dir/docker-compose.henukit.digests.yml" || -L "$previous_dir/docker-compose.henukit.digests.yml" ]]; then
    trusted_rollback_file "$previous_dir/docker-compose.henukit.digests.yml" || return 1
    trusted_rollback_file "$previous_dir/release-digest-manifest.json" || return 1
  fi
  [[ "$(tr -d '[:space:]' < "$previous_dir/RELEASE_SHA")" == "$previous_sha" ]] || return 1
  materials_manifest_is_valid "$previous_dir/materials-runtime" || return 1
  materials_manifest_is_valid "$candidate_dir/materials-runtime" || return 1
  # A candidate whose materials runtime differs from the previous release used to
  # be refused here, because rolling the containers back would have stranded its
  # tooling on the host. rollback_release now puts that tooling back, so the
  # difference is no longer a reason to refuse. Nothing about the backup can be
  # checked at this point: the contract is captured before the release is
  # activated, and the record does not fill up until the install runs.
  return 0
}

capture_rollback_contract() {
  local previous_sha="$1"
  local candidate_sha="$2"
  local previous_dir="$release_root/$previous_sha"
  rollback_contract_is_ready "$previous_sha" "$candidate_sha" || return 1
  reset_materials_runtime_record "$candidate_sha" || return 1
  capture_materials_operational_state || return 1
  rollback_contract_previous_sha="$previous_sha"
  rollback_contract_candidate_sha="$candidate_sha"
  rollback_contract_compose_sha="$(sha256sum "$previous_dir/docker-compose.henukit.release.yml" | awk '{print $1}')"
  rollback_contract_env_sha="$(sha256sum "$rollback_env_file" | awk '{print $1}')"
  rollback_contract_materials_sha="$(sha256sum "$previous_dir/materials-runtime/SHA256SUMS" | awk '{print $1}')"
  rollback_contract_mode="normal"
  if preservation_enabled "$candidate_sha"; then
    rollback_contract_mode="$(preservation_binding "$candidate_sha")" || return 1
  fi
  [[ "$rollback_contract_compose_sha" =~ ^[0-9a-f]{64}$ &&
     "$rollback_contract_env_sha" =~ ^[0-9a-f]{64}$ &&
     "$rollback_contract_materials_sha" =~ ^[0-9a-f]{64}$ ]] || return 1
  persist_rollback_state_contract \
    "$candidate_sha" "$previous_sha" \
    "$rollback_contract_materials_path_state" "$rollback_contract_deploy_webhook_state" \
    "$rollback_contract_mode" \
    "$rollback_contract_compose_sha" "$rollback_contract_env_sha" \
    "$rollback_contract_materials_sha" || return 1
  active_alias_transaction prepare "$candidate_sha" "$previous_sha"
}

notice_url_transaction() {
  local action="$1" sha="$2"
  trusted_root_file "$notice_url_helper" "Notice URL transaction helper"
  trusted_root_parent_chain "$notice_url_helper" "Notice URL transaction helper"
  local args=(--mode "$action" --sha "$sha" --env-file "$env_file" --state-root "$state_root"
    --release-root "$release_root" --inner "$compatibility_release_link" --outer "$current_release_link"
    --source-lock "$source_deploy_lock" --plan "$notice_url_plan")
  [[ "$action" != "stage" ]] || args+=(--baseline-env "$rollback_env_file")
  [[ -z "$notice_url_evidence" ]] || args+=(--evidence "$notice_url_evidence")
  python3 -I "$notice_url_helper" "${args[@]}"
}

degraded_rollback_contract_is_ready() {
  local previous_sha="$1"
  local candidate_sha="$2"
  local previous_dir="$release_root/$previous_sha"
  local candidate_dir="$release_root/$candidate_sha"
  [[ "$rollback_contract_mode" == "degraded" &&
     "$rollback_contract_previous_sha" == "$previous_sha" &&
     "$rollback_contract_candidate_sha" == "$candidate_sha" ]] || return 1
  trusted_rollback_file "$rollback_env_file" || return 1
  trusted_rollback_file "$previous_dir/RELEASE_SHA" || return 1
  trusted_rollback_file "$previous_dir/docker-compose.henukit.release.yml" || return 1
  trusted_rollback_file "$previous_dir/materials-runtime/SHA256SUMS" || return 1
  trusted_rollback_file "$candidate_dir/materials-runtime/SHA256SUMS" || return 1
  if [[ -e "$previous_dir/docker-compose.henukit.digests.yml" || -L "$previous_dir/docker-compose.henukit.digests.yml" ]]; then
    trusted_rollback_file "$previous_dir/docker-compose.henukit.digests.yml" || return 1
    trusted_rollback_file "$previous_dir/release-digest-manifest.json" || return 1
  fi
  [[ "$(tr -d '[:space:]' < "$previous_dir/RELEASE_SHA")" == "$previous_sha" ]] || return 1
  materials_manifest_is_valid "$previous_dir/materials-runtime" || return 1
  materials_manifest_is_valid "$candidate_dir/materials-runtime" || return 1
  [[ "$(sha256sum "$previous_dir/docker-compose.henukit.release.yml" | awk '{print $1}')" == "$rollback_contract_compose_sha" ]] || return 1
  [[ "$(sha256sum "$rollback_env_file" | awk '{print $1}')" == "$rollback_contract_env_sha" ]] || return 1
  [[ "$(sha256sum "$previous_dir/materials-runtime/SHA256SUMS" | awk '{print $1}')" == "$rollback_contract_materials_sha" ]]
}

capture_degraded_rollback_contract() {
  local previous_sha="$1"
  local candidate_sha="$2"
  local previous_dir="$release_root/$previous_sha"
  rollback_contract_previous_sha="$previous_sha"
  rollback_contract_candidate_sha="$candidate_sha"
  rollback_contract_mode="degraded"
  capture_materials_operational_state || return 1
  rollback_contract_compose_sha="$(sha256sum "$previous_dir/docker-compose.henukit.release.yml" | awk '{print $1}')"
  rollback_contract_env_sha="$(sha256sum "$rollback_env_file" | awk '{print $1}')"
  rollback_contract_materials_sha="$(sha256sum "$previous_dir/materials-runtime/SHA256SUMS" | awk '{print $1}')"
  [[ "$rollback_contract_compose_sha" =~ ^[0-9a-f]{64}$ &&
     "$rollback_contract_env_sha" =~ ^[0-9a-f]{64}$ &&
     "$rollback_contract_materials_sha" =~ ^[0-9a-f]{64}$ ]] || return 1
  degraded_rollback_contract_is_ready "$previous_sha" "$candidate_sha" || return 1
  persist_rollback_state_contract \
    "$candidate_sha" "$previous_sha" \
    "$rollback_contract_materials_path_state" "$rollback_contract_deploy_webhook_state" \
    degraded \
    "$rollback_contract_compose_sha" "$rollback_contract_env_sha" \
    "$rollback_contract_materials_sha" || return 1
  active_alias_transaction prepare "$candidate_sha" "$previous_sha"
}

rollback_release() {
  local previous_sha="$1"
  local candidate_sha="$2"
  local previous_dir="$release_root/$previous_sha"
  local previous_compose="$previous_dir/docker-compose.henukit.release.yml"
  local portal_deployed_at
  local -a rollback_compose
  [[ "$previous_sha" =~ ^[0-9a-f]{40}$ ]] || return 1
  [[ "$(tr -d '[:space:]' < "$previous_dir/RELEASE_SHA" 2>/dev/null)" == "$previous_sha" ]] ||
    return 1
  [[ "$rollback_contract_previous_sha" == "$previous_sha" &&
     "$rollback_contract_candidate_sha" == "$candidate_sha" &&
     ( "$rollback_contract_mode" == "normal" || "$rollback_contract_mode" =~ ^preserve-existing:[0-9a-f]{64}$ ) ]] || return 1
  rollback_contract_is_ready "$previous_sha" "$candidate_sha" || return 1
  quizcraft_gate rollback "$candidate_sha" "$previous_sha" || return 1
  [[ "$(sha256sum "$previous_compose" | awk '{print $1}')" == "$rollback_contract_compose_sha" ]] || return 1
  [[ "$(sha256sum "$rollback_env_file" | awk '{print $1}')" == "$rollback_contract_env_sha" ]] || return 1
  [[ "$(sha256sum "$previous_dir/materials-runtime/SHA256SUMS" | awk '{print $1}')" == "$rollback_contract_materials_sha" ]] || return 1
  # The release helper installs the materials runtime before it swaps the
  # containers, so a failure that leaves the previous release running still
  # leaves the candidate's tooling on the host. Both paths below therefore undo
  # it -- but each one only after its own container work, never in front of it:
  # a runtime that will not go back is a worse outcome than a stale runtime, and
  # far worse than images that were never rolled back at all.
  if verify_active_release "$previous_sha"; then
    restore_materials_runtime_backup "$candidate_sha" || return 1
    restore_materials_control_plane || return 1
    active_alias_transaction restore "$candidate_sha" "$previous_sha" || return 1
    log "release $previous_sha remained active; rollback needs no container replacement"
    return 0
  fi
  log "rolling back to release $previous_sha"
  export RELEASE_SHA="$previous_sha"
  export PORTAL_VERSION="$previous_sha"
  portal_deployed_at="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
  [[ "$portal_deployed_at" =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z$ ]] || return 1
  export PORTAL_DEPLOYED_AT="$portal_deployed_at"
  rollback_compose=(docker compose --env-file "$rollback_env_file" -f "$previous_compose")
  if [[ -f "$previous_dir/docker-compose.henukit.digests.yml" && ! -L "$previous_dir/docker-compose.henukit.digests.yml" ]]; then
    rollback_compose+=(-f "$previous_dir/docker-compose.henukit.digests.yml")
  fi
  "${rollback_compose[@]}" config --quiet || return 1
  "${rollback_compose[@]}" up -d --remove-orphans || return 1
  restore_materials_runtime_backup "$candidate_sha" || return 1
  restore_materials_control_plane || return 1
  wait_for_active_release "$previous_sha" || return 1
  active_alias_transaction restore "$candidate_sha" "$previous_sha"
}

rollback_release_is_ready() {
  local previous_sha="$1"
  local previous_dir="$release_root/$previous_sha"
  [[ "$previous_sha" =~ ^[0-9a-f]{40}$ ]] || return 1
  [[ "$(tr -d '[:space:]' < "$previous_dir/RELEASE_SHA" 2>/dev/null)" == "$previous_sha" ]] ||
    return 1
  verify_active_release "$previous_sha"
}

degraded_recovery_audit_matches() {
  local target="$1"
  local candidate_sha="$2"
  local previous_sha="$3"
  local status="$4"
  local backup_file="${5:-}"
  local line_count expected_count
  [[ -f "$target" && ! -L "$target" ]] || return 1
  [[ "$(file_owner "$target")" == "$(id -u)" ]] || return 1
  [[ "$(file_mode "$target")" == "400" ]] || return 1
  [[ "$(grep -Fxc "candidate_sha=$candidate_sha" "$target" || true)" == "1" ]] || return 1
  [[ "$(grep -Fxc "previous_sha=$previous_sha" "$target" || true)" == "1" ]] || return 1
  [[ "$(grep -Fxc "status=$status" "$target" || true)" == "1" ]] || return 1
  [[ "$(grep -Ec '^recorded_at_utc=[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z$' "$target" || true)" == "1" ]] || return 1
  expected_count=4
  if [[ "$backup_file" == "*" ]]; then
    [[ "$(grep -Ec '^verified_backup=/[^[:cntrl:]]+$' "$target" || true)" == "1" ]] || return 1
    expected_count=5
  elif [[ -n "$backup_file" ]]; then
    [[ "$(grep -Fxc "verified_backup=$backup_file" "$target" || true)" == "1" ]] || return 1
    expected_count=5
  else
    ! grep -q '^verified_backup=' "$target" || return 1
  fi
  line_count="$(wc -l < "$target" | tr -d '[:space:]')"
  [[ "$line_count" == "$expected_count" ]]
}

ensure_degraded_recovery_audit() {
  local candidate_sha="$1"
  local previous_sha="$2"
  local status="$3"
  local suffix="$4"
  local backup_file="${5:-}"
  local directory="$state_root/degraded-recoveries"
  local target="$directory/${candidate_sha}.${suffix}"
  local incoming="$directory/.${candidate_sha}.${suffix}.$$"
  if [[ -e "$target" ]]; then
    degraded_recovery_audit_matches \
      "$target" "$candidate_sha" "$previous_sha" "$status" "$backup_file" ||
      die "degraded recovery audit conflicts with the requested recovery: $target"
    return
  fi
  umask 077
  {
    printf 'candidate_sha=%s\n' "$candidate_sha"
    printf 'previous_sha=%s\n' "$previous_sha"
    printf 'status=%s\n' "$status"
    printf 'recorded_at_utc=%s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)"
    [[ -z "$backup_file" ]] || printf 'verified_backup=%s\n' "$backup_file"
  } > "$incoming"
  chmod 0400 "$incoming"
  ln "$incoming" "$target" || {
    rm -f -- "$incoming"
    die "could not atomically publish degraded recovery audit"
  }
  rm -f -- "$incoming"
}

restore_degraded_baseline() {
  local previous_sha="$1"
  quizcraft_gate rollback "$rollback_contract_candidate_sha" "$previous_sha" || return 1
  export HENUKIT_QUIZCRAFT_GUARD_ACTION=guard-rollback
  local previous_dir="$release_root/$previous_sha"
  local previous_helper="$previous_dir/bin/deploy-henukit-artifact.sh"
  [[ "$previous_sha" =~ ^[0-9a-f]{40}$ ]] || return 1
  [[ "$(tr -d '[:space:]' < "$previous_dir/RELEASE_SHA" 2>/dev/null)" == "$previous_sha" ]] ||
    return 1
  [[ -x "$previous_helper" ]] || return 1
  log "restoring known degraded baseline $previous_sha"
  "$previous_helper" "$previous_dir" "$rollback_env_file" || return 1
  degraded_baseline_images_match "$previous_sha" || return 1
  active_alias_transaction restore-aliases "$rollback_contract_candidate_sha" "$previous_sha" || return 1
  degraded_baseline_matches "$previous_sha"
}

fail_candidate_activation() {
  local phase="$1"
  local previous_sha="$2"
  local release_sha="$3"
  if [[ -n "$recovery_baseline_sha" ]]; then
    restore_degraded_baseline "$previous_sha" ||
      die "$phase failed and restoration of degraded baseline $previous_sha also failed"
    restore_materials_control_plane ||
      die "$phase failed; degraded baseline returned but materials operational state did not restore"
    complete_rollback_state_contract "$release_sha" ||
      die "$phase failed; degraded baseline returned but its state contract did not complete"
    ensure_degraded_recovery_audit \
      "$release_sha" "$previous_sha" restored_known_degraded_baseline restored
    die "$phase failed; restored known degraded baseline $previous_sha; retry requires a new candidate SHA"
  fi
  rollback_release "$previous_sha" "$release_sha" ||
    die "$phase failed and rollback to $previous_sha also failed"
  verify_preservation "$release_sha" runtime "$previous_sha" || die "$phase failed; rollback returned but existing authority changed"
  complete_rollback_state_contract "$release_sha" ||
    die "$phase failed; rollback succeeded but its state contract did not complete"
  die "$phase failed; rolled back to $previous_sha"
}

deploy_release() {
  local run_id="$1"
  local release_sha="$2"
  local run_url="$3"
  local artifact_override="${4:-}"
  local run_attempt="${5:-}"
  local artifact_dir runtime_archive release_dir release_incoming
  local image helper previous_sha activation_status activation_record artifact_identity

  [[ "$release_sha" =~ ^[0-9a-f]{40}$ ]] || die "release source returned an invalid SHA"
  if [[ -n "$recovery_baseline_sha" && "$recovery_baseline_sha" == "$release_sha" ]]; then
    die "recovery baseline and candidate SHA must differ"
  fi
  if [[ -n "$pending_approved_release_sha" &&
        "$pending_approved_release_sha" != "$release_sha" ]]; then
    die "approved pending release $pending_approved_release_sha must finish or be withdrawn before release $release_sha"
  fi

  verify_preservation "$release_sha" || die "preservation authority changed before preparation"
  if [[ -r "$release_root/$release_sha/docker-compose.henukit.release.yml" ]]; then
    configure_getwork_relay_ingress "$release_sha" ||
      die "active release relay ingress could not be restricted to the HENUKit network"
  fi
  if active_release_matches "$release_sha"; then
    activation_record=""
    if [[ -f "$state_root/last-activated-sha" ]]; then
      activation_record="$(tr -d '[:space:]' < "$state_root/last-activated-sha")"
    fi
    if [[ "$activation_record" != "$release_sha" &&
          -e "$state_root/rollback-contracts/pending/$release_sha" ]]; then
      load_rollback_state_contract "$release_sha" ||
        die "active release has an invalid pending rollback state contract"
      restore_materials_control_plane ||
        die "active release could not restore its captured materials operational state"
    fi
    verify_active_release "$release_sha" || die "active release failed public health verification"
    if [[ -n "$recovery_baseline_sha" ]]; then
      degraded_recovery_audit_matches \
        "$state_root/degraded-recoveries/${release_sha}.authorized" \
        "$release_sha" "$recovery_baseline_sha" authorized "*" ||
        die "active recovery candidate has no matching immutable authorization audit"
    fi
    if release_uses_account_portfolio "$release_sha"; then
      grant_account_operator_permissions "$release_sha" || die "active release permission grant did not converge"
    fi
    if [[ -n "$recovery_baseline_sha" ]]; then
      ensure_degraded_recovery_audit \
        "$release_sha" "$recovery_baseline_sha" activated activated
    fi
    record_activation "$release_sha"
    log "release $release_sha is already active"
    return
  fi

  if [[ -n "$recovery_baseline_sha" &&
        -e "$state_root/degraded-recoveries/${release_sha}.authorized" &&
        "$pending_approved_release_sha" != "$release_sha" ]]; then
    degraded_recovery_audit_matches \
      "$state_root/degraded-recoveries/${release_sha}.authorized" \
      "$release_sha" "$recovery_baseline_sha" authorized "*" ||
      die "existing degraded recovery authorization audit is invalid"
    validate_degraded_baseline_authority "$recovery_baseline_sha"
    degraded_baseline_matches "$recovery_baseline_sha" ||
      die "prior degraded recovery is neither active nor restored to its exact baseline"
    ensure_degraded_recovery_audit \
      "$release_sha" "$recovery_baseline_sha" restored_known_degraded_baseline restored
    die "prior degraded recovery attempt converged to the known degraded baseline; retry requires a new candidate SHA"
  fi

  if [[ -n "$artifact_override" ]]; then
    log "using verified local main artifact set from $run_url"
    verify_artifact_dir "$artifact_override" "$release_sha" signed
    artifact_dir="$artifact_override"
  else
    log "downloading successful main artifact set from $run_url"
    downloaded_artifact_dir=""
    download_artifacts "$run_id" "$release_sha"
    artifact_dir="$downloaded_artifact_dir"
  fi
  runtime_archive="$artifact_dir/henukit-runtime-${release_sha}.tar.gz"
  release_dir="$release_root/$release_sha"

  if [[ ! -d "$release_dir" ]]; then
    release_incoming="$(mktemp -d "$release_root/.${release_sha}.incoming.XXXXXX")"
    scratch_dirs+=("$release_incoming")
    tar --no-same-owner -xzf "$runtime_archive" -C "$release_incoming"
    [[ "$(tr -d '[:space:]' < "$release_incoming/RELEASE_SHA")" == "$release_sha" ]] ||
      die "runtime RELEASE_SHA does not match the release source"
    [[ -x "$release_incoming/bin/deploy-henukit-artifact.sh" ]] ||
      die "runtime artifact has no executable deployment helper"
    mv "$release_incoming" "$release_dir"
  fi
  [[ "$(tr -d '[:space:]' < "$release_dir/RELEASE_SHA")" == "$release_sha" ]] ||
    die "release directory SHA does not match the workflow run"
  [[ -x "$release_dir/bin/deploy-henukit-artifact.sh" ]] ||
    die "release directory has no executable deployment helper"
  if [[ -z "$artifact_override" ]]; then
    verify_workflow_continuation_gate_receipt "$artifact_dir" "$release_dir" "$release_sha"
  fi
  verify_account_boundary_manifest "$release_dir" "$release_sha"
  verify_preservation "$release_sha" candidate || die "candidate configuration cannot preserve existing authority"
verify_skipped_images_not_enabled_on_target_host "$release_sha"

  local digest_manifest_src="$artifact_dir/henukit-release-digest-manifest-${release_sha}.json"
  if [[ -z "$artifact_override" && -f "$digest_manifest_src" && ! -L "$digest_manifest_src" ]]; then
    local runtime_digest_verify
    runtime_digest_verify="$(checksum_file_digest "$artifact_dir" "henukit-runtime-${release_sha}.tar.gz")" ||
      die "could not read verified runtime checksum digest"
    validate_trusted_digest_manifest "$digest_manifest_src" "$release_sha" "$runtime_digest_verify" ||
      die "staged release digest manifest failed re-verification"
    if [[ -f "$release_dir/release-digest-manifest.json" ]]; then
      cmp -s "$digest_manifest_src" "$release_dir/release-digest-manifest.json" ||
        die "existing release digest manifest disagrees with staged GitHub-trusted manifest"
    else
      install -m 0400 "$digest_manifest_src" "$release_dir/release-digest-manifest.json"
    fi
    render_digest_compose_override "$release_dir" "$release_dir/release-digest-manifest.json"
  fi


  if ! release_is_approved "$release_sha"; then
    prepared_backup_file=""
    prepare_backup "$release_sha"
    quizcraft_gate prepare "$release_sha" || die "QuizCraft preparation failed before approval"
    log "release $release_sha prepared with verified backup $prepared_backup_file"
    log "release $release_sha awaits exact-SHA approval at $state_root/approvals/$release_sha"
    return
  fi

  if [[ -n "$recovery_baseline_sha" ]]; then
    if [[ -n "$artifact_override" ]]; then
      artifact_identity="local:$(sha256sum "$artifact_dir/henukit-release-${release_sha}.manifest" | awk '{print $1}')"
    else
      [[ "$run_attempt" =~ ^[1-9][0-9]*$ ]] || die "workflow run attempt is invalid"
      artifact_identity="actions:${run_id}:${run_attempt}"
    fi
    validate_recovery_source_binding "$release_sha" "$artifact_identity"
    validate_recovery_baseline_binding "$release_sha" "$recovery_baseline_sha"
    previous_sha="$recovery_baseline_sha"
    validate_degraded_baseline_authority "$previous_sha"
    degraded_baseline_matches "$previous_sha" ||
      die "declared degraded baseline does not match the current release link and exact image set"
    if rollback_release_is_ready "$previous_sha"; then
      die "declared recovery baseline is healthy; use the normal rollback-protected activation path"
    fi
    capture_degraded_rollback_contract "$previous_sha" "$release_sha" ||
      die "declared recovery baseline could not bind its materials rollback contract"
    log "authorized degraded-baseline recovery from exact release $previous_sha"
  else
    previous_sha="$(current_release_sha 2>/dev/null || true)"
    rollback_release_is_ready "$previous_sha" ||
      die "no healthy fixed-SHA rollback release is ready; refusing production activation"
    # Original activator has already made its private full-env backup. Keep the
    # single ordinary URL preimage independently before binding normal rollback.
    if [[ -n "$notice_url_plan" ]]; then
      notice_url_transaction stage "$release_sha" || die "Notice URL stage requires reconciliation"
    fi
    capture_rollback_contract "$previous_sha" "$release_sha" ||
      die "candidate and previous releases do not satisfy the exact rollback contract; refusing production activation"
  fi
  prepared_backup_file=""
  if [[ -n "$recovery_baseline_sha" &&
        "$pending_approved_release_sha" == "$release_sha" &&
        -e "$state_root/degraded-recoveries/${release_sha}.authorized" ]]; then
    prepare_backup "$release_sha"
  else
    prepare_backup "$release_sha" yes
  fi
  log "release $release_sha has a fresh verified pre-activation backup $prepared_backup_file"
  if [[ -n "$target_release_sha" || "$mode" == "--local-artifacts" ]]; then
    verify_release_is_branch_ancestor "$release_sha"
  else
    [[ "$(github_branch_head)" == "$release_sha" ]] ||
      die "GitHub branch head changed during preparation; refusing stale activation"
  fi
  if [[ -n "$recovery_baseline_sha" ]]; then
    ensure_degraded_recovery_audit \
      "$release_sha" "$previous_sha" authorized authorized "$prepared_backup_file"
  fi
  require_activation_disk_headroom
  configure_getwork_relay_ingress "$release_sha" ||
    die "candidate relay ingress could not be restricted to the HENUKit network"
  verify_preservation "$release_sha" candidate || die "preservation authority changed before approval consumption"
  quizcraft_gate begin "$release_sha" "$previous_sha" || die "QuizCraft release identity could not bind before approval consumption"
  consume_approval "$release_sha"
  if [[ -z "$artifact_override" && -f "$digest_manifest_src" && ! -L "$digest_manifest_src" ]]; then
    pull_and_verify_acr_images "$release_dir/release-digest-manifest.json" "$release_sha"
  else
    for image in "${load_images[@]}"; do
      if image_is_skipped "$image"; then
        log "loading ${image}:${release_sha}: skipped (not enabled on target host)"
        continue
      fi
      log "loading ${image}:${release_sha}"
      gzip -dc "$artifact_dir/${image}-${release_sha}.docker.tar.gz" | docker load >/dev/null
    done
  fi

  if ! quiesce_materials_control_plane; then
    restore_materials_control_plane ||
      die "materials quiesce failed and the captured operational state could not be restored"
    die "materials quiesce failed; restored the captured operational state"
  fi

  if ! quizcraft_gate migrate "$release_sha" "$previous_sha"; then
    fail_candidate_activation "QuizCraft write freeze/backup/schema" "$previous_sha" "$release_sha"
  fi
  export HENUKIT_QUIZCRAFT_GUARD_ACTION=guard
  if preservation_enabled "$release_sha"; then
    export HENUKIT_PRESERVE_EXISTING_SHA="$release_sha"
  fi
  helper="$release_dir/bin/deploy-henukit-artifact.sh"
  set +e
  if [[ -n "$migration" ]]; then
    "$helper" "$release_dir" "$env_file" "$migration"
    activation_status=$?
  else
    "$helper" "$release_dir" "$env_file"
    activation_status=$?
  fi
  set -e
  if [[ "$activation_status" -ne 0 ]]; then
    fail_candidate_activation "release activation" "$previous_sha" "$release_sha"
  fi

  if ! wait_for_active_release "$release_sha"; then
    fail_candidate_activation "release verification" "$previous_sha" "$release_sha"
  fi
  if ! restore_materials_control_plane; then
    fail_candidate_activation "materials operational-state restoration" "$previous_sha" "$release_sha"
  fi
  if ! grant_account_operator_permissions "$release_sha"; then
    fail_candidate_activation "permission grant" "$previous_sha" "$release_sha"
  fi
  if [[ -n "$recovery_baseline_sha" ]]; then
    ensure_degraded_recovery_audit "$release_sha" "$previous_sha" activated activated
  fi
  record_activation "$release_sha"
  if [[ -n "$notice_url_plan" ]]; then
    # Activation is already committed. Returning failure here would make the
    # outer activator restore its temporary whole-env copy underneath the new
    # healthy containers. Keep this independent receipt pending for reconciliation.
    notice_url_transaction health "$release_sha" ||
      log "release active; Notice URL receipt requires explicit reconciliation before business acceptance"
  fi
  log "release $release_sha activated and deterministic smoke checks passed; manual acceptance remains"
}

reconcile_pending_rollback_contract() {
  local contract contract_candidate candidate_sha activation_record pending_count candidate_ready
  rollback_reconciliation_handled="0"
  pending_count=0
  contract=""
  for contract_candidate in "$state_root/rollback-contracts/pending/"*; do
    [[ -e "$contract_candidate" ]] || continue
    contract="$contract_candidate"
    pending_count=$((pending_count + 1))
  done
  ((pending_count <= 1)) || die "multiple pending rollback contracts require operator reconciliation"
  ((pending_count == 1)) || return 0

  candidate_sha="$(basename "$contract")"
  verify_preservation "$candidate_sha" || die "interrupted preservation authority changed; operator review required"
  [[ "$candidate_sha" =~ ^[0-9a-f]{40}$ ]] || die "pending rollback contract has an invalid candidate SHA"
  activation_record=""
  if [[ -f "$state_root/last-activated-sha" ]]; then
    activation_record="$(tr -d '[:space:]' < "$state_root/last-activated-sha")"
  fi
  if [[ "$activation_record" == "$candidate_sha" ]]; then
    load_rollback_state_contract "$candidate_sha" ||
      die "activated release has an invalid pending rollback contract"
    record_activation "$candidate_sha"
    rollback_reconciliation_handled="1"
    return 0
  fi
  if release_is_approved "$candidate_sha" &&
     active_alias_transaction unconsumed "$candidate_sha" >/dev/null 2>&1; then
    # Resume only the exact original approval inode before consumption. A new
    # same-SHA approval cannot replay an interrupted migration/helper attempt.
    pending_approved_release_sha="$candidate_sha"
    return 0
  fi

  load_rollback_state_contract "$candidate_sha" ||
    die "interrupted release has an invalid rollback state contract"
  if [[ "$rollback_contract_mode" == "degraded" ]]; then
    degraded_recovery_audit_matches \
      "$state_root/degraded-recoveries/${candidate_sha}.authorized" \
      "$candidate_sha" "$rollback_contract_previous_sha" authorized "*" ||
      die "interrupted degraded recovery has no matching immutable authorization audit"
  fi
  if active_release_matches "$candidate_sha"; then
    candidate_ready=0
    if restore_materials_control_plane && wait_for_active_release "$candidate_sha"; then
      if ! release_uses_account_portfolio "$candidate_sha" ||
         grant_account_operator_permissions "$candidate_sha"; then
        candidate_ready=1
      fi
    fi
    if [[ "$candidate_ready" == "1" ]]; then
      if [[ "$rollback_contract_mode" == "degraded" ]]; then
        ensure_degraded_recovery_audit \
          "$candidate_sha" "$rollback_contract_previous_sha" activated activated
      fi
      record_activation "$candidate_sha"
      log "interrupted active release $candidate_sha converged from its persisted rollback contract"
      rollback_reconciliation_handled="1"
      return 0
    fi
    log "interrupted active release $candidate_sha failed convergence; restoring its persisted baseline"
  fi

  if [[ "$rollback_contract_mode" == "degraded" ]]; then
    validate_degraded_baseline_authority "$rollback_contract_previous_sha"
    degraded_rollback_contract_is_ready \
      "$rollback_contract_previous_sha" "$candidate_sha" ||
      die "interrupted degraded recovery contract no longer matches trusted disk state"
    restore_degraded_baseline "$rollback_contract_previous_sha" ||
      die "interrupted degraded recovery could not restore its exact baseline"
    restore_materials_control_plane ||
      die "interrupted degraded recovery could not restore materials operational state"
    ensure_degraded_recovery_audit \
      "$candidate_sha" "$rollback_contract_previous_sha" \
      restored_known_degraded_baseline restored
  else
    rollback_release "$rollback_contract_previous_sha" "$candidate_sha" ||
      die "interrupted release could not restore its persisted rollback contract"
  fi
  verify_preservation "$candidate_sha" runtime "$rollback_contract_previous_sha" || die "rollback authority changed; operator review required"
  complete_rollback_state_contract "$candidate_sha" ||
    die "interrupted release rollback succeeded but its contract did not complete"
  if [[ "$rollback_contract_mode" == "degraded" ]]; then
    die "interrupted degraded recovery $candidate_sha reconciled to $rollback_contract_previous_sha; retry requires a new candidate SHA"
  fi
  die "interrupted release $candidate_sha reconciled to $rollback_contract_previous_sha; issue a new exact-SHA approval before retrying"
}

check_once() {
  local run_row run_id run_attempt release_sha run_status run_conclusion run_url branch_head
  if [[ -e "$state_root/scoped-food-release" || -L "$state_root/scoped-food-release" ]]; then
    log "scoped Food release is recorded; full activation is paused until its explicit rollback"
    return
  fi
  reconcile_pending_rollback_contract
  [[ "$rollback_reconciliation_handled" == "0" ]] || return 0
  if [[ -n "$target_release_sha" ]]; then
    verify_release_is_branch_ancestor "$target_release_sha"
    run_row="$(
      gh run list \
        --repo "$repo" \
        --workflow "$workflow" \
        --branch "$branch" \
        --event push \
        --commit "$target_release_sha" \
        --limit 20 \
        --json databaseId,attempt,headSha,status,conclusion,url \
        --jq 'first(.[] | select(.status == "completed" and .conclusion == "success")) | [(.databaseId|tostring),(.attempt|tostring),.headSha,.status,.conclusion,.url] | @tsv'
    )" || die "GitHub workflow lookup failed for target release $target_release_sha"
    [[ -n "$run_row" ]] ||
      die "target release $target_release_sha has no completed successful $workflow run on $branch"
    IFS=$'\t' read -r run_id run_attempt release_sha run_status run_conclusion run_url <<<"$run_row"
    [[ "$run_id" =~ ^[1-9][0-9]*$ ]] || die "GitHub returned an invalid workflow run id"
    [[ "$run_attempt" =~ ^[1-9][0-9]*$ ]] || die "GitHub returned an invalid workflow run attempt"
    [[ "$release_sha" == "$target_release_sha" && "$run_status" == "completed" && "$run_conclusion" == "success" ]] ||
      die "target release $target_release_sha has no completed successful $workflow run on $branch"
    if [[ -n "${HENUKIT_EXPECTED_ACTIONS_IDENTITY:-}" &&
          "$HENUKIT_EXPECTED_ACTIONS_IDENTITY" != "actions:${run_id}:${run_attempt}" ]]; then
      die "release Actions identity differs from the automatic authorization"
    fi
    deploy_release "$run_id" "$release_sha" "$run_url" "" "$run_attempt"
    return
  fi
  run_row="$(
    gh run list \
      --repo "$repo" \
      --workflow "$workflow" \
      --branch "$branch" \
      --event push \
      --limit 20 \
      --json databaseId,attempt,headSha,status,conclusion,url \
      --jq 'first(.[]) | [(.databaseId|tostring),(.attempt|tostring),.headSha,.status,.conclusion,.url] | @tsv'
  )"
  if [[ -z "$run_row" ]]; then
    log "no completed successful $workflow run found on $branch"
    return
  fi
  IFS=$'\t' read -r run_id run_attempt release_sha run_status run_conclusion run_url <<<"$run_row"
  [[ "$run_id" =~ ^[0-9]+$ ]] || die "GitHub returned an invalid workflow run id"
  [[ "$run_attempt" =~ ^[1-9][0-9]*$ ]] || die "GitHub returned an invalid workflow run attempt"
  if [[ -n "${HENUKIT_EXPECTED_ACTIONS_IDENTITY:-}" &&
        "$HENUKIT_EXPECTED_ACTIONS_IDENTITY" != "actions:${run_id}:${run_attempt}" ]]; then
    die "release Actions identity differs from the automatic authorization"
  fi
  if [[ "$run_status" != "completed" || "$run_conclusion" != "success" ]]; then
    log "latest $branch workflow run $run_id is not successfully completed; refusing stale artifacts"
    return
  fi
  branch_head="$(github_branch_head)"
  [[ "$branch_head" =~ ^[0-9a-f]{40}$ ]] || die "GitHub returned an invalid $branch head SHA"
  if [[ "$branch_head" != "$release_sha" ]]; then
    log "successful run SHA is no longer current $branch; refusing stale artifacts"
    return
  fi
  deploy_release "$run_id" "$release_sha" "$run_url" "" "$run_attempt"
}

check_local_artifacts() {
  [[ ! -e "$state_root/scoped-food-release" && ! -L "$state_root/scoped-food-release" ]] ||
    die "scoped Food release must be rolled back before full activation"
  reconcile_pending_rollback_contract
  [[ "$rollback_reconciliation_handled" == "0" ]] || return 0
  verify_release_is_branch_ancestor "$local_release_sha"
  stage_local_artifacts "$local_artifact_dir" "$local_release_sha"
  deploy_release \
    "local-${local_release_sha}" \
    "$local_release_sha" \
    "$local_artifact_dir" \
    "$downloaded_artifact_dir"
}

quiesce_file="$state_root/quiesce.request"
quiesced_file="$state_root/quiesced"
quiesce_sha=""
quiesce_instance=""
quiesce_nonce=""
quiesce_requested() {
  local mode owner
  [[ -e "$quiesce_file" ]] || return 1
  [[ -f "$quiesce_file" && ! -L "$quiesce_file" ]] ||
    die "watcher quiesce request must be a regular non-symlink file"
  mode="$(file_mode "$quiesce_file")"
  owner="$(file_owner "$quiesce_file")"
  [[ "$owner" == "$(id -u)" ]] || die "watcher quiesce request has the wrong owner"
  [[ "$mode" == "600" || "$mode" == "400" ]] ||
    die "watcher quiesce request mode must be 0600 or 0400"
  read -r quiesce_sha quiesce_instance quiesce_nonce extra < "$quiesce_file"
  [[ "$quiesce_sha" =~ ^[0-9a-f]{40}$ && "$quiesce_instance" =~ ^[1-9][0-9]*$ &&
     "$quiesce_nonce" =~ ^[0-9a-f]{32}$ && -z "${extra:-}" ]] ||
    die "watcher quiesce request is not bound to this watcher instance"
  if [[ "$quiesce_instance" != "$$" ]]; then
    log "ignoring stale quiesce request for watcher instance $quiesce_instance"
    return 1
  fi
  return 0
}

acknowledge_quiesce() {
  local incoming="$state_root/.quiesced.$$"
  umask 077
  printf '%s %s %s\n' "$quiesce_sha" "$quiesce_instance" "$quiesce_nonce" > "$incoming"
  chmod 0600 "$incoming"
  mv "$incoming" "$quiesced_file"
}

source_deploy_identity="$(active_alias_transaction source)" || die "original source coordination is unavailable"
exec 6<"$state_root"
flock -n 6 || die "baseline adoption holds the release state lock"
exec 7<"$source_deploy_lock"
flock -n 7 || die "original source deployment holds its protocol lock"
active_alias_transaction locks || die "inherited release coordination changed"

if [[ "$mode" == "--notice-url" ]]; then
  # Only the accepted fixed runtime and this one ordinary key are reconciled.
  # Do not invoke verify_active_release: its legacy full smoke includes POSTs.
  notice_active_sha="$(tr -d '\r\n' < "$state_root/last-activated-sha")"
  [[ "$notice_active_sha" =~ ^[0-9a-f]{40}$ ]] || die "Notice URL requires an accepted active release marker"
  active_alias_transaction check "$notice_active_sha" || die "active aliases need original owner reconciliation"
  if [[ "$notice_url_action" == "apply" ]]; then
    [[ "$(github_branch_head)" == "$notice_url_sha" ]] || die "Notice URL target is no longer current main"
  fi
  notice_url_transaction "$notice_url_action" "$notice_url_sha"
  exit 0
fi

if [[ "$mode" == "--local-artifacts" ]]; then
  check_local_artifacts
  exit 0
fi

if [[ "$mode" == "--once" ]]; then
  check_once
  exit 0
fi

log "watching $repo $workflow on $branch every ${poll_seconds}s"
instance_incoming="$state_root/.watcher.instance.$$"
umask 077
printf '%s\n' "$$" > "$instance_incoming"
chmod 0600 "$instance_incoming"
mv "$instance_incoming" "$watcher_instance_file"
watcher_instance_owned=1
while true; do
  if quiesce_requested; then
    acknowledge_quiesce
    log "quiesce requested at a safe boundary; releasing the watcher lock"
    exit 0
  fi
  check_once
  if quiesce_requested; then
    acknowledge_quiesce
    log "quiesce requested after a completed check; releasing the watcher lock"
    exit 0
  fi
  sleep "$poll_seconds"
done
