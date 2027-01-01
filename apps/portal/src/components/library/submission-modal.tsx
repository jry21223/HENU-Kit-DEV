"use client";

import Link from "next/link";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { DisclosurePanel } from "@/components/disclosure-panel";
import { AgentPromptBar } from "@/components/exam-scope/agent-prompt-bar";
import { InviteCopyButton } from "@/components/invite-copy-button";
import { Combobox } from "@/components/ui/combobox";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Select, type SelectOption } from "@/components/ui/select";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import {
  createLibrarySubmissionUploadIntent,
  fetchMyLibrarySubmissions,
  fetchSession,
  finalizeLibrarySubmission,
  redirectToLogin,
  withdrawLibrarySubmission,
} from "@/lib/api/client";
import type {
  LibrarySubmissionAttributionMode,
  LibrarySubmissionAttributionRole,
  LibrarySubmissionLicenseStatus,
  LibrarySubmissionSourceType,
  MaterialType,
  PortalLibrarySubmission,
  PortalSession,
} from "@/lib/api/types";
import { formatTimestamp } from "@/lib/format-date";
import { commandKey } from "@/lib/idempotency";
import { MATERIAL_TYPES } from "@/lib/library/material-types";
import { buildLibraryInviteText } from "@/lib/share-invite";
import {
  computeFileSha256Hex,
  containsContactInfo,
  formatFileSize,
  formatSubmissionError,
  hasAllowedSubmissionExtension,
  isWithinSubmissionSizeLimit,
  MAX_SUBMISSION_BYTES,
  sanitizeSingleLineNote,
  SUBMISSION_ACCEPT_ATTR,
  SUBMISSION_LICENSE_STATUS_OPTIONS,
  SUBMISSION_SOURCE_TYPE_OPTIONS,
  SUBMISSION_STATUS_META,
  suggestTitleFromFilename,
  uploadFileToPresignedUrl,
  validateSubmissionSubject,
  validateSubmissionTitle,
} from "@/lib/library/submissions";

export interface SubmissionModalProps {
  open: boolean;
  activeTab: "upload" | "mine";
  onTabChange: (tab: "upload" | "mine") => void;
  subjects: string[];
  session: PortalSession | null | undefined;
  onSessionResolved: (session: PortalSession | null) => void;
  onOpenChange: (open: boolean) => void;
}

type UploadStep = "idle" | "hashing" | "intent" | "uploading" | "finalizing" | "done";

const MATERIAL_TYPE_OPTIONS: readonly SelectOption[] = (
  Object.entries(MATERIAL_TYPES) as Array<[MaterialType, { name: string }]>
).map(([key, meta]) => ({ value: key, label: meta.name }));

const ATTRIBUTION_MODE_OPTIONS: readonly SelectOption[] = [
  { value: "named", label: "实名署名（在资料页与榜单展示）" },
  { value: "anonymous", label: "匿名投稿（榜单展示为「匿名同学 #xxxx」）" },
];

const ATTRIBUTION_ROLE_OPTIONS: readonly SelectOption[] = [
  { value: "collector", label: "整理收集" },
  { value: "author", label: "原创作者" },
];

function safeGithubPrUrl(raw?: string | null): string | null {
  if (!raw) return null;
  try {
    const parsed = new URL(raw);
    if (parsed.protocol === "https:" && parsed.hostname === "github.com") {
      return parsed.toString();
    }
  } catch {
    return null;
  }
  return null;
}

