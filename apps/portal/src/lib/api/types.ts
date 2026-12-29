/**
 * Portal Gateway types plus frozen Portal API compatibility types for posts,
 * schools, and campus. Library Material follows the active Library/Portal
 * Gateway contracts; Portal API's legacy Study projection is not its source.
 */

export type {
  MasterySubject,
  PersonalPracticeStats,
  PersonalPracticeStatsEnvelope,
  PortalSession,
} from "./portal-session.generated";

export interface ErrorEnvelope {
  error: string | { code: string; message: string };
  /** Gateway envelopes: the user-facing text for `error` (see gateway-errors.ts). */
  message?: string;
  detail?: string;
  request_id?: string;
}

// ---- Account Portfolio ----

/** A persisted account summary from Portal Gateway, never a session fixture. */
export interface AccountSummary {
  points_balance: number;
  plan: "free" | "lifetime";
  lifetime: boolean;
  unread_notification_count: number;
  open_ticket_count: number;
}

export interface AccountSummaryResponse {
  data: AccountSummary;
  request_id: string;
}

/** One immutable point-ledger fact belonging to the signed-in user. */
export interface AccountPointEntry {
  id: string;
  amount: number;
  reason: string;
  created_at: string;
}

export interface AccountPointsResponse {
  data: {
    balance: number;
    entries: AccountPointEntry[];
    next_cursor: string | null;
  };
  request_id: string;
}

/** The signed-in user's durable membership entitlement. */
export interface AccountMembership {
  plan: "free" | "lifetime";
  lifetime: boolean;
}

export interface AccountMembershipResponse {
  data: AccountMembership;
  request_id: string;
}

export type AccountMembershipOrderStatus =
  | "created"
  | "pending_payment"
  | "paid"
  | "closed"
  | "failed"
  | "refunded";

export interface AccountMembershipOrder {
  id: string;
  plan: "lifetime";
  amount_cents: number;
  status: AccountMembershipOrderStatus;
  version: number;
  created_at: string;
  updated_at: string;
}

export interface AccountMembershipOrderResponse {
  data: {
    order: AccountMembershipOrder;
    /**
     * Single-use WeChat payment URI rendered as a QR code. Present only while
     * the order awaits payment and the code is still valid, so an absent value
     * means "no scannable code", never "assume it worked".
     */
    checkout_url?: string;
  };
  request_id: string;
}

export interface AccountMembershipOrdersResponse {
  data: { orders: AccountMembershipOrder[] };
  request_id: string;
}

export type AccountTicketStatus = "open" | "in_progress" | "resolved";

export interface AccountNotification {
  id: string;
  title: string;
  body: string;
  kind: string;
  ticket_id?: string;
  ticket_reference?: string;
  action_href?: string | null;
  read_at?: string;
  created_at: string;
}

export interface AccountNotificationsResponse {
  data: {
    notifications: AccountNotification[];
  };
  request_id: string;
}

export interface AccountNotificationResponse {
  data: {
    notification: AccountNotification;
  };
  request_id: string;
}

export interface AccountTicket {
  id: string;
  reference: string;
  title: string;
  category: string;
  status: AccountTicketStatus;
  version: number;
  created_at: string;
  updated_at: string;
}

export interface AccountTicketsResponse {
  data: {
    tickets: AccountTicket[];
  };
  request_id: string;
}

export interface AccountTicketResponse {
  data: {
    ticket: AccountTicket;
  };
  request_id: string;
}

export interface AccountTicketMessage {
  id: string;
  author_kind: "user" | "operator";
  body: string;
  created_at: string;
}

export interface AccountTicketEvent {
  id: string;
  kind: "operator_reply" | "status_transition" | "reopened";
  from_status: AccountTicketStatus;
  to_status: AccountTicketStatus;
  created_at: string;
}

export interface AccountTicketDetailResponse {
  data: {
    ticket: AccountTicket;
    messages: AccountTicketMessage[];
    events: AccountTicketEvent[];
  };
  request_id: string;
}

