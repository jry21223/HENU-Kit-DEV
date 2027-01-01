"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { DisclosurePanel } from "@/components/disclosure-panel";
import { InviteCopyButton } from "@/components/invite-copy-button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { QqGroupDialog } from "@/components/qq-group-dialog";
import {
  ExamScopeApiError,
  submitExamScopeSubmission,
  type SubmitExamScopeReceipt,
} from "@/lib/exam-scope/api";
import {
  SUBMISSION_COLLEGE_SUGGESTIONS,
  SUBMISSION_SOURCE_OPTIONS,
  SUBMISSION_TERM_SUGGESTIONS,
  createInitialSubmissionForm,
  formatSubmissionDraft,
  getSourceTypeLabel,
  termLabelToId,
  validateSubmissionForm,
  type ExamScopeSubmissionForm,
  type SubmissionFieldKey,
  type SubmissionSourceType,
} from "@/lib/exam-scope/submission";
import {
  buildCourseInviteText,
  buildExamScopeUrl,
  copyTextToClipboard,
} from "@/lib/share-invite";
import { cn } from "@/lib/cn";
import { AgentPromptBar } from "./agent-prompt-bar";

export type SubmissionPreset = {
  targetSlug?: string;
  termLabel?: string;
  collegeName?: string;
  courseName?: string;
};

export function ExamScopeSubmissionDrawer({
  open,
  onOpenChange,
  preset,
  hint,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  preset?: SubmissionPreset | null;
  hint?: string;
}) {
  const formKey = `${open ? "open" : "closed"}-${preset?.termLabel ?? ""}-${preset?.collegeName ?? ""}-${preset?.courseName ?? ""}-${hint ?? ""}`;

  return (
    <ExamScopeSubmissionDrawerBody
      key={formKey}
      open={open}
      onOpenChange={onOpenChange}
      preset={preset}
      hint={hint}
    />
  );
}

