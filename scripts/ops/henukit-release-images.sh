#!/usr/bin/env bash
# Canonical HENU Kit release-image inventory. Keep runtime roles together with
# build metadata so CI, an amd64 local builder, and the production watcher
# cannot silently disagree about an artifact set.
set -Eeuo pipefail

program="henukit-release-images"

release_names=(
  console
  console-gateway
  platform-core
  platform-mail-worker
  platform-smtp-provider
  portal
  portal-summary
  portal-api
  account-portfolio
  notice
  notice-worker
  food
  food-mcp
  library
  library-mcp
  career-opportunities
  getwork-mcp
  career-mcp
  portal-gateway
  quizcraft
)
release_images=(
  henukit-console
  henukit-console-gateway
  henukit-platform-core
  henukit-platform-mail-worker
  henukit-platform-smtp-provider
  henukit-portal
  henukit-portal-summary
  henukit-portal-api
  henukit-account-portfolio
  henukit-notice
  henukit-notice-worker
  henukit-food
  henukit-food-mcp
  henukit-library
  henukit-library-mcp
  henukit-career-opportunities
  henukit-getwork-mcp
  henukit-career-mcp
  henukit-portal-gateway
  henukit-quizcraft
)
release_services=(
  console
  console-gateway
  platform-core
  platform-mail-worker
  platform-smtp-provider
  portal
  portal-summary
  portal-api
  account-portfolio
  notice
  notice-worker
  food
  food-mcp
  library
  library-mcp
  career-opportunities
  getwork-mcp
  career-mcp
  portal-gateway
  quizcraft
)
release_roles=(
  baseline
  baseline
  baseline
  baseline
  baseline
  baseline
  baseline
  baseline
  conditional
  conditional
  conditional
  conditional
  conditional
  conditional
  conditional
  conditional
  conditional
  conditional
  baseline
  conditional
)
release_contexts=(
  .
  services/console-gateway
  services/platform-core
  services/platform-core
  services/platform-core
  .
  services/portal-summary
  services/portal-api
  services/account-portfolio
  services/notice
  services/notice
  services/food
  services/food-mcp
  services/library
  services/library-mcp
  services/career-opportunities
  services/getwork-mcp
  services/career-mcp
  services/portal-gateway
  products/quizcraft/go-service
)
release_dockerfiles=(
  apps/console/Dockerfile
  services/console-gateway/Dockerfile
  services/platform-core/Dockerfile
  services/platform-core/Dockerfile.worker
  services/platform-core/Dockerfile.smtp-provider
  apps/portal/Dockerfile
  services/portal-summary/Dockerfile
  services/portal-api/Dockerfile
  services/account-portfolio/Dockerfile
  services/notice/Dockerfile
  services/notice/Dockerfile.worker
  services/food/Dockerfile
  services/food-mcp/Dockerfile
  services/library/Dockerfile
  services/library-mcp/Dockerfile
  services/career-opportunities/Dockerfile
  services/getwork-mcp/Dockerfile
  services/career-mcp/Dockerfile
  services/portal-gateway/Dockerfile
  products/quizcraft/go-service/Dockerfile
)
# The Portal bake flags below are deliberately 1: this inventory describes the
# #166 cutover release build only (see docs/operations/practice-wiring-matrix.md,
# ADR-0036). Every default in the repo stays 0 (fail-closed); a release built
# from this inventory MUST be deployed with the server-side gates
# (PORTAL_ENABLE_QUIZCRAFT_CATALOG / PORTAL_ENABLE_QUIZCRAFT_V2_READS /
# PORTAL_PRACTICE_COMMANDS_ENABLED) enabled in the same bundle, or the browser
# surfaces render honest 404/503s — never a mock/legacy fallback.
release_build_args=(
  $'VITE_BASE_PATH=/'
  ""
  ""
  ""
  ""
  $'NEXT_PUBLIC_PORTAL_GATEWAY_URL=\nNEXT_PUBLIC_PORTAL_GATEWAY_BASE_URL=/api\nNEXT_PUBLIC_PORTAL_REQUIRE_GATEWAY=1\nNEXT_PUBLIC_PORTAL_ENABLE_QUIZCRAFT_CATALOG=1\nNEXT_PUBLIC_PORTAL_ENABLE_QUIZCRAFT_V2_READS=1'
  ""
  ""
  ""
  ""
  ""
  ""
  ""
  ""
  ""
  ""
  ""
  ""
  ""
  ""
)
# Optional images that a target host may explicitly skip when the host does not
# run that service locally (for example, production delegates getwork-mcp to the
# remote WSL node under ADR-0043). Every entry must remain a conditional image.
release_skippable_images=(
  henukit-getwork-mcp
)