export interface AccountCreateTicketInput {
  title: string;
  category: string;
  body: string;
}

export interface AccountTicketFollowUpInput {
  body: string;
  expected_version: number;
}

// ---- Library (gateway courses + portal-api materials) ----

export interface CourseSummary {
  id: string;
  name: string;
  subject: string;
  material_count: number;
}

export interface LibraryCoursesResponse {
  courses: CourseSummary[];
  request_id: string;
}

export type MaterialType = "handout" | "exam" | "slides" | "exercise" | "answer" | "note" | "textbook";

/** 转换后的 PPT 单页 */
export interface Slide {
  title: string;
  blocks?: string[];
}

export interface MaterialAttribution {
  authors?: string[];
  collectors?: string[];
}

export interface Material {
  id: string;
  type: MaterialType;
  subject: string;
  title: string;
  author: string;
  intro: string;
  tags?: string[];
  toc: string[];
  pages: string[][];
  price: number;
  previewPages: number;
  rating?: number;
  downloads: number;
  favs?: number;
  /** 是否展示唯一 owner 下载入口；最终资格由点击后的 Library 请求重验 */
  downloadAvailable: boolean;
  fileSize?: number;
  fileFormat?: string;
  coverUrl?: string;
  pageCount?: number;
  updatedAt?: string;
  attribution?: MaterialAttribution;
  /** 已转换的 PPT 页(详情接口返回) */
  slides?: Slide[];
}

export interface MaterialListResponse {
  materials: Material[];
  statistics: {
    releaseId: string | null;
    materialCount: number;
    downloadStarts: number;
    countingSince: string | null;
    asOf: string;
  };
  request_id: string;
}

/** 首页资料库区块只读各类型数量（#555）：与 /library 目录同一口径，不含目录本身。 */
export interface LibraryMaterialCountsResponse {
  counts: {
    releaseId: string | null;
    materialCount: number;
    byType: Record<MaterialType, number>;
    asOf: string;
  };
  request_id: string;
}

export interface MaterialDetailResponse {
  material: Material;
  request_id: string;
}

export type LibraryLeaderboardSeasonStatus = "draft" | "active" | "ended";

export interface PublicLibraryLeaderboardSeason {
  id: string;
  slug: string;
  name: string;
  starts_at: string;
  ends_at: string;
  prize_summary: string;
  claim_guidance: string;
  status: LibraryLeaderboardSeasonStatus;
}

export interface PublicLibraryLeaderboardEntry {
  rank: number;
  display_name: string;
  is_anonymous: boolean;
  count: number;
  last_credited_at: string;
}

export interface PublicLibraryHistoricalAcknowledgement {
  name: string;
  role: "collector" | "author";
  count: number;
}

export interface PublicLibraryUnifiedContributorEntry {
  rank: number;
  display_name: string;
  is_anonymous: boolean;
  roles: Array<"collector" | "author">;
  count: number;
  last_credited_at?: string;
}

export interface PublicLibraryLeaderboardData {
  season: PublicLibraryLeaderboardSeason | null;
  season_rankings: PublicLibraryLeaderboardEntry[];
  my_rank: PublicLibraryLeaderboardEntry | null;
  all_time_rankings: PublicLibraryLeaderboardEntry[];
  historical_acknowledgements: PublicLibraryHistoricalAcknowledgement[];
  contributors?: PublicLibraryUnifiedContributorEntry[];
  as_of: string;
}

export interface PublicLibraryLeaderboardResponse {
  data: PublicLibraryLeaderboardData;
  request_id: string;
}

export type LibrarySubmissionStatus =
  | "uploading"
  | "pending_review"
  | "pr_creating"
  | "pr_open"
  | "published"
  | "rejected"
  | "withdrawn"
  | "pr_failed";

export type LibrarySubmissionAttributionMode = "named" | "anonymous";
export type LibrarySubmissionAttributionRole = "collector" | "author";
export type LibrarySubmissionSourceType =
  | "teacher-courseware"
  | "teacher-handout"
  | "course-group"
  | "student-recall"
  | "community-note"
  | "personal-note"
  | "doc-converted"
  | "other";
