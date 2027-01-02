// Code generated from console-gateway.yaml (SHA256 e36f9ac146a6a13a205fd1a58394d8bfbe3b93bb46a8e0550ac65d46ac2bbe64); DO NOT EDIT.
import { consoleRequest, readConsoleJSON, consoleReturnTo } from "./console-session";

export interface ConsoleAccessContext {
  permissions: Array<string>;
  scopes: Array<ConsoleScope>;
  verified_at: string;
}

export interface ConsoleAccountLookupRequest {
  email: string;
}

export interface ConsoleAccountLookupResult {
  account: ConsoleLookedUpAccount | null;
}

export interface ConsoleAccountMembership {
  lifetime: boolean;
  plan: "free" | "lifetime";
  version: number;
}

export interface ConsoleAccountMembershipEnvelope {
  membership: ConsoleAccountMembership;
}

export type ConsoleAccountOperationKind = "membership_grant" | "membership_revoke" | "point_adjustment" | "ticket_reply" | "ticket_transition";

export interface ConsoleAccountOperationResult {
  operation: ConsoleAccountOperationKind;
  result?: ConsoleAccountTicketCommandResult | ConsoleAccountMembershipEnvelope | ConsoleAccountPointAdjustmentResult;
  status: "succeeded" | "unknown";
}

export interface ConsoleAccountPointAdjustmentResult {
  balance: number;
  entry: ConsolePointLedgerEntry;
}

export interface ConsoleAccountTicket {
  category: string;
  created_at: string;
  display_name?: string;
  email?: string;
  id: string;
  reference: string;
  status: "open" | "in_progress" | "resolved";
  title: string;
  updated_at: string;
  version: number;
}

export interface ConsoleAccountTicketCommandResult {
  ticket: ConsoleAccountTicket;
}

export interface ConsoleAccountTicketDetail {
  events: Array<ConsoleAccountTicketEvent>;
  messages: Array<ConsoleAccountTicketMessage>;
  ticket: ConsoleAccountTicket;
}

export interface ConsoleAccountTicketEvent {
  created_at: string;
  from_status: "open" | "in_progress" | "resolved";
  id: string;
  kind: "operator_reply" | "status_transition" | "reopened";
  to_status: "open" | "in_progress" | "resolved";
}

export interface ConsoleAccountTicketFacts {
  as_of: string;
  counts: {
  in_progress: number;
  open: number;
  resolved: number;
  unresolved: number;
};
  scope: "global";
  stale: boolean;
  window: ConsoleTicketFactWindow;
}

export interface ConsoleAccountTicketMessage {
  author_kind: "user" | "operator";
  body: string;
  created_at: string;
  id: string;
}

export interface ConsoleAccountTicketQueue {
  tickets: Array<ConsoleAccountTicket>;
}

export interface ConsoleLibraryAuditActiveRelease {
  activated_at: string;
  activation_digest: string;
  material_counts: ConsoleLibraryAuditMaterialCounts;
  receipt_sha256: string;
  release_id: string;
}

export interface ConsoleLibraryAuditEvent {
  activation_digest: string;
  event_id: string;
  event_type: "release_activated";
  material_count: number;
  occurred_at: string;
  outcome: "succeeded";
  previous_release_id: string | null;
  release_id: string;
  summary: string;
}

export interface ConsoleLibraryAuditEvidenceSummary {
  active_delivery_id?: string;
  active_delivery_state?: MaterialsReleaseEvidenceState;
  delivery_count: number;
  projected_at?: string;
  projection_note: string;
  projection_status: MaterialsReleaseProjectionStatus;
  recommended_action?: MaterialsReleaseRecommendedAction;
  source_at?: string;
  webhook_succeeded_not_published: boolean;
}

export interface ConsoleLibraryAuditMaterialCounts {
  authenticated: number;
  public_free: number;
  published: number;
  restricted: number;
  total: number;
  withdrawn: number;
}

export interface ConsoleLibraryAuditPage {
  active_release: ConsoleLibraryAuditActiveRelease | null;
  checked_at: string;
  events: Array<ConsoleLibraryAuditEvent>;
  next_cursor: string | null;
  read_only: boolean;
  release_evidence: ConsoleLibraryAuditEvidenceSummary;
  release_id: string | null;
}

export interface ConsoleLibraryContributionSeason {
  claim_guidance: string;
  created_at: string;
  ends_at: string;
  id: string;
  name: string;
  prize_summary: string;
  slug: string;
  starts_at: string;
  status: ConsoleLibraryContributionSeasonStatus;
  updated_at: string;
  version: number;
}

export interface ConsoleLibraryContributionSeasonList {
  seasons: Array<ConsoleLibraryContributionSeason>;
}

export type ConsoleLibraryContributionSeasonStatus = "draft" | "active" | "ended";

export interface ConsoleLibrarySubmission {
  attribution_mode: LibrarySubmissionAttributionMode;
  attribution_role: LibrarySubmissionAttributionRole;
  byte_size: number;
  college?: string;
  content_type: string;
  copyright_confirmed: boolean;
  created_at: string;
  github_branch?: string | null;
  github_pr_number?: number | null;
  github_pr_url?: string | null;
  id: string;
  license_status: LibrarySubmissionLicenseStatus;
  material_type: LibraryCanonicalMaterialType;
  no_pii_confirmed: boolean;
  original_filename: string;
  oss_object_key: string;
  pr_error?: string | null;
  proposed_filename: string;
  public_display_name: string;
  published_at?: string | null;
  published_material_id?: string | null;
  published_release_id?: string | null;
  review_note?: string | null;
  review_status?: LibrarySubmissionReviewStatus | null;
  reviewed_at?: string | null;
  reviewer_user_id?: string | null;
  season_id?: string | null;
  sha256: string;
  source_note: string;
  source_type: LibrarySubmissionSourceType;
  status: LibrarySubmissionStatus;
  subject: string;
  submitter_user_id: string;
  title: string;
  updated_at: string;
  version: number;
  year?: string;
}

export interface ConsoleLibrarySubmissionApproveRequest {
  college?: string;
  license_status?: LibrarySubmissionLicenseStatus;
  material_type?: LibraryCanonicalMaterialType;
  proposed_filename?: string;
  review_note?: string;
  review_status?: LibrarySubmissionReviewStatus;
  source_note?: string;
  source_type?: LibrarySubmissionSourceType;
  subject?: string;
  title?: string;
  version: number;
  year?: string;
}

export interface ConsoleLibrarySubmissionDownloadGrant {
  expires_at: string;
  location: string;
  method: "GET";
}

export interface ConsoleLibrarySubmissionList {
  submissions: Array<ConsoleLibrarySubmission>;
}

export interface ConsoleLibrarySubmissionRejectRequest {
  review_note: string;
  version: number;
}

export interface ConsoleLibrarySubmissionRetryPRRequest {
  version: number;
}

export interface ConsoleLookedUpAccount {
  display_name?: string;
  email: string;
  id: string;
  status: "active" | "suspended" | "deleted";
}

export interface ConsoleMaterialCapabilities {
  download: boolean;
  preview: boolean;
}

export interface ConsoleMaterialPage {
  checked_at: string;
  materials: Array<ConsoleMaterialProjection>;
  next_cursor: string | null;
  release_id: string | null;
}

export interface ConsoleMaterialProjection {
  access_level: "public_free" | "authenticated" | "restricted";
  capabilities: ConsoleMaterialCapabilities;
  material_id: string;
  release_id: string;
  revision: string;
  sha256: string;
  status: "published" | "withdrawn";
}

export interface ConsoleMembershipAccountPage {
  accounts: Array<ConsoleMembershipAccountSummary>;
  next_page: number | null;
}

export interface ConsoleMembershipAccountSearchRequest {
  page: number;
  query: string;
}

export interface ConsoleMembershipAccountSummary {
  display_name?: string;
  email: string;
  id: string;
  membership: ConsoleAccountMembership | null;
  status: "active" | "suspended" | "deleted";
}

export interface ConsoleMembershipMutationRequest {
  expected_version: number;
  reason: string;
}

export interface ConsoleMembershipOrder {
  amount_cents: number;
  created_at: string;
  id: string;
  plan: "lifetime";
  status: "created" | "pending_payment" | "paid" | "closed" | "failed" | "refunded";
  updated_at: string;
  version: number;
}

export interface ConsoleMembershipOrderCommandRequest {
  expected_version: number;
  reason: string;
}

export interface ConsoleMembershipOrderRefund {
  amount_cents: number;
  id: string;
  status: "processing" | "succeeded" | "closed" | "abnormal";
}

export interface ConsoleMembershipOrderRefundResult {
  order: ConsoleMembershipOrder;
  refund: ConsoleMembershipOrderRefund;
}

export interface ConsoleMembershipOrderResult {
  order: ConsoleMembershipOrder;
}

export interface ConsoleModuleMetric {
  hint?: string;
  label: string;
  value: string;
}

export interface ConsoleModuleSummary {
  as_of?: string;
  id: "portal" | "platform" | "notice" | "library" | "quizcraft" | "food";
  last_success_at?: string;
  metrics: Array<ConsoleModuleMetric>;
  request_id: string;
  status: "ok" | "empty" | "partial" | "stale" | "unavailable";
  status_message: string;
  unavailable_reason?: ConsoleModuleUnavailableReason;
}

export type ConsoleModuleUnavailableReason = "not_onboarded" | "operator_disabled";

export interface ConsoleOperatorReplyRequest {
  body: string;
  expected_version: number;
}

export interface ConsoleOverview {
  generated_at: string;
  modules: Array<ConsoleModuleSummary>;
}

export interface ConsolePointAdjustmentRequest {
  amount: number;
  reason: string;
  user_id: string;
}

export interface ConsolePointLedgerEntry {
  amount: number;
  created_at: string;
  id: string;
  reason: string;
}

export interface ConsoleScope {
  kind: "platform" | "product";
  product_code?: string;
}

export interface ConsoleSession {
  access_context: ConsoleAccessContext;
  expires_at: string;
  user: {
  id: string;
};
}

export interface ConsoleTicketFactReference {
  id: string;
  reference: string;
  status: "open" | "in_progress" | "resolved";
  title: string;
  updated_at: string;
  version: number;
}

export interface ConsoleTicketFactWindow {
  filter: ConsoleTicketFactsFilter;
  has_more: boolean;
  items: Array<ConsoleTicketFactReference>;
  limit: number;
  matched_total: number;
  returned: number;
}

export type ConsoleTicketFactsFilter = "unresolved" | "all" | "open" | "in_progress" | "resolved";

export interface ConsoleTicketTransitionRequest {
  expected_version: number;
  status: "in_progress" | "resolved";
}

export interface ControlPlatformWorkerRequest {
  action: "pause" | "drain" | "resume";
  expected_revision: number;
  reason: string;
}

export interface CorrectionReviewCommand {
  expected_version: string;
  kind: "correction_resolve" | "correction_reject";
  payload: ReviewPayload;
  resource_id: string;
}

export interface CourseArchiveCommand {
  expected_version: string;
  kind: "course_archive";
  payload: EmptyPayload;
  resource_id: string;
}

export interface CourseCreateCommand {
  kind: "course_create";
  payload: CourseCreatePayload;
}

export interface CourseCreatePayload {
  collegeId: string;
  description?: string;
  examScope?: string;
  grade: string;
  majorId: string;
  name: string;
  schoolId: string;
  slug: string;
  status?: "draft" | "published" | "archived";
}

export interface CourseMutationPayload {
  collegeId?: string;
  description?: string;
  examScope?: string;
  grade?: string;
  majorId?: string;
  name?: string;
  schoolId?: string;
  slug?: string;
  status?: "draft" | "published" | "archived";
}

export interface CourseUpdateCommand {
  expected_version: string;
  kind: "course_update";
  payload: CourseMutationPayload;
  resource_id: string;
}

export interface CoverTaskDetail {
  actionable_reason: string;
  actionable_reason_code: string;
  attempt: number;
  checked_at: string;
  completed_at?: string;
  cover_bytes?: number;
  cover_height?: number;
  cover_sha256?: string;
  cover_width?: number;
  created_at: string;
  delivery_generation: number;
  last_receipt: CoverTaskReceipt;
  last_retry?: CoverTaskLastRetry;
  lease_state: "none" | "active" | "expired";
  lease_until?: string;
  leased_node_ref?: string;
  material_id: string;
  material_ref: string;
  operational_status: CoverTaskOperationalStatus;
  outcome_reason?: string;
  recent_events?: Array<CoverTaskReceipt>;
  release_id: string;
  render_version: string;
  retry_count: number;
  retry_eligibility: CoverTaskRetryEligibility;
  route_generation: number;
  source_at: string;
  source_sha256: string;
  status: "queued" | "leased" | "completed" | "skipped" | "quarantined" | "outcome_unknown";
  task_id: string;
  task_ref: string;
  updated_at: string;
  version: number;
  wait_duration_seconds: number;
}

export interface CoverTaskLastRetry {
  actor_user_id: string;
  reason: string;
  requested_at: string;
}

export interface CoverTaskListSnapshot {
  checked_at: string;
  counts: {
  completed: number;
  lease_expired: number;
  outcome_unknown: number;
  quarantined: number;
  running: number;
  skipped: number;
  total: number;
  undispatched: number;
};
  source_at?: string;
  tasks: Array<CoverTaskDetail>;
}

export type CoverTaskOperationalStatus = "undispatched" | "running" | "lease_expired" | "quarantined" | "outcome_unknown" | "completed" | "skipped";

export interface CoverTaskReceipt {
  actor_ref?: string;
  attempt: number;
  event_type: string;
  reason_code: string;
  recorded_at: string;
  summary: string;
}

export interface CoverTaskRetryEligibility {
  allowed: boolean;
  current_input_valid: boolean;
  has_active_lease: boolean;
  reason: string;
  reason_code: string;
  safe_to_recompute: boolean;
  version_compatible: boolean;
}

export interface CoverTaskRetryReceipt {
  actor_user_id: string;
  attempt: number;
  delivery_generation: number;
  idempotency_key: string;
  idempotent_replay: boolean;
  operation: "cover_task_retry";
  operational_status: "undispatched";
  previous_version: number;
  reason: string;
  recorded_at: string;
  retry_count: number;
  status: "succeeded";
  task_id: string;
  task_ref: string;
  task_status: "queued";
  version: number;
}

export interface CreateConsoleLibraryContributionSeasonRequest {
  claim_guidance?: string;
  ends_at: string;
  name: string;
  prize_summary?: string;
  slug: string;
  starts_at: string;
  status: ConsoleLibraryContributionSeasonStatus;
}

export interface CreateNoticeSourceRequest {
  canonical_url: string;
  code: string;
  name: string;
}

export interface CreateNoticeVersionRequest {
  body: string;
  source_published_at?: string;
  source_url: string;
  title: string;
}

export interface EmptyPayload {
}

export interface ErrorEnvelope {
  error: ErrorObject;
  request_id: string;
}

export interface ErrorObject {
  code: string;
  message: string;
}

export interface FoodAnomalyTicket {
  created_at: string;
  details: string;
  id: string;
  kind: "duplicate" | "spam" | "quality" | "location";
  severity: "low" | "medium" | "high";
  status: "open" | "resolved" | "dismissed";
  updated_at: string;
  venue_name: string;
  version: number;
}

export type FoodCampus = "minglun" | "jinming" | "longzihu";

export interface FoodCommand {
  expected_version: number;
  kind: FoodCommandKind;
  payload: FoodCommandPayload;
  resource_id: string;
}

export type FoodCommandKind = "submission_approve" | "submission_reject" | "submission_edit" | "post_edit" | "anomaly_resolve" | "anomaly_dismiss" | "tier_adjustment_confirm" | "tier_adjustment_reject";

export interface FoodCommandPayload {
  campus?: FoodCampus;
  description?: string;
  hidden?: boolean;
  hours_reference?: string;
  item_name?: string;
  note: string;
  price_reference?: string;
  review_text?: string;
  tier?: FoodPostTier;
  venue_name?: string;
}

export interface FoodFactReference {
  id: string;
  status: "pending" | "open";
  updated_at: string;
  version: number;
}

export interface FoodFactWindow {
  filter: "pending" | "open";
  has_more: boolean;
  items: Array<FoodFactReference>;
  limit: number;
  returned: number;
}

export interface FoodFacts {
  as_of: string;
  counts: {
  open_anomalies: number;
  pending_submissions: number;
  pending_tier_adjustments: number;
};
  scope: "global";
  stale: boolean;
  windows: {
  anomalies: FoodFactWindow;
  submissions: FoodFactWindow;
  tier_adjustments: FoodFactWindow;
};
}

export interface FoodFailedOperation {
  error_code: "FOOD_CONFLICT";
  operation: FoodCommandKind;
  resource_id: string;
  state: "failed";
}

export type FoodOperationOutcome = FoodOperationResult | FoodFailedOperation;

export interface FoodOperationResult {
  operation: FoodCommandKind;
  resource_id?: string;
  state: "succeeded" | "unknown";
  version?: number;
}

export interface FoodPost {
  author_display_name: string;
  campus: FoodCampus;
  created_at: string;
  hidden: boolean;
  hours_reference: string;
  id: string;
  price_reference: string;
  review_text: string;
  tier: FoodPostTier;
  updated_at: string;
  venue_name: string;
  version: number;
}

export type FoodPostTier = "hang" | "top" | "elite" | "npc" | "bad";

export interface FoodSubmission {
  campus: FoodCampus | null;
  description: string;
  id: string;
  item_name: string;
  status: "pending" | "approved" | "rejected";
  submitted_at: string;
  updated_at: string;
  venue_name: string;
  version: number;
}

export interface FoodTierAdjustment {
  created_at: string;
  current_tier: "featured" | "recommended" | "standard" | "watch";
  id: string;
  proposed_tier: "featured" | "recommended" | "standard" | "watch";
  reason: string;
  status: "pending" | "confirmed" | "rejected";
  updated_at: string;
  venue_name: string;
  version: number;
}

export interface FoodWorkspace {
  anomaly_tickets: Array<FoodAnomalyTicket>;
  as_of: string;
  posts: Array<FoodPost>;
  stale: boolean;
  status: "ok" | "empty" | "stale";
  status_message: string;
  submissions: Array<FoodSubmission>;
  tier_adjustments: Array<FoodTierAdjustment>;
}

export type LibraryCanonicalMaterialType = "handout" | "exam" | "slides" | "exercise" | "answer" | "note" | "textbook";

export type LibraryCommand = CourseCreateCommand | CourseUpdateCommand | CourseArchiveCommand | MaterialCreateCommand | MaterialUpdateCommand | MaterialArchiveCommand | SubmissionReviewCommand | CorrectionReviewCommand;

export type LibraryCommandKind = "course_create" | "course_update" | "course_archive" | "material_create" | "material_update" | "material_archive" | "submission_approve" | "submission_reject" | "correction_resolve" | "correction_reject";

export interface LibraryCorrection {
  description: string;
  id: string;
  reason: string;
  status: "pending" | "approved" | "rejected";
  target_id: string;
  target_type: "course" | "material";
  updated_at: string;
}

export interface LibraryCourse {
  grade: string;
  id: string;
  name: string;
  slug: string;
  status: "draft" | "published" | "archived";
  updated_at: string;
}

export interface LibraryDownload {
  access_level: "public" | "authenticated" | "restricted";
  downloaded_at: string;
  id: string;
  material_id: string;
  material_title: string;
}

export interface LibraryMaterial {
  access_level: "public" | "authenticated" | "restricted";
  course_id: string;
  file_name: string;
  file_size: number;
  id: string;
  status: "draft" | "pending" | "published" | "rejected" | "archived";
  title: string;
  type: "knowledge_note" | "mock_paper" | "answer" | "quick_review" | "past_exam" | "other";
  updated_at: string;
}

export interface LibraryOperationResult {
  operation: LibraryCommandKind;
  resource_id?: string;
  state: "succeeded" | "unknown";
}

export interface LibraryReadiness {
  capabilities: {
  change_requests_ready?: boolean;
  commands: boolean;
  courses_write?: boolean;
  materials_write?: boolean;
  operation_results: boolean;
  publish?: boolean;
  releases_read?: boolean;
  review?: boolean;
  workspace: boolean;
};
  checked_at: string;
  management: "not_ready" | "ready";
  reason: "management_migration_pending" | "native_catalog_ready" | "none";
}

export type LibrarySubmissionAttributionMode = "named" | "anonymous";

export type LibrarySubmissionAttributionRole = "collector" | "author";

export type LibrarySubmissionLicenseStatus = "learning-reference" | "public-review-only" | "authorized-redistribution";

export type LibrarySubmissionReviewStatus = "basic-reviewed" | "verified";

export type LibrarySubmissionSourceType = "teacher-courseware" | "teacher-handout" | "course-group" | "student-recall" | "community-note" | "personal-note" | "doc-converted" | "other";

export type LibrarySubmissionStatus = "uploading" | "pending_review" | "pr_creating" | "pr_open" | "published" | "rejected" | "withdrawn" | "pr_failed";

export interface LibraryWorkspace {
  corrections: Array<LibraryCorrection>;
  courses: Array<LibraryCourse>;
  degraded: boolean;
  downloads: Array<LibraryDownload>;
  generated_at: string;
  materials: Array<LibraryMaterial>;
  status: "ok" | "partial" | "unavailable";
  status_message: string;
  submissions: Array<LibraryMaterial>;
}

export interface MaterialArchiveCommand {
  expected_version: string;
  kind: "material_archive";
  payload: EmptyPayload;
  resource_id: string;
}

export interface MaterialChangeCandidateDiff {
  current_revision?: string;
  current_sha256?: string;
  current_status?: string;
  expected_revision: string;
  expected_sha256: string;
  material_id: string;
  reason?: string;
  result: "match" | "missing" | "conflict";
}

export interface MaterialChangeConfirmRequest {
  confirmation_token: string;
  expected_release_id: string;
  expected_release_sha256: string;
  materials: Array<MaterialChangeRequestItem>;
  operation: "withdraw";
}

export interface MaterialChangeDryRun {
  all_match: boolean;
  all_present: boolean;
  candidate_diffs: Array<MaterialChangeCandidateDiff>;
  confirmation_expires_at?: string;
  confirmation_token?: string;
  current_release_id?: string;
  current_release_sha256?: string;
  expected_release_id: string;
  expected_release_sha256: string;
  operation: "withdraw";
  ready: boolean;
}

export interface MaterialChangeRequestInput {
  expected_release_id: string;
  expected_release_sha256: string;
  materials: Array<MaterialChangeRequestItem>;
  operation: "withdraw";
}

export interface MaterialChangeRequestItem {
  expected_revision: string;
  expected_sha256: string;
  material_id: string;
}

export interface MaterialChangeRequestItemStatus {
  material_id: string;
  reason?: string;
  status: "pending" | "confirmed" | "rejected" | "conflict";
}

export interface MaterialChangeRequestStatus {
  created_at?: string;
  expires_at?: string;
  items: Array<MaterialChangeRequestItemStatus>;
  operation?: "withdraw";
  request_id?: string;
  status: "pending" | "confirmed" | "expired" | "rejected" | "conflict" | "unknown";
}

export interface MaterialCreateCommand {
  kind: "material_create";
  payload: MaterialCreatePayload;
}

export interface MaterialCreatePayload {
  accessLevel?: "free" | "login_required";
  courseId: string;
  description?: string;
  fileName?: string;
  fileSize?: number;
  previewContent?: string;
  status?: "draft" | "pending" | "published" | "rejected" | "archived";
  storageKey: string;
  title: string;
  type?: "knowledge_note" | "mock_paper" | "answer" | "quick_review" | "past_exam" | "other";
}

export interface MaterialUpdateCommand {
  expected_version: string;
  kind: "material_update";
  payload: MaterialUpdatePayload;
  resource_id: string;
}

export interface MaterialUpdatePayload {
  accessLevel?: "free" | "login_required";
  courseId?: string;
  description?: string;
  previewContent?: string;
  status?: "draft" | "pending" | "published" | "rejected" | "archived";
  title?: string;
  type?: "knowledge_note" | "mock_paper" | "answer" | "quick_review" | "past_exam" | "other";
}

export interface MaterialsReleaseDeliveryEvidence {
  accepted_at?: string;
  correlation_kind: "webhook_delivery" | "admin_request";
  delivery_id: string;
  guidance: string;
  receipt_sha256?: string;
  recommended_action: MaterialsReleaseRecommendedAction;
  ref: string;
  release_commit_sha256?: string;
  release_id?: string;
  repository: string;
  runbook_ref: string;
  source_sha: string;
  stages: MaterialsReleaseStages;
  state: MaterialsReleaseEvidenceState;
  updated_at?: string;
  webhook_succeeded_not_published: boolean;
}

export interface MaterialsReleaseEvidenceDetail {
  checked_at: string;
  delivery: MaterialsReleaseDeliveryEvidence;
  non_blocking: boolean;
  projected_at?: string;
  projection_note: string;
  projection_status: MaterialsReleaseProjectionStatus;
  read_only: boolean;
  source_at?: string;
  versions: MaterialsReleaseEvidenceVersions;
}

export interface MaterialsReleaseEvidenceSnapshot {
  checked_at: string;
  deliveries: Array<MaterialsReleaseDeliveryEvidence>;
  non_blocking: boolean;
  projected_at?: string;
  projection_note: string;
  projection_status: MaterialsReleaseProjectionStatus;
  read_only: boolean;
  source_at?: string;
  versions: MaterialsReleaseEvidenceVersions;
}

export type MaterialsReleaseEvidenceState = "waiting" | "missing_receipt" | "single_object_only" | "in_maintenance" | "unknown_commit" | "recovering" | "verified" | "superseded" | "failed_before_maintenance";

export interface MaterialsReleaseEvidenceVersions {
  active_materials_receipt_sha256?: string;
  active_materials_release_id: string;
  app_version: string;
  materials_tool_version: string;
}

export type MaterialsReleaseProjectionStatus = "ok" | "missing" | "unreadable" | "stale";