usage() {
  cat >&2 <<'EOF'
usage: henukit-release-images.sh <command> [arguments]

Commands:
  --check                         Validate the canonical inventory.
  --records                       Print name, image, compose service, role.
  --artifact-images               Print every required image archive name.
  --load-images                   Print every image the runtime must load.
  --baseline-images               Print images always expected to run.
  --conditional-services          Print service/image pairs expected when present.
  --skippable-images              Print optional images a non-target host may skip.
  --skippable-services            Print service/image pairs eligible for skipping.
  --github-matrix                 Emit a GitHub Actions matrix JSON document.
  --field <name> <field>          Print image, context, dockerfile, or build_args.
EOF
}

die() {
  printf '%s: %s\n' "$program" "$*" >&2
  exit 1
}

record_count() {
  printf '%s\n' "${#release_names[@]}"
}

record_index() {
  local requested="$1"
  local index
  for ((index = 0; index < ${#release_names[@]}; index++)); do
    if [[ "${release_names[$index]}" == "$requested" ]]; then
      printf '%s\n' "$index"
      return 0
    fi
  done
  return 1
}

record_field() {
  local name="$1"
  local field="$2"
  local index
  index="$(record_index "$name")" || die "unknown release image name: $name"
  case "$field" in
    image) printf '%s' "${release_images[$index]}" ;;
    context) printf '%s' "${release_contexts[$index]}" ;;
    dockerfile) printf '%s' "${release_dockerfiles[$index]}" ;;
    build_args) printf '%s' "${release_build_args[$index]}" ;;
    service) printf '%s' "${release_services[$index]}" ;;
    role) printf '%s' "${release_roles[$index]}" ;;
    *) die "unsupported field: $field" ;;
  esac
}

json_quote() {
  local value="$1"
  value="${value//\\/\\\\}"
  value="${value//\"/\\\"}"
  value="${value//$'\n'/\\n}"
  value="${value//$'\r'/\\r}"
  value="${value//$'\t'/\\t}"
  printf '"%s"' "$value"
}