export type LibrarySubmissionLicenseStatus =
  | "learning-reference"
  | "public-review-only"
  | "authorized-redistribution";

export interface PortalLibrarySubmission {
  id: string;
  status: LibrarySubmissionStatus;
  subject: string;
  material_type: MaterialType;
  title: string;
  proposed_filename: string;
  original_filename: string;
  year?: string;
  college?: string;
  byte_size: number;
  sha256: string;
  attribution_mode: LibrarySubmissionAttributionMode;
  attribution_role: LibrarySubmissionAttributionRole;
  public_display_name: string;
  source_type: LibrarySubmissionSourceType;
  source_note: string;
  license_status: LibrarySubmissionLicenseStatus;
  no_pii_confirmed: boolean;
  copyright_confirmed: boolean;
  review_note?: string | null;
  reviewed_at?: string | null;
  github_pr_number?: number | null;
  github_pr_url?: string | null;
  published_material_id?: string | null;
  published_at?: string | null;
  season_id?: string | null;
  version: number;
  created_at: string;
  updated_at: string;
}

export interface PortalLibrarySubmissionUploadIntentInput {
  subject: string;
  material_type: MaterialType;
  title: string;
  original_filename: string;
  content_type: string;
  byte_size: number;
  sha256: string;
  year?: string;
  college?: string;
  attribution_mode: LibrarySubmissionAttributionMode;
  attribution_role: LibrarySubmissionAttributionRole;
  public_display_name?: string;
  source_type: LibrarySubmissionSourceType;
  source_note: string;
  license_status: LibrarySubmissionLicenseStatus;
  no_pii_confirmed: true;
  copyright_confirmed: true;
}

export interface PortalLibrarySubmissionUploadIntentData {
  submission: PortalLibrarySubmission;
  upload_url: string;
  upload_method: "PUT";
  upload_headers: Record<string, string>;
  expires_at: string;
}

export interface PortalLibrarySubmissionUploadIntentResponse {
  data: PortalLibrarySubmissionUploadIntentData;
  request_id: string;
}

export interface PortalLibrarySubmissionFinalizeInput {
  sha256: string;
  byte_size: number;
}

export interface PortalLibrarySubmissionWithdrawInput {
  version: number;
}

export interface PortalLibrarySubmissionResponse {
  data: PortalLibrarySubmission;
  request_id: string;
}

export interface PortalLibrarySubmissionsResponse {
  data: {
    submissions: PortalLibrarySubmission[];
  };
  request_id: string;
}

// ---- Food ----

export interface VenueSummary {
  id: string;
  name: string;
  rating: number;
  tier: string;
  campus: string;
}

export interface FoodVenuesResponse {
  campus: string;
  venues: VenueSummary[];
  request_id: string;
}

export interface PostBlock {
  type: "h2" | "p" | "quote" | "list" | "img";
  text?: string;
  items?: string[];
  src?: string;
  ref?: number;
}

export interface Shop {
  name: string;
}

export type CampusKey = "minglun" | "jinming" | "longzihu";

export interface FoodPost {
  id: string;
  campus: CampusKey;
  title: string;
  excerpt: string;
  blocks: PostBlock[];
  author: string;
  likes: number;
  stars: number;
  tags: string[];
  shop: Shop;
  time: string;
  hidden: boolean;
  images?: string[];
}

export interface FoodComment {
  id: string;
  postId: string;
  author: string;
  time: string;
  text: string;
}

export interface FoodPostListResponse {
  posts: FoodPost[];
  request_id: string;
}

export interface FoodPostDetailResponse {
  post: FoodPost;
  comments: FoodComment[];
  request_id: string;
}

// ---- Practice ----

/** Browser input for one real QuizCraft session. The API selects questions. */
export interface PortalPracticeSessionInput {
  bank_id: string;
  bank_version_id: string;
  mode: "random" | "difficult" | "chapter" | "favorites";
  chapter_id?: string;
  question_count?: number;
  unanswered_only?: boolean;
}