export default function SubmissionModal({
  open,
  activeTab,
  onTabChange,
  subjects,
  session,
  onSessionResolved,
  onOpenChange,
}: SubmissionModalProps) {
  const subjectOptions = useMemo<SelectOption[]>(
    () => subjects.map((item) => ({ value: item, label: item })),
    [subjects]
  );
  // Upload form state
  const [file, setFile] = useState<File | null>(null);
  const [subject, setSubject] = useState("");
  const [materialType, setMaterialType] = useState<MaterialType>("note");
  const [title, setTitle] = useState("");
  const [titleEdited, setTitleEdited] = useState(false);
  const [year, setYear] = useState("");
  const [college, setCollege] = useState("");
  const [sourceType, setSourceType] = useState<LibrarySubmissionSourceType>("personal-note");
  const [licenseStatus, setLicenseStatus] =
    useState<LibrarySubmissionLicenseStatus>("learning-reference");
  const [sourceNote, setSourceNote] = useState("");
  const [attributionMode, setAttributionMode] =
    useState<LibrarySubmissionAttributionMode>("named");
  const [attributionRole, setAttributionRole] =
    useState<LibrarySubmissionAttributionRole>("collector");
  const [publicDisplayNameInput, setPublicDisplayNameInput] = useState<string | null>(null);
  const [noPiiConfirmed, setNoPiiConfirmed] = useState(false);
  const [copyrightConfirmed, setCopyrightConfirmed] = useState(false);
  const [rulesOpen, setRulesOpen] = useState(false);

  const publicDisplayName = publicDisplayNameInput ?? session?.display_name ?? "";

  // Upload workflow state
  const [step, setStep] = useState<UploadStep>("idle");
  const [uploadPercent, setUploadPercent] = useState(0);
  const [formError, setFormError] = useState<string | null>(null);
  const [formErrorSeq, setFormErrorSeq] = useState(0);
  const [submittedRecord, setSubmittedRecord] = useState<PortalLibrarySubmission | null>(null);
  const attemptKeysRef = useRef<{ intent: string; finalize: string } | null>(null);
  const uploadAbortRef = useRef<AbortController | null>(null);
  const errorRef = useRef<HTMLParagraphElement | null>(null);

  const reportFormError = (message: string | null) => {
    setFormError(message);
    if (message) {
      setFormErrorSeq((seq) => seq + 1);
    }
  };

  // My submissions state
  const [mineLoaded, setMineLoaded] = useState(false);
  const [mineRefreshing, setMineRefreshing] = useState(false);
  const [mineError, setMineError] = useState<string | null>(null);
  const [mySubmissions, setMySubmissions] = useState<PortalLibrarySubmission[]>([]);
  const [withdrawingId, setWithdrawingId] = useState<string | null>(null);
  const withdrawKeysRef = useRef(new Map<string, string>());

  // Verify session when modal opens if unknown
  useEffect(() => {
    if (!open || session !== undefined) return;
    let active = true;
    fetchSession()
      .then((resolved) => {
        if (active) onSessionResolved(resolved);
      })
      .catch(() => {
        if (active) onSessionResolved(null);
      });
    return () => {
      active = false;
    };
  }, [open, session, onSessionResolved]);

  const loadMine = useCallback(async () => {
    setMineRefreshing(true);
    setMineError(null);
    try {
      const resp = await fetchMyLibrarySubmissions();
      setMySubmissions(resp.data.submissions);
      setMineLoaded(true);
    } catch (err) {
      setMineError(formatSubmissionError(err));
    } finally {
      setMineRefreshing(false);
    }
  }, []);

  useEffect(() => {
    if (!open || !session || activeTab !== "mine") return;
    let active = true;
    fetchMyLibrarySubmissions()
      .then((resp) => {
        if (!active) return;
        setMySubmissions(resp.data.submissions);
        setMineError(null);
        setMineLoaded(true);
      })
      .catch((err) => {
        if (!active) return;
        setMineError(formatSubmissionError(err));
        setMineLoaded(true);
      });
    return () => {
      active = false;
    };
  }, [open, session, activeTab]);

  // Abort active XHR if modal closes
  useEffect(() => {
    if (!open && uploadAbortRef.current) {
      uploadAbortRef.current.abort();
      uploadAbortRef.current = null;
    }
  }, [open]);

  // Keep error banner inside the dialog viewport whenever an error is reported
  useEffect(() => {
    if (formError && typeof errorRef.current?.scrollIntoView === "function") {
      errorRef.current.scrollIntoView({ block: "nearest" });
    }
  }, [formError, formErrorSeq]);

  const resetAttemptKeys = () => {
    attemptKeysRef.current = null;
  };

  const handleFileChange = (picked: File | null) => {
    reportFormError(null);
    setSubmittedRecord(null);
    resetAttemptKeys();
    if (!picked) {
      setFile(null);
      return;
    }
    if (!hasAllowedSubmissionExtension(picked.name)) {
      setFile(null);
      reportFormError("仅支持 pdf、pptx、ppt、docx、md、txt、zip 格式文件。");
      return;
    }
    if (!isWithinSubmissionSizeLimit(picked.size)) {
      setFile(null);
      reportFormError("单个投稿文件大小须在 1 字节至 100 MB（100,000,000 字节）之间，请压缩或拆分后重试。");
      return;
    }
    setFile(picked);
    if (!titleEdited || title.trim() === "") {
      setTitle(suggestTitleFromFilename(picked.name));
    }
  };

  const resetFormForNext = () => {
    setFile(null);
    setTitle("");
    setTitleEdited(false);
    setSourceNote("");
    setNoPiiConfirmed(false);
    setCopyrightConfirmed(false);
    setStep("idle");
    setUploadPercent(0);
    reportFormError(null);
    setSubmittedRecord(null);
    resetAttemptKeys();
  };

  const handleSubmit = async (event: React.FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (isBusy) return;
    reportFormError(null);

    if (!file) {
      reportFormError("请先选择要投递的资料文件。");
      return;
    }
    if (!hasAllowedSubmissionExtension(file.name)) {
      reportFormError("仅支持 pdf、pptx、ppt、docx、md、txt、zip 格式文件。");
      return;
    }
    if (!isWithinSubmissionSizeLimit(file.size)) {
      reportFormError("单个投稿文件大小须在 1 字节至 100 MB（100,000,000 字节）之间。");
      return;
    }
    const subjectErr = validateSubmissionSubject(subject);
    if (subjectErr) {
      reportFormError(subjectErr);
      return;
    }
    const titleErr = validateSubmissionTitle(title);
    if (titleErr) {
      reportFormError(titleErr);
      return;
    }
    const cleanNote = sanitizeSingleLineNote(sourceNote);
    if (!cleanNote || cleanNote.length > 1000) {
      reportFormError("请填写 1–1000 字的单行来源说明。");
      return;
    }
    if (containsContactInfo(cleanNote)) {
      reportFormError("来源说明中请勿包含邮箱、手机号、QQ、微信号或学号等个人联系方式。");
      return;
    }
    if (materialType === "textbook" && licenseStatus !== "authorized-redistribution") {
      reportFormError("电子版教材须选择「已获公开再分发授权」，并在来源说明中注明公开授权依据。");
      return;
    }
    let cleanDisplayName = "";
    if (attributionMode === "named") {
      cleanDisplayName = publicDisplayName.trim();
      if (!cleanDisplayName || cleanDisplayName.length > 64) {
        reportFormError("实名署名须为 1–64 个字符。");
        return;
      }
      if (containsContactInfo(cleanDisplayName)) {
        reportFormError("公开署名不得包含邮箱、手机号、QQ、微信号或学号等个人联系方式。");
        return;
      }
    }
    if (!noPiiConfirmed || !copyrightConfirmed) {
      reportFormError("提交前须先勾选隐私与版权公开确认项。");
      return;
    }

    const keys = attemptKeysRef.current ?? {
      intent: commandKey("library-upload"),
      finalize: commandKey("library-finalize"),
    };
    attemptKeysRef.current = keys;

    const abortController = new AbortController();
    uploadAbortRef.current = abortController;

    try {
      setStep("hashing");
      setUploadPercent(0);
      const sha256 = await computeFileSha256Hex(file);

      setStep("intent");
      const intentResp = await createLibrarySubmissionUploadIntent(
        {
          subject: subject.trim(),
          material_type: materialType,
          title: title.trim(),
          original_filename: file.name.trim(),
          content_type: file.type.trim() || "application/octet-stream",
          byte_size: file.size,
          sha256,
          ...(year.trim() ? { year: year.trim() } : {}),
          ...(college.trim() ? { college: college.trim() } : {}),
          attribution_mode: attributionMode,
          attribution_role: attributionRole,
          ...(attributionMode === "named" ? { public_display_name: cleanDisplayName } : {}),
          source_type: sourceType,
          source_note: cleanNote,
          license_status: licenseStatus,
          no_pii_confirmed: true,
          copyright_confirmed: true,
        },
        keys.intent
      );

      setStep("uploading");
      await uploadFileToPresignedUrl({
        url: intentResp.data.upload_url,
        method: intentResp.data.upload_method,
        headers: intentResp.data.upload_headers,
        file,
        onProgress: setUploadPercent,
        signal: abortController.signal,
      });

      setStep("finalizing");
      const finalResp = await finalizeLibrarySubmission(
        intentResp.data.submission.id,
        { sha256, byte_size: file.size },
        keys.finalize
      );

      setSubmittedRecord(finalResp.data);
      setStep("done");
      resetAttemptKeys();
    } catch (err) {
      setStep("idle");
      reportFormError(formatSubmissionError(err));
    } finally {
      uploadAbortRef.current = null;
    }
  };

  const handleWithdraw = async (item: PortalLibrarySubmission) => {
    const key = withdrawKeysRef.current.get(item.id) ?? commandKey("library-withdraw");
    withdrawKeysRef.current.set(item.id, key);
    setWithdrawingId(item.id);
    setMineError(null);
    try {
      const resp = await withdrawLibrarySubmission(item.id, { version: item.version }, key);
      withdrawKeysRef.current.delete(item.id);
      setMySubmissions((current) =>
        current.map((row) => (row.id === resp.data.id ? resp.data : row))
      );
    } catch (err) {
      setMineError(formatSubmissionError(err));
    } finally {
      setWithdrawingId(null);
    }
  };

  const isBusy =
    step === "hashing" || step === "intent" || step === "uploading" || step === "finalizing";

  const getLibraryInviteText = () =>
    buildLibraryInviteText({
      origin: typeof window !== "undefined" ? window.location.origin : undefined,
    });

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="w-[min(94vw,42rem)] p-5 sm:p-6">
        <DialogHeader>
          <p className="font-mono text-xs text-ink/60">
            <span className="tracking-[0.2em]">SUBMISSION</span> / 资料投稿
          </p>
          <DialogTitle className="mt-1">向资料库投递公开学习资料</DialogTitle>
          <DialogDescription>
            审核通过并上架后自动署名致谢并计入贡献榜。
          </DialogDescription>
        </DialogHeader>

        <div className="mt-3 border-l-2 border-accent bg-paper-raised px-3 py-1">
          <div className="flex items-center justify-between gap-2">
            <p className="text-xs leading-5 text-ink/75">
              上限 100 MB · 常见文档与压缩包
            </p>
            <button
              type="button"
              aria-expanded={rulesOpen}
              aria-controls="library-submission-rules"
              onClick={() => setRulesOpen((prev) => !prev)}
              className="inline-flex min-h-11 shrink-0 items-center gap-1 px-1 font-mono text-xs text-accent-text transition-colors hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
            >
              <span>{rulesOpen ? "收起" : "格式与规则"}</span>
              <span aria-hidden="true">{rulesOpen ? "▴" : "▾"}</span>
            </button>
          </div>
          <DisclosurePanel id="library-submission-rules" open={rulesOpen}>
            <p className="border-t border-line py-2 text-xs leading-5 text-ink/75">
              支持最大 100 MB 的 pdf、pptx、ppt、docx、md、txt、zip 文件；请确保不含姓名、学号、联系方式与未授权教材内容，审核通过后公开免费供全校同学查阅。
            </p>
          </DisclosurePanel>
        </div>

        <AgentPromptBar
          variant="library"
          promptContext={college.trim() ? { collegeName: college.trim() } : undefined}
          onNavigateAway={() => onOpenChange(false)}
          className="mt-2.5"
        />

        {session === undefined ? (
          <div className="mt-5 border border-line px-4 py-8 text-center font-mono text-xs text-ink/60">
            正在核验登录状态…
          </div>
        ) : session === null ? (
          <div data-library-submit-auth-gate className="mt-5 border border-line bg-ink/5 p-5">
            <h3 className="font-display text-lg font-bold text-ink">
              请先使用 @henu.edu.cn 校园邮箱登录
            </h3>
            <p className="mt-2 text-sm leading-6 text-ink/70">
              为确保投稿来源可追溯、便于发送审核进度通知与私密发奖，资料投稿需验证河南大学校园邮箱账户。登录后将自动返回资料库继续投稿。
            </p>
            <div className="mt-5 flex flex-wrap gap-2.5">
              <button
                type="button"
                onClick={() => redirectToLogin("/library?submit=1")}
                className="inline-flex min-h-11 items-center border border-ink bg-ink px-5 font-mono text-xs text-paper transition-[transform,color,background-color,border-color] duration-150 ease-out hover:border-accent hover:bg-accent hover:text-ink active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100"
              >
                去登录（登录后返回资料库）
              </button>
              <Link
                href="/account"
                onClick={() => onOpenChange(false)}
                className="inline-flex min-h-11 items-center border border-ink px-4 font-mono text-xs text-ink transition-[transform,color,background-color] duration-150 ease-out hover:bg-ink hover:text-paper active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100"
              >
                前往账户中心
              </Link>
              <InviteCopyButton
                getText={getLibraryInviteText}
                idleLabel="叫有资料的同学来投"
                copiedLabel="已复制投稿链接"
                variant="subtle"
              />
            </div>
          </div>
        ) : (
          <Tabs
            value={activeTab}
            onValueChange={(value) => onTabChange(value === "mine" ? "mine" : "upload")}
            className="mt-4"
          >
            <TabsList className="w-full">
              <TabsTrigger value="upload">上传新资料</TabsTrigger>
              <TabsTrigger value="mine">我的投稿</TabsTrigger>
            </TabsList>

            <TabsContent value="upload">
              {step === "done" && submittedRecord ? (
                <div
                  data-library-submit-success
                  className="enter-drop border border-ink bg-accent/5 p-5 text-sm"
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
                    <div className="min-w-0 flex-1">
                      <span className="inline-flex items-center gap-1.5 border border-ink bg-ink px-2 py-0.5 font-mono text-xs text-paper">
                        <span aria-hidden="true" className="size-1.5 bg-accent" />
                        已提交 · 等待审核
                      </span>
                      <p className="mt-2 font-display text-lg font-bold text-ink">
                        投稿已提交，等待审核
                      </p>
                      <p className="mt-1.5 leading-6 text-ink/75">
                        《{submittedRecord.title}》（{submittedRecord.subject}）已通过完整性校验并进入审核队列。审核结果与上架通知会发送到你的「账户中心 → 系统通知」。
                      </p>
                    </div>
                  </div>
                  <div className="mt-4 flex flex-wrap gap-2.5">
                    <button
                      type="button"
                      onClick={() => onTabChange("mine")}
                      className="inline-flex min-h-11 items-center border border-ink bg-ink px-4 font-mono text-xs text-paper transition-[transform,color,background-color,border-color] duration-150 ease-out hover:border-accent hover:bg-accent hover:text-ink active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100"
                    >
                      查看我的投稿
                    </button>
                    <button
                      type="button"
                      onClick={resetFormForNext}
                      className="inline-flex min-h-11 items-center border border-ink bg-paper-raised px-4 font-mono text-xs text-ink transition-[transform,color,background-color] duration-150 ease-out hover:bg-ink hover:text-paper active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100"
                    >
                      继续投递下一份
                    </button>
                    <InviteCopyButton
                      getText={getLibraryInviteText}
                      idleLabel="邀请同学一起投"
                      copiedLabel="已复制邀请文案"
                      variant="subtle"
                    />
                  </div>
                </div>
              ) : (
                <form onSubmit={(e) => void handleSubmit(e)} className="space-y-4">
                  {/* File picker */}
                  <div>
                    <p
                      id="submission-file-heading"
                      className="mb-1.5 block font-mono text-xs text-ink/70"
                    >
                      资料文件（必填，最大 100 MB）
                    </p>
                    <div className="flex flex-wrap items-center gap-3 border border-line bg-paper px-3 py-2">
                      <input
                        id="submission-file"
                        type="file"
                        accept={SUBMISSION_ACCEPT_ATTR}
                        disabled={isBusy}
                        aria-describedby="submission-file-hint"
                        onChange={(e) => handleFileChange(e.target.files?.[0] ?? null)}
                        className="peer sr-only"
                      />
                      <label
                        htmlFor="submission-file"
                        className={
                          isBusy
                            ? "inline-flex min-h-11 shrink-0 cursor-not-allowed items-center border border-line bg-ink/5 px-4 font-mono text-xs text-ink/65"
                            : "inline-flex min-h-11 shrink-0 cursor-pointer items-center border border-ink bg-paper px-4 font-mono text-xs text-ink transition-colors hover:bg-ink hover:text-paper peer-focus-visible:outline-2 peer-focus-visible:outline-offset-2 peer-focus-visible:outline-focus-ring"
                        }
                      >
                        {file ? "重新选择文件" : "选择资料文件"}
                      </label>
                      <span className="min-w-0 flex-1 break-all font-mono text-xs text-ink/70">
                        {file ? `已选：${file.name}（${formatFileSize(file.size)}）` : "尚未选择文件"}
                      </span>
                    </div>
                    <p id="submission-file-hint" className="mt-1 font-mono text-xs text-ink/60">
                      支持格式：pdf、pptx、ppt、docx、md、txt、zip；上限 {formatFileSize(MAX_SUBMISSION_BYTES)}
                    </p>
                  </div>

                  {/* Course & material type */}
                  <div className="grid gap-3 sm:grid-cols-2">
                    <div>
                      <label
                        htmlFor="submission-subject"
                        className="mb-1 block font-mono text-xs text-ink/70"
                      >
                        课程名称（必填）
                      </label>
                      <Combobox
                        id="submission-subject"
                        allowCustomValue
                        customValuePrefix="使用新课程："
                        value={subject}
                        disabled={isBusy}
                        options={subjectOptions}
                        onValueChange={(next) => {
                          setSubject(next);
                          resetAttemptKeys();
                        }}
                        placeholder="如：高等数学 / 数据结构"
                        emptyMessage="无匹配课程，可直接输入新课程名"
                      />
                    </div>

                    <div>
                      <label
                        htmlFor="submission-type"
                        className="mb-1 block font-mono text-xs text-ink/70"
                      >
                        资料类型（必填）
                      </label>
                      <Select
                        id="submission-type"
                        value={materialType}
                        disabled={isBusy}
                        options={MATERIAL_TYPE_OPTIONS}
                        onValueChange={(nextValue) => {
                          const next = nextValue as MaterialType;
                          setMaterialType(next);
                          if (next === "textbook") {
                            setLicenseStatus("authorized-redistribution");
                          }
                          resetAttemptKeys();
                        }}
                        triggerClassName="border-line bg-paper text-sm"
                      />
                    </div>
                  </div>

                  {/* Title */}
                  <div>
                    <label
                      htmlFor="submission-title"
                      className="mb-1 block font-mono text-xs text-ink/70"
                    >
                      资料标题（必填）
                    </label>
                    <input
                      id="submission-title"
                      type="text"
                      value={title}
                      disabled={isBusy}
                      onChange={(e) => {
                        setTitle(e.target.value);
                        setTitleEdited(true);
                        resetAttemptKeys();
                      }}
                      placeholder="如：高等数学上册期末重点梳理"
                      className="min-h-11 w-full border border-line bg-paper px-3 py-2 text-sm text-ink outline-none focus:border-ink"
                    />
                  </div>

                  {/* Optional year & college */}
                  <div className="grid gap-3 sm:grid-cols-2">
                    <div>
                      <label
                        htmlFor="submission-year"
                        className="mb-1 block font-mono text-xs text-ink/70"
                      >
                        学年 / 年份（选填）
                      </label>
                      <input
                        id="submission-year"
                        type="text"
                        value={year}
                        disabled={isBusy}
                        onChange={(e) => {
                          setYear(e.target.value);
                          resetAttemptKeys();
                        }}
                        placeholder="如：2025 秋"
                        className="min-h-11 w-full border border-line bg-paper px-3 py-2 text-sm text-ink outline-none focus:border-ink"
                      />
                    </div>
                    <div>
                      <label
                        htmlFor="submission-college"
                        className="mb-1 block font-mono text-xs text-ink/70"
                      >
                        开课学院（选填）
                      </label>
                      <input
                        id="submission-college"
                        type="text"
                        value={college}
                        disabled={isBusy}
                        onChange={(e) => {
                          setCollege(e.target.value);
                          resetAttemptKeys();
                        }}
                        placeholder="如：计算机与信息工程学院"
                        className="min-h-11 w-full border border-line bg-paper px-3 py-2 text-sm text-ink outline-none focus:border-ink"
                      />
                    </div>
                  </div>

                  {/* Source type & license status */}
                  <div className="grid gap-3 sm:grid-cols-2">
                    <div>
                      <label
                        htmlFor="submission-source-type"
                        className="mb-1 block font-mono text-xs text-ink/70"
                      >
                        资料来源类别（必填）
                      </label>
                      <Select
                        id="submission-source-type"
                        value={sourceType}
                        disabled={isBusy}
                        options={SUBMISSION_SOURCE_TYPE_OPTIONS}
                        onValueChange={(nextValue) => {
                          setSourceType(nextValue as LibrarySubmissionSourceType);
                          resetAttemptKeys();
                        }}
                        triggerClassName="border-line bg-paper text-sm"
                      />
                    </div>

                    <div>
                      <label
                        htmlFor="submission-license-status"
                        className="mb-1 block font-mono text-xs text-ink/70"
                      >
                        分享授权边界（必填）
                      </label>
                      <Select
                        id="submission-license-status"
                        value={licenseStatus}
                        disabled={isBusy}
                        options={SUBMISSION_LICENSE_STATUS_OPTIONS}
                        onValueChange={(nextValue) => {
                          setLicenseStatus(nextValue as LibrarySubmissionLicenseStatus);
                          resetAttemptKeys();
                        }}
                        triggerClassName="border-line bg-paper text-sm"
                      />
                    </div>
                  </div>

                  {materialType === "textbook" ? (
                    <div className="border border-accent bg-accent/5 p-3 text-xs leading-6 text-ink/75">
                      <p className="font-mono font-medium text-accent-text">电子版教材合规提醒</p>
                      <p className="mt-1">
                        电子版教材仅收录有明确公开再分发授权的版本（如开源教材、作者或出版社授权公开版本）。请选择「已获公开再分发授权」，并在下方来源说明中写明授权出处。
                      </p>
                    </div>
                  ) : null}

                  {/* Source note (single line) */}
                  <div>
                    <label
                      htmlFor="submission-source-note"
                      className="mb-1 block font-mono text-xs text-ink/70"
                    >
                      来源说明（必填，单行填写，勿留个人联系方式）
                    </label>
                    <input
                      id="submission-source-note"
                      type="text"
                      value={sourceNote}
                      disabled={isBusy}
                      onChange={(e) => {
                        setSourceNote(e.target.value.replace(/\r?\n+/g, " "));
                        resetAttemptKeys();
                      }}
                      placeholder="如：2025 秋季学期本人课堂复习整理，已去除姓名与学号"
                      className="min-h-11 w-full border border-line bg-paper px-3 py-2 text-sm text-ink outline-none focus:border-ink"
                    />
                  </div>

                  {/* Attribution */}
                  <fieldset className="space-y-3 border border-line p-3.5">
                    <legend className="px-1 font-mono text-xs text-ink/70">署名与榜单展示</legend>
                    <div className="grid gap-3 sm:grid-cols-2">
                      <div>
                        <label
                          htmlFor="submission-attribution-mode"
                          className="mb-1 block font-mono text-xs text-ink/70"
                        >
                          署名方式
                        </label>
                        <Select
                          id="submission-attribution-mode"
                          value={attributionMode}
                          disabled={isBusy}
                          options={ATTRIBUTION_MODE_OPTIONS}
                          onValueChange={(nextValue) => {
                            setAttributionMode(
                              nextValue as LibrarySubmissionAttributionMode
                            );
                            resetAttemptKeys();
                          }}
                          triggerClassName="border-line bg-paper text-sm"
                        />
                      </div>
                      <div>
                        <label
                          htmlFor="submission-attribution-role"
                          className="mb-1 block font-mono text-xs text-ink/70"
                        >
                          贡献角色
                        </label>
                        <Select
                          id="submission-attribution-role"
                          value={attributionRole}
                          disabled={isBusy}
                          options={ATTRIBUTION_ROLE_OPTIONS}
                          onValueChange={(nextValue) => {
                            setAttributionRole(
                              nextValue as LibrarySubmissionAttributionRole
                            );
                            resetAttemptKeys();
                          }}
                          triggerClassName="border-line bg-paper text-sm"
                        />
                      </div>
                    </div>

                    {attributionMode === "named" ? (
                      <div>
                        <label
                          htmlFor="submission-display-name"
                          className="mb-1 block font-mono text-xs text-ink/70"
                        >
                          公开署名（必填，勿填真实手机号、邮箱、QQ、微信号或学号）
                        </label>
                        <input
                          id="submission-display-name"
                          type="text"
                          value={publicDisplayName}
                          disabled={isBusy}
                          onChange={(e) => {
                            setPublicDisplayNameInput(e.target.value);
                            resetAttemptKeys();
                          }}
                          placeholder="如：河大某同学 / 数学学习小组"
                          className="min-h-11 w-full border border-line bg-paper px-3 py-2 text-sm text-ink outline-none focus:border-ink"
                        />
                      </div>
                    ) : (
                      <p className="font-mono text-xs text-ink/60">
                        匿名投稿不会在资料详情页显示署名，排行榜以「匿名同学 #xxxx」展示。
                      </p>
                    )}
                  </fieldset>

                  {/* Required confirmations */}
                  <div className="space-y-2 text-xs leading-6 text-ink/75">
                    <label className="flex min-h-11 cursor-pointer items-start gap-2.5">
                      <input
                        type="checkbox"
                        checked={noPiiConfirmed}
                        disabled={isBusy}
                        onChange={(e) => setNoPiiConfirmed(e.target.checked)}
                        className="mt-1 size-4 shrink-0 accent-ink"
                      />
                      <span>
                        我确认资料正文、文件名及来源说明中不包含个人姓名、学号、手机号、邮箱等隐私信息。
                      </span>
                    </label>
                    <label className="flex min-h-11 cursor-pointer items-start gap-2.5">
                      <input
                        type="checkbox"
                        checked={copyrightConfirmed}
                        disabled={isBusy}
                        onChange={(e) => setCopyrightConfirmed(e.target.checked)}
                        className="mt-1 size-4 shrink-0 accent-ink"
                      />
                      <span>
                        我确认资料来源合法、不侵犯他人知识产权，并知晓审核通过后将公开发布供全校同学免费下载。
                      </span>
                    </label>
                  </div>

                  {/* Step progress */}
                  {isBusy ? (
                    <div
                      data-library-upload-progress
                      aria-live="polite"
                      className="border border-line bg-ink/5 p-3.5 font-mono text-xs text-ink"
                    >
                      <div className="flex items-center justify-between gap-2">
                        <span>
                          {step === "hashing" && "1/4 正在计算文件校验摘要（SHA-256）…"}
                          {step === "intent" && "2/4 正在申请直传凭证…"}
                          {step === "uploading" && `3/4 正在直传文件… ${uploadPercent}%`}
                          {step === "finalizing" && "4/4 正在核验文件完整性并提交审核…"}
                        </span>
                        {step === "uploading" ? <span>{uploadPercent}%</span> : null}
                      </div>
                      <div className="mt-2 h-1.5 w-full bg-line">
                        <div
                          className="h-full bg-ink transition-[width] duration-150"
                          style={{
                            width:
                              step === "hashing"
                                ? "15%"
                                : step === "intent"
                                  ? "30%"
                                  : step === "uploading"
                                    ? `${Math.max(30, Math.round(30 + uploadPercent * 0.55))}%`
                                    : "92%",
                          }}
                        />
                      </div>
                    </div>
                  ) : null}

                  {formError ? (
                    <p
                      ref={errorRef}
                      role="alert"
                      data-library-submit-error
                      className="border border-accent bg-accent/5 px-3.5 py-2.5 text-sm leading-6 text-accent-text"
                    >
                      {formError}
                    </p>
                  ) : null}

                  <div className="flex flex-wrap items-center justify-end gap-3 border-t border-line pt-4">
                    <button
                      type="submit"
                      disabled={isBusy}
                      className="inline-flex min-h-11 items-center border border-ink bg-ink px-5 font-mono text-xs text-paper transition-[transform,color,background-color,border-color] duration-150 ease-out hover:border-accent hover:bg-accent hover:text-ink active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-focus-ring disabled:cursor-wait disabled:opacity-60 motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100"
                    >
                      {isBusy ? "正在上传并校验…" : "提交资料审核"}
                    </button>
                  </div>
                </form>
              )}
            </TabsContent>

            <TabsContent value="mine" className="space-y-4">
              <div className="flex items-center justify-between gap-2">
                <p className="font-mono text-xs text-ink/60">
                  仅展示你本人提交的资料记录；审核通过并上架后可点击直达资料页。
                </p>
                <button
                  type="button"
                  onClick={() => void loadMine()}
                  disabled={mineRefreshing}
                  className="inline-flex min-h-11 shrink-0 items-center border border-line px-3 font-mono text-xs text-ink/75 transition-colors hover:border-ink hover:text-ink focus-visible:outline-2 focus-visible:outline-focus-ring disabled:opacity-50"
                >
                  {mineRefreshing ? "刷新中…" : "刷新"}
                </button>
              </div>

              {mineError ? (
                <p
                  role="alert"
                  className="border border-accent bg-accent/5 px-3.5 py-2.5 text-sm leading-6 text-accent-text"
                >
                  {mineError}
                </p>
              ) : null}

              {(!mineLoaded || mineRefreshing) && mySubmissions.length === 0 ? (
                <p className="border border-line py-8 text-center font-mono text-xs text-ink/60">
                  正在加载我的投稿…
                </p>
              ) : mySubmissions.length === 0 ? (
                <div className="border-y border-line py-8 text-center">
                  <p className="font-display text-base font-bold text-ink">还没有投稿记录</p>
                  <p className="mt-1 text-xs text-ink/60">
                    点击下方按钮即可上传你的笔记、课件或往年真题。
                  </p>
                  <button
                    type="button"
                    onClick={() => onTabChange("upload")}
                    className="mt-4 inline-flex min-h-11 items-center border border-ink bg-ink px-4 font-mono text-xs text-paper transition-colors hover:border-accent hover:bg-accent hover:text-ink focus-visible:outline-2 focus-visible:outline-focus-ring"
                  >
                    去上传第一份资料
                  </button>
                </div>
              ) : (
                <ul className="border-t border-ink">
                  {mySubmissions.map((item) => {
                    const statusMeta = SUBMISSION_STATUS_META[item.status] ?? {
                      label: item.status,
                      tone: "neutral" as const,
                    };
                    const typeName = MATERIAL_TYPES[item.material_type]?.name ?? item.material_type;
                    const prUrl = safeGithubPrUrl(item.github_pr_url);
                    const canWithdraw =
                      item.status === "uploading" || item.status === "pending_review";
                    return (
                      <li key={item.id} className="border-b border-line py-4">
                        <div className="flex flex-wrap items-start justify-between gap-2">
                          <div className="min-w-0 flex-1">
                            <div className="flex flex-wrap items-center gap-2">
                              <span className="font-display text-base font-bold text-ink">
                                {item.title}
                              </span>
                              <span
                                className={
                                  statusMeta.tone === "ink"
                                    ? "border border-ink bg-ink px-2 py-0.5 font-mono text-xs text-paper"
                                    : statusMeta.tone === "accent"
                                      ? "border border-accent px-2 py-0.5 font-mono text-xs text-accent-text"
                                      : "border border-line px-2 py-0.5 font-mono text-xs text-ink/70"
                                }
                              >
                                {statusMeta.label}
                              </span>
                            </div>
                            <p className="mt-1 font-mono text-xs text-ink/60">
                              {item.subject} · {typeName} · {formatFileSize(item.byte_size)} ·{" "}
                              {formatTimestamp(item.created_at)}
                            </p>
                          </div>

                          {canWithdraw ? (
                            <button
                              type="button"
                              disabled={withdrawingId === item.id}
                              onClick={() => void handleWithdraw(item)}
                              className="inline-flex min-h-11 shrink-0 items-center border border-line px-3 font-mono text-xs text-ink/75 transition-colors hover:border-ink hover:text-ink focus-visible:outline-2 focus-visible:outline-focus-ring disabled:opacity-50"
                            >
                              {withdrawingId === item.id ? "撤回中…" : "撤回投稿"}
                            </button>
                          ) : null}
                        </div>

                        {item.status === "rejected" && item.review_note ? (
                          <p className="mt-2 border-l-2 border-accent pl-3 text-xs leading-6 text-ink/75">
                            驳回说明：{item.review_note}
                          </p>
                        ) : null}

                        <div className="mt-2 flex flex-wrap items-center gap-3 font-mono text-xs">
                          {item.status === "published" && item.published_material_id ? (
                            <Link
                              href={`/library/item/${encodeURIComponent(item.published_material_id)}`}
                              onClick={() => onOpenChange(false)}
                              className="inline-flex min-h-11 items-center text-accent-text underline underline-offset-4 hover:text-ink"
                            >
                              查看已上架资料 →
                            </Link>
                          ) : null}
                          {prUrl ? (
                            <a
                              href={prUrl}
                              target="_blank"
                              rel="noopener noreferrer"
                              className="inline-flex min-h-11 items-center text-ink/70 underline underline-offset-4 hover:text-accent-text"
                            >
                              查看收录进度{item.github_pr_number ? ` (#${item.github_pr_number})` : ""} ↗
                            </a>
                          ) : null}
                        </div>
                      </li>
                    );
                  })}
                </ul>
              )}
            </TabsContent>
          </Tabs>
        )}
      </DialogContent>
    </Dialog>
  );
}