export type MaterialsReleaseRecommendedAction = "wait" | "inspect" | "recover_by_runbook" | "none";

export interface MaterialsReleaseStageEvidence {
  active_release_id?: string;
  asset_count?: number;
  attempt_locator?: string;
  complete_commit?: boolean;
  download_starts_since_activation?: number;
  journal_phase?: string;
  maintenance_active?: boolean;
  observed_at?: string;
  receipt_sha256?: string;
  release_commit_sha256?: string;
  release_id?: string;
  reviewed_assets?: number;
  single_object_receipt_count?: number;
  status: MaterialsReleaseStageStatus;
  summary: string;
  verified_release_id?: string;
}

export type MaterialsReleaseStageStatus = "confirmed" | "pending" | "missing" | "partial" | "maintenance" | "unknown" | "recovering" | "failed" | "superseded";

export interface MaterialsReleaseStages {
  accepted: MaterialsReleaseStageEvidence;
  activation: MaterialsReleaseStageEvidence;
  download_readback: MaterialsReleaseStageEvidence;
  oss_commit: MaterialsReleaseStageEvidence;
  prepared: MaterialsReleaseStageEvidence;
  sealed: MaterialsReleaseStageEvidence;
}

export interface NoticeAudience {
  kind?: "all_students" | "college" | "role";
  value?: string;
}

export interface NoticeDistributionRequest {
  audience: NoticeAudience;
  channel: "in_app" | "email" | "qq_group";
  expected_revision: number;
}

export interface NoticeReviewRequest {
  decision: "approved" | "rejected";
  expected_revision: number;
  note?: string;
}

export interface NoticeSnapshot {
  generated_at: string;
  items: Array<NoticeVersion>;
}

export interface NoticeSource {
  code: string;
  id: string;
  name: string;
}

export interface NoticeVersion {
  body: string;
  content_hash: string;
  created_at: string;
  distribution_attempt_count?: number;
  distribution_count: number;
  distribution_status?: "queued" | "processing" | "delivered" | "failed";
  id: string;
  revision: number;
  source: NoticeSource;
  source_published_at?: string;
  source_url: string;
  state: "pending_review" | "approved" | "rejected" | "distributed";
  title: string;
  version: number;
}

export interface PlatformAccessGrantInput {
  role_code: string;
  scope: PlatformScope;
}

export interface PlatformNode {
  desired_state: "running" | "paused" | "revoked" | "unknown";
  id: string;
  last_heartbeat_at?: string;
  name: string;
  processes: Array<PlatformWorkerProcess>;
  source: string;
  source_at?: string;
  status: "online" | "process_disconnected" | "no_capacity" | "unknown";
  version: string;
}

export interface PlatformOperationResult {
  operation: "session_revoke" | "access_update" | "worker_control";
  resource_id?: string;
  resource_version?: number;
  status: "succeeded" | "unknown";
}

export interface PlatformOperationsAccount {
  authorization_revision: number;
  created_at: string;
  display_name?: string;
  email: string;
  email_verified: boolean;
  grants: Array<PlatformAccessGrantInput>;
  id: string;
  status: "active" | "suspended" | "deleted";
}

export interface PlatformOperationsAccountPage {
  accounts: Array<PlatformOperationsAccount>;
  next_cursor: string | null;
  next_page: number | null;
}

export interface PlatformOperationsAccountSearchRequest {
  cursor?: string;
  page: number;
  query: string;
  snapshot_at: string;
}

export interface PlatformOperationsAuditEvent {
  actor_user_id: string;
  created_at: string;
  decision: "allowed" | "denied";
  display_name?: string;
  email?: string;
  permission_code: string;
  reason_code: string;
  request_id: string;
  target_kind: "platform" | "product" | "resource";
  target_product_code?: string;
  target_resource_id?: string;
  target_resource_type?: string;
}

export interface PlatformOperationsDependencies {
  postgres: "ready" | "unavailable";
  redis: "ready" | "unavailable";
}

export interface PlatformOperationsInboxItem {
  created_at: string;
  id: string;
  owner_user_id?: string;
  priority: "low" | "normal" | "high" | "urgent";
  sla_due_at?: string;
  source_product_code: string;
  source_resource_id: string;
  source_resource_type: string;
  source_resource_url?: string;
  status: "open" | "in_progress" | "blocked" | "resolved" | "cancelled" | "archived";
  updated_at: string;
  version: number;
}

export interface PlatformOperationsMailStatus {
  accepted: number;
  dead_letters: number;
  delivered: number;
  failed: number;
  pending: number;
  processing: number;
  retry_due: number;
}

export interface PlatformOperationsPageState {
  next_cursor: string | null;
  next_page: number | null;
  page: number;
}

export interface PlatformOperationsPagination {
  accounts: PlatformOperationsPageState;
  audit: PlatformOperationsPageState;
  inbox_items: PlatformOperationsPageState;
  sessions: PlatformOperationsPageState;
}

export interface PlatformOperationsSession {
  client_id?: string;
  display_name?: string;
  email: string;
  expires_at: string;
  id: string;
  kind: "core" | "client_exchange";
  last_seen_at: string;
  revoked_at?: string;
  user_id: string;
}

export interface PlatformOperationsSnapshot {
  access_context: ConsoleAccessContext;
  accounts: Array<PlatformOperationsAccount>;
  audit: Array<PlatformOperationsAuditEvent>;
  dependencies: PlatformOperationsDependencies;
  generated_at: string;
  inbox_items: Array<PlatformOperationsInboxItem>;
  mail: PlatformOperationsMailStatus;
  nodes?: Array<PlatformNode>;
  pagination: PlatformOperationsPagination;
  sessions: Array<PlatformOperationsSession>;
}

export interface PlatformScope {
  kind: "platform" | "product" | "resource";
  product_code?: string;
  resource_id?: string;
  resource_type?: string;
}

export interface PlatformWorkerProcess {
  active_leases?: number;
  capability: string;
  desired_state: "running" | "paused" | "draining" | "revoked" | "unknown";
  desired_state_reason?: string;
  desired_state_updated_at?: string;
  id: string;
  last_heartbeat_at?: string;
  name: string;
  revision?: number;
  slots_total: number;
  slots_used: number;
  source_at?: string;
  status: "online" | "draining" | "drained" | "disconnected" | "unknown";
  version: string;
}

export interface ReleaseChangeConfirmRequest {
  confirmation_token: string;
  expected_active_receipt_sha256: string;
  expected_active_release_id: string;
  expected_retained_receipt_sha256: string;
  expected_retained_release_id: string;
  operation: "replacement" | "restore";
}

export interface ReleaseChangeDryRun {
  all_match: boolean;
  confirmation_expires_at?: string;
  confirmation_token?: string;
  current_active_receipt_sha256?: string;
  current_active_release_id?: string;
  expected_active_receipt_sha256: string;
  expected_active_release_id: string;
  expected_retained_receipt_sha256: string;
  expected_retained_release_id: string;
  operation: "replacement" | "restore";
  ready: boolean;
  retained_release_present: boolean;
}

export interface ReleaseChangeRequestInput {
  expected_active_receipt_sha256: string;
  expected_active_release_id: string;
  expected_retained_receipt_sha256: string;
  expected_retained_release_id: string;
  operation: "replacement" | "restore";
}

export interface ReleaseChangeRequestStatus {
  claimed_at?: string;
  completed_at?: string;
  completion_reason?: string;
  completion_result?: "succeeded" | "failed" | "conflict" | "needs_reconcile";
  created_at?: string;
  expected_active_receipt_sha256?: string;
  expected_active_release_id?: string;
  expected_retained_receipt_sha256?: string;
  expected_retained_release_id?: string;
  expires_at?: string;
  operation?: "replacement" | "restore";
  request_id?: string;
  status: "pending" | "claimed" | "confirmed" | "conflict" | "expired" | "failed" | "unknown";
}

export interface RetryCoverTaskRequest {
  expected_version: number;
  reason: string;
}

export interface ReviewPayload {
  reviewReason?: string;
}

export interface RevokePlatformSessionRequest {
  expected_active: boolean;
}

export interface SubmissionReviewCommand {
  expected_version: string;
  kind: "submission_approve" | "submission_reject";
  payload: ReviewPayload;
  resource_id: string;
}

export interface SuccessEnvelope {
  data: unknown;
  request_id: string;
}

export interface UpdateConsoleLibraryContributionSeasonRequest {
  claim_guidance?: string;
  ends_at?: string;
  name?: string;
  prize_summary?: string;
  starts_at?: string;
  status?: ConsoleLibraryContributionSeasonStatus;
  version: number;
}