/** A server-selected question. It deliberately has no answer key. */
export interface PortalPracticeQuestion {
  question_id: string;
  question_version_id: string;
  type: "single" | "multi" | "judge" | "blank";
  chapter_id: string;
  chapter: string;
  content: string;
  options?: string[];
  blank_count?: number;
  blank_input_mode?: "code" | "text";
}

export interface PortalPracticeSessionResponse {
  request_id: string;
  data: {
    session_id: string;
    bank_id: string;
    bank_version_id: string;
    mode: "random" | "difficult" | "chapter" | "favorites";
    excluded_unavailable_count: number;
    /** 章节题不够一组时，说明剩下的是已经做过的题。 */
    repeat_notice?: string;
    questions: PortalPracticeQuestion[];
  };
}

export interface PortalPracticeAnswerInput {
  question_id: string;
  question_version_id: string;
  answer: unknown;
}

export type PracticeFeedbackCategory =
  | "wrong_answer"
  | "explanation_issue"
  | "question_issue"
  | "media_or_formula"
  | "ambiguous"
  | "typo"
  | "outdated"
  | "other";

export interface PortalPracticeFeedbackInput {
  bank_id: string;
  question_id: string;
  question_version_id: string;
  category: PracticeFeedbackCategory;
  detail: string;
}

export interface PracticeFeedbackOperation {
  operation_id: string;
  state: string;
  idempotency_key: string;
  request_id: string;
  resource_id: string;
}

export interface PortalPracticeFeedbackResponse {
  request_id: string;
  data: PracticeFeedbackOperation;
}

export interface PracticeFeedbackStatus {
  feedback_id: string;
  bank_id: string;
  question_id: string;
  question_version_id: string;
  category: PracticeFeedbackCategory;
  status: "pending" | "in_progress" | "blocked" | "resolved" | "archived";
  created_at: string;
  updated_at: string;
}

export interface PortalPracticeFeedbackStatusResponse {
  request_id: string;
  data: PracticeFeedbackStatus;
}

export interface PracticeFeedbackBoardSummary {
  total_active: number;
  pending: number;
  in_progress: number;
  blocked: number;
  resolved: number;
  bank_count: number;
  updated_at: string;
}

export interface PracticeFeedbackBoardBank {
  bank_id: string;
  bank_key: string;
  bank_name: string;
  total: number;
  pending: number;
  in_progress: number;
  blocked: number;
  resolved: number;
  last_resolved_at?: string;
}

export interface PracticeFeedbackBoardCategory {
  category: string;
  label: string;
  count: number;
  resolved: number;
  pending: number;
}

export interface PracticeFeedbackBoardRecentItem {
  id: string;
  bank_id: string;
  bank_key: string;
  bank_name: string;
  chapter_name: string;
  category: string;
  category_label: string;
  status: string;
  updated_at: string;
  summary: string;
}

export interface PracticeFeedbackBoardData {
  bank_id?: string;
  summary: PracticeFeedbackBoardSummary;
  by_bank: PracticeFeedbackBoardBank[];
  by_category: PracticeFeedbackBoardCategory[];
  recent_resolved: PracticeFeedbackBoardRecentItem[];
}

export interface PracticeFeedbackBoardResponse {
  request_id: string;
  data: PracticeFeedbackBoardData;
}

export interface FavoriteFolder {
  bank_id: string;
  bank_name: string;
  available_count: number;
  unavailable_count: number;
}

export interface FavoritesOverviewResponse {
  request_id: string;
  data: FavoriteFolder[];
}

export interface FavoriteQuestion {
  bank_id: string;
  question_id: string;
  available: boolean;
  question_version_id?: string;
}

export interface FavoriteListResponse {
  request_id: string;
  data: FavoriteQuestion[];
}

export interface FavoriteWriteResponse {
  request_id: string;
  data: PracticeFeedbackOperation;
}

export type PracticeReviewSource = "wrong" | "favorites";