validate_inventory() {
  local expected_count index other name image service role context dockerfile build_args
  expected_count="${#release_names[@]}"
  [[ "$expected_count" -eq "${#release_images[@]}" &&
     "$expected_count" -eq "${#release_services[@]}" &&
     "$expected_count" -eq "${#release_roles[@]}" &&
     "$expected_count" -eq "${#release_contexts[@]}" &&
     "$expected_count" -eq "${#release_dockerfiles[@]}" &&
     "$expected_count" -eq "${#release_build_args[@]}" ]] ||
    die "all inventory columns must have the same length"
  [[ "$expected_count" -gt 0 ]] || die "inventory must not be empty"

  for ((index = 0; index < expected_count; index++)); do
    name="${release_names[$index]}"
    image="${release_images[$index]}"
    service="${release_services[$index]}"
    role="${release_roles[$index]}"
    context="${release_contexts[$index]}"
    dockerfile="${release_dockerfiles[$index]}"
    build_args="${release_build_args[$index]}"
    [[ "$name" =~ ^[a-z0-9][a-z0-9-]*$ ]] || die "invalid image record name: $name"
    [[ "$image" =~ ^henukit-[a-z0-9][a-z0-9-]*$ ]] || die "invalid image name: $image"
    [[ "$service" =~ ^[a-z0-9][a-z0-9-]*$ ]] || die "invalid Compose service: $service"
    [[ "$role" == "baseline" || "$role" == "conditional" ]] || die "invalid runtime role: $role"
    [[ "$context" == "." || ( "$context" != /* && "$context" != *".."* ) ]] || die "invalid build context: $context"
    [[ "$dockerfile" != /* && "$dockerfile" != *".."* && "$dockerfile" == *"/Dockerfile"* ]] ||
      die "invalid Dockerfile path: $dockerfile"
    [[ "$build_args" != *$'\r'* ]] || die "build arguments must use LF line endings"
    for ((other = 0; other < index; other++)); do
      [[ "$name" != "${release_names[$other]}" ]] || die "duplicate record name: $name"
      [[ "$image" != "${release_images[$other]}" ]] || die "duplicate image: $image"
      [[ "$service" != "${release_services[$other]}" ]] || die "duplicate Compose service: $service"
    done
  done

  local skip_index matched found_role
  for ((skip_index = 0; skip_index < ${#release_skippable_images[@]}; skip_index++)); do
    image="${release_skippable_images[$skip_index]}"
    [[ "$image" =~ ^henukit-[a-z0-9][a-z0-9-]*$ ]] || die "invalid skippable image: $image"
    for ((other = 0; other < skip_index; other++)); do
      [[ "$image" != "${release_skippable_images[$other]}" ]] || die "duplicate skippable image: $image"
    done
    matched=0
    found_role=""
    for ((index = 0; index < expected_count; index++)); do
      if [[ "${release_images[$index]}" == "$image" ]]; then
        matched=1
        found_role="${release_roles[$index]}"
        break
      fi
    done
    [[ "$matched" -eq 1 ]] || die "skippable image is not in the canonical inventory: $image"
    [[ "$found_role" == "conditional" ]] || die "skippable image must have conditional role: $image"
  done
}

emit_records() {
  local index
  for ((index = 0; index < ${#release_names[@]}; index++)); do
    printf '%s\t%s\t%s\t%s\n' \
      "${release_names[$index]}" \
      "${release_images[$index]}" \
      "${release_services[$index]}" \
      "${release_roles[$index]}"
  done
}

emit_images() {
  local role_filter="${1:-}"
  local index
  for ((index = 0; index < ${#release_names[@]}; index++)); do
    if [[ -z "$role_filter" || "${release_roles[$index]}" == "$role_filter" ]]; then
      printf '%s\n' "${release_images[$index]}"
    fi
  done
}

emit_conditional_services() {
  local index
  for ((index = 0; index < ${#release_names[@]}; index++)); do
    if [[ "${release_roles[$index]}" == "conditional" ]]; then
      printf '%s\t%s\n' "${release_services[$index]}" "${release_images[$index]}"
    fi
  done
}

emit_skippable_images() {
  local index
  for ((index = 0; index < ${#release_skippable_images[@]}; index++)); do
    printf '%s\n' "${release_skippable_images[$index]}"
  done
}

emit_skippable_services() {
  local skip_image index
  for skip_image in "${release_skippable_images[@]-}"; do
    [[ -n "$skip_image" ]] || continue
    for ((index = 0; index < ${#release_names[@]}; index++)); do
      if [[ "${release_images[$index]}" == "$skip_image" ]]; then
        printf '%s\t%s\n' "${release_services[$index]}" "${release_images[$index]}"
        break
      fi
    done
  done
}

emit_github_matrix() {
  local index separator=""
  printf '{"include":['
  for ((index = 0; index < ${#release_names[@]}; index++)); do
    printf '%s{"name":' "$separator"
    json_quote "${release_names[$index]}"
    printf ',"image":'
    json_quote "${release_images[$index]}"
    printf ',"context":'
    json_quote "${release_contexts[$index]}"
    printf ',"dockerfile":'
    json_quote "${release_dockerfiles[$index]}"
    printf ',"build_args":'
    json_quote "${release_build_args[$index]}"
    printf '}'
    separator=,
  done
  printf ']}\n'
}

validate_inventory

case "${1:-}" in
  --check)
    [[ $# -eq 1 ]] || { usage; exit 64; }
    ;;
  --records)
    [[ $# -eq 1 ]] || { usage; exit 64; }
    emit_records
    ;;
  --artifact-images|--load-images)
    [[ $# -eq 1 ]] || { usage; exit 64; }
    emit_images
    ;;
  --baseline-images)
    [[ $# -eq 1 ]] || { usage; exit 64; }
    emit_images baseline
    ;;
  --conditional-services)
    [[ $# -eq 1 ]] || { usage; exit 64; }
    emit_conditional_services
    ;;
  --skippable-images)
    [[ $# -eq 1 ]] || { usage; exit 64; }
    emit_skippable_images
    ;;
  --skippable-services)
    [[ $# -eq 1 ]] || { usage; exit 64; }
    emit_skippable_services
    ;;
  --github-matrix)
    [[ $# -eq 1 ]] || { usage; exit 64; }
    emit_github_matrix
    ;;
  --field)
    [[ $# -eq 3 ]] || { usage; exit 64; }
    record_field "$2" "$3"
    ;;
  *)
    usage
    exit 64
    ;;
esac