export interface UpdatePlatformAccessRequest {
  expected_revision: number;
  grants: Array<PlatformAccessGrantInput>;
  status: "active" | "suspended" | "deleted";
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function isUUID(value: unknown): value is string {
  // PostgreSQL's uuid type and google/uuid.Parse accept the canonical
  // 8-4-4-4-12 hexadecimal shape even when deterministic imported values do
  // not carry RFC version/variant marker bits.
  return typeof value === "string" && /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(value);
}

function isDateTime(value: unknown): value is string {
  return typeof value === "string" && !Number.isNaN(Date.parse(value));
}

function isConsoleAccessContext(value: unknown): value is ConsoleAccessContext {
  return isRecord(value) && "permissions" in value && Array.isArray(value["permissions"]) && value["permissions"].every((item) => typeof item === "string") && "scopes" in value && Array.isArray(value["scopes"]) && value["scopes"].every((item) => isConsoleScope(item)) && "verified_at" in value && isDateTime(value["verified_at"]) && Object.keys(value).every((key) => ["permissions","scopes","verified_at"].includes(key));
}

function isConsoleAccountLookupRequest(value: unknown): value is ConsoleAccountLookupRequest {
  return isRecord(value) && "email" in value && typeof value["email"] === "string" && Array.from(value["email"]).length >= 5 && Array.from(value["email"]).length <= 320 && new RegExp("^[^\\s@]+@[^\\s@]+\\.[^\\s@]+$").test(value["email"]) && Object.keys(value).every((key) => ["email"].includes(key));
}

function isConsoleAccountLookupResult(value: unknown): value is ConsoleAccountLookupResult {
  return isRecord(value) && "account" in value && true && ([(isConsoleLookedUpAccount(value["account"])), (value["account"] === null)].filter(Boolean).length === 1) && Object.keys(value).every((key) => ["account"].includes(key));
}

function isConsoleAccountMembership(value: unknown): value is ConsoleAccountMembership {
  return isRecord(value) && "lifetime" in value && typeof value["lifetime"] === "boolean" && "plan" in value && typeof value["plan"] === "string" && ["free","lifetime"].includes(value["plan"]) && "version" in value && typeof value["version"] === "number" && Number.isSafeInteger(value["version"]) && value["version"] >= 1 && Object.keys(value).every((key) => ["lifetime","plan","version"].includes(key)) && true && (!(isRecord(value) && "plan" in value && value["plan"] === "free") || isRecord(value) && "lifetime" in value && value["lifetime"] === false) && true && (!(isRecord(value) && "plan" in value && value["plan"] === "lifetime") || isRecord(value) && "lifetime" in value && value["lifetime"] === true);
}

function isConsoleAccountMembershipEnvelope(value: unknown): value is ConsoleAccountMembershipEnvelope {
  return isRecord(value) && "membership" in value && isConsoleAccountMembership(value["membership"]) && Object.keys(value).every((key) => ["membership"].includes(key));
}

function isConsoleAccountOperationKind(value: unknown): value is ConsoleAccountOperationKind {
  return typeof value === "string" && ["membership_grant","membership_revoke","point_adjustment","ticket_reply","ticket_transition"].includes(value);
}

function isConsoleAccountOperationResult(value: unknown): value is ConsoleAccountOperationResult {
  return isRecord(value) && "operation" in value && isConsoleAccountOperationKind(value["operation"]) && (!("result" in value) || true && ([(isConsoleAccountTicketCommandResult(value["result"])), (isConsoleAccountMembershipEnvelope(value["result"])), (isConsoleAccountPointAdjustmentResult(value["result"]))].filter(Boolean).length === 1)) && "status" in value && typeof value["status"] === "string" && ["succeeded","unknown"].includes(value["status"]) && Object.keys(value).every((key) => ["operation","result","status"].includes(key));
}

function isConsoleAccountPointAdjustmentResult(value: unknown): value is ConsoleAccountPointAdjustmentResult {
  return isRecord(value) && "balance" in value && typeof value["balance"] === "number" && Number.isSafeInteger(value["balance"]) && value["balance"] >= 0 && value["balance"] <= 9.007199254740991e+15 && "entry" in value && isConsolePointLedgerEntry(value["entry"]) && Object.keys(value).every((key) => ["balance","entry"].includes(key));
}

function isConsoleAccountTicket(value: unknown): value is ConsoleAccountTicket {
  return isRecord(value) && "category" in value && typeof value["category"] === "string" && Array.from(value["category"]).length <= 80 && new RegExp("^[a-z][a-z0-9_-]*$").test(value["category"]) && "created_at" in value && isDateTime(value["created_at"]) && (!("display_name" in value) || typeof value["display_name"] === "string" && Array.from(value["display_name"]).length <= 80) && (!("email" in value) || typeof value["email"] === "string" && Array.from(value["email"]).length <= 320) && "id" in value && isUUID(value["id"]) && "reference" in value && typeof value["reference"] === "string" && new RegExp("^HKT-[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$").test(value["reference"]) && "status" in value && typeof value["status"] === "string" && ["open","in_progress","resolved"].includes(value["status"]) && "title" in value && typeof value["title"] === "string" && Array.from(value["title"]).length <= 160 && "updated_at" in value && isDateTime(value["updated_at"]) && "version" in value && typeof value["version"] === "number" && Number.isSafeInteger(value["version"]) && value["version"] >= 1 && Object.keys(value).every((key) => ["category","created_at","display_name","email","id","reference","status","title","updated_at","version"].includes(key));
}

function isConsoleAccountTicketCommandResult(value: unknown): value is ConsoleAccountTicketCommandResult {
  return isRecord(value) && "ticket" in value && isConsoleAccountTicket(value["ticket"]) && Object.keys(value).every((key) => ["ticket"].includes(key));
}

function isConsoleAccountTicketDetail(value: unknown): value is ConsoleAccountTicketDetail {
  return isRecord(value) && "events" in value && Array.isArray(value["events"]) && value["events"].length <= 1000 && value["events"].every((item) => isConsoleAccountTicketEvent(item)) && "messages" in value && Array.isArray(value["messages"]) && value["messages"].length <= 1000 && value["messages"].every((item) => isConsoleAccountTicketMessage(item)) && "ticket" in value && isConsoleAccountTicket(value["ticket"]) && Object.keys(value).every((key) => ["events","messages","ticket"].includes(key));
}

function isConsoleAccountTicketEvent(value: unknown): value is ConsoleAccountTicketEvent {
  return isRecord(value) && "created_at" in value && isDateTime(value["created_at"]) && "from_status" in value && typeof value["from_status"] === "string" && ["open","in_progress","resolved"].includes(value["from_status"]) && "id" in value && isUUID(value["id"]) && "kind" in value && typeof value["kind"] === "string" && ["operator_reply","status_transition","reopened"].includes(value["kind"]) && "to_status" in value && typeof value["to_status"] === "string" && ["open","in_progress","resolved"].includes(value["to_status"]) && Object.keys(value).every((key) => ["created_at","from_status","id","kind","to_status"].includes(key));
}

function isConsoleAccountTicketFacts(value: unknown): value is ConsoleAccountTicketFacts {
  return isRecord(value) && "as_of" in value && isDateTime(value["as_of"]) && "counts" in value && isRecord(value["counts"]) && "in_progress" in value["counts"] && typeof value["counts"]["in_progress"] === "number" && Number.isSafeInteger(value["counts"]["in_progress"]) && value["counts"]["in_progress"] >= 0 && value["counts"]["in_progress"] <= 9.007199254740991e+15 && "open" in value["counts"] && typeof value["counts"]["open"] === "number" && Number.isSafeInteger(value["counts"]["open"]) && value["counts"]["open"] >= 0 && value["counts"]["open"] <= 9.007199254740991e+15 && "resolved" in value["counts"] && typeof value["counts"]["resolved"] === "number" && Number.isSafeInteger(value["counts"]["resolved"]) && value["counts"]["resolved"] >= 0 && value["counts"]["resolved"] <= 9.007199254740991e+15 && "unresolved" in value["counts"] && typeof value["counts"]["unresolved"] === "number" && Number.isSafeInteger(value["counts"]["unresolved"]) && value["counts"]["unresolved"] >= 0 && value["counts"]["unresolved"] <= 9.007199254740991e+15 && Object.keys(value["counts"]).every((key) => ["in_progress","open","resolved","unresolved"].includes(key)) && "scope" in value && value["scope"] === "global" && "stale" in value && value["stale"] === false && "window" in value && isConsoleTicketFactWindow(value["window"]) && Object.keys(value).every((key) => ["as_of","counts","scope","stale","window"].includes(key));
}

function isConsoleAccountTicketMessage(value: unknown): value is ConsoleAccountTicketMessage {
  return isRecord(value) && "author_kind" in value && typeof value["author_kind"] === "string" && ["user","operator"].includes(value["author_kind"]) && "body" in value && typeof value["body"] === "string" && Array.from(value["body"]).length <= 5000 && "created_at" in value && isDateTime(value["created_at"]) && "id" in value && isUUID(value["id"]) && Object.keys(value).every((key) => ["author_kind","body","created_at","id"].includes(key));
}

function isConsoleAccountTicketQueue(value: unknown): value is ConsoleAccountTicketQueue {
  return isRecord(value) && "tickets" in value && Array.isArray(value["tickets"]) && value["tickets"].length <= 500 && value["tickets"].every((item) => isConsoleAccountTicket(item)) && Object.keys(value).every((key) => ["tickets"].includes(key));
}

function isConsoleLibraryAuditActiveRelease(value: unknown): value is ConsoleLibraryAuditActiveRelease {
  return isRecord(value) && "activated_at" in value && isDateTime(value["activated_at"]) && "activation_digest" in value && typeof value["activation_digest"] === "string" && new RegExp("^[a-f0-9]{64}$").test(value["activation_digest"]) && "material_counts" in value && isConsoleLibraryAuditMaterialCounts(value["material_counts"]) && "receipt_sha256" in value && typeof value["receipt_sha256"] === "string" && new RegExp("^[a-f0-9]{64}$").test(value["receipt_sha256"]) && "release_id" in value && typeof value["release_id"] === "string" && new RegExp("^[a-f0-9]{40}-[a-f0-9]{16}$").test(value["release_id"]) && Object.keys(value).every((key) => ["activated_at","activation_digest","material_counts","receipt_sha256","release_id"].includes(key));
}

function isConsoleLibraryAuditEvent(value: unknown): value is ConsoleLibraryAuditEvent {
  return isRecord(value) && "activation_digest" in value && typeof value["activation_digest"] === "string" && new RegExp("^[a-f0-9]{64}$").test(value["activation_digest"]) && "event_id" in value && isUUID(value["event_id"]) && "event_type" in value && typeof value["event_type"] === "string" && ["release_activated"].includes(value["event_type"]) && "material_count" in value && typeof value["material_count"] === "number" && Number.isSafeInteger(value["material_count"]) && value["material_count"] >= 0 && "occurred_at" in value && isDateTime(value["occurred_at"]) && "outcome" in value && typeof value["outcome"] === "string" && ["succeeded"].includes(value["outcome"]) && "previous_release_id" in value && true && ([(typeof value["previous_release_id"] === "string" && new RegExp("^[a-f0-9]{40}-[a-f0-9]{16}$").test(value["previous_release_id"])), (value["previous_release_id"] === null)].filter(Boolean).length === 1) && "release_id" in value && typeof value["release_id"] === "string" && new RegExp("^[a-f0-9]{40}-[a-f0-9]{16}$").test(value["release_id"]) && "summary" in value && typeof value["summary"] === "string" && Array.from(value["summary"]).length >= 1 && Array.from(value["summary"]).length <= 240 && Object.keys(value).every((key) => ["activation_digest","event_id","event_type","material_count","occurred_at","outcome","previous_release_id","release_id","summary"].includes(key));
}

function isConsoleLibraryAuditEvidenceSummary(value: unknown): value is ConsoleLibraryAuditEvidenceSummary {
  return isRecord(value) && (!("active_delivery_id" in value) || typeof value["active_delivery_id"] === "string" && Array.from(value["active_delivery_id"]).length <= 128) && (!("active_delivery_state" in value) || isMaterialsReleaseEvidenceState(value["active_delivery_state"])) && "delivery_count" in value && typeof value["delivery_count"] === "number" && Number.isSafeInteger(value["delivery_count"]) && value["delivery_count"] >= 0 && (!("projected_at" in value) || isDateTime(value["projected_at"])) && "projection_note" in value && typeof value["projection_note"] === "string" && Array.from(value["projection_note"]).length <= 400 && "projection_status" in value && isMaterialsReleaseProjectionStatus(value["projection_status"]) && (!("recommended_action" in value) || isMaterialsReleaseRecommendedAction(value["recommended_action"])) && (!("source_at" in value) || isDateTime(value["source_at"])) && "webhook_succeeded_not_published" in value && typeof value["webhook_succeeded_not_published"] === "boolean" && Object.keys(value).every((key) => ["active_delivery_id","active_delivery_state","delivery_count","projected_at","projection_note","projection_status","recommended_action","source_at","webhook_succeeded_not_published"].includes(key));
}

function isConsoleLibraryAuditMaterialCounts(value: unknown): value is ConsoleLibraryAuditMaterialCounts {
  return isRecord(value) && "authenticated" in value && typeof value["authenticated"] === "number" && Number.isSafeInteger(value["authenticated"]) && value["authenticated"] >= 0 && "public_free" in value && typeof value["public_free"] === "number" && Number.isSafeInteger(value["public_free"]) && value["public_free"] >= 0 && "published" in value && typeof value["published"] === "number" && Number.isSafeInteger(value["published"]) && value["published"] >= 0 && "restricted" in value && typeof value["restricted"] === "number" && Number.isSafeInteger(value["restricted"]) && value["restricted"] >= 0 && "total" in value && typeof value["total"] === "number" && Number.isSafeInteger(value["total"]) && value["total"] >= 0 && "withdrawn" in value && typeof value["withdrawn"] === "number" && Number.isSafeInteger(value["withdrawn"]) && value["withdrawn"] >= 0 && Object.keys(value).every((key) => ["authenticated","public_free","published","restricted","total","withdrawn"].includes(key));
}

function isConsoleLibraryAuditPage(value: unknown): value is ConsoleLibraryAuditPage {
  return isRecord(value) && "active_release" in value && true && ([(isConsoleLibraryAuditActiveRelease(value["active_release"])), (value["active_release"] === null)].filter(Boolean).length === 1) && "checked_at" in value && isDateTime(value["checked_at"]) && "events" in value && Array.isArray(value["events"]) && value["events"].length <= 50 && value["events"].every((item) => isConsoleLibraryAuditEvent(item)) && "next_cursor" in value && true && ([(typeof value["next_cursor"] === "string" && Array.from(value["next_cursor"]).length >= 1 && Array.from(value["next_cursor"]).length <= 512), (value["next_cursor"] === null)].filter(Boolean).length === 1) && "read_only" in value && value["read_only"] === true && "release_evidence" in value && isConsoleLibraryAuditEvidenceSummary(value["release_evidence"]) && "release_id" in value && true && ([(typeof value["release_id"] === "string" && new RegExp("^[a-f0-9]{40}-[a-f0-9]{16}$").test(value["release_id"])), (value["release_id"] === null)].filter(Boolean).length === 1) && Object.keys(value).every((key) => ["active_release","checked_at","events","next_cursor","read_only","release_evidence","release_id"].includes(key));
}

function isConsoleLibraryContributionSeason(value: unknown): value is ConsoleLibraryContributionSeason {
  return isRecord(value) && "claim_guidance" in value && typeof value["claim_guidance"] === "string" && Array.from(value["claim_guidance"]).length <= 1000 && "created_at" in value && isDateTime(value["created_at"]) && "ends_at" in value && isDateTime(value["ends_at"]) && "id" in value && isUUID(value["id"]) && "name" in value && typeof value["name"] === "string" && Array.from(value["name"]).length >= 1 && Array.from(value["name"]).length <= 120 && "prize_summary" in value && typeof value["prize_summary"] === "string" && Array.from(value["prize_summary"]).length <= 1000 && "slug" in value && typeof value["slug"] === "string" && Array.from(value["slug"]).length >= 1 && Array.from(value["slug"]).length <= 80 && new RegExp("^[a-z0-9][a-z0-9-]{0,79}$").test(value["slug"]) && "starts_at" in value && isDateTime(value["starts_at"]) && "status" in value && isConsoleLibraryContributionSeasonStatus(value["status"]) && "updated_at" in value && isDateTime(value["updated_at"]) && "version" in value && typeof value["version"] === "number" && Number.isSafeInteger(value["version"]) && value["version"] >= 1 && Object.keys(value).every((key) => ["claim_guidance","created_at","ends_at","id","name","prize_summary","slug","starts_at","status","updated_at","version"].includes(key));
}

function isConsoleLibraryContributionSeasonList(value: unknown): value is ConsoleLibraryContributionSeasonList {
  return isRecord(value) && "seasons" in value && Array.isArray(value["seasons"]) && value["seasons"].length <= 100 && value["seasons"].every((item) => isConsoleLibraryContributionSeason(item)) && Object.keys(value).every((key) => ["seasons"].includes(key));
}

function isConsoleLibraryContributionSeasonStatus(value: unknown): value is ConsoleLibraryContributionSeasonStatus {
  return typeof value === "string" && ["draft","active","ended"].includes(value);
}

function isConsoleLibrarySubmission(value: unknown): value is ConsoleLibrarySubmission {
  return isRecord(value) && "attribution_mode" in value && isLibrarySubmissionAttributionMode(value["attribution_mode"]) && "attribution_role" in value && isLibrarySubmissionAttributionRole(value["attribution_role"]) && "byte_size" in value && typeof value["byte_size"] === "number" && Number.isSafeInteger(value["byte_size"]) && value["byte_size"] >= 1 && value["byte_size"] <= 1e+08 && (!("college" in value) || typeof value["college"] === "string" && Array.from(value["college"]).length <= 120) && "content_type" in value && typeof value["content_type"] === "string" && Array.from(value["content_type"]).length <= 160 && "copyright_confirmed" in value && typeof value["copyright_confirmed"] === "boolean" && "created_at" in value && isDateTime(value["created_at"]) && (!("github_branch" in value) || true && ([(typeof value["github_branch"] === "string" && Array.from(value["github_branch"]).length <= 160), (value["github_branch"] === null)].filter(Boolean).length === 1)) && (!("github_pr_number" in value) || true && ([(typeof value["github_pr_number"] === "number" && Number.isSafeInteger(value["github_pr_number"]) && value["github_pr_number"] >= 1), (value["github_pr_number"] === null)].filter(Boolean).length === 1)) && (!("github_pr_url" in value) || true && ([(typeof value["github_pr_url"] === "string" && Array.from(value["github_pr_url"]).length <= 512), (value["github_pr_url"] === null)].filter(Boolean).length === 1)) && "id" in value && isUUID(value["id"]) && "license_status" in value && isLibrarySubmissionLicenseStatus(value["license_status"]) && "material_type" in value && isLibraryCanonicalMaterialType(value["material_type"]) && "no_pii_confirmed" in value && typeof value["no_pii_confirmed"] === "boolean" && "original_filename" in value && typeof value["original_filename"] === "string" && Array.from(value["original_filename"]).length >= 1 && Array.from(value["original_filename"]).length <= 255 && "oss_object_key" in value && typeof value["oss_object_key"] === "string" && new RegExp("^submissions/pending/").test(value["oss_object_key"]) && (!("pr_error" in value) || true && ([(typeof value["pr_error"] === "string" && Array.from(value["pr_error"]).length <= 1000), (value["pr_error"] === null)].filter(Boolean).length === 1)) && "proposed_filename" in value && typeof value["proposed_filename"] === "string" && Array.from(value["proposed_filename"]).length >= 1 && Array.from(value["proposed_filename"]).length <= 255 && "public_display_name" in value && typeof value["public_display_name"] === "string" && Array.from(value["public_display_name"]).length <= 64 && (!("published_at" in value) || true && ([(isDateTime(value["published_at"])), (value["published_at"] === null)].filter(Boolean).length === 1)) && (!("published_material_id" in value) || true && ([(isUUID(value["published_material_id"])), (value["published_material_id"] === null)].filter(Boolean).length === 1)) && (!("published_release_id" in value) || true && ([(typeof value["published_release_id"] === "string" && Array.from(value["published_release_id"]).length <= 128), (value["published_release_id"] === null)].filter(Boolean).length === 1)) && (!("review_note" in value) || true && ([(typeof value["review_note"] === "string" && Array.from(value["review_note"]).length <= 1000), (value["review_note"] === null)].filter(Boolean).length === 1)) && (!("review_status" in value) || true && ([(isLibrarySubmissionReviewStatus(value["review_status"])), (value["review_status"] === null)].filter(Boolean).length === 1)) && (!("reviewed_at" in value) || true && ([(isDateTime(value["reviewed_at"])), (value["reviewed_at"] === null)].filter(Boolean).length === 1)) && (!("reviewer_user_id" in value) || true && ([(isUUID(value["reviewer_user_id"])), (value["reviewer_user_id"] === null)].filter(Boolean).length === 1)) && (!("season_id" in value) || true && ([(isUUID(value["season_id"])), (value["season_id"] === null)].filter(Boolean).length === 1)) && "sha256" in value && typeof value["sha256"] === "string" && new RegExp("^[0-9a-f]{64}$").test(value["sha256"]) && "source_note" in value && typeof value["source_note"] === "string" && Array.from(value["source_note"]).length <= 1000 && "source_type" in value && isLibrarySubmissionSourceType(value["source_type"]) && "status" in value && isLibrarySubmissionStatus(value["status"]) && "subject" in value && typeof value["subject"] === "string" && Array.from(value["subject"]).length >= 1 && Array.from(value["subject"]).length <= 160 && "submitter_user_id" in value && isUUID(value["submitter_user_id"]) && "title" in value && typeof value["title"] === "string" && Array.from(value["title"]).length >= 1 && Array.from(value["title"]).length <= 255 && "updated_at" in value && isDateTime(value["updated_at"]) && "version" in value && typeof value["version"] === "number" && Number.isSafeInteger(value["version"]) && value["version"] >= 1 && (!("year" in value) || typeof value["year"] === "string" && Array.from(value["year"]).length <= 64) && Object.keys(value).every((key) => ["attribution_mode","attribution_role","byte_size","college","content_type","copyright_confirmed","created_at","github_branch","github_pr_number","github_pr_url","id","license_status","material_type","no_pii_confirmed","original_filename","oss_object_key","pr_error","proposed_filename","public_display_name","published_at","published_material_id","published_release_id","review_note","review_status","reviewed_at","reviewer_user_id","season_id","sha256","source_note","source_type","status","subject","submitter_user_id","title","updated_at","version","year"].includes(key));
}

function isConsoleLibrarySubmissionApproveRequest(value: unknown): value is ConsoleLibrarySubmissionApproveRequest {
  return isRecord(value) && (!("college" in value) || typeof value["college"] === "string" && Array.from(value["college"]).length <= 120) && (!("license_status" in value) || isLibrarySubmissionLicenseStatus(value["license_status"])) && (!("material_type" in value) || isLibraryCanonicalMaterialType(value["material_type"])) && (!("proposed_filename" in value) || typeof value["proposed_filename"] === "string" && Array.from(value["proposed_filename"]).length >= 1 && Array.from(value["proposed_filename"]).length <= 255 && new RegExp("\\.([pP][dD][fF]|[pP][pP][tT][xX]?|[dD][oO][cC][xX]|[mM][dD]|[tT][xX][tT]|[zZ][iI][pP])$").test(value["proposed_filename"])) && (!("review_note" in value) || typeof value["review_note"] === "string" && Array.from(value["review_note"]).length <= 1000) && (!("review_status" in value) || isLibrarySubmissionReviewStatus(value["review_status"])) && (!("source_note" in value) || typeof value["source_note"] === "string" && Array.from(value["source_note"]).length >= 1 && Array.from(value["source_note"]).length <= 1000) && (!("source_type" in value) || isLibrarySubmissionSourceType(value["source_type"])) && (!("subject" in value) || typeof value["subject"] === "string" && Array.from(value["subject"]).length >= 1 && Array.from(value["subject"]).length <= 160) && (!("title" in value) || typeof value["title"] === "string" && Array.from(value["title"]).length >= 1 && Array.from(value["title"]).length <= 255) && "version" in value && typeof value["version"] === "number" && Number.isSafeInteger(value["version"]) && value["version"] >= 1 && (!("year" in value) || typeof value["year"] === "string" && Array.from(value["year"]).length <= 64) && Object.keys(value).every((key) => ["college","license_status","material_type","proposed_filename","review_note","review_status","source_note","source_type","subject","title","version","year"].includes(key));
}

function isConsoleLibrarySubmissionDownloadGrant(value: unknown): value is ConsoleLibrarySubmissionDownloadGrant {
  return isRecord(value) && "expires_at" in value && isDateTime(value["expires_at"]) && "location" in value && typeof value["location"] === "string" && Array.from(value["location"]).length <= 2048 && "method" in value && value["method"] === "GET" && Object.keys(value).every((key) => ["expires_at","location","method"].includes(key));
}

function isConsoleLibrarySubmissionList(value: unknown): value is ConsoleLibrarySubmissionList {
  return isRecord(value) && "submissions" in value && Array.isArray(value["submissions"]) && value["submissions"].length <= 200 && value["submissions"].every((item) => isConsoleLibrarySubmission(item)) && Object.keys(value).every((key) => ["submissions"].includes(key));
}

function isConsoleLibrarySubmissionRejectRequest(value: unknown): value is ConsoleLibrarySubmissionRejectRequest {
  return isRecord(value) && "review_note" in value && typeof value["review_note"] === "string" && Array.from(value["review_note"]).length >= 1 && Array.from(value["review_note"]).length <= 1000 && "version" in value && typeof value["version"] === "number" && Number.isSafeInteger(value["version"]) && value["version"] >= 1 && Object.keys(value).every((key) => ["review_note","version"].includes(key));
}

function isConsoleLibrarySubmissionRetryPRRequest(value: unknown): value is ConsoleLibrarySubmissionRetryPRRequest {
  return isRecord(value) && "version" in value && typeof value["version"] === "number" && Number.isSafeInteger(value["version"]) && value["version"] >= 1 && Object.keys(value).every((key) => ["version"].includes(key));
}

function isConsoleLookedUpAccount(value: unknown): value is ConsoleLookedUpAccount {
  return isRecord(value) && (!("display_name" in value) || typeof value["display_name"] === "string" && Array.from(value["display_name"]).length <= 80) && "email" in value && typeof value["email"] === "string" && Array.from(value["email"]).length <= 320 && "id" in value && isUUID(value["id"]) && "status" in value && typeof value["status"] === "string" && ["active","suspended","deleted"].includes(value["status"]) && Object.keys(value).every((key) => ["display_name","email","id","status"].includes(key));
}

function isConsoleMaterialCapabilities(value: unknown): value is ConsoleMaterialCapabilities {
  return isRecord(value) && "download" in value && typeof value["download"] === "boolean" && "preview" in value && typeof value["preview"] === "boolean" && Object.keys(value).every((key) => ["download","preview"].includes(key));
}

function isConsoleMaterialPage(value: unknown): value is ConsoleMaterialPage {
  return isRecord(value) && "checked_at" in value && isDateTime(value["checked_at"]) && "materials" in value && Array.isArray(value["materials"]) && value["materials"].length <= 50 && value["materials"].every((item) => isConsoleMaterialProjection(item)) && "next_cursor" in value && true && ([(typeof value["next_cursor"] === "string" && Array.from(value["next_cursor"]).length >= 1 && Array.from(value["next_cursor"]).length <= 512), (value["next_cursor"] === null)].filter(Boolean).length === 1) && "release_id" in value && true && ([(typeof value["release_id"] === "string" && new RegExp("^[a-f0-9]{40}-[a-f0-9]{16}$").test(value["release_id"])), (value["release_id"] === null)].filter(Boolean).length === 1) && Object.keys(value).every((key) => ["checked_at","materials","next_cursor","release_id"].includes(key));
}

function isConsoleMaterialProjection(value: unknown): value is ConsoleMaterialProjection {
  return isRecord(value) && "access_level" in value && typeof value["access_level"] === "string" && ["public_free","authenticated","restricted"].includes(value["access_level"]) && "capabilities" in value && isConsoleMaterialCapabilities(value["capabilities"]) && "material_id" in value && isUUID(value["material_id"]) && "release_id" in value && typeof value["release_id"] === "string" && new RegExp("^[a-f0-9]{40}-[a-f0-9]{16}$").test(value["release_id"]) && "revision" in value && typeof value["revision"] === "string" && Array.from(value["revision"]).length >= 1 && Array.from(value["revision"]).length <= 1024 && "sha256" in value && typeof value["sha256"] === "string" && new RegExp("^[a-f0-9]{64}$").test(value["sha256"]) && "status" in value && typeof value["status"] === "string" && ["published","withdrawn"].includes(value["status"]) && Object.keys(value).every((key) => ["access_level","capabilities","material_id","release_id","revision","sha256","status"].includes(key));
}

function isConsoleMembershipAccountPage(value: unknown): value is ConsoleMembershipAccountPage {
  return isRecord(value) && "accounts" in value && Array.isArray(value["accounts"]) && value["accounts"].length <= 20 && value["accounts"].every((item) => isConsoleMembershipAccountSummary(item)) && "next_page" in value && true && ([(typeof value["next_page"] === "number" && Number.isSafeInteger(value["next_page"]) && value["next_page"] >= 2 && value["next_page"] <= 10000), (value["next_page"] === null)].filter(Boolean).length === 1) && Object.keys(value).every((key) => ["accounts","next_page"].includes(key));
}

function isConsoleMembershipAccountSearchRequest(value: unknown): value is ConsoleMembershipAccountSearchRequest {
  return isRecord(value) && "page" in value && typeof value["page"] === "number" && Number.isSafeInteger(value["page"]) && value["page"] >= 1 && value["page"] <= 10000 && "query" in value && typeof value["query"] === "string" && Array.from(value["query"]).length <= 100 && Object.keys(value).every((key) => ["page","query"].includes(key));
}

function isConsoleMembershipAccountSummary(value: unknown): value is ConsoleMembershipAccountSummary {
  return isRecord(value) && (!("display_name" in value) || typeof value["display_name"] === "string" && Array.from(value["display_name"]).length <= 80) && "email" in value && typeof value["email"] === "string" && Array.from(value["email"]).length <= 320 && "id" in value && isUUID(value["id"]) && "membership" in value && true && ([(isConsoleAccountMembership(value["membership"])), (value["membership"] === null)].filter(Boolean).length === 1) && "status" in value && typeof value["status"] === "string" && ["active","suspended","deleted"].includes(value["status"]) && Object.keys(value).every((key) => ["display_name","email","id","membership","status"].includes(key));
}

function isConsoleMembershipMutationRequest(value: unknown): value is ConsoleMembershipMutationRequest {
  return isRecord(value) && "expected_version" in value && typeof value["expected_version"] === "number" && Number.isSafeInteger(value["expected_version"]) && value["expected_version"] >= 1 && "reason" in value && typeof value["reason"] === "string" && Array.from(value["reason"]).length >= 1 && Array.from(value["reason"]).length <= 1000 && Object.keys(value).every((key) => ["expected_version","reason"].includes(key));
}

function isConsoleMembershipOrder(value: unknown): value is ConsoleMembershipOrder {
  return isRecord(value) && "amount_cents" in value && typeof value["amount_cents"] === "number" && Number.isSafeInteger(value["amount_cents"]) && "created_at" in value && isDateTime(value["created_at"]) && "id" in value && isUUID(value["id"]) && "plan" in value && typeof value["plan"] === "string" && ["lifetime"].includes(value["plan"]) && "status" in value && typeof value["status"] === "string" && ["created","pending_payment","paid","closed","failed","refunded"].includes(value["status"]) && "updated_at" in value && isDateTime(value["updated_at"]) && "version" in value && typeof value["version"] === "number" && Number.isSafeInteger(value["version"]) && value["version"] >= 1 && Object.keys(value).every((key) => ["amount_cents","created_at","id","plan","status","updated_at","version"].includes(key));
}

function isConsoleMembershipOrderCommandRequest(value: unknown): value is ConsoleMembershipOrderCommandRequest {
  return isRecord(value) && "expected_version" in value && typeof value["expected_version"] === "number" && Number.isSafeInteger(value["expected_version"]) && value["expected_version"] >= 1 && "reason" in value && typeof value["reason"] === "string" && Array.from(value["reason"]).length >= 1 && Array.from(value["reason"]).length <= 1000 && Object.keys(value).every((key) => ["expected_version","reason"].includes(key));
}

function isConsoleMembershipOrderRefund(value: unknown): value is ConsoleMembershipOrderRefund {
  return isRecord(value) && "amount_cents" in value && typeof value["amount_cents"] === "number" && Number.isSafeInteger(value["amount_cents"]) && "id" in value && typeof value["id"] === "string" && new RegExp("^HNR[A-Z2-7]{29}$").test(value["id"]) && "status" in value && typeof value["status"] === "string" && ["processing","succeeded","closed","abnormal"].includes(value["status"]) && Object.keys(value).every((key) => ["amount_cents","id","status"].includes(key));
}

function isConsoleMembershipOrderRefundResult(value: unknown): value is ConsoleMembershipOrderRefundResult {
  return isRecord(value) && "order" in value && isConsoleMembershipOrder(value["order"]) && "refund" in value && isConsoleMembershipOrderRefund(value["refund"]) && Object.keys(value).every((key) => ["order","refund"].includes(key));
}

function isConsoleMembershipOrderResult(value: unknown): value is ConsoleMembershipOrderResult {
  return isRecord(value) && "order" in value && isConsoleMembershipOrder(value["order"]) && Object.keys(value).every((key) => ["order"].includes(key));
}

function isConsoleModuleMetric(value: unknown): value is ConsoleModuleMetric {
  return isRecord(value) && (!("hint" in value) || typeof value["hint"] === "string" && Array.from(value["hint"]).length <= 120) && "label" in value && typeof value["label"] === "string" && Array.from(value["label"]).length <= 40 && "value" in value && typeof value["value"] === "string" && Array.from(value["value"]).length <= 80 && Object.keys(value).every((key) => ["hint","label","value"].includes(key));
}

function isConsoleModuleSummary(value: unknown): value is ConsoleModuleSummary {
  return isRecord(value) && (!("as_of" in value) || isDateTime(value["as_of"])) && "id" in value && typeof value["id"] === "string" && ["portal","platform","notice","library","quizcraft","food"].includes(value["id"]) && (!("last_success_at" in value) || isDateTime(value["last_success_at"])) && "metrics" in value && Array.isArray(value["metrics"]) && value["metrics"].length <= 8 && value["metrics"].every((item) => isConsoleModuleMetric(item)) && "request_id" in value && typeof value["request_id"] === "string" && Array.from(value["request_id"]).length <= 120 && new RegExp("^req_[A-Za-z0-9_-]+$").test(value["request_id"]) && "status" in value && typeof value["status"] === "string" && ["ok","empty","partial","stale","unavailable"].includes(value["status"]) && "status_message" in value && typeof value["status_message"] === "string" && Array.from(value["status_message"]).length <= 240 && (!("unavailable_reason" in value) || isConsoleModuleUnavailableReason(value["unavailable_reason"])) && Object.keys(value).every((key) => ["as_of","id","last_success_at","metrics","request_id","status","status_message","unavailable_reason"].includes(key)) && true && (!(isRecord(value) && "unavailable_reason" in value && isConsoleModuleUnavailableReason(value["unavailable_reason"])) || isRecord(value) && (!("status" in value) || value["status"] === "unavailable")) && ((isRecord(value) && "as_of" in value && true && "last_success_at" in value && true) || (isRecord(value) && "status" in value && typeof value["status"] === "string" && ["ok","empty","partial","unavailable"].includes(value["status"])));
}

function isConsoleModuleUnavailableReason(value: unknown): value is ConsoleModuleUnavailableReason {
  return typeof value === "string" && ["not_onboarded","operator_disabled"].includes(value);
}

function isConsoleOperatorReplyRequest(value: unknown): value is ConsoleOperatorReplyRequest {
  return isRecord(value) && "body" in value && typeof value["body"] === "string" && Array.from(value["body"]).length >= 1 && Array.from(value["body"]).length <= 5000 && "expected_version" in value && typeof value["expected_version"] === "number" && Number.isSafeInteger(value["expected_version"]) && value["expected_version"] >= 1 && Object.keys(value).every((key) => ["body","expected_version"].includes(key));
}

function isConsoleOverview(value: unknown): value is ConsoleOverview {
  return isRecord(value) && "generated_at" in value && isDateTime(value["generated_at"]) && "modules" in value && Array.isArray(value["modules"]) && value["modules"].length >= 6 && value["modules"].length <= 6 && value["modules"].every((item) => isConsoleModuleSummary(item)) && Array.isArray(value["modules"]) && value["modules"].filter((item) => isRecord(item) && "id" in item && item["id"] === "portal").length >= 1 && value["modules"].filter((item) => isRecord(item) && "id" in item && item["id"] === "portal").length <= 1 && Array.isArray(value["modules"]) && value["modules"].filter((item) => isRecord(item) && "id" in item && item["id"] === "platform").length >= 1 && value["modules"].filter((item) => isRecord(item) && "id" in item && item["id"] === "platform").length <= 1 && Array.isArray(value["modules"]) && value["modules"].filter((item) => isRecord(item) && "id" in item && item["id"] === "notice").length >= 1 && value["modules"].filter((item) => isRecord(item) && "id" in item && item["id"] === "notice").length <= 1 && Array.isArray(value["modules"]) && value["modules"].filter((item) => isRecord(item) && "id" in item && item["id"] === "library").length >= 1 && value["modules"].filter((item) => isRecord(item) && "id" in item && item["id"] === "library").length <= 1 && Array.isArray(value["modules"]) && value["modules"].filter((item) => isRecord(item) && "id" in item && item["id"] === "quizcraft").length >= 1 && value["modules"].filter((item) => isRecord(item) && "id" in item && item["id"] === "quizcraft").length <= 1 && Array.isArray(value["modules"]) && value["modules"].filter((item) => isRecord(item) && "id" in item && item["id"] === "food").length >= 1 && value["modules"].filter((item) => isRecord(item) && "id" in item && item["id"] === "food").length <= 1 && Object.keys(value).every((key) => ["generated_at","modules"].includes(key));
}

function isConsolePointAdjustmentRequest(value: unknown): value is ConsolePointAdjustmentRequest {
  return isRecord(value) && "amount" in value && true && ([(typeof value["amount"] === "number" && Number.isSafeInteger(value["amount"]) && value["amount"] >= 1 && value["amount"] <= 9.007199254740991e+15), (typeof value["amount"] === "number" && Number.isSafeInteger(value["amount"]) && value["amount"] >= -9.007199254740991e+15 && value["amount"] <= -1)].filter(Boolean).length === 1) && "reason" in value && typeof value["reason"] === "string" && Array.from(value["reason"]).length >= 1 && Array.from(value["reason"]).length <= 1000 && "user_id" in value && isUUID(value["user_id"]) && Object.keys(value).every((key) => ["amount","reason","user_id"].includes(key));
}

function isConsolePointLedgerEntry(value: unknown): value is ConsolePointLedgerEntry {
  return isRecord(value) && "amount" in value && true && ([(typeof value["amount"] === "number" && Number.isSafeInteger(value["amount"]) && value["amount"] >= -9.007199254740991e+15 && value["amount"] <= -1), (typeof value["amount"] === "number" && Number.isSafeInteger(value["amount"]) && value["amount"] >= 1 && value["amount"] <= 9.007199254740991e+15)].filter(Boolean).length === 1) && "created_at" in value && isDateTime(value["created_at"]) && "id" in value && isUUID(value["id"]) && "reason" in value && typeof value["reason"] === "string" && Array.from(value["reason"]).length >= 1 && Array.from(value["reason"]).length <= 1000 && Object.keys(value).every((key) => ["amount","created_at","id","reason"].includes(key));
}

function isConsoleScope(value: unknown): value is ConsoleScope {
  return isRecord(value) && "kind" in value && typeof value["kind"] === "string" && ["platform","product"].includes(value["kind"]) && (!("product_code" in value) || typeof value["product_code"] === "string" && Array.from(value["product_code"]).length >= 1 && Array.from(value["product_code"]).length <= 80) && Object.keys(value).every((key) => ["kind","product_code"].includes(key)) && true && (!(isRecord(value) && "kind" in value && value["kind"] === "product") || isRecord(value) && "product_code" in value && typeof value["product_code"] === "string" && Array.from(value["product_code"]).length >= 1 && Array.from(value["product_code"]).length <= 80);
}

function isConsoleSession(value: unknown): value is ConsoleSession {
  return isRecord(value) && "access_context" in value && isConsoleAccessContext(value["access_context"]) && "expires_at" in value && isDateTime(value["expires_at"]) && "user" in value && isRecord(value["user"]) && "id" in value["user"] && isUUID(value["user"]["id"]) && Object.keys(value["user"]).every((key) => ["id"].includes(key)) && Object.keys(value).every((key) => ["access_context","expires_at","user"].includes(key));
}

function isConsoleTicketFactReference(value: unknown): value is ConsoleTicketFactReference {
  return isRecord(value) && "id" in value && isUUID(value["id"]) && "reference" in value && typeof value["reference"] === "string" && new RegExp("^HKT-[0-9a-f-]{36}$").test(value["reference"]) && "status" in value && typeof value["status"] === "string" && ["open","in_progress","resolved"].includes(value["status"]) && "title" in value && typeof value["title"] === "string" && Array.from(value["title"]).length >= 1 && Array.from(value["title"]).length <= 160 && "updated_at" in value && isDateTime(value["updated_at"]) && "version" in value && typeof value["version"] === "number" && Number.isSafeInteger(value["version"]) && value["version"] >= 1 && Object.keys(value).every((key) => ["id","reference","status","title","updated_at","version"].includes(key));
}

function isConsoleTicketFactWindow(value: unknown): value is ConsoleTicketFactWindow {
  return isRecord(value) && "filter" in value && isConsoleTicketFactsFilter(value["filter"]) && "has_more" in value && typeof value["has_more"] === "boolean" && "items" in value && Array.isArray(value["items"]) && value["items"].length <= 100 && value["items"].every((item) => isConsoleTicketFactReference(item)) && "limit" in value && value["limit"] === 100 && "matched_total" in value && typeof value["matched_total"] === "number" && Number.isSafeInteger(value["matched_total"]) && value["matched_total"] >= 0 && value["matched_total"] <= 9.007199254740991e+15 && "returned" in value && typeof value["returned"] === "number" && Number.isSafeInteger(value["returned"]) && value["returned"] >= 0 && value["returned"] <= 100 && Object.keys(value).every((key) => ["filter","has_more","items","limit","matched_total","returned"].includes(key));
}

function isConsoleTicketFactsFilter(value: unknown): value is ConsoleTicketFactsFilter {
  return typeof value === "string" && ["unresolved","all","open","in_progress","resolved"].includes(value);
}

function isConsoleTicketTransitionRequest(value: unknown): value is ConsoleTicketTransitionRequest {
  return isRecord(value) && "expected_version" in value && typeof value["expected_version"] === "number" && Number.isSafeInteger(value["expected_version"]) && value["expected_version"] >= 1 && "status" in value && typeof value["status"] === "string" && ["in_progress","resolved"].includes(value["status"]) && Object.keys(value).every((key) => ["expected_version","status"].includes(key));
}

function isControlPlatformWorkerRequest(value: unknown): value is ControlPlatformWorkerRequest {
  return isRecord(value) && "action" in value && typeof value["action"] === "string" && ["pause","drain","resume"].includes(value["action"]) && "expected_revision" in value && typeof value["expected_revision"] === "number" && Number.isSafeInteger(value["expected_revision"]) && value["expected_revision"] >= 1 && "reason" in value && typeof value["reason"] === "string" && Array.from(value["reason"]).length >= 1 && Array.from(value["reason"]).length <= 200 && Object.keys(value).every((key) => ["action","expected_revision","reason"].includes(key));
}

function isCorrectionReviewCommand(value: unknown): value is CorrectionReviewCommand {
  return isRecord(value) && "expected_version" in value && isDateTime(value["expected_version"]) && "kind" in value && typeof value["kind"] === "string" && ["correction_resolve","correction_reject"].includes(value["kind"]) && "payload" in value && isReviewPayload(value["payload"]) && "resource_id" in value && isUUID(value["resource_id"]) && Object.keys(value).every((key) => ["expected_version","kind","payload","resource_id"].includes(key));
}

function isCourseArchiveCommand(value: unknown): value is CourseArchiveCommand {
  return isRecord(value) && "expected_version" in value && isDateTime(value["expected_version"]) && "kind" in value && value["kind"] === "course_archive" && "payload" in value && isEmptyPayload(value["payload"]) && "resource_id" in value && isUUID(value["resource_id"]) && Object.keys(value).every((key) => ["expected_version","kind","payload","resource_id"].includes(key));
}

function isCourseCreateCommand(value: unknown): value is CourseCreateCommand {
  return isRecord(value) && "kind" in value && value["kind"] === "course_create" && "payload" in value && isCourseCreatePayload(value["payload"]) && Object.keys(value).every((key) => ["kind","payload"].includes(key));
}

function isCourseCreatePayload(value: unknown): value is CourseCreatePayload {
  return isRecord(value) && "collegeId" in value && isUUID(value["collegeId"]) && (!("description" in value) || typeof value["description"] === "string" && Array.from(value["description"]).length <= 4000) && (!("examScope" in value) || typeof value["examScope"] === "string" && Array.from(value["examScope"]).length <= 2000) && "grade" in value && typeof value["grade"] === "string" && Array.from(value["grade"]).length <= 32 && "majorId" in value && isUUID(value["majorId"]) && "name" in value && typeof value["name"] === "string" && Array.from(value["name"]).length <= 160 && "schoolId" in value && isUUID(value["schoolId"]) && "slug" in value && typeof value["slug"] === "string" && Array.from(value["slug"]).length <= 160 && (!("status" in value) || typeof value["status"] === "string" && ["draft","published","archived"].includes(value["status"])) && Object.keys(value).every((key) => ["collegeId","description","examScope","grade","majorId","name","schoolId","slug","status"].includes(key));
}

function isCourseMutationPayload(value: unknown): value is CourseMutationPayload {
  return isRecord(value) && (!("collegeId" in value) || isUUID(value["collegeId"])) && (!("description" in value) || typeof value["description"] === "string" && Array.from(value["description"]).length <= 4000) && (!("examScope" in value) || typeof value["examScope"] === "string" && Array.from(value["examScope"]).length <= 2000) && (!("grade" in value) || typeof value["grade"] === "string" && Array.from(value["grade"]).length <= 32) && (!("majorId" in value) || isUUID(value["majorId"])) && (!("name" in value) || typeof value["name"] === "string" && Array.from(value["name"]).length <= 160) && (!("schoolId" in value) || isUUID(value["schoolId"])) && (!("slug" in value) || typeof value["slug"] === "string" && Array.from(value["slug"]).length <= 160) && (!("status" in value) || typeof value["status"] === "string" && ["draft","published","archived"].includes(value["status"])) && Object.keys(value).every((key) => ["collegeId","description","examScope","grade","majorId","name","schoolId","slug","status"].includes(key));
}

function isCourseUpdateCommand(value: unknown): value is CourseUpdateCommand {
  return isRecord(value) && "expected_version" in value && isDateTime(value["expected_version"]) && "kind" in value && value["kind"] === "course_update" && "payload" in value && isCourseMutationPayload(value["payload"]) && "resource_id" in value && isUUID(value["resource_id"]) && Object.keys(value).every((key) => ["expected_version","kind","payload","resource_id"].includes(key));
}

function isCoverTaskDetail(value: unknown): value is CoverTaskDetail {
  return isRecord(value) && "actionable_reason" in value && typeof value["actionable_reason"] === "string" && Array.from(value["actionable_reason"]).length <= 400 && "actionable_reason_code" in value && typeof value["actionable_reason_code"] === "string" && Array.from(value["actionable_reason_code"]).length <= 128 && "attempt" in value && typeof value["attempt"] === "number" && Number.isSafeInteger(value["attempt"]) && value["attempt"] >= 0 && "checked_at" in value && isDateTime(value["checked_at"]) && (!("completed_at" in value) || isDateTime(value["completed_at"])) && (!("cover_bytes" in value) || typeof value["cover_bytes"] === "number" && Number.isSafeInteger(value["cover_bytes"]) && value["cover_bytes"] >= 1) && (!("cover_height" in value) || typeof value["cover_height"] === "number" && Number.isSafeInteger(value["cover_height"]) && value["cover_height"] >= 1) && (!("cover_sha256" in value) || typeof value["cover_sha256"] === "string" && new RegExp("^[0-9a-f]{64}$").test(value["cover_sha256"])) && (!("cover_width" in value) || typeof value["cover_width"] === "number" && Number.isSafeInteger(value["cover_width"]) && value["cover_width"] >= 1) && "created_at" in value && isDateTime(value["created_at"]) && "delivery_generation" in value && typeof value["delivery_generation"] === "number" && Number.isSafeInteger(value["delivery_generation"]) && value["delivery_generation"] >= 1 && "last_receipt" in value && isCoverTaskReceipt(value["last_receipt"]) && (!("last_retry" in value) || isCoverTaskLastRetry(value["last_retry"])) && "lease_state" in value && typeof value["lease_state"] === "string" && ["none","active","expired"].includes(value["lease_state"]) && (!("lease_until" in value) || isDateTime(value["lease_until"])) && (!("leased_node_ref" in value) || typeof value["leased_node_ref"] === "string" && Array.from(value["leased_node_ref"]).length <= 128) && "material_id" in value && isUUID(value["material_id"]) && "material_ref" in value && typeof value["material_ref"] === "string" && Array.from(value["material_ref"]).length <= 255 && "operational_status" in value && isCoverTaskOperationalStatus(value["operational_status"]) && (!("outcome_reason" in value) || typeof value["outcome_reason"] === "string" && Array.from(value["outcome_reason"]).length <= 128) && (!("recent_events" in value) || Array.isArray(value["recent_events"]) && value["recent_events"].length <= 20 && value["recent_events"].every((item) => isCoverTaskReceipt(item))) && "release_id" in value && typeof value["release_id"] === "string" && Array.from(value["release_id"]).length <= 120 && "render_version" in value && typeof value["render_version"] === "string" && Array.from(value["render_version"]).length <= 32 && "retry_count" in value && typeof value["retry_count"] === "number" && Number.isSafeInteger(value["retry_count"]) && value["retry_count"] >= 0 && "retry_eligibility" in value && isCoverTaskRetryEligibility(value["retry_eligibility"]) && "route_generation" in value && typeof value["route_generation"] === "number" && Number.isSafeInteger(value["route_generation"]) && value["route_generation"] >= 1 && "source_at" in value && isDateTime(value["source_at"]) && "source_sha256" in value && typeof value["source_sha256"] === "string" && new RegExp("^[0-9a-f]{64}$").test(value["source_sha256"]) && "status" in value && typeof value["status"] === "string" && ["queued","leased","completed","skipped","quarantined","outcome_unknown"].includes(value["status"]) && "task_id" in value && isUUID(value["task_id"]) && "task_ref" in value && typeof value["task_ref"] === "string" && Array.from(value["task_ref"]).length <= 64 && "updated_at" in value && isDateTime(value["updated_at"]) && "version" in value && typeof value["version"] === "number" && Number.isSafeInteger(value["version"]) && value["version"] >= 1 && "wait_duration_seconds" in value && typeof value["wait_duration_seconds"] === "number" && Number.isSafeInteger(value["wait_duration_seconds"]) && value["wait_duration_seconds"] >= 0 && Object.keys(value).every((key) => ["actionable_reason","actionable_reason_code","attempt","checked_at","completed_at","cover_bytes","cover_height","cover_sha256","cover_width","created_at","delivery_generation","last_receipt","last_retry","lease_state","lease_until","leased_node_ref","material_id","material_ref","operational_status","outcome_reason","recent_events","release_id","render_version","retry_count","retry_eligibility","route_generation","source_at","source_sha256","status","task_id","task_ref","updated_at","version","wait_duration_seconds"].includes(key));
}

function isCoverTaskLastRetry(value: unknown): value is CoverTaskLastRetry {
  return isRecord(value) && "actor_user_id" in value && isUUID(value["actor_user_id"]) && "reason" in value && typeof value["reason"] === "string" && Array.from(value["reason"]).length <= 500 && "requested_at" in value && isDateTime(value["requested_at"]) && Object.keys(value).every((key) => ["actor_user_id","reason","requested_at"].includes(key));
}

function isCoverTaskListSnapshot(value: unknown): value is CoverTaskListSnapshot {
  return isRecord(value) && "checked_at" in value && isDateTime(value["checked_at"]) && "counts" in value && isRecord(value["counts"]) && "completed" in value["counts"] && typeof value["counts"]["completed"] === "number" && Number.isSafeInteger(value["counts"]["completed"]) && value["counts"]["completed"] >= 0 && "lease_expired" in value["counts"] && typeof value["counts"]["lease_expired"] === "number" && Number.isSafeInteger(value["counts"]["lease_expired"]) && value["counts"]["lease_expired"] >= 0 && "outcome_unknown" in value["counts"] && typeof value["counts"]["outcome_unknown"] === "number" && Number.isSafeInteger(value["counts"]["outcome_unknown"]) && value["counts"]["outcome_unknown"] >= 0 && "quarantined" in value["counts"] && typeof value["counts"]["quarantined"] === "number" && Number.isSafeInteger(value["counts"]["quarantined"]) && value["counts"]["quarantined"] >= 0 && "running" in value["counts"] && typeof value["counts"]["running"] === "number" && Number.isSafeInteger(value["counts"]["running"]) && value["counts"]["running"] >= 0 && "skipped" in value["counts"] && typeof value["counts"]["skipped"] === "number" && Number.isSafeInteger(value["counts"]["skipped"]) && value["counts"]["skipped"] >= 0 && "total" in value["counts"] && typeof value["counts"]["total"] === "number" && Number.isSafeInteger(value["counts"]["total"]) && value["counts"]["total"] >= 0 && "undispatched" in value["counts"] && typeof value["counts"]["undispatched"] === "number" && Number.isSafeInteger(value["counts"]["undispatched"]) && value["counts"]["undispatched"] >= 0 && Object.keys(value["counts"]).every((key) => ["completed","lease_expired","outcome_unknown","quarantined","running","skipped","total","undispatched"].includes(key)) && (!("source_at" in value) || isDateTime(value["source_at"])) && "tasks" in value && Array.isArray(value["tasks"]) && value["tasks"].length <= 100 && value["tasks"].every((item) => isCoverTaskDetail(item)) && Object.keys(value).every((key) => ["checked_at","counts","source_at","tasks"].includes(key));
}

function isCoverTaskOperationalStatus(value: unknown): value is CoverTaskOperationalStatus {
  return typeof value === "string" && ["undispatched","running","lease_expired","quarantined","outcome_unknown","completed","skipped"].includes(value);
}

function isCoverTaskReceipt(value: unknown): value is CoverTaskReceipt {
  return isRecord(value) && (!("actor_ref" in value) || typeof value["actor_ref"] === "string" && Array.from(value["actor_ref"]).length <= 128) && "attempt" in value && typeof value["attempt"] === "number" && Number.isSafeInteger(value["attempt"]) && value["attempt"] >= 0 && "event_type" in value && typeof value["event_type"] === "string" && Array.from(value["event_type"]).length <= 64 && "reason_code" in value && typeof value["reason_code"] === "string" && Array.from(value["reason_code"]).length <= 128 && "recorded_at" in value && isDateTime(value["recorded_at"]) && "summary" in value && typeof value["summary"] === "string" && Array.from(value["summary"]).length <= 400 && Object.keys(value).every((key) => ["actor_ref","attempt","event_type","reason_code","recorded_at","summary"].includes(key));
}

function isCoverTaskRetryEligibility(value: unknown): value is CoverTaskRetryEligibility {
  return isRecord(value) && "allowed" in value && typeof value["allowed"] === "boolean" && "current_input_valid" in value && typeof value["current_input_valid"] === "boolean" && "has_active_lease" in value && typeof value["has_active_lease"] === "boolean" && "reason" in value && typeof value["reason"] === "string" && Array.from(value["reason"]).length <= 400 && "reason_code" in value && typeof value["reason_code"] === "string" && Array.from(value["reason_code"]).length <= 128 && "safe_to_recompute" in value && typeof value["safe_to_recompute"] === "boolean" && "version_compatible" in value && typeof value["version_compatible"] === "boolean" && Object.keys(value).every((key) => ["allowed","current_input_valid","has_active_lease","reason","reason_code","safe_to_recompute","version_compatible"].includes(key));
}

function isCoverTaskRetryReceipt(value: unknown): value is CoverTaskRetryReceipt {
  return isRecord(value) && "actor_user_id" in value && isUUID(value["actor_user_id"]) && "attempt" in value && typeof value["attempt"] === "number" && Number.isSafeInteger(value["attempt"]) && value["attempt"] >= 0 && "delivery_generation" in value && typeof value["delivery_generation"] === "number" && Number.isSafeInteger(value["delivery_generation"]) && value["delivery_generation"] >= 1 && "idempotency_key" in value && typeof value["idempotency_key"] === "string" && Array.from(value["idempotency_key"]).length >= 8 && Array.from(value["idempotency_key"]).length <= 200 && "idempotent_replay" in value && typeof value["idempotent_replay"] === "boolean" && "operation" in value && value["operation"] === "cover_task_retry" && "operational_status" in value && typeof value["operational_status"] === "string" && ["undispatched"].includes(value["operational_status"]) && "previous_version" in value && typeof value["previous_version"] === "number" && Number.isSafeInteger(value["previous_version"]) && value["previous_version"] >= 1 && "reason" in value && typeof value["reason"] === "string" && Array.from(value["reason"]).length <= 500 && "recorded_at" in value && isDateTime(value["recorded_at"]) && "retry_count" in value && typeof value["retry_count"] === "number" && Number.isSafeInteger(value["retry_count"]) && value["retry_count"] >= 1 && "status" in value && typeof value["status"] === "string" && ["succeeded"].includes(value["status"]) && "task_id" in value && isUUID(value["task_id"]) && "task_ref" in value && typeof value["task_ref"] === "string" && Array.from(value["task_ref"]).length <= 64 && "task_status" in value && typeof value["task_status"] === "string" && ["queued"].includes(value["task_status"]) && "version" in value && typeof value["version"] === "number" && Number.isSafeInteger(value["version"]) && value["version"] >= 1 && Object.keys(value).every((key) => ["actor_user_id","attempt","delivery_generation","idempotency_key","idempotent_replay","operation","operational_status","previous_version","reason","recorded_at","retry_count","status","task_id","task_ref","task_status","version"].includes(key));
}

function isCreateConsoleLibraryContributionSeasonRequest(value: unknown): value is CreateConsoleLibraryContributionSeasonRequest {
  return isRecord(value) && (!("claim_guidance" in value) || typeof value["claim_guidance"] === "string" && Array.from(value["claim_guidance"]).length <= 1000) && "ends_at" in value && isDateTime(value["ends_at"]) && "name" in value && typeof value["name"] === "string" && Array.from(value["name"]).length >= 1 && Array.from(value["name"]).length <= 120 && (!("prize_summary" in value) || typeof value["prize_summary"] === "string" && Array.from(value["prize_summary"]).length <= 1000) && "slug" in value && typeof value["slug"] === "string" && Array.from(value["slug"]).length >= 1 && Array.from(value["slug"]).length <= 80 && new RegExp("^[a-z0-9][a-z0-9-]{0,79}$").test(value["slug"]) && "starts_at" in value && isDateTime(value["starts_at"]) && "status" in value && isConsoleLibraryContributionSeasonStatus(value["status"]) && Object.keys(value).every((key) => ["claim_guidance","ends_at","name","prize_summary","slug","starts_at","status"].includes(key));
}

function isCreateNoticeSourceRequest(value: unknown): value is CreateNoticeSourceRequest {
  return isRecord(value) && "canonical_url" in value && typeof value["canonical_url"] === "string" && new RegExp("^https://").test(value["canonical_url"]) && "code" in value && typeof value["code"] === "string" && new RegExp("^[a-z0-9][a-z0-9-]{1,62}$").test(value["code"]) && "name" in value && typeof value["name"] === "string" && Array.from(value["name"]).length >= 1 && Array.from(value["name"]).length <= 120 && Object.keys(value).every((key) => ["canonical_url","code","name"].includes(key));
}

function isCreateNoticeVersionRequest(value: unknown): value is CreateNoticeVersionRequest {
  return isRecord(value) && "body" in value && typeof value["body"] === "string" && Array.from(value["body"]).length >= 1 && Array.from(value["body"]).length <= 100000 && (!("source_published_at" in value) || isDateTime(value["source_published_at"])) && "source_url" in value && typeof value["source_url"] === "string" && new RegExp("^https://").test(value["source_url"]) && "title" in value && typeof value["title"] === "string" && Array.from(value["title"]).length >= 1 && Array.from(value["title"]).length <= 200 && Object.keys(value).every((key) => ["body","source_published_at","source_url","title"].includes(key));
}

function isEmptyPayload(value: unknown): value is EmptyPayload {
  return isRecord(value) && Object.keys(value).length === 0;
}

function isErrorEnvelope(value: unknown): value is ErrorEnvelope {
  return isRecord(value) && "error" in value && isErrorObject(value["error"]) && "request_id" in value && typeof value["request_id"] === "string" && Array.from(value["request_id"]).length <= 100 && new RegExp("^req_[A-Za-z0-9_-]+$").test(value["request_id"]);
}

function isErrorObject(value: unknown): value is ErrorObject {
  return isRecord(value) && "code" in value && typeof value["code"] === "string" && "message" in value && typeof value["message"] === "string";
}

function isFoodAnomalyTicket(value: unknown): value is FoodAnomalyTicket {
  return isRecord(value) && "created_at" in value && isDateTime(value["created_at"]) && "details" in value && typeof value["details"] === "string" && Array.from(value["details"]).length <= 2000 && "id" in value && isUUID(value["id"]) && "kind" in value && typeof value["kind"] === "string" && ["duplicate","spam","quality","location"].includes(value["kind"]) && "severity" in value && typeof value["severity"] === "string" && ["low","medium","high"].includes(value["severity"]) && "status" in value && typeof value["status"] === "string" && ["open","resolved","dismissed"].includes(value["status"]) && "updated_at" in value && isDateTime(value["updated_at"]) && "venue_name" in value && typeof value["venue_name"] === "string" && Array.from(value["venue_name"]).length <= 160 && "version" in value && typeof value["version"] === "number" && Number.isSafeInteger(value["version"]) && value["version"] >= 1 && Object.keys(value).every((key) => ["created_at","details","id","kind","severity","status","updated_at","venue_name","version"].includes(key));
}

function isFoodCampus(value: unknown): value is FoodCampus {
  return typeof value === "string" && ["minglun","jinming","longzihu"].includes(value);
}

function isFoodCommand(value: unknown): value is FoodCommand {
  return isRecord(value) && "expected_version" in value && typeof value["expected_version"] === "number" && Number.isSafeInteger(value["expected_version"]) && value["expected_version"] >= 1 && "kind" in value && isFoodCommandKind(value["kind"]) && "payload" in value && isFoodCommandPayload(value["payload"]) && "resource_id" in value && isUUID(value["resource_id"]) && Object.keys(value).every((key) => ["expected_version","kind","payload","resource_id"].includes(key));
}

function isFoodCommandKind(value: unknown): value is FoodCommandKind {
  return typeof value === "string" && ["submission_approve","submission_reject","submission_edit","post_edit","anomaly_resolve","anomaly_dismiss","tier_adjustment_confirm","tier_adjustment_reject"].includes(value);
}

function isFoodCommandPayload(value: unknown): value is FoodCommandPayload {
  return isRecord(value) && (!("campus" in value) || isFoodCampus(value["campus"])) && (!("description" in value) || typeof value["description"] === "string" && Array.from(value["description"]).length <= 2000) && (!("hidden" in value) || typeof value["hidden"] === "boolean") && (!("hours_reference" in value) || typeof value["hours_reference"] === "string" && Array.from(value["hours_reference"]).length <= 200) && (!("item_name" in value) || typeof value["item_name"] === "string" && Array.from(value["item_name"]).length >= 1 && Array.from(value["item_name"]).length <= 160) && "note" in value && typeof value["note"] === "string" && Array.from(value["note"]).length >= 2 && Array.from(value["note"]).length <= 1000 && (!("price_reference" in value) || typeof value["price_reference"] === "string" && Array.from(value["price_reference"]).length <= 200) && (!("review_text" in value) || typeof value["review_text"] === "string" && Array.from(value["review_text"]).length >= 2 && Array.from(value["review_text"]).length <= 2000) && (!("tier" in value) || isFoodPostTier(value["tier"])) && (!("venue_name" in value) || typeof value["venue_name"] === "string" && Array.from(value["venue_name"]).length >= 1 && Array.from(value["venue_name"]).length <= 160) && Object.keys(value).every((key) => ["campus","description","hidden","hours_reference","item_name","note","price_reference","review_text","tier","venue_name"].includes(key));
}

function isFoodFactReference(value: unknown): value is FoodFactReference {
  return isRecord(value) && "id" in value && isUUID(value["id"]) && "status" in value && typeof value["status"] === "string" && ["pending","open"].includes(value["status"]) && "updated_at" in value && isDateTime(value["updated_at"]) && "version" in value && typeof value["version"] === "number" && Number.isSafeInteger(value["version"]) && value["version"] >= 1 && Object.keys(value).every((key) => ["id","status","updated_at","version"].includes(key));
}

function isFoodFactWindow(value: unknown): value is FoodFactWindow {
  return isRecord(value) && "filter" in value && typeof value["filter"] === "string" && ["pending","open"].includes(value["filter"]) && "has_more" in value && typeof value["has_more"] === "boolean" && "items" in value && Array.isArray(value["items"]) && value["items"].length <= 200 && value["items"].every((item) => isFoodFactReference(item)) && "limit" in value && value["limit"] === 200 && "returned" in value && typeof value["returned"] === "number" && Number.isSafeInteger(value["returned"]) && value["returned"] >= 0 && value["returned"] <= 200 && Object.keys(value).every((key) => ["filter","has_more","items","limit","returned"].includes(key));
}

function isFoodFacts(value: unknown): value is FoodFacts {
  return isRecord(value) && "as_of" in value && isDateTime(value["as_of"]) && "counts" in value && isRecord(value["counts"]) && "open_anomalies" in value["counts"] && typeof value["counts"]["open_anomalies"] === "number" && Number.isSafeInteger(value["counts"]["open_anomalies"]) && value["counts"]["open_anomalies"] >= 0 && value["counts"]["open_anomalies"] <= 9.007199254740991e+15 && "pending_submissions" in value["counts"] && typeof value["counts"]["pending_submissions"] === "number" && Number.isSafeInteger(value["counts"]["pending_submissions"]) && value["counts"]["pending_submissions"] >= 0 && value["counts"]["pending_submissions"] <= 9.007199254740991e+15 && "pending_tier_adjustments" in value["counts"] && typeof value["counts"]["pending_tier_adjustments"] === "number" && Number.isSafeInteger(value["counts"]["pending_tier_adjustments"]) && value["counts"]["pending_tier_adjustments"] >= 0 && value["counts"]["pending_tier_adjustments"] <= 9.007199254740991e+15 && Object.keys(value["counts"]).every((key) => ["open_anomalies","pending_submissions","pending_tier_adjustments"].includes(key)) && "scope" in value && value["scope"] === "global" && "stale" in value && value["stale"] === false && "windows" in value && isRecord(value["windows"]) && "anomalies" in value["windows"] && isFoodFactWindow(value["windows"]["anomalies"]) && "submissions" in value["windows"] && isFoodFactWindow(value["windows"]["submissions"]) && "tier_adjustments" in value["windows"] && isFoodFactWindow(value["windows"]["tier_adjustments"]) && Object.keys(value["windows"]).every((key) => ["anomalies","submissions","tier_adjustments"].includes(key)) && Object.keys(value).every((key) => ["as_of","counts","scope","stale","windows"].includes(key));
}

function isFoodFailedOperation(value: unknown): value is FoodFailedOperation {
  return isRecord(value) && "error_code" in value && typeof value["error_code"] === "string" && ["FOOD_CONFLICT"].includes(value["error_code"]) && "operation" in value && isFoodCommandKind(value["operation"]) && "resource_id" in value && isUUID(value["resource_id"]) && "state" in value && typeof value["state"] === "string" && ["failed"].includes(value["state"]) && Object.keys(value).every((key) => ["error_code","operation","resource_id","state"].includes(key));
}

function isFoodOperationOutcome(value: unknown): value is FoodOperationOutcome {
  return true && ([(isFoodOperationResult(value)), (isFoodFailedOperation(value))].filter(Boolean).length === 1);
}

function isFoodOperationResult(value: unknown): value is FoodOperationResult {
  return isRecord(value) && "operation" in value && isFoodCommandKind(value["operation"]) && (!("resource_id" in value) || isUUID(value["resource_id"])) && "state" in value && typeof value["state"] === "string" && ["succeeded","unknown"].includes(value["state"]) && (!("version" in value) || typeof value["version"] === "number" && Number.isSafeInteger(value["version"]) && value["version"] >= 1) && Object.keys(value).every((key) => ["operation","resource_id","state","version"].includes(key));
}

function isFoodPost(value: unknown): value is FoodPost {
  return isRecord(value) && "author_display_name" in value && typeof value["author_display_name"] === "string" && Array.from(value["author_display_name"]).length >= 1 && Array.from(value["author_display_name"]).length <= 120 && "campus" in value && isFoodCampus(value["campus"]) && "created_at" in value && isDateTime(value["created_at"]) && "hidden" in value && typeof value["hidden"] === "boolean" && "hours_reference" in value && typeof value["hours_reference"] === "string" && Array.from(value["hours_reference"]).length <= 200 && "id" in value && isUUID(value["id"]) && "price_reference" in value && typeof value["price_reference"] === "string" && Array.from(value["price_reference"]).length <= 200 && "review_text" in value && typeof value["review_text"] === "string" && Array.from(value["review_text"]).length >= 2 && Array.from(value["review_text"]).length <= 2000 && "tier" in value && isFoodPostTier(value["tier"]) && "updated_at" in value && isDateTime(value["updated_at"]) && "venue_name" in value && typeof value["venue_name"] === "string" && Array.from(value["venue_name"]).length <= 160 && "version" in value && typeof value["version"] === "number" && Number.isSafeInteger(value["version"]) && value["version"] >= 1 && Object.keys(value).every((key) => ["author_display_name","campus","created_at","hidden","hours_reference","id","price_reference","review_text","tier","updated_at","venue_name","version"].includes(key));
}

function isFoodPostTier(value: unknown): value is FoodPostTier {
  return typeof value === "string" && ["hang","top","elite","npc","bad"].includes(value);
}

function isFoodSubmission(value: unknown): value is FoodSubmission {
  return isRecord(value) && "campus" in value && true && ([(isFoodCampus(value["campus"])), (value["campus"] === null)].filter(Boolean).length === 1) && "description" in value && typeof value["description"] === "string" && Array.from(value["description"]).length <= 2000 && "id" in value && isUUID(value["id"]) && "item_name" in value && typeof value["item_name"] === "string" && Array.from(value["item_name"]).length <= 160 && "status" in value && typeof value["status"] === "string" && ["pending","approved","rejected"].includes(value["status"]) && "submitted_at" in value && isDateTime(value["submitted_at"]) && "updated_at" in value && isDateTime(value["updated_at"]) && "venue_name" in value && typeof value["venue_name"] === "string" && Array.from(value["venue_name"]).length <= 160 && "version" in value && typeof value["version"] === "number" && Number.isSafeInteger(value["version"]) && value["version"] >= 1 && Object.keys(value).every((key) => ["campus","description","id","item_name","status","submitted_at","updated_at","venue_name","version"].includes(key));
}

function isFoodTierAdjustment(value: unknown): value is FoodTierAdjustment {
  return isRecord(value) && "created_at" in value && isDateTime(value["created_at"]) && "current_tier" in value && typeof value["current_tier"] === "string" && ["featured","recommended","standard","watch"].includes(value["current_tier"]) && "id" in value && isUUID(value["id"]) && "proposed_tier" in value && typeof value["proposed_tier"] === "string" && ["featured","recommended","standard","watch"].includes(value["proposed_tier"]) && "reason" in value && typeof value["reason"] === "string" && Array.from(value["reason"]).length <= 2000 && "status" in value && typeof value["status"] === "string" && ["pending","confirmed","rejected"].includes(value["status"]) && "updated_at" in value && isDateTime(value["updated_at"]) && "venue_name" in value && typeof value["venue_name"] === "string" && Array.from(value["venue_name"]).length <= 160 && "version" in value && typeof value["version"] === "number" && Number.isSafeInteger(value["version"]) && value["version"] >= 1 && Object.keys(value).every((key) => ["created_at","current_tier","id","proposed_tier","reason","status","updated_at","venue_name","version"].includes(key));
}

function isFoodWorkspace(value: unknown): value is FoodWorkspace {
  return isRecord(value) && "anomaly_tickets" in value && Array.isArray(value["anomaly_tickets"]) && value["anomaly_tickets"].length <= 200 && value["anomaly_tickets"].every((item) => isFoodAnomalyTicket(item)) && "as_of" in value && isDateTime(value["as_of"]) && "posts" in value && Array.isArray(value["posts"]) && value["posts"].length <= 200 && value["posts"].every((item) => isFoodPost(item)) && "stale" in value && typeof value["stale"] === "boolean" && "status" in value && typeof value["status"] === "string" && ["ok","empty","stale"].includes(value["status"]) && "status_message" in value && typeof value["status_message"] === "string" && Array.from(value["status_message"]).length <= 240 && "submissions" in value && Array.isArray(value["submissions"]) && value["submissions"].length <= 200 && value["submissions"].every((item) => isFoodSubmission(item)) && "tier_adjustments" in value && Array.isArray(value["tier_adjustments"]) && value["tier_adjustments"].length <= 200 && value["tier_adjustments"].every((item) => isFoodTierAdjustment(item)) && Object.keys(value).every((key) => ["anomaly_tickets","as_of","posts","stale","status","status_message","submissions","tier_adjustments"].includes(key));
}

function isLibraryCanonicalMaterialType(value: unknown): value is LibraryCanonicalMaterialType {
  return typeof value === "string" && ["handout","exam","slides","exercise","answer","note","textbook"].includes(value);
}

function isLibraryCommand(value: unknown): value is LibraryCommand {
  return true && ([(isCourseCreateCommand(value)), (isCourseUpdateCommand(value)), (isCourseArchiveCommand(value)), (isMaterialCreateCommand(value)), (isMaterialUpdateCommand(value)), (isMaterialArchiveCommand(value)), (isSubmissionReviewCommand(value)), (isCorrectionReviewCommand(value))].filter(Boolean).length === 1);
}

function isLibraryCommandKind(value: unknown): value is LibraryCommandKind {
  return typeof value === "string" && ["course_create","course_update","course_archive","material_create","material_update","material_archive","submission_approve","submission_reject","correction_resolve","correction_reject"].includes(value);
}

function isLibraryCorrection(value: unknown): value is LibraryCorrection {
  return isRecord(value) && "description" in value && typeof value["description"] === "string" && Array.from(value["description"]).length <= 2000 && "id" in value && isUUID(value["id"]) && "reason" in value && typeof value["reason"] === "string" && Array.from(value["reason"]).length <= 120 && "status" in value && typeof value["status"] === "string" && ["pending","approved","rejected"].includes(value["status"]) && "target_id" in value && isUUID(value["target_id"]) && "target_type" in value && typeof value["target_type"] === "string" && ["course","material"].includes(value["target_type"]) && "updated_at" in value && isDateTime(value["updated_at"]) && Object.keys(value).every((key) => ["description","id","reason","status","target_id","target_type","updated_at"].includes(key));
}

function isLibraryCourse(value: unknown): value is LibraryCourse {
  return isRecord(value) && "grade" in value && typeof value["grade"] === "string" && Array.from(value["grade"]).length <= 32 && "id" in value && isUUID(value["id"]) && "name" in value && typeof value["name"] === "string" && Array.from(value["name"]).length <= 160 && "slug" in value && typeof value["slug"] === "string" && Array.from(value["slug"]).length <= 160 && "status" in value && typeof value["status"] === "string" && ["draft","published","archived"].includes(value["status"]) && "updated_at" in value && isDateTime(value["updated_at"]) && Object.keys(value).every((key) => ["grade","id","name","slug","status","updated_at"].includes(key));
}

function isLibraryDownload(value: unknown): value is LibraryDownload {
  return isRecord(value) && "access_level" in value && typeof value["access_level"] === "string" && ["public","authenticated","restricted"].includes(value["access_level"]) && "downloaded_at" in value && isDateTime(value["downloaded_at"]) && "id" in value && isUUID(value["id"]) && "material_id" in value && isUUID(value["material_id"]) && "material_title" in value && typeof value["material_title"] === "string" && Array.from(value["material_title"]).length <= 200 && Object.keys(value).every((key) => ["access_level","downloaded_at","id","material_id","material_title"].includes(key));
}

function isLibraryMaterial(value: unknown): value is LibraryMaterial {
  return isRecord(value) && "access_level" in value && typeof value["access_level"] === "string" && ["public","authenticated","restricted"].includes(value["access_level"]) && "course_id" in value && isUUID(value["course_id"]) && "file_name" in value && typeof value["file_name"] === "string" && Array.from(value["file_name"]).length <= 255 && "file_size" in value && typeof value["file_size"] === "number" && Number.isSafeInteger(value["file_size"]) && value["file_size"] >= 0 && "id" in value && isUUID(value["id"]) && "status" in value && typeof value["status"] === "string" && ["draft","pending","published","rejected","archived"].includes(value["status"]) && "title" in value && typeof value["title"] === "string" && Array.from(value["title"]).length <= 200 && "type" in value && typeof value["type"] === "string" && ["knowledge_note","mock_paper","answer","quick_review","past_exam","other"].includes(value["type"]) && "updated_at" in value && isDateTime(value["updated_at"]) && Object.keys(value).every((key) => ["access_level","course_id","file_name","file_size","id","status","title","type","updated_at"].includes(key));
}

function isLibraryOperationResult(value: unknown): value is LibraryOperationResult {
  return isRecord(value) && "operation" in value && isLibraryCommandKind(value["operation"]) && (!("resource_id" in value) || isUUID(value["resource_id"])) && "state" in value && typeof value["state"] === "string" && ["succeeded","unknown"].includes(value["state"]) && Object.keys(value).every((key) => ["operation","resource_id","state"].includes(key));
}

function isLibraryReadiness(value: unknown): value is LibraryReadiness {
  return isRecord(value) && "capabilities" in value && isRecord(value["capabilities"]) && (!("change_requests_ready" in value["capabilities"]) || typeof value["capabilities"]["change_requests_ready"] === "boolean") && "commands" in value["capabilities"] && typeof value["capabilities"]["commands"] === "boolean" && (!("courses_write" in value["capabilities"]) || typeof value["capabilities"]["courses_write"] === "boolean") && (!("materials_write" in value["capabilities"]) || typeof value["capabilities"]["materials_write"] === "boolean") && "operation_results" in value["capabilities"] && typeof value["capabilities"]["operation_results"] === "boolean" && (!("publish" in value["capabilities"]) || typeof value["capabilities"]["publish"] === "boolean") && (!("releases_read" in value["capabilities"]) || typeof value["capabilities"]["releases_read"] === "boolean") && (!("review" in value["capabilities"]) || typeof value["capabilities"]["review"] === "boolean") && "workspace" in value["capabilities"] && typeof value["capabilities"]["workspace"] === "boolean" && Object.keys(value["capabilities"]).every((key) => ["change_requests_ready","commands","courses_write","materials_write","operation_results","publish","releases_read","review","workspace"].includes(key)) && "checked_at" in value && isDateTime(value["checked_at"]) && "management" in value && typeof value["management"] === "string" && ["not_ready","ready"].includes(value["management"]) && "reason" in value && typeof value["reason"] === "string" && ["management_migration_pending","native_catalog_ready","none"].includes(value["reason"]) && Object.keys(value).every((key) => ["capabilities","checked_at","management","reason"].includes(key));
}

function isLibrarySubmissionAttributionMode(value: unknown): value is LibrarySubmissionAttributionMode {
  return typeof value === "string" && ["named","anonymous"].includes(value);
}

function isLibrarySubmissionAttributionRole(value: unknown): value is LibrarySubmissionAttributionRole {
  return typeof value === "string" && ["collector","author"].includes(value);
}

function isLibrarySubmissionLicenseStatus(value: unknown): value is LibrarySubmissionLicenseStatus {
  return typeof value === "string" && ["learning-reference","public-review-only","authorized-redistribution"].includes(value);
}

function isLibrarySubmissionReviewStatus(value: unknown): value is LibrarySubmissionReviewStatus {
  return typeof value === "string" && ["basic-reviewed","verified"].includes(value);
}

function isLibrarySubmissionSourceType(value: unknown): value is LibrarySubmissionSourceType {
  return typeof value === "string" && ["teacher-courseware","teacher-handout","course-group","student-recall","community-note","personal-note","doc-converted","other"].includes(value);
}

function isLibrarySubmissionStatus(value: unknown): value is LibrarySubmissionStatus {
  return typeof value === "string" && ["uploading","pending_review","pr_creating","pr_open","published","rejected","withdrawn","pr_failed"].includes(value);
}

function isLibraryWorkspace(value: unknown): value is LibraryWorkspace {
  return isRecord(value) && "corrections" in value && Array.isArray(value["corrections"]) && value["corrections"].length <= 500 && value["corrections"].every((item) => isLibraryCorrection(item)) && "courses" in value && Array.isArray(value["courses"]) && value["courses"].length <= 500 && value["courses"].every((item) => isLibraryCourse(item)) && "degraded" in value && typeof value["degraded"] === "boolean" && "downloads" in value && Array.isArray(value["downloads"]) && value["downloads"].length <= 200 && value["downloads"].every((item) => isLibraryDownload(item)) && "generated_at" in value && isDateTime(value["generated_at"]) && "materials" in value && Array.isArray(value["materials"]) && value["materials"].length <= 500 && value["materials"].every((item) => isLibraryMaterial(item)) && "status" in value && typeof value["status"] === "string" && ["ok","partial","unavailable"].includes(value["status"]) && "status_message" in value && typeof value["status_message"] === "string" && Array.from(value["status_message"]).length <= 240 && "submissions" in value && Array.isArray(value["submissions"]) && value["submissions"].length <= 500 && value["submissions"].every((item) => isLibraryMaterial(item)) && Object.keys(value).every((key) => ["corrections","courses","degraded","downloads","generated_at","materials","status","status_message","submissions"].includes(key));
}

function isMaterialArchiveCommand(value: unknown): value is MaterialArchiveCommand {
  return isRecord(value) && "expected_version" in value && isDateTime(value["expected_version"]) && "kind" in value && value["kind"] === "material_archive" && "payload" in value && isEmptyPayload(value["payload"]) && "resource_id" in value && isUUID(value["resource_id"]) && Object.keys(value).every((key) => ["expected_version","kind","payload","resource_id"].includes(key));
}

function isMaterialChangeCandidateDiff(value: unknown): value is MaterialChangeCandidateDiff {
  return isRecord(value) && (!("current_revision" in value) || typeof value["current_revision"] === "string" && Array.from(value["current_revision"]).length <= 1024) && (!("current_sha256" in value) || typeof value["current_sha256"] === "string" && new RegExp("^[a-f0-9]{64}$").test(value["current_sha256"])) && (!("current_status" in value) || typeof value["current_status"] === "string" && Array.from(value["current_status"]).length <= 32) && "expected_revision" in value && typeof value["expected_revision"] === "string" && Array.from(value["expected_revision"]).length >= 1 && Array.from(value["expected_revision"]).length <= 1024 && "expected_sha256" in value && typeof value["expected_sha256"] === "string" && new RegExp("^[a-f0-9]{64}$").test(value["expected_sha256"]) && "material_id" in value && isUUID(value["material_id"]) && (!("reason" in value) || typeof value["reason"] === "string" && Array.from(value["reason"]).length <= 64) && "result" in value && typeof value["result"] === "string" && ["match","missing","conflict"].includes(value["result"]) && Object.keys(value).every((key) => ["current_revision","current_sha256","current_status","expected_revision","expected_sha256","material_id","reason","result"].includes(key));
}

function isMaterialChangeConfirmRequest(value: unknown): value is MaterialChangeConfirmRequest {
  return isRecord(value) && "confirmation_token" in value && typeof value["confirmation_token"] === "string" && Array.from(value["confirmation_token"]).length >= 32 && Array.from(value["confirmation_token"]).length <= 4096 && "expected_release_id" in value && typeof value["expected_release_id"] === "string" && new RegExp("^[a-f0-9]{40}-[a-f0-9]{16}$").test(value["expected_release_id"]) && "expected_release_sha256" in value && typeof value["expected_release_sha256"] === "string" && new RegExp("^[a-f0-9]{64}$").test(value["expected_release_sha256"]) && "materials" in value && Array.isArray(value["materials"]) && value["materials"].length >= 1 && value["materials"].length <= 100 && value["materials"].every((item) => isMaterialChangeRequestItem(item)) && "operation" in value && value["operation"] === "withdraw" && Object.keys(value).every((key) => ["confirmation_token","expected_release_id","expected_release_sha256","materials","operation"].includes(key));
}

function isMaterialChangeDryRun(value: unknown): value is MaterialChangeDryRun {
  return isRecord(value) && "all_match" in value && typeof value["all_match"] === "boolean" && "all_present" in value && typeof value["all_present"] === "boolean" && "candidate_diffs" in value && Array.isArray(value["candidate_diffs"]) && value["candidate_diffs"].length <= 100 && value["candidate_diffs"].every((item) => isMaterialChangeCandidateDiff(item)) && (!("confirmation_expires_at" in value) || isDateTime(value["confirmation_expires_at"])) && (!("confirmation_token" in value) || typeof value["confirmation_token"] === "string" && Array.from(value["confirmation_token"]).length >= 32 && Array.from(value["confirmation_token"]).length <= 4096) && (!("current_release_id" in value) || typeof value["current_release_id"] === "string" && new RegExp("^[a-f0-9]{40}-[a-f0-9]{16}$").test(value["current_release_id"])) && (!("current_release_sha256" in value) || typeof value["current_release_sha256"] === "string" && new RegExp("^[a-f0-9]{64}$").test(value["current_release_sha256"])) && "expected_release_id" in value && typeof value["expected_release_id"] === "string" && new RegExp("^[a-f0-9]{40}-[a-f0-9]{16}$").test(value["expected_release_id"]) && "expected_release_sha256" in value && typeof value["expected_release_sha256"] === "string" && new RegExp("^[a-f0-9]{64}$").test(value["expected_release_sha256"]) && "operation" in value && value["operation"] === "withdraw" && "ready" in value && typeof value["ready"] === "boolean" && Object.keys(value).every((key) => ["all_match","all_present","candidate_diffs","confirmation_expires_at","confirmation_token","current_release_id","current_release_sha256","expected_release_id","expected_release_sha256","operation","ready"].includes(key));
}

function isMaterialChangeRequestInput(value: unknown): value is MaterialChangeRequestInput {
  return isRecord(value) && "expected_release_id" in value && typeof value["expected_release_id"] === "string" && new RegExp("^[a-f0-9]{40}-[a-f0-9]{16}$").test(value["expected_release_id"]) && "expected_release_sha256" in value && typeof value["expected_release_sha256"] === "string" && new RegExp("^[a-f0-9]{64}$").test(value["expected_release_sha256"]) && "materials" in value && Array.isArray(value["materials"]) && value["materials"].length >= 1 && value["materials"].length <= 100 && value["materials"].every((item) => isMaterialChangeRequestItem(item)) && "operation" in value && value["operation"] === "withdraw" && Object.keys(value).every((key) => ["expected_release_id","expected_release_sha256","materials","operation"].includes(key));
}

function isMaterialChangeRequestItem(value: unknown): value is MaterialChangeRequestItem {
  return isRecord(value) && "expected_revision" in value && typeof value["expected_revision"] === "string" && Array.from(value["expected_revision"]).length >= 1 && Array.from(value["expected_revision"]).length <= 1024 && "expected_sha256" in value && typeof value["expected_sha256"] === "string" && new RegExp("^[a-f0-9]{64}$").test(value["expected_sha256"]) && "material_id" in value && isUUID(value["material_id"]) && Object.keys(value).every((key) => ["expected_revision","expected_sha256","material_id"].includes(key));
}

function isMaterialChangeRequestItemStatus(value: unknown): value is MaterialChangeRequestItemStatus {
  return isRecord(value) && "material_id" in value && isUUID(value["material_id"]) && (!("reason" in value) || typeof value["reason"] === "string" && Array.from(value["reason"]).length <= 64) && "status" in value && typeof value["status"] === "string" && ["pending","confirmed","rejected","conflict"].includes(value["status"]) && Object.keys(value).every((key) => ["material_id","reason","status"].includes(key));
}

function isMaterialChangeRequestStatus(value: unknown): value is MaterialChangeRequestStatus {
  return isRecord(value) && (!("created_at" in value) || isDateTime(value["created_at"])) && (!("expires_at" in value) || isDateTime(value["expires_at"])) && "items" in value && Array.isArray(value["items"]) && value["items"].length <= 100 && value["items"].every((item) => isMaterialChangeRequestItemStatus(item)) && (!("operation" in value) || value["operation"] === "withdraw") && (!("request_id" in value) || isUUID(value["request_id"])) && "status" in value && typeof value["status"] === "string" && ["pending","confirmed","expired","rejected","conflict","unknown"].includes(value["status"]) && Object.keys(value).every((key) => ["created_at","expires_at","items","operation","request_id","status"].includes(key));
}

function isMaterialCreateCommand(value: unknown): value is MaterialCreateCommand {
  return isRecord(value) && "kind" in value && value["kind"] === "material_create" && "payload" in value && isMaterialCreatePayload(value["payload"]) && Object.keys(value).every((key) => ["kind","payload"].includes(key));
}

function isMaterialCreatePayload(value: unknown): value is MaterialCreatePayload {
  return isRecord(value) && (!("accessLevel" in value) || typeof value["accessLevel"] === "string" && ["free","login_required"].includes(value["accessLevel"])) && "courseId" in value && isUUID(value["courseId"]) && (!("description" in value) || typeof value["description"] === "string" && Array.from(value["description"]).length <= 4000) && (!("fileName" in value) || typeof value["fileName"] === "string" && Array.from(value["fileName"]).length <= 255) && (!("fileSize" in value) || typeof value["fileSize"] === "number" && Number.isSafeInteger(value["fileSize"]) && value["fileSize"] >= 0) && (!("previewContent" in value) || typeof value["previewContent"] === "string" && Array.from(value["previewContent"]).length <= 20000) && (!("status" in value) || typeof value["status"] === "string" && ["draft","pending","published","rejected","archived"].includes(value["status"])) && "storageKey" in value && typeof value["storageKey"] === "string" && Array.from(value["storageKey"]).length <= 512 && "title" in value && typeof value["title"] === "string" && Array.from(value["title"]).length <= 200 && (!("type" in value) || typeof value["type"] === "string" && ["knowledge_note","mock_paper","answer","quick_review","past_exam","other"].includes(value["type"])) && Object.keys(value).every((key) => ["accessLevel","courseId","description","fileName","fileSize","previewContent","status","storageKey","title","type"].includes(key));
}

function isMaterialUpdateCommand(value: unknown): value is MaterialUpdateCommand {
  return isRecord(value) && "expected_version" in value && isDateTime(value["expected_version"]) && "kind" in value && value["kind"] === "material_update" && "payload" in value && isMaterialUpdatePayload(value["payload"]) && "resource_id" in value && isUUID(value["resource_id"]) && Object.keys(value).every((key) => ["expected_version","kind","payload","resource_id"].includes(key));
}

function isMaterialUpdatePayload(value: unknown): value is MaterialUpdatePayload {
  return isRecord(value) && (!("accessLevel" in value) || typeof value["accessLevel"] === "string" && ["free","login_required"].includes(value["accessLevel"])) && (!("courseId" in value) || isUUID(value["courseId"])) && (!("description" in value) || typeof value["description"] === "string" && Array.from(value["description"]).length <= 4000) && (!("previewContent" in value) || typeof value["previewContent"] === "string" && Array.from(value["previewContent"]).length <= 20000) && (!("status" in value) || typeof value["status"] === "string" && ["draft","pending","published","rejected","archived"].includes(value["status"])) && (!("title" in value) || typeof value["title"] === "string" && Array.from(value["title"]).length <= 200) && (!("type" in value) || typeof value["type"] === "string" && ["knowledge_note","mock_paper","answer","quick_review","past_exam","other"].includes(value["type"])) && Object.keys(value).every((key) => ["accessLevel","courseId","description","previewContent","status","title","type"].includes(key));
}

function isMaterialsReleaseDeliveryEvidence(value: unknown): value is MaterialsReleaseDeliveryEvidence {
  return isRecord(value) && (!("accepted_at" in value) || isDateTime(value["accepted_at"])) && "correlation_kind" in value && typeof value["correlation_kind"] === "string" && ["webhook_delivery","admin_request"].includes(value["correlation_kind"]) && "delivery_id" in value && typeof value["delivery_id"] === "string" && Array.from(value["delivery_id"]).length >= 1 && Array.from(value["delivery_id"]).length <= 128 && new RegExp("^[A-Za-z0-9][A-Za-z0-9-]{0,127}$").test(value["delivery_id"]) && "guidance" in value && typeof value["guidance"] === "string" && Array.from(value["guidance"]).length <= 600 && (!("receipt_sha256" in value) || typeof value["receipt_sha256"] === "string" && Array.from(value["receipt_sha256"]).length <= 64) && "recommended_action" in value && isMaterialsReleaseRecommendedAction(value["recommended_action"]) && "ref" in value && typeof value["ref"] === "string" && Array.from(value["ref"]).length <= 200 && (!("release_commit_sha256" in value) || typeof value["release_commit_sha256"] === "string" && Array.from(value["release_commit_sha256"]).length <= 64) && (!("release_id" in value) || typeof value["release_id"] === "string" && Array.from(value["release_id"]).length <= 120) && "repository" in value && typeof value["repository"] === "string" && Array.from(value["repository"]).length <= 200 && "runbook_ref" in value && typeof value["runbook_ref"] === "string" && Array.from(value["runbook_ref"]).length <= 200 && "source_sha" in value && typeof value["source_sha"] === "string" && Array.from(value["source_sha"]).length <= 64 && "stages" in value && isMaterialsReleaseStages(value["stages"]) && "state" in value && isMaterialsReleaseEvidenceState(value["state"]) && (!("updated_at" in value) || isDateTime(value["updated_at"])) && "webhook_succeeded_not_published" in value && typeof value["webhook_succeeded_not_published"] === "boolean" && Object.keys(value).every((key) => ["accepted_at","correlation_kind","delivery_id","guidance","receipt_sha256","recommended_action","ref","release_commit_sha256","release_id","repository","runbook_ref","source_sha","stages","state","updated_at","webhook_succeeded_not_published"].includes(key));
}

function isMaterialsReleaseEvidenceDetail(value: unknown): value is MaterialsReleaseEvidenceDetail {
  return isRecord(value) && "checked_at" in value && isDateTime(value["checked_at"]) && "delivery" in value && isMaterialsReleaseDeliveryEvidence(value["delivery"]) && "non_blocking" in value && value["non_blocking"] === true && (!("projected_at" in value) || isDateTime(value["projected_at"])) && "projection_note" in value && typeof value["projection_note"] === "string" && Array.from(value["projection_note"]).length <= 400 && "projection_status" in value && isMaterialsReleaseProjectionStatus(value["projection_status"]) && "read_only" in value && value["read_only"] === true && (!("source_at" in value) || isDateTime(value["source_at"])) && "versions" in value && isMaterialsReleaseEvidenceVersions(value["versions"]) && Object.keys(value).every((key) => ["checked_at","delivery","non_blocking","projected_at","projection_note","projection_status","read_only","source_at","versions"].includes(key));
}

function isMaterialsReleaseEvidenceSnapshot(value: unknown): value is MaterialsReleaseEvidenceSnapshot {
  return isRecord(value) && "checked_at" in value && isDateTime(value["checked_at"]) && "deliveries" in value && Array.isArray(value["deliveries"]) && value["deliveries"].length <= 50 && value["deliveries"].every((item) => isMaterialsReleaseDeliveryEvidence(item)) && "non_blocking" in value && value["non_blocking"] === true && (!("projected_at" in value) || isDateTime(value["projected_at"])) && "projection_note" in value && typeof value["projection_note"] === "string" && Array.from(value["projection_note"]).length <= 400 && "projection_status" in value && isMaterialsReleaseProjectionStatus(value["projection_status"]) && "read_only" in value && value["read_only"] === true && (!("source_at" in value) || isDateTime(value["source_at"])) && "versions" in value && isMaterialsReleaseEvidenceVersions(value["versions"]) && Object.keys(value).every((key) => ["checked_at","deliveries","non_blocking","projected_at","projection_note","projection_status","read_only","source_at","versions"].includes(key));
}

function isMaterialsReleaseEvidenceState(value: unknown): value is MaterialsReleaseEvidenceState {
  return typeof value === "string" && ["waiting","missing_receipt","single_object_only","in_maintenance","unknown_commit","recovering","verified","superseded","failed_before_maintenance"].includes(value);
}

function isMaterialsReleaseEvidenceVersions(value: unknown): value is MaterialsReleaseEvidenceVersions {
  return isRecord(value) && (!("active_materials_receipt_sha256" in value) || typeof value["active_materials_receipt_sha256"] === "string" && Array.from(value["active_materials_receipt_sha256"]).length <= 64) && "active_materials_release_id" in value && typeof value["active_materials_release_id"] === "string" && Array.from(value["active_materials_release_id"]).length <= 120 && "app_version" in value && typeof value["app_version"] === "string" && Array.from(value["app_version"]).length >= 1 && Array.from(value["app_version"]).length <= 120 && "materials_tool_version" in value && typeof value["materials_tool_version"] === "string" && Array.from(value["materials_tool_version"]).length >= 1 && Array.from(value["materials_tool_version"]).length <= 120 && Object.keys(value).every((key) => ["active_materials_receipt_sha256","active_materials_release_id","app_version","materials_tool_version"].includes(key));
}

function isMaterialsReleaseProjectionStatus(value: unknown): value is MaterialsReleaseProjectionStatus {
  return typeof value === "string" && ["ok","missing","unreadable","stale"].includes(value);
}

function isMaterialsReleaseRecommendedAction(value: unknown): value is MaterialsReleaseRecommendedAction {
  return typeof value === "string" && ["wait","inspect","recover_by_runbook","none"].includes(value);
}

function isMaterialsReleaseStageEvidence(value: unknown): value is MaterialsReleaseStageEvidence {
  return isRecord(value) && (!("active_release_id" in value) || typeof value["active_release_id"] === "string" && Array.from(value["active_release_id"]).length <= 120) && (!("asset_count" in value) || typeof value["asset_count"] === "number" && Number.isSafeInteger(value["asset_count"]) && value["asset_count"] >= 0) && (!("attempt_locator" in value) || typeof value["attempt_locator"] === "string" && Array.from(value["attempt_locator"]).length <= 64) && (!("complete_commit" in value) || typeof value["complete_commit"] === "boolean") && (!("download_starts_since_activation" in value) || typeof value["download_starts_since_activation"] === "number" && Number.isSafeInteger(value["download_starts_since_activation"]) && value["download_starts_since_activation"] >= 0) && (!("journal_phase" in value) || typeof value["journal_phase"] === "string" && Array.from(value["journal_phase"]).length <= 64) && (!("maintenance_active" in value) || typeof value["maintenance_active"] === "boolean") && (!("observed_at" in value) || isDateTime(value["observed_at"])) && (!("receipt_sha256" in value) || typeof value["receipt_sha256"] === "string" && Array.from(value["receipt_sha256"]).length <= 64) && (!("release_commit_sha256" in value) || typeof value["release_commit_sha256"] === "string" && Array.from(value["release_commit_sha256"]).length <= 64) && (!("release_id" in value) || typeof value["release_id"] === "string" && Array.from(value["release_id"]).length <= 120) && (!("reviewed_assets" in value) || typeof value["reviewed_assets"] === "number" && Number.isSafeInteger(value["reviewed_assets"]) && value["reviewed_assets"] >= 0) && (!("single_object_receipt_count" in value) || typeof value["single_object_receipt_count"] === "number" && Number.isSafeInteger(value["single_object_receipt_count"]) && value["single_object_receipt_count"] >= 0) && "status" in value && isMaterialsReleaseStageStatus(value["status"]) && "summary" in value && typeof value["summary"] === "string" && Array.from(value["summary"]).length <= 400 && (!("verified_release_id" in value) || typeof value["verified_release_id"] === "string" && Array.from(value["verified_release_id"]).length <= 120) && Object.keys(value).every((key) => ["active_release_id","asset_count","attempt_locator","complete_commit","download_starts_since_activation","journal_phase","maintenance_active","observed_at","receipt_sha256","release_commit_sha256","release_id","reviewed_assets","single_object_receipt_count","status","summary","verified_release_id"].includes(key));
}

function isMaterialsReleaseStageStatus(value: unknown): value is MaterialsReleaseStageStatus {
  return typeof value === "string" && ["confirmed","pending","missing","partial","maintenance","unknown","recovering","failed","superseded"].includes(value);
}

function isMaterialsReleaseStages(value: unknown): value is MaterialsReleaseStages {
  return isRecord(value) && "accepted" in value && isMaterialsReleaseStageEvidence(value["accepted"]) && "activation" in value && isMaterialsReleaseStageEvidence(value["activation"]) && "download_readback" in value && isMaterialsReleaseStageEvidence(value["download_readback"]) && "oss_commit" in value && isMaterialsReleaseStageEvidence(value["oss_commit"]) && "prepared" in value && isMaterialsReleaseStageEvidence(value["prepared"]) && "sealed" in value && isMaterialsReleaseStageEvidence(value["sealed"]) && Object.keys(value).every((key) => ["accepted","activation","download_readback","oss_commit","prepared","sealed"].includes(key));
}

function isNoticeAudience(value: unknown): value is NoticeAudience {
  return isRecord(value) && (!("kind" in value) || typeof value["kind"] === "string" && ["all_students","college","role"].includes(value["kind"])) && (!("value" in value) || typeof value["value"] === "string" && Array.from(value["value"]).length >= 1 && Array.from(value["value"]).length <= 120) && Object.keys(value).every((key) => ["kind","value"].includes(key)) && ((isRecord(value) && "kind" in value && typeof value["kind"] === "string" && ["all_students"].includes(value["kind"]) && Object.keys(value).every((key) => ["kind"].includes(key))) || (isRecord(value) && "kind" in value && typeof value["kind"] === "string" && ["college","role"].includes(value["kind"]) && "value" in value && typeof value["value"] === "string" && Array.from(value["value"]).length >= 1 && Array.from(value["value"]).length <= 120 && Object.keys(value).every((key) => ["kind","value"].includes(key))));
}

function isNoticeDistributionRequest(value: unknown): value is NoticeDistributionRequest {
  return isRecord(value) && "audience" in value && isNoticeAudience(value["audience"]) && "channel" in value && typeof value["channel"] === "string" && ["in_app","email","qq_group"].includes(value["channel"]) && "expected_revision" in value && typeof value["expected_revision"] === "number" && Number.isSafeInteger(value["expected_revision"]) && value["expected_revision"] >= 1 && Object.keys(value).every((key) => ["audience","channel","expected_revision"].includes(key));
}

function isNoticeReviewRequest(value: unknown): value is NoticeReviewRequest {
  return isRecord(value) && "decision" in value && typeof value["decision"] === "string" && ["approved","rejected"].includes(value["decision"]) && "expected_revision" in value && typeof value["expected_revision"] === "number" && Number.isSafeInteger(value["expected_revision"]) && value["expected_revision"] >= 1 && (!("note" in value) || typeof value["note"] === "string" && Array.from(value["note"]).length <= 1000) && Object.keys(value).every((key) => ["decision","expected_revision","note"].includes(key));
}

function isNoticeSnapshot(value: unknown): value is NoticeSnapshot {
  return isRecord(value) && "generated_at" in value && isDateTime(value["generated_at"]) && "items" in value && Array.isArray(value["items"]) && value["items"].length <= 50 && value["items"].every((item) => isNoticeVersion(item)) && Object.keys(value).every((key) => ["generated_at","items"].includes(key));
}

function isNoticeSource(value: unknown): value is NoticeSource {
  return isRecord(value) && "code" in value && typeof value["code"] === "string" && "id" in value && isUUID(value["id"]) && "name" in value && typeof value["name"] === "string" && Object.keys(value).every((key) => ["code","id","name"].includes(key));
}

function isNoticeVersion(value: unknown): value is NoticeVersion {
  return isRecord(value) && "body" in value && typeof value["body"] === "string" && "content_hash" in value && typeof value["content_hash"] === "string" && new RegExp("^[a-f0-9]{64}$").test(value["content_hash"]) && "created_at" in value && isDateTime(value["created_at"]) && (!("distribution_attempt_count" in value) || typeof value["distribution_attempt_count"] === "number" && Number.isSafeInteger(value["distribution_attempt_count"]) && value["distribution_attempt_count"] >= 0) && "distribution_count" in value && typeof value["distribution_count"] === "number" && Number.isSafeInteger(value["distribution_count"]) && value["distribution_count"] >= 0 && (!("distribution_status" in value) || typeof value["distribution_status"] === "string" && ["queued","processing","delivered","failed"].includes(value["distribution_status"])) && "id" in value && isUUID(value["id"]) && "revision" in value && typeof value["revision"] === "number" && Number.isSafeInteger(value["revision"]) && value["revision"] >= 1 && "source" in value && isNoticeSource(value["source"]) && (!("source_published_at" in value) || isDateTime(value["source_published_at"])) && "source_url" in value && typeof value["source_url"] === "string" && "state" in value && typeof value["state"] === "string" && ["pending_review","approved","rejected","distributed"].includes(value["state"]) && "title" in value && typeof value["title"] === "string" && "version" in value && typeof value["version"] === "number" && Number.isSafeInteger(value["version"]) && value["version"] >= 1 && Object.keys(value).every((key) => ["body","content_hash","created_at","distribution_attempt_count","distribution_count","distribution_status","id","revision","source","source_published_at","source_url","state","title","version"].includes(key));
}

function isPlatformAccessGrantInput(value: unknown): value is PlatformAccessGrantInput {
  return isRecord(value) && "role_code" in value && typeof value["role_code"] === "string" && new RegExp("^[a-z][a-z0-9-]{1,63}$").test(value["role_code"]) && "scope" in value && isPlatformScope(value["scope"]) && Object.keys(value).every((key) => ["role_code","scope"].includes(key));
}

function isPlatformNode(value: unknown): value is PlatformNode {
  return isRecord(value) && "desired_state" in value && typeof value["desired_state"] === "string" && ["running","paused","revoked","unknown"].includes(value["desired_state"]) && "id" in value && typeof value["id"] === "string" && Array.from(value["id"]).length >= 1 && Array.from(value["id"]).length <= 120 && (!("last_heartbeat_at" in value) || isDateTime(value["last_heartbeat_at"])) && "name" in value && typeof value["name"] === "string" && Array.from(value["name"]).length >= 1 && Array.from(value["name"]).length <= 120 && "processes" in value && Array.isArray(value["processes"]) && value["processes"].length <= 20 && value["processes"].every((item) => isPlatformWorkerProcess(item)) && "source" in value && typeof value["source"] === "string" && Array.from(value["source"]).length >= 1 && Array.from(value["source"]).length <= 120 && (!("source_at" in value) || isDateTime(value["source_at"])) && "status" in value && typeof value["status"] === "string" && ["online","process_disconnected","no_capacity","unknown"].includes(value["status"]) && "version" in value && typeof value["version"] === "string" && Array.from(value["version"]).length >= 1 && Array.from(value["version"]).length <= 120 && Object.keys(value).every((key) => ["desired_state","id","last_heartbeat_at","name","processes","source","source_at","status","version"].includes(key));
}

function isPlatformOperationResult(value: unknown): value is PlatformOperationResult {
  return isRecord(value) && "operation" in value && typeof value["operation"] === "string" && ["session_revoke","access_update","worker_control"].includes(value["operation"]) && (!("resource_id" in value) || isUUID(value["resource_id"])) && (!("resource_version" in value) || typeof value["resource_version"] === "number" && Number.isSafeInteger(value["resource_version"]) && value["resource_version"] >= 1) && "status" in value && typeof value["status"] === "string" && ["succeeded","unknown"].includes(value["status"]) && Object.keys(value).every((key) => ["operation","resource_id","resource_version","status"].includes(key));
}

function isPlatformOperationsAccount(value: unknown): value is PlatformOperationsAccount {
  return isRecord(value) && "authorization_revision" in value && typeof value["authorization_revision"] === "number" && Number.isSafeInteger(value["authorization_revision"]) && value["authorization_revision"] >= 1 && "created_at" in value && isDateTime(value["created_at"]) && (!("display_name" in value) || typeof value["display_name"] === "string" && Array.from(value["display_name"]).length <= 80) && "email" in value && typeof value["email"] === "string" && Array.from(value["email"]).length <= 320 && "email_verified" in value && typeof value["email_verified"] === "boolean" && "grants" in value && Array.isArray(value["grants"]) && value["grants"].length <= 50 && value["grants"].every((item) => isPlatformAccessGrantInput(item)) && "id" in value && isUUID(value["id"]) && "status" in value && typeof value["status"] === "string" && ["active","suspended","deleted"].includes(value["status"]) && Object.keys(value).every((key) => ["authorization_revision","created_at","display_name","email","email_verified","grants","id","status"].includes(key));
}

function isPlatformOperationsAccountPage(value: unknown): value is PlatformOperationsAccountPage {
  return isRecord(value) && "accounts" in value && Array.isArray(value["accounts"]) && value["accounts"].length <= 20 && value["accounts"].every((item) => isPlatformOperationsAccount(item)) && "next_cursor" in value && true && ([(typeof value["next_cursor"] === "string" && Array.from(value["next_cursor"]).length >= 1 && Array.from(value["next_cursor"]).length <= 512), (value["next_cursor"] === null)].filter(Boolean).length === 1) && "next_page" in value && true && ([(typeof value["next_page"] === "number" && Number.isSafeInteger(value["next_page"]) && value["next_page"] >= 2), (value["next_page"] === null)].filter(Boolean).length === 1) && Object.keys(value).every((key) => ["accounts","next_cursor","next_page"].includes(key));
}

function isPlatformOperationsAccountSearchRequest(value: unknown): value is PlatformOperationsAccountSearchRequest {
  return isRecord(value) && (!("cursor" in value) || typeof value["cursor"] === "string" && Array.from(value["cursor"]).length <= 512) && "page" in value && typeof value["page"] === "number" && Number.isSafeInteger(value["page"]) && value["page"] >= 1 && "query" in value && typeof value["query"] === "string" && Array.from(value["query"]).length >= 2 && Array.from(value["query"]).length <= 100 && "snapshot_at" in value && isDateTime(value["snapshot_at"]) && Object.keys(value).every((key) => ["cursor","page","query","snapshot_at"].includes(key));
}

function isPlatformOperationsAuditEvent(value: unknown): value is PlatformOperationsAuditEvent {
  return isRecord(value) && "actor_user_id" in value && isUUID(value["actor_user_id"]) && "created_at" in value && isDateTime(value["created_at"]) && "decision" in value && typeof value["decision"] === "string" && ["allowed","denied"].includes(value["decision"]) && (!("display_name" in value) || typeof value["display_name"] === "string" && Array.from(value["display_name"]).length <= 80) && (!("email" in value) || typeof value["email"] === "string" && Array.from(value["email"]).length <= 320) && "permission_code" in value && typeof value["permission_code"] === "string" && "reason_code" in value && typeof value["reason_code"] === "string" && "request_id" in value && typeof value["request_id"] === "string" && "target_kind" in value && typeof value["target_kind"] === "string" && ["platform","product","resource"].includes(value["target_kind"]) && (!("target_product_code" in value) || typeof value["target_product_code"] === "string") && (!("target_resource_id" in value) || typeof value["target_resource_id"] === "string") && (!("target_resource_type" in value) || typeof value["target_resource_type"] === "string") && Object.keys(value).every((key) => ["actor_user_id","created_at","decision","display_name","email","permission_code","reason_code","request_id","target_kind","target_product_code","target_resource_id","target_resource_type"].includes(key));
}

function isPlatformOperationsDependencies(value: unknown): value is PlatformOperationsDependencies {
  return isRecord(value) && "postgres" in value && typeof value["postgres"] === "string" && ["ready","unavailable"].includes(value["postgres"]) && "redis" in value && typeof value["redis"] === "string" && ["ready","unavailable"].includes(value["redis"]) && Object.keys(value).every((key) => ["postgres","redis"].includes(key));
}

function isPlatformOperationsInboxItem(value: unknown): value is PlatformOperationsInboxItem {
  return isRecord(value) && "created_at" in value && isDateTime(value["created_at"]) && "id" in value && isUUID(value["id"]) && (!("owner_user_id" in value) || isUUID(value["owner_user_id"])) && "priority" in value && typeof value["priority"] === "string" && ["low","normal","high","urgent"].includes(value["priority"]) && (!("sla_due_at" in value) || isDateTime(value["sla_due_at"])) && "source_product_code" in value && typeof value["source_product_code"] === "string" && "source_resource_id" in value && typeof value["source_resource_id"] === "string" && "source_resource_type" in value && typeof value["source_resource_type"] === "string" && (!("source_resource_url" in value) || typeof value["source_resource_url"] === "string") && "status" in value && typeof value["status"] === "string" && ["open","in_progress","blocked","resolved","cancelled","archived"].includes(value["status"]) && "updated_at" in value && isDateTime(value["updated_at"]) && "version" in value && typeof value["version"] === "number" && Number.isSafeInteger(value["version"]) && value["version"] >= 1 && Object.keys(value).every((key) => ["created_at","id","owner_user_id","priority","sla_due_at","source_product_code","source_resource_id","source_resource_type","source_resource_url","status","updated_at","version"].includes(key));
}

function isPlatformOperationsMailStatus(value: unknown): value is PlatformOperationsMailStatus {
  return isRecord(value) && "accepted" in value && typeof value["accepted"] === "number" && Number.isSafeInteger(value["accepted"]) && value["accepted"] >= 0 && "dead_letters" in value && typeof value["dead_letters"] === "number" && Number.isSafeInteger(value["dead_letters"]) && value["dead_letters"] >= 0 && "delivered" in value && typeof value["delivered"] === "number" && Number.isSafeInteger(value["delivered"]) && value["delivered"] >= 0 && "failed" in value && typeof value["failed"] === "number" && Number.isSafeInteger(value["failed"]) && value["failed"] >= 0 && "pending" in value && typeof value["pending"] === "number" && Number.isSafeInteger(value["pending"]) && value["pending"] >= 0 && "processing" in value && typeof value["processing"] === "number" && Number.isSafeInteger(value["processing"]) && value["processing"] >= 0 && "retry_due" in value && typeof value["retry_due"] === "number" && Number.isSafeInteger(value["retry_due"]) && value["retry_due"] >= 0 && Object.keys(value).every((key) => ["accepted","dead_letters","delivered","failed","pending","processing","retry_due"].includes(key));
}

function isPlatformOperationsPageState(value: unknown): value is PlatformOperationsPageState {
  return isRecord(value) && "next_cursor" in value && true && ([(typeof value["next_cursor"] === "string" && Array.from(value["next_cursor"]).length >= 1 && Array.from(value["next_cursor"]).length <= 512), (value["next_cursor"] === null)].filter(Boolean).length === 1) && "next_page" in value && true && ([(typeof value["next_page"] === "number" && Number.isSafeInteger(value["next_page"]) && value["next_page"] >= 2), (value["next_page"] === null)].filter(Boolean).length === 1) && "page" in value && typeof value["page"] === "number" && Number.isSafeInteger(value["page"]) && value["page"] >= 1 && Object.keys(value).every((key) => ["next_cursor","next_page","page"].includes(key));
}

function isPlatformOperationsPagination(value: unknown): value is PlatformOperationsPagination {
  return isRecord(value) && "accounts" in value && isPlatformOperationsPageState(value["accounts"]) && "audit" in value && isPlatformOperationsPageState(value["audit"]) && "inbox_items" in value && isPlatformOperationsPageState(value["inbox_items"]) && "sessions" in value && isPlatformOperationsPageState(value["sessions"]) && Object.keys(value).every((key) => ["accounts","audit","inbox_items","sessions"].includes(key));
}

function isPlatformOperationsSession(value: unknown): value is PlatformOperationsSession {
  return isRecord(value) && (!("client_id" in value) || typeof value["client_id"] === "string") && (!("display_name" in value) || typeof value["display_name"] === "string" && Array.from(value["display_name"]).length <= 80) && "email" in value && typeof value["email"] === "string" && Array.from(value["email"]).length <= 320 && "expires_at" in value && isDateTime(value["expires_at"]) && "id" in value && isUUID(value["id"]) && "kind" in value && typeof value["kind"] === "string" && ["core","client_exchange"].includes(value["kind"]) && "last_seen_at" in value && isDateTime(value["last_seen_at"]) && (!("revoked_at" in value) || isDateTime(value["revoked_at"])) && "user_id" in value && isUUID(value["user_id"]) && Object.keys(value).every((key) => ["client_id","display_name","email","expires_at","id","kind","last_seen_at","revoked_at","user_id"].includes(key));
}

function isPlatformOperationsSnapshot(value: unknown): value is PlatformOperationsSnapshot {
  return isRecord(value) && "access_context" in value && isConsoleAccessContext(value["access_context"]) && "accounts" in value && Array.isArray(value["accounts"]) && value["accounts"].length <= 20 && value["accounts"].every((item) => isPlatformOperationsAccount(item)) && "audit" in value && Array.isArray(value["audit"]) && value["audit"].length <= 20 && value["audit"].every((item) => isPlatformOperationsAuditEvent(item)) && "dependencies" in value && isPlatformOperationsDependencies(value["dependencies"]) && "generated_at" in value && isDateTime(value["generated_at"]) && "inbox_items" in value && Array.isArray(value["inbox_items"]) && value["inbox_items"].length <= 20 && value["inbox_items"].every((item) => isPlatformOperationsInboxItem(item)) && "mail" in value && isPlatformOperationsMailStatus(value["mail"]) && (!("nodes" in value) || Array.isArray(value["nodes"]) && value["nodes"].length <= 20 && value["nodes"].every((item) => isPlatformNode(item))) && "pagination" in value && isPlatformOperationsPagination(value["pagination"]) && "sessions" in value && Array.isArray(value["sessions"]) && value["sessions"].length <= 20 && value["sessions"].every((item) => isPlatformOperationsSession(item)) && Object.keys(value).every((key) => ["access_context","accounts","audit","dependencies","generated_at","inbox_items","mail","nodes","pagination","sessions"].includes(key));
}

function isPlatformScope(value: unknown): value is PlatformScope {
  return isRecord(value) && "kind" in value && typeof value["kind"] === "string" && ["platform","product","resource"].includes(value["kind"]) && (!("product_code" in value) || typeof value["product_code"] === "string") && (!("resource_id" in value) || typeof value["resource_id"] === "string") && (!("resource_type" in value) || typeof value["resource_type"] === "string") && Object.keys(value).every((key) => ["kind","product_code","resource_id","resource_type"].includes(key));
}

function isPlatformWorkerProcess(value: unknown): value is PlatformWorkerProcess {
  return isRecord(value) && (!("active_leases" in value) || typeof value["active_leases"] === "number" && Number.isSafeInteger(value["active_leases"]) && value["active_leases"] >= 0) && "capability" in value && typeof value["capability"] === "string" && Array.from(value["capability"]).length >= 1 && Array.from(value["capability"]).length <= 120 && "desired_state" in value && typeof value["desired_state"] === "string" && ["running","paused","draining","revoked","unknown"].includes(value["desired_state"]) && (!("desired_state_reason" in value) || typeof value["desired_state_reason"] === "string" && Array.from(value["desired_state_reason"]).length >= 1 && Array.from(value["desired_state_reason"]).length <= 200) && (!("desired_state_updated_at" in value) || isDateTime(value["desired_state_updated_at"])) && "id" in value && typeof value["id"] === "string" && Array.from(value["id"]).length >= 1 && Array.from(value["id"]).length <= 120 && (!("last_heartbeat_at" in value) || isDateTime(value["last_heartbeat_at"])) && "name" in value && typeof value["name"] === "string" && Array.from(value["name"]).length >= 1 && Array.from(value["name"]).length <= 120 && (!("revision" in value) || typeof value["revision"] === "number" && Number.isSafeInteger(value["revision"]) && value["revision"] >= 1) && "slots_total" in value && typeof value["slots_total"] === "number" && Number.isSafeInteger(value["slots_total"]) && value["slots_total"] >= 0 && "slots_used" in value && typeof value["slots_used"] === "number" && Number.isSafeInteger(value["slots_used"]) && value["slots_used"] >= 0 && (!("source_at" in value) || isDateTime(value["source_at"])) && "status" in value && typeof value["status"] === "string" && ["online","draining","drained","disconnected","unknown"].includes(value["status"]) && "version" in value && typeof value["version"] === "string" && Array.from(value["version"]).length >= 1 && Array.from(value["version"]).length <= 120 && Object.keys(value).every((key) => ["active_leases","capability","desired_state","desired_state_reason","desired_state_updated_at","id","last_heartbeat_at","name","revision","slots_total","slots_used","source_at","status","version"].includes(key));
}

function isReleaseChangeConfirmRequest(value: unknown): value is ReleaseChangeConfirmRequest {
  return isRecord(value) && "confirmation_token" in value && typeof value["confirmation_token"] === "string" && Array.from(value["confirmation_token"]).length >= 32 && Array.from(value["confirmation_token"]).length <= 4096 && "expected_active_receipt_sha256" in value && typeof value["expected_active_receipt_sha256"] === "string" && new RegExp("^[a-f0-9]{64}$").test(value["expected_active_receipt_sha256"]) && "expected_active_release_id" in value && typeof value["expected_active_release_id"] === "string" && new RegExp("^[a-f0-9]{40}-[a-f0-9]{16}$").test(value["expected_active_release_id"]) && "expected_retained_receipt_sha256" in value && typeof value["expected_retained_receipt_sha256"] === "string" && new RegExp("^[a-f0-9]{64}$").test(value["expected_retained_receipt_sha256"]) && "expected_retained_release_id" in value && typeof value["expected_retained_release_id"] === "string" && new RegExp("^[a-f0-9]{40}-[a-f0-9]{16}$").test(value["expected_retained_release_id"]) && "operation" in value && typeof value["operation"] === "string" && ["replacement","restore"].includes(value["operation"]) && Object.keys(value).every((key) => ["confirmation_token","expected_active_receipt_sha256","expected_active_release_id","expected_retained_receipt_sha256","expected_retained_release_id","operation"].includes(key));
}

function isReleaseChangeDryRun(value: unknown): value is ReleaseChangeDryRun {
  return isRecord(value) && "all_match" in value && typeof value["all_match"] === "boolean" && (!("confirmation_expires_at" in value) || isDateTime(value["confirmation_expires_at"])) && (!("confirmation_token" in value) || typeof value["confirmation_token"] === "string" && Array.from(value["confirmation_token"]).length >= 32 && Array.from(value["confirmation_token"]).length <= 4096) && (!("current_active_receipt_sha256" in value) || typeof value["current_active_receipt_sha256"] === "string" && new RegExp("^[a-f0-9]{64}$").test(value["current_active_receipt_sha256"])) && (!("current_active_release_id" in value) || typeof value["current_active_release_id"] === "string" && new RegExp("^[a-f0-9]{40}-[a-f0-9]{16}$").test(value["current_active_release_id"])) && "expected_active_receipt_sha256" in value && typeof value["expected_active_receipt_sha256"] === "string" && new RegExp("^[a-f0-9]{64}$").test(value["expected_active_receipt_sha256"]) && "expected_active_release_id" in value && typeof value["expected_active_release_id"] === "string" && new RegExp("^[a-f0-9]{40}-[a-f0-9]{16}$").test(value["expected_active_release_id"]) && "expected_retained_receipt_sha256" in value && typeof value["expected_retained_receipt_sha256"] === "string" && new RegExp("^[a-f0-9]{64}$").test(value["expected_retained_receipt_sha256"]) && "expected_retained_release_id" in value && typeof value["expected_retained_release_id"] === "string" && new RegExp("^[a-f0-9]{40}-[a-f0-9]{16}$").test(value["expected_retained_release_id"]) && "operation" in value && typeof value["operation"] === "string" && ["replacement","restore"].includes(value["operation"]) && "ready" in value && typeof value["ready"] === "boolean" && "retained_release_present" in value && typeof value["retained_release_present"] === "boolean" && Object.keys(value).every((key) => ["all_match","confirmation_expires_at","confirmation_token","current_active_receipt_sha256","current_active_release_id","expected_active_receipt_sha256","expected_active_release_id","expected_retained_receipt_sha256","expected_retained_release_id","operation","ready","retained_release_present"].includes(key));
}

function isReleaseChangeRequestInput(value: unknown): value is ReleaseChangeRequestInput {
  return isRecord(value) && "expected_active_receipt_sha256" in value && typeof value["expected_active_receipt_sha256"] === "string" && new RegExp("^[a-f0-9]{64}$").test(value["expected_active_receipt_sha256"]) && "expected_active_release_id" in value && typeof value["expected_active_release_id"] === "string" && new RegExp("^[a-f0-9]{40}-[a-f0-9]{16}$").test(value["expected_active_release_id"]) && "expected_retained_receipt_sha256" in value && typeof value["expected_retained_receipt_sha256"] === "string" && new RegExp("^[a-f0-9]{64}$").test(value["expected_retained_receipt_sha256"]) && "expected_retained_release_id" in value && typeof value["expected_retained_release_id"] === "string" && new RegExp("^[a-f0-9]{40}-[a-f0-9]{16}$").test(value["expected_retained_release_id"]) && "operation" in value && typeof value["operation"] === "string" && ["replacement","restore"].includes(value["operation"]) && Object.keys(value).every((key) => ["expected_active_receipt_sha256","expected_active_release_id","expected_retained_receipt_sha256","expected_retained_release_id","operation"].includes(key));
}

function isReleaseChangeRequestStatus(value: unknown): value is ReleaseChangeRequestStatus {
  return isRecord(value) && (!("claimed_at" in value) || isDateTime(value["claimed_at"])) && (!("completed_at" in value) || isDateTime(value["completed_at"])) && (!("completion_reason" in value) || typeof value["completion_reason"] === "string" && Array.from(value["completion_reason"]).length <= 500) && (!("completion_result" in value) || typeof value["completion_result"] === "string" && ["succeeded","failed","conflict","needs_reconcile"].includes(value["completion_result"])) && (!("created_at" in value) || isDateTime(value["created_at"])) && (!("expected_active_receipt_sha256" in value) || typeof value["expected_active_receipt_sha256"] === "string" && new RegExp("^[a-f0-9]{64}$").test(value["expected_active_receipt_sha256"])) && (!("expected_active_release_id" in value) || typeof value["expected_active_release_id"] === "string" && new RegExp("^[a-f0-9]{40}-[a-f0-9]{16}$").test(value["expected_active_release_id"])) && (!("expected_retained_receipt_sha256" in value) || typeof value["expected_retained_receipt_sha256"] === "string" && new RegExp("^[a-f0-9]{64}$").test(value["expected_retained_receipt_sha256"])) && (!("expected_retained_release_id" in value) || typeof value["expected_retained_release_id"] === "string" && new RegExp("^[a-f0-9]{40}-[a-f0-9]{16}$").test(value["expected_retained_release_id"])) && (!("expires_at" in value) || isDateTime(value["expires_at"])) && (!("operation" in value) || typeof value["operation"] === "string" && ["replacement","restore"].includes(value["operation"])) && (!("request_id" in value) || isUUID(value["request_id"])) && "status" in value && typeof value["status"] === "string" && ["pending","claimed","confirmed","conflict","expired","failed","unknown"].includes(value["status"]) && Object.keys(value).every((key) => ["claimed_at","completed_at","completion_reason","completion_result","created_at","expected_active_receipt_sha256","expected_active_release_id","expected_retained_receipt_sha256","expected_retained_release_id","expires_at","operation","request_id","status"].includes(key));
}

function isRetryCoverTaskRequest(value: unknown): value is RetryCoverTaskRequest {
  return isRecord(value) && "expected_version" in value && typeof value["expected_version"] === "number" && Number.isSafeInteger(value["expected_version"]) && value["expected_version"] >= 1 && "reason" in value && typeof value["reason"] === "string" && Array.from(value["reason"]).length >= 1 && Array.from(value["reason"]).length <= 500 && Object.keys(value).every((key) => ["expected_version","reason"].includes(key));
}

function isReviewPayload(value: unknown): value is ReviewPayload {
  return isRecord(value) && (!("reviewReason" in value) || typeof value["reviewReason"] === "string" && Array.from(value["reviewReason"]).length <= 1000) && Object.keys(value).every((key) => ["reviewReason"].includes(key));
}

function isRevokePlatformSessionRequest(value: unknown): value is RevokePlatformSessionRequest {
  return isRecord(value) && "expected_active" in value && value["expected_active"] === true && Object.keys(value).every((key) => ["expected_active"].includes(key));
}

function isSubmissionReviewCommand(value: unknown): value is SubmissionReviewCommand {
  return isRecord(value) && "expected_version" in value && isDateTime(value["expected_version"]) && "kind" in value && typeof value["kind"] === "string" && ["submission_approve","submission_reject"].includes(value["kind"]) && "payload" in value && isReviewPayload(value["payload"]) && "resource_id" in value && isUUID(value["resource_id"]) && Object.keys(value).every((key) => ["expected_version","kind","payload","resource_id"].includes(key));
}

function isSuccessEnvelope(value: unknown): value is SuccessEnvelope {
  return isRecord(value) && "data" in value && true && "request_id" in value && typeof value["request_id"] === "string" && Array.from(value["request_id"]).length <= 100 && new RegExp("^req_[A-Za-z0-9_-]+$").test(value["request_id"]);
}

function isUpdateConsoleLibraryContributionSeasonRequest(value: unknown): value is UpdateConsoleLibraryContributionSeasonRequest {
  return isRecord(value) && (!("claim_guidance" in value) || typeof value["claim_guidance"] === "string" && Array.from(value["claim_guidance"]).length <= 1000) && (!("ends_at" in value) || isDateTime(value["ends_at"])) && (!("name" in value) || typeof value["name"] === "string" && Array.from(value["name"]).length >= 1 && Array.from(value["name"]).length <= 120) && (!("prize_summary" in value) || typeof value["prize_summary"] === "string" && Array.from(value["prize_summary"]).length <= 1000) && (!("starts_at" in value) || isDateTime(value["starts_at"])) && (!("status" in value) || isConsoleLibraryContributionSeasonStatus(value["status"])) && "version" in value && typeof value["version"] === "number" && Number.isSafeInteger(value["version"]) && value["version"] >= 1 && Object.keys(value).every((key) => ["claim_guidance","ends_at","name","prize_summary","starts_at","status","version"].includes(key));
}

function isUpdatePlatformAccessRequest(value: unknown): value is UpdatePlatformAccessRequest {
  return isRecord(value) && "expected_revision" in value && typeof value["expected_revision"] === "number" && Number.isSafeInteger(value["expected_revision"]) && value["expected_revision"] >= 1 && "grants" in value && Array.isArray(value["grants"]) && value["grants"].length <= 50 && value["grants"].every((item) => isPlatformAccessGrantInput(item)) && "status" in value && typeof value["status"] === "string" && ["active","suspended","deleted"].includes(value["status"]) && Object.keys(value).every((key) => ["expected_revision","grants","status"].includes(key));
}

export type ConsoleSessionResult =
  | { state: "authenticated"; session: ConsoleSession }
  | { state: "signed_out" | "denied" | "unavailable" };

export async function fetchConsoleSession(): Promise<ConsoleSessionResult> {
  try {
    const response = await consoleRequest("/api/v1/session", { credentials: "same-origin", headers: { Accept: "application/json" } });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (!response.ok) return { state: "unavailable" };
    const envelope: unknown = await readConsoleJSON(response);
    if (!isSuccessEnvelope(envelope) || !isConsoleSession(envelope.data)) return { state: "unavailable" };
    return { state: "authenticated", session: envelope.data };
  } catch {
    return { state: "unavailable" };
  }
}

export type ConsoleOverviewResult =
  | { state: "authenticated"; overview: ConsoleOverview }
  | { state: "signed_out" | "denied" | "unavailable" };

export async function fetchConsoleOverview(options: { signal?: AbortSignal } = {}): Promise<ConsoleOverviewResult> {
  try {
    const response = await consoleRequest("/api/v1/overview", { signal: options.signal, credentials: "same-origin", headers: { Accept: "application/json" } });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (!response.ok) return { state: "unavailable" };
    const envelope: unknown = await readConsoleJSON(response);
    if (!isSuccessEnvelope(envelope) || !isConsoleOverview(envelope.data)) return { state: "unavailable" };
    return { state: "authenticated", overview: envelope.data };
  } catch {
    return { state: "unavailable" };
  }
}

export type PlatformOperationsResult =
  | { state: "authenticated"; operations: PlatformOperationsSnapshot }
  | { state: "signed_out" | "denied" | "invalid" | "rate_limited" | "unavailable" };

export interface PlatformOperationsPageRequest {
  accounts_page: number;
  sessions_page: number;
  inbox_page: number;
  audit_page: number;
  snapshot_at?: string;
  accounts_cursor?: string;
  sessions_cursor?: string;
  inbox_cursor?: string;
  audit_cursor?: string;
}

export async function fetchPlatformOperations(pages: PlatformOperationsPageRequest = { accounts_page: 1, sessions_page: 1, inbox_page: 1, audit_page: 1 }, options: { signal?: AbortSignal } = {}): Promise<PlatformOperationsResult> {
  try {
    const query = new URLSearchParams(Object.entries(pages).filter((entry): entry is [string, string | number] => entry[1] !== undefined).map(([key, value]) => [key, String(value)]));
    const response = await consoleRequest("/api/v1/operations?" + query.toString(), { signal: options.signal, credentials: "same-origin", headers: { Accept: "application/json" } });
    if (response.status === 400) return { state: "invalid" };
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (response.status === 429) return { state: "rate_limited" };
    if (!response.ok) return { state: "unavailable" };
    const envelope: unknown = await readConsoleJSON(response);
    if (!isSuccessEnvelope(envelope) || !isPlatformOperationsSnapshot(envelope.data)) return { state: "unavailable" };
    return { state: "authenticated", operations: envelope.data };
  } catch {
    return { state: "unavailable" };
  }
}

export type PlatformOperationAccountSearchResult =
  | { state: "authenticated"; page: PlatformOperationsAccountPage }
  | { state: "signed_out" | "denied" | "invalid" | "rate_limited" | "unavailable" };

export async function searchPlatformOperationAccounts(input: PlatformOperationsAccountSearchRequest): Promise<PlatformOperationAccountSearchResult> {
  try {
    const response = await consoleRequest("/api/v1/operations/accounts/search", { method: "POST", credentials: "same-origin", headers: { Accept: "application/json", "Content-Type": "application/json" }, body: JSON.stringify(input) });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (response.status === 400) return { state: "invalid" };
    if (response.status === 429) return { state: "rate_limited" };
    if (!response.ok) return { state: "unavailable" };
    const envelope: unknown = await readConsoleJSON(response);
    if (!isSuccessEnvelope(envelope) || !isPlatformOperationsAccountPage(envelope.data)) return { state: "unavailable" };
    return { state: "authenticated", page: envelope.data };
  } catch {
    return { state: "unavailable" };
  }
}

export type PlatformOperationWriteResult =
  | { state: "succeeded" | "unknown"; result: PlatformOperationResult }
  | { state: "signed_out" | "denied" | "conflict" | "invalid" | "not_found" | "unavailable" };

async function writePlatformOperation(path: string, operation: "session_revoke" | "access_update" | "worker_control", body: unknown, idempotencyKey: string): Promise<PlatformOperationWriteResult> {
  try {
    const response = await consoleRequest(path, { method: "POST", credentials: "same-origin", headers: { Accept: "application/json", "Content-Type": "application/json", "Idempotency-Key": idempotencyKey }, body: JSON.stringify(body) });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (response.status === 404) return { state: "not_found" };
    if (response.status === 409) return { state: "conflict" };
    if (response.status === 400) return { state: "invalid" };
    if (!response.ok) return { state: "unknown" as const, result: { operation, status: "unknown" } };
    const envelope: unknown = await readConsoleJSON(response);
    if (!isSuccessEnvelope(envelope) || !isPlatformOperationResult(envelope.data)) return { state: "unknown" as const, result: { operation, status: "unknown" } };
    return { state: envelope.data.status, result: envelope.data };
  } catch {
    return { state: "unknown" as const, result: { operation, status: "unknown" } };
  }
}

export function revokePlatformSession(sessionID: string, idempotencyKey: string): Promise<PlatformOperationWriteResult> {
  return writePlatformOperation("/api/v1/operations/sessions/{session_id}/revocations".replace("{session_id}", encodeURIComponent(sessionID)), "session_revoke", { expected_active: true }, idempotencyKey);
}

export function updatePlatformAccess(userID: string, input: UpdatePlatformAccessRequest, idempotencyKey: string): Promise<PlatformOperationWriteResult> {
  return writePlatformOperation("/api/v1/operations/users/{user_id}/access-updates".replace("{user_id}", encodeURIComponent(userID)), "access_update", input, idempotencyKey);
}

export function controlPlatformWorker(workerID: string, input: ControlPlatformWorkerRequest, idempotencyKey: string): Promise<PlatformOperationWriteResult> {
  return writePlatformOperation("/api/v1/operations/workers/{worker_id}/controls".replace("{worker_id}", encodeURIComponent(workerID)), "worker_control", input, idempotencyKey);
}

export async function resolvePlatformOperation(operation: "session_revoke" | "access_update" | "worker_control", idempotencyKey: string): Promise<PlatformOperationWriteResult> {
  try {
    const path = "/api/v1/operations/results/{operation}".replace("{operation}", operation);
    const response = await consoleRequest(path, { credentials: "same-origin", headers: { Accept: "application/json", "Idempotency-Key": idempotencyKey } });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (response.status === 400) return { state: "invalid" };
    if (!response.ok) return { state: "unavailable" };
    const envelope: unknown = await readConsoleJSON(response);
    if (!isSuccessEnvelope(envelope) || !isPlatformOperationResult(envelope.data)) return { state: "unavailable" };
    return { state: envelope.data.status, result: envelope.data };
  } catch {
    return { state: "unavailable" };
  }
}

export type AccountLookupResult =
  | { state: "authenticated"; account: ConsoleLookedUpAccount | null }
  | { state: "signed_out" | "denied" | "invalid" | "unavailable" };

export async function lookupConsoleAccount(email: string): Promise<AccountLookupResult> {
  try {
    const response = await consoleRequest("/api/v1/operations/account-lookups", { method: "POST", credentials: "same-origin", headers: { Accept: "application/json", "Content-Type": "application/json" }, body: JSON.stringify({ email }) });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (response.status === 400) return { state: "invalid" };
    if (!response.ok) return { state: "unavailable" };
    const envelope: unknown = await readConsoleJSON(response);
    if (!isSuccessEnvelope(envelope) || !isConsoleAccountLookupResult(envelope.data)) return { state: "unavailable" };
    return { state: "authenticated", account: envelope.data.account };
  } catch { return { state: "unavailable" }; }
}

export type NoticeSnapshotResult =
  | { state: "authenticated"; snapshot: NoticeSnapshot }
  | { state: "signed_out" | "denied" | "not_configured" | "unavailable" };

export async function fetchNoticeSnapshot(options: { signal?: AbortSignal } = {}): Promise<NoticeSnapshotResult> {
  try {
    const response = await consoleRequest("/api/v1/notices", { signal: options.signal, credentials: "same-origin", headers: { Accept: "application/json" } });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (response.status === 503) {
      const failure: unknown = await readConsoleJSON(response);
      return isErrorEnvelope(failure) && failure.error.code === "NOTICE_NOT_CONFIGURED" ? { state: "not_configured" } : { state: "unavailable" };
    }
    if (!response.ok) return { state: "unavailable" };
    const envelope: unknown = await readConsoleJSON(response);
    if (!isSuccessEnvelope(envelope) || !isNoticeSnapshot(envelope.data)) return { state: "unavailable" };
    return { state: "authenticated", snapshot: envelope.data };
  } catch { return { state: "unavailable" }; }
}

export type NoticeWriteResult = { state: "succeeded"; result: Record<string, unknown> } | { state: "signed_out" | "denied" | "conflict" | "invalid" | "not_found" | "unknown" | "unavailable" };

async function writeNotice(path: string, input: unknown, idempotencyKey: string): Promise<NoticeWriteResult> {
  try {
    const response = await consoleRequest(path, { method: "POST", credentials: "same-origin", headers: { Accept: "application/json", "Content-Type": "application/json", "Idempotency-Key": idempotencyKey }, body: JSON.stringify(input) });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (response.status === 404) return { state: "not_found" };
    if (response.status === 409) return { state: "conflict" };
    if (response.status === 400) return { state: "invalid" };
    if (!response.ok) return { state: "unknown" };
    const envelope: unknown = await readConsoleJSON(response);
    if (!isSuccessEnvelope(envelope) || !isRecord(envelope.data)) return { state: "unknown" };
    return { state: "succeeded", result: envelope.data };
  } catch { return { state: "unknown" }; }
}

export function createNoticeSource(input: CreateNoticeSourceRequest, idempotencyKey: string): Promise<NoticeWriteResult> { return writeNotice("/api/v1/notices/sources", input, idempotencyKey); }
export function createNoticeVersion(sourceID: string, input: CreateNoticeVersionRequest, idempotencyKey: string): Promise<NoticeWriteResult> { return writeNotice("/api/v1/notices/sources/{source_id}/versions".replace("{source_id}", encodeURIComponent(sourceID)), input, idempotencyKey); }
export function reviewNoticeVersion(versionID: string, input: NoticeReviewRequest, idempotencyKey: string): Promise<NoticeWriteResult> { return writeNotice("/api/v1/notices/versions/{version_id}/reviews".replace("{version_id}", encodeURIComponent(versionID)), input, idempotencyKey); }
export function distributeNoticeVersion(versionID: string, input: NoticeDistributionRequest, idempotencyKey: string): Promise<NoticeWriteResult> { return writeNotice("/api/v1/notices/versions/{version_id}/distributions".replace("{version_id}", encodeURIComponent(versionID)), input, idempotencyKey); }

export async function resolveNoticeOperation(operation: "source_create" | "version_create" | "review" | "distribution", idempotencyKey: string): Promise<NoticeWriteResult> {
  try {
    const response = await consoleRequest("/api/v1/notices/operations/{operation}".replace("{operation}", operation), { credentials: "same-origin", headers: { Accept: "application/json", "Idempotency-Key": idempotencyKey } });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (response.status === 409) return { state: "conflict" };
    if (!response.ok) return { state: "unavailable" };
    const envelope: unknown = await readConsoleJSON(response);
    if (!isSuccessEnvelope(envelope) || !isRecord(envelope.data)) return { state: "unavailable" };
    return envelope.data.status === "unknown" ? { state: "unknown" } : { state: "succeeded", result: envelope.data };
  } catch { return { state: "unavailable" }; }
}

export type LibraryReadinessResult = { state: "authenticated"; readiness: LibraryReadiness } | { state: "signed_out" | "denied" | "unavailable" };

export async function fetchLibraryReadiness(options: { signal?: AbortSignal } = {}): Promise<LibraryReadinessResult> {
  try {
    const response = await consoleRequest("/api/v1/library/readiness", { signal: options.signal, credentials: "same-origin", headers: { Accept: "application/json" } });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (!response.ok) return { state: "unavailable" };
    const envelope: unknown = await readConsoleJSON(response);
    if (!isSuccessEnvelope(envelope) || !isLibraryReadiness(envelope.data)) return { state: "unavailable" };
    return { state: "authenticated", readiness: envelope.data };
  } catch { return { state: "unavailable" }; }
}

export type LibraryWorkspaceResult = { state: "authenticated"; workspace: LibraryWorkspace } | { state: "signed_out" | "denied" | "unavailable" };

export async function fetchLibraryWorkspace(): Promise<LibraryWorkspaceResult> {
  try {
    const response = await consoleRequest("/api/v1/library", { credentials: "same-origin", headers: { Accept: "application/json" } });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (!response.ok) return { state: "unavailable" };
    const envelope: unknown = await readConsoleJSON(response);
    if (!isSuccessEnvelope(envelope) || !isLibraryWorkspace(envelope.data)) return { state: "unavailable" };
    return { state: "authenticated", workspace: envelope.data };
  } catch { return { state: "unavailable" }; }
}

export type LibraryWriteResult = { state: "succeeded" | "unknown"; result?: LibraryOperationResult } | { state: "signed_out" | "denied" | "conflict" | "invalid" | "unavailable" };

export async function executeLibraryCommand(input: LibraryCommand, idempotencyKey: string): Promise<LibraryWriteResult> {
  try {
    const response = await consoleRequest("/api/v1/library/commands", { method: "POST", credentials: "same-origin", headers: { Accept: "application/json", "Content-Type": "application/json", "Idempotency-Key": idempotencyKey }, body: JSON.stringify(input) });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (response.status === 409) return { state: "conflict" };
    if (response.status === 400) return { state: "invalid" };
    if (!response.ok) return { state: "unknown" };
    const envelope: unknown = await readConsoleJSON(response);
    if (!isSuccessEnvelope(envelope) || !isLibraryOperationResult(envelope.data)) return { state: "unknown" };
    return { state: envelope.data.state, result: envelope.data };
  } catch { return { state: "unknown" }; }
}

export async function resolveLibraryOperation(operation: LibraryCommandKind, idempotencyKey: string): Promise<LibraryWriteResult> {
  try {
    const response = await consoleRequest("/api/v1/library/operations/{operation}".replace("{operation}", operation), { credentials: "same-origin", headers: { Accept: "application/json", "Idempotency-Key": idempotencyKey } });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (response.status === 409) return { state: "conflict" };
    if (!response.ok) return { state: "unavailable" };
    const envelope: unknown = await readConsoleJSON(response);
    if (!isSuccessEnvelope(envelope) || !isLibraryOperationResult(envelope.data)) return { state: "unavailable" };
    return { state: envelope.data.state, result: envelope.data };
  } catch { return { state: "unavailable" }; }
}

export type ConsoleMaterialPageResult =
  | { state: "authenticated"; page: ConsoleMaterialPage }
  | { state: "signed_out" | "denied" | "invalid" | "conflict" | "unavailable"; code?: string };

export interface ConsoleMaterialsPageRequest {
  limit?: number;
  cursor?: string;
  signal?: AbortSignal;
}

function readSafeErrorCode(payload: unknown): string | undefined {
  if (!isRecord(payload) || !isRecord(payload["error"])) return undefined;
  const code = payload["error"]["code"];
  return typeof code === "string" && /^[A-Z0-9_]{1,64}$/.test(code) ? code : undefined;
}

export async function fetchConsoleMaterials(options: ConsoleMaterialsPageRequest = {}): Promise<ConsoleMaterialPageResult> {
  const query = new URLSearchParams();
  if (options.limit !== undefined) {
    if (!Number.isSafeInteger(options.limit) || options.limit < 1 || options.limit > 50) return { state: "invalid" };
    query.set("limit", String(options.limit));
  }
  if (options.cursor !== undefined) {
    const cursorLength = Array.from(options.cursor).length;
    if (cursorLength < 1 || cursorLength > 512) return { state: "invalid" };
    query.set("cursor", options.cursor);
  }
  const suffix = query.size > 0 ? "?" + query.toString() : "";
  try {
    const response = await consoleRequest("/api/v1/library/materials" + suffix, { signal: options.signal, credentials: "same-origin", cache: "no-store", headers: { Accept: "application/json" } });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (response.status === 400) return { state: "invalid" };
    if (response.status === 409) {
      let code: string | undefined;
      try {
        code = readSafeErrorCode(await readConsoleJSON(response));
      } catch {
        code = undefined;
      }
      return { state: "conflict", code };
    }
    if (!response.ok) return { state: "unavailable" };
    const envelope: unknown = await readConsoleJSON(response);
    if (!isSuccessEnvelope(envelope) || !isConsoleMaterialPage(envelope.data)) return { state: "unavailable" };
    return { state: "authenticated", page: envelope.data };
  } catch { return { state: "unavailable" }; }
}

export type ConsoleMaterialAccessStatusResult =
  | { state: "authenticated"; material: ConsoleMaterialProjection }
  | { state: "signed_out" | "denied" | "invalid" | "not_found" | "unavailable" };

export async function fetchConsoleMaterialAccessStatus(materialID: string, options: { signal?: AbortSignal } = {}): Promise<ConsoleMaterialAccessStatusResult> {
  if (!isUUID(materialID)) return { state: "invalid" };
  try {
    const response = await consoleRequest("/api/v1/library/materials/{material_id}/access-status".replace("{material_id}", encodeURIComponent(materialID)), { signal: options.signal, credentials: "same-origin", cache: "no-store", headers: { Accept: "application/json" } });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (response.status === 400) return { state: "invalid" };
    if (response.status === 404) return { state: "not_found" };
    if (!response.ok) return { state: "unavailable" };
    const envelope: unknown = await readConsoleJSON(response);
    if (!isSuccessEnvelope(envelope) || !isConsoleMaterialProjection(envelope.data)) return { state: "unavailable" };
    return { state: "authenticated", material: envelope.data };
  } catch { return { state: "unavailable" }; }
}

export type ConsoleMaterialChangeDryRunResult =
  | { state: "authenticated"; dryRun: MaterialChangeDryRun }
  | { state: "signed_out" | "denied" | "invalid" | "unavailable"; code?: string };

export async function dryRunConsoleLibraryMaterialChangeRequest(
  input: MaterialChangeRequestInput,
  options: { signal?: AbortSignal } = {},
): Promise<ConsoleMaterialChangeDryRunResult> {
  try {
    const response = await consoleRequest("/api/v1/library/material-change-requests/dry-run", {
      method: "POST",
      credentials: "same-origin",
      signal: options.signal,
      headers: { Accept: "application/json", "Content-Type": "application/json" },
      body: JSON.stringify(input),
    });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (response.status === 400) return { state: "invalid", code: readSafeErrorCode(await readConsoleJSON(response)) };
    if (!response.ok) return { state: "unavailable" };
    const envelope: unknown = await readConsoleJSON(response);
    if (!isSuccessEnvelope(envelope) || !isMaterialChangeDryRun(envelope.data)) return { state: "unavailable" };
    return { state: "authenticated", dryRun: envelope.data };
  } catch { return { state: "unavailable" }; }
}

export type ConsoleMaterialChangeConfirmResult =
  | { state: "authenticated"; request: MaterialChangeRequestStatus }
  | { state: "signed_out" | "denied" | "invalid" | "conflict" | "expired" | "rejected" | "error"; request?: MaterialChangeRequestStatus; code?: string };

function materialChangeConfirmState(request: MaterialChangeRequestStatus): ConsoleMaterialChangeConfirmResult["state"] {
  switch (request.status) {
    case "pending":
    case "confirmed":
      return "authenticated";
    case "expired":
      return "expired";
    case "rejected":
      return "rejected";
    case "conflict":
      return "conflict";
    default:
      return "error";
  }
}

export async function confirmConsoleLibraryMaterialChangeRequest(input: MaterialChangeConfirmRequest, idempotencyKey: string): Promise<ConsoleMaterialChangeConfirmResult> {
  try {
    const response = await consoleRequest("/api/v1/library/material-change-requests", {
      method: "POST",
      credentials: "same-origin",
      headers: { Accept: "application/json", "Content-Type": "application/json", "Idempotency-Key": idempotencyKey },
      body: JSON.stringify(input),
    });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (response.status === 400) return { state: "invalid", code: readSafeErrorCode(await readConsoleJSON(response)) };
    const envelope: unknown = await readConsoleJSON(response);
    if (isSuccessEnvelope(envelope) && isMaterialChangeRequestStatus(envelope.data)) {
      const request = envelope.data;
      const state = materialChangeConfirmState(request);
      return state === "authenticated" ? { state, request } : { state, request };
    }
    if (response.status === 409) return { state: "conflict", code: readSafeErrorCode(envelope) };
    if (!response.ok) return { state: "error", code: readSafeErrorCode(envelope) };
    return { state: "error" };
  } catch { return { state: "error" }; }
}

export type ConsoleMaterialChangeStatusResult =
  | { state: "authenticated"; request: MaterialChangeRequestStatus }
  | { state: "signed_out" | "denied" | "error" };

export async function fetchConsoleLibraryMaterialChangeRequest(requestID: string, options: { signal?: AbortSignal } = {}): Promise<ConsoleMaterialChangeStatusResult> {
  if (!isUUID(requestID)) return { state: "error" };
  try {
    const response = await consoleRequest("/api/v1/library/material-change-requests/{request_id}".replace("{request_id}", encodeURIComponent(requestID)), {
      credentials: "same-origin",
      signal: options.signal,
      headers: { Accept: "application/json" },
    });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (!response.ok) return { state: "error" };
    const envelope: unknown = await readConsoleJSON(response);
    if (!isSuccessEnvelope(envelope) || !isMaterialChangeRequestStatus(envelope.data)) return { state: "error" };
    return { state: "authenticated", request: envelope.data };
  } catch { return { state: "error" }; }
}

export type ConsoleLibraryAuditPageResult =
  | { state: "authenticated"; page: ConsoleLibraryAuditPage }
  | { state: "signed_out" | "denied" | "invalid" | "conflict" | "unavailable"; code?: string };

export interface ConsoleLibraryAuditPageRequest {
  limit?: number;
  cursor?: string;
  signal?: AbortSignal;
}

export async function fetchConsoleLibraryAudit(options: ConsoleLibraryAuditPageRequest = {}): Promise<ConsoleLibraryAuditPageResult> {
  const query = new URLSearchParams();
  if (options.limit !== undefined) {
    if (!Number.isSafeInteger(options.limit) || options.limit < 1 || options.limit > 50) return { state: "invalid" };
    query.set("limit", String(options.limit));
  }
  if (options.cursor !== undefined) {
    const cursorLength = Array.from(options.cursor).length;
    if (cursorLength < 1 || cursorLength > 512) return { state: "invalid" };
    query.set("cursor", options.cursor);
  }
  const suffix = query.size > 0 ? "?" + query.toString() : "";
  try {
    const response = await consoleRequest("/api/v1/library/audit" + suffix, { signal: options.signal, credentials: "same-origin", cache: "no-store", headers: { Accept: "application/json" } });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (response.status === 400) return { state: "invalid" };
    if (response.status === 409) {
      let code: string | undefined;
      try {
        code = readSafeErrorCode(await readConsoleJSON(response));
      } catch {
        code = undefined;
      }
      return { state: "conflict", code };
    }
    if (!response.ok) return { state: "unavailable" };
    const envelope: unknown = await readConsoleJSON(response);
    if (!isSuccessEnvelope(envelope) || !isConsoleLibraryAuditPage(envelope.data)) return { state: "unavailable" };
    return { state: "authenticated", page: envelope.data };
  } catch { return { state: "unavailable" }; }
}

export type FoodFactsResult = { state: "authenticated"; facts: FoodFacts } | { state: "signed_out" | "denied" | "unavailable" };
export type AccountTicketFactsResult = { state: "authenticated"; facts: ConsoleAccountTicketFacts } | { state: "signed_out" | "denied" | "unavailable" };

function factWindowMatches(window: FoodFactWindow, count: number, status: "pending" | "open"): boolean {
  return window.filter === status && window.returned === window.items.length && window.returned === Math.min(count, 200) && window.has_more === (count > window.returned) && window.items.every(item => item.status === status) && new Set(window.items.map(item => item.id)).size === window.returned;
}

export async function fetchFoodFacts(options: { signal?: AbortSignal } = {}): Promise<FoodFactsResult> {
  try {
    const response = await consoleRequest("/api/v1/food/facts", { credentials: "same-origin", signal: options.signal, headers: { Accept: "application/json" } });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (!response.ok) return { state: "unavailable" };
    const envelope: unknown = await readConsoleJSON(response);
    if (!isSuccessEnvelope(envelope) || !isFoodFacts(envelope.data)) return { state: "unavailable" };
    const facts = envelope.data;
    if (!factWindowMatches(facts.windows.submissions, facts.counts.pending_submissions, "pending") || !factWindowMatches(facts.windows.anomalies, facts.counts.open_anomalies, "open") || !factWindowMatches(facts.windows.tier_adjustments, facts.counts.pending_tier_adjustments, "pending")) return { state: "unavailable" };
    return { state: "authenticated", facts };
  } catch { return { state: "unavailable" }; }
}

export async function fetchAccountTicketFacts(status: ConsoleTicketFactsFilter = "unresolved", options: { signal?: AbortSignal } = {}): Promise<AccountTicketFactsResult> {
  if (!["unresolved", "all", "open", "in_progress", "resolved"].includes(status)) return { state: "unavailable" };
  try {
    const response = await consoleRequest("/api/v1/account/tickets/facts" + "?status=" + encodeURIComponent(status), { credentials: "same-origin", signal: options.signal, headers: { Accept: "application/json" } });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (!response.ok) return { state: "unavailable" };
    const envelope: unknown = await readConsoleJSON(response);
    if (!isSuccessEnvelope(envelope) || !isConsoleAccountTicketFacts(envelope.data)) return { state: "unavailable" };
    const facts = envelope.data, counts = facts.counts, window = facts.window;
    const total = status === "all" ? counts.unresolved + counts.resolved : counts[status];
    if (!Number.isSafeInteger(counts.unresolved + counts.resolved) || counts.unresolved !== counts.open + counts.in_progress || window.filter !== status || window.matched_total !== total || window.returned !== window.items.length || window.returned !== Math.min(total, 100) || window.has_more !== (total > window.returned) || new Set(window.items.map(item => item.id)).size !== window.returned || !window.items.every(item => item.reference === "HKT-" + item.id.toLowerCase() && (status === "all" || (status === "unresolved" ? item.status !== "resolved" : item.status === status)))) return { state: "unavailable" };
    return { state: "authenticated", facts };
  } catch { return { state: "unavailable" }; }
}

export type FoodWorkspaceResult = { state: "authenticated"; workspace: FoodWorkspace } | { state: "signed_out" | "denied" | "unavailable" };

export async function fetchFoodWorkspace(campus?: FoodCampus): Promise<FoodWorkspaceResult> {
  try {
    const route = "/api/v1/food" + (campus ? "?campus=" + encodeURIComponent(campus) : "");
    const response = await consoleRequest(route, { credentials: "same-origin", headers: { Accept: "application/json" } });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (!response.ok) return { state: "unavailable" };
    const envelope: unknown = await readConsoleJSON(response);
    if (!isSuccessEnvelope(envelope) || !isFoodWorkspace(envelope.data)) return { state: "unavailable" };
    return { state: "authenticated", workspace: envelope.data };
  } catch { return { state: "unavailable" }; }
}

export type FoodWriteResult = { state: "succeeded" | "unknown"; result?: FoodOperationResult } | { state: "signed_out" | "denied" | "conflict" | "invalid" | "unavailable" };

export async function executeFoodCommand(input: FoodCommand, idempotencyKey: string): Promise<FoodWriteResult> {
  try {
    const response = await consoleRequest("/api/v1/food/commands", { method: "POST", credentials: "same-origin", headers: { Accept: "application/json", "Content-Type": "application/json", "Idempotency-Key": idempotencyKey }, body: JSON.stringify(input) });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (response.status === 409) return { state: "conflict" };
    if (response.status === 400) return { state: "invalid" };
    if (!response.ok) return { state: "unknown" };
    const envelope: unknown = await readConsoleJSON(response);
    if (!isSuccessEnvelope(envelope) || !isFoodOperationResult(envelope.data)) return { state: "unknown" };
    return { state: envelope.data.state, result: envelope.data };
  } catch { return { state: "unknown" }; }
}

export type FoodOperationLookupResult = FoodWriteResult | { state: "failed"; result: FoodFailedOperation };

export async function resolveFoodOperation(operation: FoodCommandKind, idempotencyKey: string): Promise<FoodOperationLookupResult> {
  try {
    const response = await consoleRequest("/api/v1/food/operations/{operation}/outcome".replace("{operation}", operation), { credentials: "same-origin", headers: { Accept: "application/json", "Idempotency-Key": idempotencyKey } });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (response.status === 409) return { state: "conflict" };
    if (!response.ok) return { state: "unavailable" };
    const envelope: unknown = await readConsoleJSON(response);
    if (!isSuccessEnvelope(envelope) || !isFoodOperationOutcome(envelope.data) || envelope.data.operation !== operation) return { state: "unavailable" };
    if (envelope.data.state === "failed") return { state: "failed", result: envelope.data };
    return { state: envelope.data.state, result: envelope.data };
  } catch { return { state: "unavailable" }; }
}

export type AccountMembershipReadResult =
  | { state: "authenticated"; membership: ConsoleAccountMembership }
  | { state: "signed_out" | "denied" | "not_found" | "invalid" | "unavailable" };

export type AccountMembershipPageResult =
  | { state: "authenticated"; page: ConsoleMembershipAccountPage }
  | { state: "signed_out" | "denied" | "invalid" | "unavailable" };

export async function searchAccountMemberships(input: ConsoleMembershipAccountSearchRequest): Promise<AccountMembershipPageResult> {
  try {
    const response = await consoleRequest("/api/v1/account/memberships/search", { method: "POST", credentials: "same-origin", headers: { Accept: "application/json", "Content-Type": "application/json" }, body: JSON.stringify(input) });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (response.status === 400) return { state: "invalid" };
    if (!response.ok) return { state: "unavailable" };
    const envelope: unknown = await readConsoleJSON(response);
    if (!isSuccessEnvelope(envelope) || !isConsoleMembershipAccountPage(envelope.data)) return { state: "unavailable" };
    return { state: "authenticated", page: envelope.data };
  } catch { return { state: "unavailable" }; }
}

export async function fetchAccountMembership(userID: string): Promise<AccountMembershipReadResult> {
  try {
    const response = await consoleRequest("/api/v1/account/memberships/{user_id}".replace("{user_id}", encodeURIComponent(userID)), { credentials: "same-origin", headers: { Accept: "application/json" } });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (response.status === 404) return { state: "not_found" };
    if (response.status === 400) return { state: "invalid" };
    if (!response.ok) return { state: "unavailable" };
    const envelope: unknown = await readConsoleJSON(response);
    if (!isSuccessEnvelope(envelope) || !isConsoleAccountMembershipEnvelope(envelope.data)) return { state: "unavailable" };
    return { state: "authenticated", membership: envelope.data.membership };
  } catch { return { state: "unavailable" }; }
}

export type AccountMembershipWriteResult =
  | { state: "succeeded"; membership: ConsoleAccountMembership }
  | { state: "signed_out" | "denied" | "not_found" | "conflict" | "invalid" | "unavailable" };

async function writeAccountMembership(path: string, input: ConsoleMembershipMutationRequest, idempotencyKey: string): Promise<AccountMembershipWriteResult> {
  try {
    const response = await consoleRequest(path, { method: "POST", credentials: "same-origin", headers: { Accept: "application/json", "Content-Type": "application/json", "Idempotency-Key": idempotencyKey }, body: JSON.stringify(input) });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (response.status === 404) return { state: "not_found" };
    if (response.status === 409) return { state: "conflict" };
    if (response.status === 400) return { state: "invalid" };
    if (!response.ok) return { state: "unavailable" };
    const envelope: unknown = await readConsoleJSON(response);
    if (!isSuccessEnvelope(envelope) || !isConsoleAccountMembershipEnvelope(envelope.data)) return { state: "unavailable" };
    return { state: "succeeded", membership: envelope.data.membership };
  } catch { return { state: "unavailable" }; }
}

export function grantAccountMembership(userID: string, input: ConsoleMembershipMutationRequest, idempotencyKey: string): Promise<AccountMembershipWriteResult> {
  return writeAccountMembership("/api/v1/account/memberships/{user_id}/grants".replace("{user_id}", encodeURIComponent(userID)), input, idempotencyKey);
}

export function revokeAccountMembership(userID: string, input: ConsoleMembershipMutationRequest, idempotencyKey: string): Promise<AccountMembershipWriteResult> {
  return writeAccountMembership("/api/v1/account/memberships/{user_id}/revocations".replace("{user_id}", encodeURIComponent(userID)), input, idempotencyKey);
}

export type AccountPointAdjustmentWriteResult =
  | { state: "succeeded"; result: ConsoleAccountPointAdjustmentResult }
  | { state: "signed_out" | "denied" | "conflict" | "invalid" | "unavailable" };

export async function adjustAccountPoints(input: ConsolePointAdjustmentRequest, idempotencyKey: string): Promise<AccountPointAdjustmentWriteResult> {
  try {
    const response = await consoleRequest("/api/v1/account/points/adjustments", { method: "POST", credentials: "same-origin", headers: { Accept: "application/json", "Content-Type": "application/json", "Idempotency-Key": idempotencyKey }, body: JSON.stringify(input) });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (response.status === 409) return { state: "conflict" };
    if (response.status === 400) return { state: "invalid" };
    if (!response.ok) return { state: "unavailable" };
    const envelope: unknown = await readConsoleJSON(response);
    if (!isSuccessEnvelope(envelope) || !isConsoleAccountPointAdjustmentResult(envelope.data)) return { state: "unavailable" };
    return { state: "succeeded", result: envelope.data };
  } catch { return { state: "unavailable" }; }
}

export type AccountOperationReadResult =
  | { state: "succeeded" | "unknown"; result: ConsoleAccountOperationResult }
  | { state: "signed_out" | "denied" | "invalid" | "unavailable" };

export async function resolveAccountOperation(operation: ConsoleAccountOperationKind, key: string): Promise<AccountOperationReadResult> {
  try {
    const path = "/api/v1/account/operations/{operation}/{idempotency_key}".replace("{operation}", encodeURIComponent(operation)).replace("{idempotency_key}", encodeURIComponent(key));
    const response = await consoleRequest(path, { credentials: "same-origin", headers: { Accept: "application/json" } });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (response.status === 400) return { state: "invalid" };
    if (!response.ok) return { state: "unavailable" };
    const envelope: unknown = await readConsoleJSON(response);
    if (!isSuccessEnvelope(envelope) || !isConsoleAccountOperationResult(envelope.data) || envelope.data.operation !== operation) return { state: "unavailable" };
    const result = envelope.data;
    if (result.status === "unknown") return result.result === undefined ? { state: "unknown", result } : { state: "unavailable" };
    const valid = operation === "point_adjustment" ? isConsoleAccountPointAdjustmentResult(result.result)
      : operation === "membership_grant" || operation === "membership_revoke" ? isConsoleAccountMembershipEnvelope(result.result)
      : isConsoleAccountTicketCommandResult(result.result);
    return valid ? { state: "succeeded", result } : { state: "unavailable" };
  } catch { return { state: "unavailable" }; }
}

export async function resolveAccountTicketOperation(operation: "ticket_reply" | "ticket_transition", key: string): Promise<AccountTicketWriteResult | { state: "unknown" }> {
  const result = await resolveAccountOperation(operation, key);
  if (result.state !== "succeeded") return { state: result.state };
  if (!isConsoleAccountTicketCommandResult(result.result.result)) return { state: "unavailable" };
  return { state: "succeeded", ticket: result.result.result.ticket };
}

export type AccountTicketQueueResult = { state: "authenticated"; queue: ConsoleAccountTicketQueue } | { state: "signed_out" | "denied" | "unavailable" };

export async function fetchAccountTicketQueue(): Promise<AccountTicketQueueResult> {
  try {
    const response = await consoleRequest("/api/v1/account/tickets", { credentials: "same-origin", headers: { Accept: "application/json" } });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (!response.ok) return { state: "unavailable" };
    const envelope: unknown = await readConsoleJSON(response);
    if (!isSuccessEnvelope(envelope) || !isConsoleAccountTicketQueue(envelope.data)) return { state: "unavailable" };
    return { state: "authenticated", queue: envelope.data };
  } catch { return { state: "unavailable" }; }
}

export type AccountTicketDetailResult = { state: "authenticated"; ticket: ConsoleAccountTicketDetail } | { state: "signed_out" | "denied" | "not_found" | "invalid" | "unavailable" };

export async function fetchAccountTicket(ticketID: string): Promise<AccountTicketDetailResult> {
  try {
    const response = await consoleRequest("/api/v1/account/tickets/{ticket_id}".replace("{ticket_id}", encodeURIComponent(ticketID)), { credentials: "same-origin", headers: { Accept: "application/json" } });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (response.status === 404) return { state: "not_found" };
    if (response.status === 400) return { state: "invalid" };
    if (!response.ok) return { state: "unavailable" };
    const envelope: unknown = await readConsoleJSON(response);
    if (!isSuccessEnvelope(envelope) || !isConsoleAccountTicketDetail(envelope.data)) return { state: "unavailable" };
    return { state: "authenticated", ticket: envelope.data };
  } catch { return { state: "unavailable" }; }
}

export type AccountTicketWriteResult = { state: "succeeded"; ticket: ConsoleAccountTicket } | { state: "signed_out" | "denied" | "not_found" | "conflict" | "invalid" | "unavailable" };

async function writeAccountTicket(path: string, input: ConsoleOperatorReplyRequest | ConsoleTicketTransitionRequest, idempotencyKey: string): Promise<AccountTicketWriteResult> {
  try {
    const response = await consoleRequest(path, { method: "POST", credentials: "same-origin", headers: { Accept: "application/json", "Content-Type": "application/json", "Idempotency-Key": idempotencyKey }, body: JSON.stringify(input) });
    if (response.status === 401) return { state: "signed_out" };
    if (response.status === 403) return { state: "denied" };
    if (response.status === 404) return { state: "not_found" };
    if (response.status === 409) return { state: "conflict" };
    if (response.status === 400) return { state: "invalid" };
    if (!response.ok) return { state: "unavailable" };
    const envelope: unknown = await readConsoleJSON(response);
    if (!isSuccessEnvelope(envelope) || !isConsoleAccountTicketCommandResult(envelope.data)) return { state: "unavailable" };
    return { state: "succeeded", ticket: envelope.data.ticket };
  } catch { return { state: "unavailable" }; }
}

export function replyToAccountTicket(ticketID: string, input: ConsoleOperatorReplyRequest, idempotencyKey: string): Promise<AccountTicketWriteResult> {
  return writeAccountTicket("/api/v1/account/tickets/{ticket_id}/replies".replace("{ticket_id}", encodeURIComponent(ticketID)), input, idempotencyKey);
}

export function transitionAccountTicket(ticketID: string, input: ConsoleTicketTransitionRequest, idempotencyKey: string): Promise<AccountTicketWriteResult> {
  return writeAccountTicket("/api/v1/account/tickets/{ticket_id}/transitions".replace("{ticket_id}", encodeURIComponent(ticketID)), input, idempotencyKey);
}

export async function logoutConsoleSession(): Promise<void> {
  const response = await consoleRequest("/api/v1/session/logout", { method: "POST", credentials: "same-origin" });
  if (!response.ok) throw new Error("Console logout failed");
}

export function consoleLoginHref(): string {
  const returnTo = consoleReturnTo();
  return "/api/v1/auth/login?return_to=" + encodeURIComponent(returnTo);
}