export interface PracticeReviewBankCount {
  bank_id: string;
  bank_name: string;
  count: number;
}

export interface PracticeReviewQuestion {
  bank_id: string;
  bank_name: string;
  question_id: string;
  question_version_id: string;
  type: "single" | "multi" | "judge" | "blank";
  chapter_id: string;
  chapter: string;
  content: string;
  options?: string[];
  answer: unknown;
  analysis: string;
  attempt_count?: number;
  correct_count?: number;
  recorded_at: string;
}

export interface PracticeReviewQuestionsPage {
  source: PracticeReviewSource;
  bank_id?: string;
  total: number;
  limit: number;
  offset: number;
  has_more: boolean;
  next_offset: number | null;
  banks: PracticeReviewBankCount[];
  items: PracticeReviewQuestion[];
}

export interface PracticeReviewQuestionsResponse {
  request_id: string;
  data: PracticeReviewQuestionsPage;
}

export interface PortalPracticeBlankResult {
  index: number;
  user_value: string;
  correct: boolean;
  expected_value: string;
}

/** Correctness and answer disclosure arrive only after server-side scoring. */
export interface PortalPracticeAnswerResponse {
  request_id: string;
  data: {
    question_id: string;
    question_version_id: string;
    correct: boolean;
    replayed: boolean;
    expected_answer: unknown;
    analysis: string;
    blank_results?: PortalPracticeBlankResult[];
  };
}

/**
 * Dark-until-cutover QuizCraft catalog data. This intentionally stays
 * separate from the legacy Portal API bank summary shape, which cannot carry
 * the immutable QuizCraft bank-version identifier required to start V2 work.
 */
export type {
  PracticeCommunityDifficulty,
  PracticeDifficultyDistribution,
  PracticeDifficultyLevel,
  PracticeObjectiveDifficulty,
  QuizCraftCatalogBank,
  QuizCraftCatalogChapter,
  QuizCraftCatalogResponse,
} from "./portal-session.generated";

export type SubjectiveDifficultyRating = 1 | 2 | 3;

export interface PracticeBankDifficultyDetail {
  bank_id: string;
  objective_difficulty: import("./portal-session.generated").PracticeObjectiveDifficulty;
  community_difficulty: import("./portal-session.generated").PracticeCommunityDifficulty;
  my_rating: SubjectiveDifficultyRating | null;
  my_rating_updated_at?: string | null;
  can_rate: boolean;
  answered_count: number;
  required_count: number;
  completed_session_count: number;
  required_sessions: number;
}

export interface PracticeBankDifficultyResponse {
  request_id: string;
  data: PracticeBankDifficultyDetail;
}

export type QuizCraftRankingPeriod = "weekly" | "lifetime";

export interface QuizCraftRankingResponse {
  request_id: string;
  data: {
    scope: "overall" | "bank";
    bank_id?: string;
    period: QuizCraftRankingPeriod;
    metric: "correct_answer_count";
    entries: Array<{
      rank: number;
      nickname: string;
      system_avatar: "scholar-blue" | "coder-green" | "reader-amber" | "owl-purple";
      correct_answer_count: number;
      accuracy?: number;
    }>;
  };
}

// ---- Campus ----

export type CampusItemType = "help" | "sell";
export type CampusItemStatus = "open" | "ongoing" | "done" | "hidden";

export interface CampusCategory {
  key: string;
  name: string;
  code: string;
}

export interface CampusItem {
  id: string;
  type: CampusItemType;
  category: string;
  title: string;
  desc: string;
  price: number;
  seller: string;
  credit: number;
  dealsDone: number;
  wants: number;
  place: string;
  deadline?: string;
  status: CampusItemStatus;
  time: string;
  images?: string[];
}

export interface CampusItemListResponse {
  items: CampusItem[];
  request_id: string;
}

export interface CampusMessage {
  id: string;
  itemId: string;
  author: string;
  time: string;
  text: string;
}

export interface CampusItemDetailResponse {
  item: CampusItem;
  messages: CampusMessage[];
  request_id: string;
}