function ExamScopeSubmissionDrawerBody({
  open,
  onOpenChange,
  preset,
  hint,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  preset?: SubmissionPreset | null;
  hint?: string;
}) {
  const [form, setForm] = useState<ExamScopeSubmissionForm>(() =>
    createInitialSubmissionForm(preset ?? undefined)
  );
  const [errors, setErrors] = useState<Partial<Record<SubmissionFieldKey, string>>>(
    {}
  );
  const [generatedDraft, setGeneratedDraft] = useState<string | null>(null);
  const [receipt, setReceipt] = useState<SubmitExamScopeReceipt | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const [submitError, setSubmitError] = useState<string | null>(null);
  const [copyState, setCopyState] = useState<"idle" | "copied" | "failed">("idle");
  const [privacyOpen, setPrivacyOpen] = useState(false);
  const [optionalOpen, setOptionalOpen] = useState(() =>
    typeof window !== "undefined" ? window.innerWidth >= 768 : true
  );
  const [qqOpen, setQqOpen] = useState(false);
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  useEffect(() => {
    return () => {
      if (timerRef.current) clearTimeout(timerRef.current);
    };
  }, []);

  const updateField = useCallback(
    <K extends SubmissionFieldKey>(key: K, value: ExamScopeSubmissionForm[K]) => {
      setForm((prev) => ({ ...prev, [key]: value }));
      setErrors((prev) => {
        if (!prev[key]) return prev;
        const next = { ...prev };
        delete next[key];
        return next;
      });
    },
    []
  );

  const revealOptionalIfNeeded = (errs: Partial<Record<SubmissionFieldKey, string>>) => {
    if (errs.questionPattern || errs.contributorHandle || errs.sourceType) {
      setOptionalOpen(true);
    }
  };

  const handleGenerateDraft = () => {
    const validation = validateSubmissionForm(form);
    if (!validation.valid) {
      setErrors(validation.errors);
      revealOptionalIfNeeded(validation.errors);
      return;
    }
    setErrors({});
    setSubmitError(null);
    setReceipt(null);
    setGeneratedDraft(formatSubmissionDraft(form));
    setCopyState("idle");
  };

  const handleSubmit = async (event: React.FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const validation = validateSubmissionForm(form);
    if (!validation.valid) {
      setErrors(validation.errors);
      revealOptionalIfNeeded(validation.errors);
      return;
    }
    setErrors({});
    setSubmitError(null);
    setSubmitting(true);
    const draftText = formatSubmissionDraft(form);
    try {
      const created = await submitExamScopeSubmission({
        target_slug: preset?.targetSlug || undefined,
        course_name: form.courseName.trim(),
        term: termLabelToId(form.termLabel),
        college: form.collegeName.trim(),
        summary: form.scopeDetail.trim(),
        question_types_note: form.questionPattern.trim() || undefined,
        source_type: form.sourceType,
        source_note: getSourceTypeLabel(form.sourceType),
        contributor_label: form.contributorHandle.trim() || undefined,
      });
      setGeneratedDraft(draftText);
      setReceipt(created);
      setCopyState("idle");
    } catch (err) {
      const message =
        err instanceof ExamScopeApiError
          ? err.message
          : "投稿暂时无法提交，请稍后重试，或点击「仅生成草稿」复制到交流群。";
      setSubmitError(message);
    } finally {
      setSubmitting(false);
    }
  };

  const handleCopy = async () => {
    if (!generatedDraft) return;
    const ok = await copyTextToClipboard(generatedDraft);
    setCopyState(ok ? "copied" : "failed");
    if (timerRef.current) clearTimeout(timerRef.current);
    timerRef.current = setTimeout(() => {
      setCopyState("idle");
      timerRef.current = null;
    }, 2500);
  };

  const getFollowupInviteText = () => {
    if (preset?.targetSlug) {
      return buildCourseInviteText({
        courseName: form.courseName.trim() || preset.courseName || "这门课程",
        collegeName: form.collegeName.trim() || preset.collegeName || "河南大学",
        slug: preset.targetSlug,
        status: "pending_review",
        origin: typeof window !== "undefined" ? window.location.origin : undefined,
      });
    }
    const url = buildExamScopeUrl(
      typeof window !== "undefined" ? window.location.origin : undefined
    );
    return `我刚向 HENU Kit 期末范围墙提交了「${form.courseName.trim() || "课程"}」范围，有同课同学欢迎一起来核对或补充：${url}`;
  };

  return (
    <>
      <Dialog open={open} onOpenChange={onOpenChange}>
        <DialogContent
          className="fixed inset-x-0 bottom-0 top-auto h-[92dvh] max-h-[92dvh] w-full translate-x-0 translate-y-0 border-x-0 border-b-0 border-t border-ink bg-paper md:inset-y-0 md:right-0 md:left-auto md:top-0 md:h-dvh md:max-h-dvh md:w-[min(94vw,36rem)] md:border-y-0 md:border-r-0 md:border-l"
          bodyClassName="p-4 sm:p-6"
        >
          <DialogHeader>
            <p className="font-mono text-xs tracking-[0.16em] text-accent-text">
              SUBMIT // EXAM SCOPE
            </p>
            <DialogTitle className="mt-1 text-xl sm:text-2xl">
              投稿 / 补充考试范围
            </DialogTitle>
            <DialogDescription className="text-xs leading-5 sm:text-sm sm:leading-6">
              {hint ??
                "填写重点章节或题型分值，人工核实后上墙公示。"}
            </DialogDescription>
          </DialogHeader>

          {/* 审核流转三步条 */}
          <ol
            aria-label="审核流转流程"
            className="mt-3 grid grid-cols-3 border border-ink bg-paper-raised font-mono text-xs sm:mt-4"
          >
            {[
              { step: "01", label: "提交审核", active: !generatedDraft && !receipt },
              { step: "02", label: "人工核实", active: Boolean(generatedDraft || receipt) },
              { step: "03", label: "上墙公示", active: false },
            ].map((item, idx) => (
              <li
                key={item.step}
                className={cn(
                  "px-2.5 py-2 sm:px-3 sm:py-2.5",
                  idx > 0 && "border-l border-line",
                  item.active ? "bg-ink text-paper" : "text-ink/75"
                )}
              >
                <span
                  className={cn(
                    "mr-1 tracking-widest",
                    item.active ? "text-accent" : "text-accent-text"
                  )}
                >
                  {item.step}
                </span>
                <span>{item.label}</span>
              </li>
            ))}
          </ol>

          {/* 渐进式隐私边界提示 */}
          <div className="mt-3 border-l-2 border-accent bg-paper-raised px-3 py-1">
            <div className="flex items-center justify-between gap-2">
              <p className="text-xs leading-5 text-ink/80">
                请勿含姓名、学号或教师联系方式
              </p>
              <button
                type="button"
                aria-expanded={privacyOpen}
                aria-controls="exam-scope-privacy-panel"
                onClick={() => setPrivacyOpen((prev) => !prev)}
                className="inline-flex min-h-11 shrink-0 items-center gap-1 px-1 font-mono text-xs text-accent-text transition-colors hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
              >
                <span>{privacyOpen ? "收起" : "隐私规则"}</span>
                <span aria-hidden="true">{privacyOpen ? "▴" : "▾"}</span>
              </button>
            </div>
            <DisclosurePanel id="exam-scope-privacy-panel" open={privacyOpen}>
              <p className="border-t border-line py-2 text-xs leading-5 text-ink/75">
                请勿填写任课教师个人手机号、邮箱、真实学生姓名或私人聊天群号；仅整理公开教学安排与考试范围要点。系统会自动拦截常见隐私信息。
              </p>
            </DisclosurePanel>
          </div>

          {generatedDraft ? (
            <div
              data-testid={receipt ? "exam-scope-submit-success" : "exam-scope-draft-result"}
              className="enter-drop mt-4 space-y-4 sm:mt-5"
            >
              <div
                role="status"
                className="border border-ink bg-paper-raised p-4 sm:p-5"
              >
                <div className="flex items-start gap-3">
                  <span
                    aria-hidden="true"
                    className="feedback-pop mt-0.5 inline-flex size-8 shrink-0 items-center justify-center border border-ink bg-ink text-accent"
                  >
                    <svg
                      viewBox="0 0 16 16"
                      className="size-4"
                      fill="none"
                      stroke="currentColor"
                      strokeWidth="2.2"
                      strokeLinecap="square"
                      strokeLinejoin="miter"
                    >
                      <path d="M2.5 8.5L6.2 12L13.5 4.5" />
                    </svg>
                  </span>
                  <div className="min-w-0 flex-1 space-y-1.5">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="inline-flex items-center gap-1.5 border border-ink bg-ink px-2 py-0.5 font-mono text-xs text-paper">
                        <span aria-hidden="true" className="size-1.5 bg-accent" />
                        {receipt ? "已提交 · 待人工审核" : "草稿已生成 · 待人工核实"}
                      </span>
                    </div>
                    <p className="font-display text-lg font-bold text-ink">
                      {receipt ? "收到啦，感谢补充" : "结构化草稿已整理好"}
                    </p>
                    {receipt ? (
                      <p className="text-xs leading-6 text-ink/80">
                        投稿已进入人工核实队列，核对无误后将同步更新至期末范围墙。不会直接写入公开列表。
                      </p>
                    ) : (
                      <p className="text-xs leading-6 text-ink/80">
                        可复制发送给交流群或同课同学，核实无误后同步更新至期末范围墙。
                      </p>
                    )}
                    {receipt ? (
                      <p className="font-mono text-xs text-ink/75">
                        提交编号：
                        <span className="select-all break-all font-bold text-ink">
                          {receipt.submission_id}
                        </span>
                      </p>
                    ) : null}
                  </div>
                </div>
              </div>

              <div className="border border-line bg-paper-raised p-4">
                <p className="font-mono text-xs text-ink/70">结构化草稿备份</p>
                <pre className="mt-2 overflow-x-auto whitespace-pre-wrap break-words font-mono text-xs leading-6 text-ink">
                  {generatedDraft}
                </pre>
              </div>

              <div className="flex flex-wrap gap-2">
                <button
                  type="button"
                  onClick={handleCopy}
                  className="inline-flex min-h-11 flex-1 items-center justify-center border border-ink bg-ink px-4 font-mono text-xs font-medium text-paper transition-[transform,color,background-color,border-color] duration-150 ease-out hover:border-accent hover:bg-accent hover:text-ink active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100"
                >
                  {copyState === "copied"
                    ? "已复制草稿"
                    : copyState === "failed"
                      ? "请手动全选复制"
                      : "复制结构化草稿"}
                </button>
                <InviteCopyButton
                  getText={getFollowupInviteText}
                  idleLabel="邀请同课同学核对"
                  copiedLabel="已复制邀请文案"
                  className="flex-1"
                />
              </div>

              <div className="flex flex-wrap gap-2">
                <button
                  type="button"
                  onClick={() => setQqOpen(true)}
                  className="inline-flex min-h-11 flex-1 items-center justify-center border border-line bg-paper-raised px-4 font-mono text-xs font-medium text-ink transition-[transform,color,background-color,border-color] duration-150 ease-out hover:border-ink hover:bg-ink hover:text-paper active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100"
                >
                  打开交流群
                </button>
                <button
                  type="button"
                  onClick={() => {
                    setGeneratedDraft(null);
                    setReceipt(null);
                  }}
                  className="inline-flex min-h-11 flex-1 items-center justify-center border border-line bg-paper-raised px-4 font-mono text-xs text-ink/80 transition-[transform,color,border-color] duration-150 ease-out hover:border-ink hover:text-ink active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100"
                >
                  {receipt ? "继续补充" : "返回修改"}
                </button>
              </div>

              <p role="status" className="min-h-5 font-mono text-xs text-accent-text">
                {copyState === "copied"
                  ? "已将标准投稿草稿复制到剪贴板。"
                  : copyState === "failed"
                    ? "剪贴板权限受限，请直接选中上方草稿文本复制。"
                    : ""}
              </p>
            </div>
          ) : (
            <form
              noValidate
              onSubmit={handleSubmit}
              className="mt-3.5 space-y-3.5 sm:mt-4 sm:space-y-4"
            >
              <AgentPromptBar
                variant="exam-scope"
                promptContext={{
                  termLabel: form.termLabel,
                  collegeName: form.collegeName,
                  courseName: form.courseName,
                  targetSlug: preset?.targetSlug,
                }}
              />

              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 sm:gap-4">
                <div>
                  <label
                    htmlFor="submit-term"
                    className="mb-1 block font-mono text-xs text-ink/80"
                  >
                    学期 <span className="text-accent-text">*</span>
                  </label>
                  <select
                    id="submit-term"
                    value={form.termLabel}
                    onChange={(e) => updateField("termLabel", e.target.value)}
                    aria-invalid={Boolean(errors.termLabel)}
                    aria-describedby={errors.termLabel ? "submit-term-err" : undefined}
                    className="min-h-11 w-full border border-ink/30 bg-paper-raised px-3 text-sm text-ink outline-none focus:border-focus-ring"
                  >
                    {SUBMISSION_TERM_SUGGESTIONS.map((term) => (
                      <option key={term} value={term}>
                        {term}
                      </option>
                    ))}
                  </select>
                  {errors.termLabel ? (
                    <p
                      id="submit-term-err"
                      role="alert"
                      className="mt-1 text-xs text-accent-text"
                    >
                      {errors.termLabel}
                    </p>
                  ) : null}
                </div>

                <div>
                  <label
                    htmlFor="submit-college"
                    className="mb-1 block font-mono text-xs text-ink/80"
                  >
                    学院 / 归属 <span className="text-accent-text">*</span>
                  </label>
                  <select
                    id="submit-college"
                    value={form.collegeName}
                    onChange={(e) => updateField("collegeName", e.target.value)}
                    aria-invalid={Boolean(errors.collegeName)}
                    aria-describedby={
                      errors.collegeName ? "submit-college-err" : undefined
                    }
                    className="min-h-11 w-full border border-ink/30 bg-paper-raised px-3 text-sm text-ink outline-none focus:border-focus-ring"
                  >
                    {SUBMISSION_COLLEGE_SUGGESTIONS.map((college) => (
                      <option key={college} value={college}>
                        {college}
                      </option>
                    ))}
                  </select>
                  {errors.collegeName ? (
                    <p
                      id="submit-college-err"
                      role="alert"
                      className="mt-1 text-xs text-accent-text"
                    >
                      {errors.collegeName}
                    </p>
                  ) : null}
                </div>
              </div>

              <div>
                <label
                  htmlFor="submit-course"
                  className="mb-1 block font-mono text-xs text-ink/80"
                >
                  课程名称 <span className="text-accent-text">*</span>
                </label>
                <input
                  id="submit-course"
                  type="text"
                  value={form.courseName}
                  onChange={(e) => updateField("courseName", e.target.value)}
                  placeholder="如：操作系统 / 线性代数"
                  aria-invalid={Boolean(errors.courseName)}
                  aria-describedby={errors.courseName ? "submit-course-err" : undefined}
                  className="min-h-11 w-full border border-ink/30 bg-paper-raised px-3 text-sm text-ink outline-none placeholder:text-ink/60 focus:border-focus-ring"
                />
                {errors.courseName ? (
                  <p
                    id="submit-course-err"
                    role="alert"
                    className="mt-1 text-xs text-accent-text"
                  >
                    {errors.courseName}
                  </p>
                ) : null}
              </div>

              <div>
                <label
                  htmlFor="submit-detail"
                  className="mb-1 block font-mono text-xs text-ink/80"
                >
                  复习范围、重点章节或不考提示{" "}
                  <span className="text-accent-text">*</span>
                </label>
                <textarea
                  id="submit-detail"
                  rows={3}
                  value={form.scopeDetail}
                  onChange={(e) => updateField("scopeDetail", e.target.value)}
                  placeholder="写明截止章节、已确认不考内容或教学班差异提醒（至少 10 字）"
                  aria-invalid={Boolean(errors.scopeDetail)}
                  aria-describedby={errors.scopeDetail ? "submit-detail-err" : undefined}
                  className="w-full resize-y border border-ink/30 bg-paper-raised p-3 text-sm leading-6 text-ink outline-none placeholder:text-ink/60 focus:border-focus-ring"
                />
                {errors.scopeDetail ? (
                  <p
                    id="submit-detail-err"
                    role="alert"
                    className="mt-1 text-xs text-accent-text"
                  >
                    {errors.scopeDetail}
                  </p>
                ) : null}
              </div>

              {/* 选填细项分层披露（手机默认收起，桌面默认展开） */}
              <div className="border border-line bg-paper-raised">
                <button
                  type="button"
                  aria-expanded={optionalOpen}
                  aria-controls="exam-scope-optional-fields"
                  onClick={() => setOptionalOpen((prev) => !prev)}
                  className="flex min-h-11 w-full items-center justify-between gap-2 px-3.5 py-2 text-left font-mono text-xs text-ink/80 transition-colors hover:bg-paper focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-focus-ring"
                >
                  <span>补充题型、来源与署名（选填）</span>
                  <span aria-hidden="true" className="text-accent-text">
                    {optionalOpen ? "收起 ▴" : "展开 ▾"}
                  </span>
                </button>
                <DisclosurePanel
                  id="exam-scope-optional-fields"
                  open={optionalOpen}
                  innerClassName="space-y-3.5 border-t border-line p-3.5"
                >
                  <div>
                    <label
                      htmlFor="submit-source"
                      className="mb-1 block font-mono text-xs text-ink/80"
                    >
                      信息来源类型
                    </label>
                    <select
                      id="submit-source"
                      value={form.sourceType}
                      onChange={(e) =>
                        updateField("sourceType", e.target.value as SubmissionSourceType)
                      }
                      className="min-h-11 w-full border border-ink/30 bg-paper px-3 text-sm text-ink outline-none focus:border-focus-ring"
                    >
                      {SUBMISSION_SOURCE_OPTIONS.map((option) => (
                        <option key={option.value} value={option.value}>
                          {option.label}
                        </option>
                      ))}
                    </select>
                  </div>

                  <div>
                    <label
                      htmlFor="submit-pattern"
                      className="mb-1 block font-mono text-xs text-ink/80"
                    >
                      题型与分值说明（选填）
                    </label>
                    <textarea
                      id="submit-pattern"
                      rows={2}
                      value={form.questionPattern}
                      onChange={(e) => updateField("questionPattern", e.target.value)}
                      placeholder="如：单选 10×2 分，填空 10×1 分，综合应用 4 题共 50 分"
                      aria-invalid={Boolean(errors.questionPattern)}
                      aria-describedby={
                        errors.questionPattern ? "submit-pattern-err" : undefined
                      }
                      className="w-full resize-y border border-ink/30 bg-paper p-3 text-sm leading-6 text-ink outline-none placeholder:text-ink/60 focus:border-focus-ring"
                    />
                    {errors.questionPattern ? (
                      <p
                        id="submit-pattern-err"
                        role="alert"
                        className="mt-1 text-xs text-accent-text"
                      >
                        {errors.questionPattern}
                      </p>
                    ) : null}
                  </div>

                  <div>
                    <label
                      htmlFor="submit-handle"
                      className="mb-1 block font-mono text-xs text-ink/80"
                    >
                      公开网名（选填，留空则显示匿名同学）
                    </label>
                    <input
                      id="submit-handle"
                      type="text"
                      value={form.contributorHandle}
                      onChange={(e) => updateField("contributorHandle", e.target.value)}
                      placeholder="请勿填写真实姓名或联系方式"
                      aria-invalid={Boolean(errors.contributorHandle)}
                      aria-describedby={
                        errors.contributorHandle ? "submit-handle-err" : undefined
                      }
                      className="min-h-11 w-full border border-ink/30 bg-paper px-3 text-sm text-ink outline-none placeholder:text-ink/60 focus:border-focus-ring"
                    />
                    {errors.contributorHandle ? (
                      <p
                        id="submit-handle-err"
                        role="alert"
                        className="mt-1 text-xs text-accent-text"
                      >
                        {errors.contributorHandle}
                      </p>
                    ) : null}
                  </div>
                </DisclosurePanel>
              </div>

              {submitError ? (
                <div
                  role="alert"
                  className="border border-accent-text bg-accent/5 px-3.5 py-2.5 text-xs leading-5 text-ink"
                >
                  <p className="font-medium text-accent-text">{submitError}</p>
                </div>
              ) : null}

              <div className="flex flex-wrap items-center justify-between gap-3 border-t border-line pt-3.5">
                <p className="text-xs leading-5 text-ink/65">
                  提交后不会直接公开，经人工核实后上墙。
                </p>
                <div className="flex flex-wrap items-center gap-2">
                  <button
                    type="button"
                    disabled={submitting}
                    onClick={handleGenerateDraft}
                    className="inline-flex min-h-11 items-center justify-center border border-ink bg-paper-raised px-4 font-mono text-xs font-medium text-ink transition-[transform,color,background-color,border-color] duration-150 ease-out hover:bg-ink hover:text-paper active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring disabled:cursor-not-allowed disabled:opacity-50 motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100"
                  >
                    仅生成草稿
                  </button>
                  <button
                    type="submit"
                    disabled={submitting}
                    className="inline-flex min-h-11 items-center justify-center border border-ink bg-ink px-5 font-mono text-xs font-medium text-paper transition-[transform,color,background-color,border-color] duration-150 ease-out hover:border-accent hover:bg-accent hover:text-ink active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring disabled:cursor-wait disabled:opacity-70 motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100"
                  >
                    {submitting ? "提交中…" : "提交待审核"}
                  </button>
                </div>
              </div>
            </form>
          )}
        </DialogContent>
      </Dialog>

      <QqGroupDialog open={qqOpen} onOpenChange={setQqOpen} />
    </>
  );
}
