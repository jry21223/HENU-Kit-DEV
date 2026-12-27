"use client";

import { useCallback, useEffect, useRef, useState } from "react";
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
import { cn } from "@/lib/cn";

export type SubmissionPreset = {
  targetSlug?: string;
  termLabel?: string;
  collegeName?: string;
  courseName?: string;
};

async function copyDraftText(text: string): Promise<boolean> {
  if (typeof navigator !== "undefined" && navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(text);
      return true;
    } catch {
      // 权限受限时走降级复制
    }
  }
  if (typeof document === "undefined") return false;
  const textarea = document.createElement("textarea");
  textarea.value = text;
  textarea.setAttribute("readonly", "");
  textarea.style.position = "fixed";
  textarea.style.left = "-9999px";
  textarea.style.opacity = "0";
  document.body.appendChild(textarea);
  textarea.select();
  let ok = false;
  try {
    ok = document.execCommand("copy");
  } catch {
    ok = false;
  } finally {
    document.body.removeChild(textarea);
  }
  return ok;
}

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

  const handleGenerateDraft = () => {
    const validation = validateSubmissionForm(form);
    if (!validation.valid) {
      setErrors(validation.errors);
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
    const ok = await copyDraftText(generatedDraft);
    setCopyState(ok ? "copied" : "failed");
    if (timerRef.current) clearTimeout(timerRef.current);
    timerRef.current = setTimeout(() => {
      setCopyState("idle");
      timerRef.current = null;
    }, 2500);
  };

  return (
    <>
      <Dialog open={open} onOpenChange={onOpenChange}>
        <DialogContent
          className="fixed inset-x-0 bottom-0 top-auto h-[92dvh] max-h-[92dvh] w-full translate-x-0 translate-y-0 border-x-0 border-b-0 border-t border-ink bg-paper md:inset-y-0 md:right-0 md:left-auto md:top-0 md:h-dvh md:max-h-dvh md:w-[min(94vw,36rem)] md:border-y-0 md:border-r-0 md:border-l"
          bodyClassName="p-5 sm:p-7"
        >
          <DialogHeader>
            <p className="font-mono text-xs tracking-[0.16em] text-accent-text">
              SUBMIT // EXAM SCOPE
            </p>
            <DialogTitle className="mt-1.5 text-2xl">
              投稿 / 补充考试范围
            </DialogTitle>
            <DialogDescription>
              {hint ??
                "填写已核实的题型分值与重点章节，提交进入待人工审核队列，核实通过后上墙公示。"}
            </DialogDescription>
          </DialogHeader>

          {/* 审核流转三步条 */}
          <ol
            aria-label="审核流转流程"
            className="mt-4 grid grid-cols-3 border border-ink bg-paper-raised font-mono text-xs"
          >
            {[
              { step: "01", label: "提交审核", active: !generatedDraft && !receipt },
              { step: "02", label: "人工核实", active: Boolean(generatedDraft || receipt) },
              { step: "03", label: "上墙公示", active: false },
            ].map((item, idx) => (
              <li
                key={item.step}
                className={cn(
                  "px-3 py-2.5",
                  idx > 0 && "border-l border-line",
                  item.active ? "bg-ink text-paper" : "text-ink/75"
                )}
              >
                <span
                  className={cn(
                    "mr-1.5 tracking-widest",
                    item.active ? "text-accent" : "text-accent-text"
                  )}
                >
                  {item.step}
                </span>
                <span>{item.label}</span>
              </li>
            ))}
          </ol>

          {/* 隐私边界提示 */}
          <div className="mt-4 border-l-2 border-accent bg-paper-raised px-3.5 py-2.5 text-xs leading-5 text-ink/80">
            <p className="font-medium text-ink">隐私与合规提醒</p>
            <p className="mt-1">
              请勿填写任课教师个人手机号、邮箱、真实学生姓名或私人聊天群号；仅整理公开教学安排与考试范围要点。
            </p>
          </div>

          {generatedDraft ? (
            <div
              data-testid={receipt ? "exam-scope-submit-success" : "exam-scope-draft-result"}
              className="mt-5 space-y-4"
            >
              <div
                role="status"
                className="border border-ink bg-paper-raised p-4"
              >
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <span className="inline-flex items-center gap-1.5 border border-ink bg-ink px-2 py-0.5 font-mono text-xs text-paper">
                    <span aria-hidden="true" className="size-1.5 bg-accent" />
                    {receipt ? "已提交 · 待人工审核" : "草稿已生成 · 待人工核实"}
                  </span>
                  <span className="font-mono text-xs text-ink/65">
                    {receipt ? "未直接写入公开列表" : "未直接写入公开列表"}
                  </span>
                </div>
                {receipt ? (
                  <div className="mt-3 space-y-1.5 text-xs leading-6 text-ink/80">
                    <p>
                      投稿已进入人工审核队列，核实无误后将同步更新至期末范围墙。
                    </p>
                    <p className="font-mono text-xs text-ink">
                      提交编号：
                      <span className="select-all break-all font-bold">
                        {receipt.submission_id}
                      </span>
                    </p>
                  </div>
                ) : (
                  <p className="mt-3 text-xs leading-6 text-ink/80">
                    已为你整理为标准结构化投稿草稿，可复制发送到交流群，核实无误后同步更新至期末范围墙。
                  </p>
                )}
              </div>

              <div className="border border-line bg-paper-raised p-4">
                <p className="font-mono text-xs text-ink/70">结构化草稿备份</p>
                <pre className="mt-2 overflow-x-auto whitespace-pre-wrap break-words font-mono text-xs leading-6 text-ink">
                  {generatedDraft}
                </pre>
              </div>

              <div className="flex flex-wrap gap-2.5">
                <button
                  type="button"
                  onClick={handleCopy}
                  className="inline-flex min-h-11 flex-1 items-center justify-center border border-ink bg-ink px-4 font-mono text-xs font-medium text-paper transition-colors hover:border-accent hover:bg-accent hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
                >
                  {copyState === "copied"
                    ? "已复制草稿"
                    : copyState === "failed"
                      ? "请手动全选复制"
                      : "复制结构化草稿"}
                </button>
                <button
                  type="button"
                  onClick={() => setQqOpen(true)}
                  className="inline-flex min-h-11 items-center justify-center border border-ink bg-paper-raised px-4 font-mono text-xs font-medium text-ink transition-colors hover:bg-ink hover:text-paper focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
                >
                  打开交流群
                </button>
                <button
                  type="button"
                  onClick={() => {
                    setGeneratedDraft(null);
                    setReceipt(null);
                  }}
                  className="inline-flex min-h-11 items-center justify-center border border-line bg-paper-raised px-4 font-mono text-xs text-ink/80 transition-colors hover:border-ink hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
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
              className="mt-5 space-y-4"
            >
              <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
                <div>
                  <label
                    htmlFor="submit-term"
                    className="mb-1.5 block font-mono text-xs text-ink/80"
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
                    className="mb-1.5 block font-mono text-xs text-ink/80"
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
                  className="mb-1.5 block font-mono text-xs text-ink/80"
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
                  htmlFor="submit-source"
                  className="mb-1.5 block font-mono text-xs text-ink/80"
                >
                  信息来源类型 <span className="text-accent-text">*</span>
                </label>
                <select
                  id="submit-source"
                  value={form.sourceType}
                  onChange={(e) =>
                    updateField("sourceType", e.target.value as SubmissionSourceType)
                  }
                  className="min-h-11 w-full border border-ink/30 bg-paper-raised px-3 text-sm text-ink outline-none focus:border-focus-ring"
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
                  className="mb-1.5 block font-mono text-xs text-ink/80"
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
                  className="w-full resize-y border border-ink/30 bg-paper-raised p-3 text-sm leading-6 text-ink outline-none placeholder:text-ink/60 focus:border-focus-ring"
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
                  htmlFor="submit-detail"
                  className="mb-1.5 block font-mono text-xs text-ink/80"
                >
                  复习范围、重点章节或不考提示{" "}
                  <span className="text-accent-text">*</span>
                </label>
                <textarea
                  id="submit-detail"
                  rows={4}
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

              <div>
                <label
                  htmlFor="submit-handle"
                  className="mb-1.5 block font-mono text-xs text-ink/80"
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
                  className="min-h-11 w-full border border-ink/30 bg-paper-raised px-3 text-sm text-ink outline-none placeholder:text-ink/60 focus:border-focus-ring"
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

              {submitError ? (
                <div
                  role="alert"
                  className="border border-accent-text bg-accent/5 px-3.5 py-2.5 text-xs leading-5 text-ink"
                >
                  <p className="font-medium text-accent-text">{submitError}</p>
                </div>
              ) : null}

              <div className="flex flex-wrap items-center justify-between gap-3 border-t border-line pt-4">
                <p className="text-xs leading-5 text-ink/65">
                  提交后不会直接公开，经人工核实后上墙。
                </p>
                <div className="flex flex-wrap items-center gap-2">
                  <button
                    type="button"
                    disabled={submitting}
                    onClick={handleGenerateDraft}
                    className="inline-flex min-h-11 items-center justify-center border border-ink bg-paper-raised px-4 font-mono text-xs font-medium text-ink transition-colors hover:bg-ink hover:text-paper focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring disabled:cursor-not-allowed disabled:opacity-50"
                  >
                    仅生成草稿
                  </button>
                  <button
                    type="submit"
                    disabled={submitting}
                    className="inline-flex min-h-11 items-center justify-center border border-ink bg-ink px-5 font-mono text-xs font-medium text-paper transition-colors hover:border-accent hover:bg-accent hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring disabled:cursor-wait disabled:opacity-70"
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