export interface CategoryListResponse {
  categories: CampusCategory[];
  request_id: string;
}

// ---- Notices ----

export interface NoticeSummary {
  id: string;
  title: string;
  source: string;
  published_at: string;
}

export interface NoticeListResponse {
  notices: NoticeSummary[];
  request_id: string;
}

// ---- Career (Work Radar) ----

/** 一次异步求职搜索的当前状态（网关原样透传 Career 服务枚举）。 */
export type CareerSearchStatus = "queued" | "running" | "completed" | "failed";

/** 搜索执行阶段（status=running 时存在）。 */
export type CareerSearchStage = "crawling" | "matching" | "rendering";

/** 求职岗位类型；空串 = 未选择。 */
export type CareerJobType = "" | "daily_intern" | "summer_intern" | "campus_recruit";

/** One normalized, source-attributed opportunity returned by a completed scan. */
export interface CareerJob {
  source_key: string;
  company: string;
  title: string;
  location: string;
  job_type?: string;
  description?: string;
  requirements?: string[];
  url: string;
  published_at?: string;
  fetched_at?: string;
  match_score: number;
  match_reasons: string[];
}

export interface CareerSearchResult {
  source_count: number;
  job_count: number;
  matched_count: number;
  summary: string;
  sources: CareerSourceScan[];
  jobs: CareerJob[];
}

export interface CareerSourceScan {
  key: string;
  status: "success" | "failed";
  found: number;
  fetched?: number;
  rejected?: number;
}

export interface CareerSearch {
  id: string;
  status: CareerSearchStatus;
  stage?: CareerSearchStage;
  user_id: string;
  has_email: boolean;
  digest_status?: "sending" | "retry" | "sent" | "skipped";
  error_code?: string;
  error_message?: string;
  created_at: string;
  result?: CareerSearchResult;
}

/**
 * 求职画像。除 user_id / updated_at 外均为可选：从未设置时网关返回
 * 仅含必填字段的空画像，读取方按缺省值展示。
 */
export interface CareerProfile {
  user_id: string;
  target_roles?: string;
  tech_stack?: string;
  locations?: string;
  job_type?: CareerJobType;
  graduation_year?: number | null;
  resume_text?: string;
  email_notification_enabled?: boolean;
  updated_at: string;
}

/** 写画像的输入；浏览器侧不传 user_id，actor 由网关从 Session 绑定。 */
export interface CareerProfileInput {
  target_roles?: string;
  tech_stack?: string;
  locations?: string;
  job_type?: CareerJobType;
  graduation_year?: number | null;
  resume_text?: string;
  email_notification_enabled?: boolean;
}

/** 网关解包后的创建 / 单次状态响应。 */
export interface CareerSearchResponse {
  search: CareerSearch;
  request_id: string;
}

/** 网关解包后的历史响应。 */
export interface CareerSearchesResponse {
  searches: CareerSearch[];
  request_id: string;
}

/** 网关解包后的画像响应。 */
export interface CareerProfileResponse {
  profile: CareerProfile;
  request_id: string;
}

/** 一次异步简历提取任务的当前状态（网关原样透传 Career 服务枚举）。 */
export type CareerExtractionStatus = "queued" | "running" | "completed" | "failed";

/**
 * 简历提取任务。文件字节在任务完成或失败后删除，保留文件名、文件校验值和提取字段；
 * completed 时 extracted 为可回填表单的画像草稿。
 */
export interface CareerResumeExtraction {
  id: string;
  status: CareerExtractionStatus;
  user_id: string;
  file_name: string;
  error_code?: string;
  error_message?: string;
  extracted?: CareerProfileInput;
  created_at: string;
}

/** 网关解包后的提取创建 / 状态响应。 */
export interface CareerResumeExtractionResponse {
  extraction: CareerResumeExtraction;
  request_id: string;
}

/** A transient entertainment rewrite; it is not a stored Career Profile. */
export interface CareerResumeSuificationResponse {
  draft: {
    resume_text: string;
  };
  request_id: string;
}
