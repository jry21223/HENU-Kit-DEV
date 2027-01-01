"use client";

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import PracticePrintSheet from "@/components/practice/practice-print-sheet";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  formatPortalError,
  PortalUnauthorizedError,
  redirectToLogin,
} from "@/lib/api/client";
import type {
  PracticeReviewBankCount,
  PracticeReviewQuestion,
  PracticeReviewSource,
} from "@/lib/api/types";
import { cn } from "@/lib/cn";
import {
  buildExportDocument,
  buildExportFilename,
  buildReviewDocxBlob,
  fetchAllReviewQuestionsForExport,
  MAX_EXPORT_QUESTIONS,
  reviewSourceLabel,
  triggerDocxDownload,
  type ReviewExportDocument,
  type ReviewExportLoadProgress,
  type ReviewExportMode,
} from "@/lib/practice/review-export";

export interface PracticeExportBankOption {
  bank_id: string;
  bank_name: string;
  count: number;
}

export interface PracticeExportDialogProps {
  source: PracticeReviewSource;
  /** Fixed bank scope (e.g. inside `/practice/favorites/[bank_id]`). */
  lockedBank?: PracticeExportBankOption;
  /** Available bank choices when exporting from an overview page. */
  bankOptions?: PracticeExportBankOption[];
  /** Currently selected bank filter on the parent page (`""` = all banks). */
  initialBankID?: string;
  /** Total exportable question count for the current scope. */
  availableCount: number;
  /** Optional custom button label. */
  triggerLabel?: string;
  /** Optional extra className for the trigger button. */
  triggerClassName?: string;
}

type ExportAction = "pdf" | "preview" | "docx" | null;

export default function PracticeExportDialog({
  source,
  lockedBank,
  bankOptions = [],
  initialBankID = "",
  availableCount,
  triggerLabel = "导出 PDF / Word",
  triggerClassName,
}: PracticeExportDialogProps) {
  const [open, setOpen] = useState(false);
  const [selectedBankID, setSelectedBankID] = useState(lockedBank?.bank_id ?? initialBankID);
  const [mode, setMode] = useState<ReviewExportMode>("with_answers");
  const [includeAnswerSheet, setIncludeAnswerSheet] = useState(true);
  const [busyAction, setBusyAction] = useState<ExportAction>(null);
  const [progress, setProgress] = useState<ReviewExportLoadProgress | null>(null);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);
  const [statusMessage, setStatusMessage] = useState<string | null>(null);
  const [printDocument, setPrintDocument] = useState<ReviewExportDocument | null>(null);
  const [previewOpen, setPreviewOpen] = useState(false);

  const abortRef = useRef<AbortController | null>(null);
  const cacheRef = useRef<Map<string, { items: PracticeReviewQuestion[]; totalAvailable: number; banks: PracticeReviewBankCount[] }>>(
    new Map()
  );

  // Sync bank selection when dialog opens.
  const handleOpenChange = (nextOpen: boolean) => {
    if (nextOpen) {
      setSelectedBankID(lockedBank?.bank_id ?? initialBankID);
      setErrorMessage(null);
      setStatusMessage(null);
    } else {
      abortRef.current?.abort();
      abortRef.current = null;
      setBusyAction(null);
      setProgress(null);
    }
    setOpen(nextOpen);
  };

  useEffect(() => {
    return () => {
      abortRef.current?.abort();
      document.body.classList.remove("practice-print-active");
    };
  }, []);

  const normalizedBankOptions = useMemo(() => {
    if (lockedBank) return [lockedBank];
    return bankOptions.filter((b) => b.count > 0);
  }, [lockedBank, bankOptions]);

  const activeScope = useMemo(() => {
    if (lockedBank) {
      return {
        bankID: lockedBank.bank_id,
        bankName: lockedBank.bank_name,
        count: lockedBank.count,
      };
    }
    if (selectedBankID) {
      const found = normalizedBankOptions.find((b) => b.bank_id === selectedBankID);
      if (found) {
        return {
          bankID: found.bank_id,
          bankName: found.bank_name,
          count: found.count,
        };
      }
    }
    const sum = normalizedBankOptions.reduce((acc, item) => acc + item.count, 0);
    return {
      bankID: "",
      bankName: "全部题库",
      count: sum > 0 ? sum : availableCount,
    };
  }, [lockedBank, selectedBankID, normalizedBankOptions, availableCount]);

  const sourceLabel = reviewSourceLabel(source);
  const canTrigger = availableCount > 0;
  const canExportScope = activeScope.count > 0 && busyAction === null;

  const loadQuestions = useCallback(
    async (bankID: string) => {
      const cacheKey = `${source}:${bankID || "all"}`;
      const cached = cacheRef.current.get(cacheKey);
      if (cached) {
        return cached;
      }
      abortRef.current?.abort();
      const controller = new AbortController();
      abortRef.current = controller;
      const result = await fetchAllReviewQuestionsForExport({
        source,
        bankID: bankID || undefined,
        signal: controller.signal,
        onProgress: (p) => setProgress(p),
      });
      cacheRef.current.set(cacheKey, {
        items: result.items,
        totalAvailable: result.totalAvailable,
        banks: result.banks,
      });
      return result;
    },
    [source]
  );

  const runPrint = useCallback((doc: ReviewExportDocument) => {
    setPrintDocument(doc);
    document.body.classList.add("practice-print-active");

    const cleanup = () => {
      document.body.classList.remove("practice-print-active");
      window.removeEventListener("afterprint", cleanup);
    };
    window.addEventListener("afterprint", cleanup);

    const waitFonts = document.fonts?.ready ?? Promise.resolve();
    void waitFonts.finally(() => {
      window.requestAnimationFrame(() => {
        window.requestAnimationFrame(() => {
          window.print();
          // Fallback cleanup in headless/print-cancelled environments where afterprint may be delayed.
          window.setTimeout(cleanup, 1500);
        });
      });
    });
  }, []);

  const handleExport = async (action: Exclude<ExportAction, null>) => {
    if (!canExportScope) return;
    setBusyAction(action);
    setErrorMessage(null);
    setStatusMessage(null);
    setProgress(null);

    try {
      const loaded = await loadQuestions(activeScope.bankID);
      if (loaded.items.length === 0) {
        setErrorMessage("当前筛选范围内暂无可导出题目，请更换题库范围后重试。");
        return;
      }

      const doc = buildExportDocument(loaded.items, {
        source,
        bankID: activeScope.bankID || undefined,
        bankName: activeScope.bankName,
        mode,
        includeAnswerSheet: mode === "questions_only" ? includeAnswerSheet : false,
        totalAvailable: loaded.totalAvailable,
      });

      if (action === "docx") {
        const filename = buildExportFilename({
          source,
          bankName: activeScope.bankName,
          extension: "docx",
        });
        const blob = buildReviewDocxBlob(doc);
        triggerDocxDownload(blob, filename);
        setStatusMessage(`已生成 Word 文档（共 ${doc.totalCount} 题）：${filename}`);
      } else if (action === "preview") {
        setPrintDocument(doc);
        setPreviewOpen(true);
        setStatusMessage(`已准备好 ${doc.totalCount} 道题的打印排版预览。`);
      } else {
        setStatusMessage(`已打开系统打印面板（共 ${doc.totalCount} 题），请选择「另存为 PDF」或直接打印。`);
        runPrint(doc);
      }
    } catch (error) {
      if (error instanceof DOMException && error.name === "AbortError") {
        return;
      }
      if (error instanceof PortalUnauthorizedError) {
        redirectToLogin(window.location.pathname + window.location.search);
        return;
      }
      setErrorMessage(formatPortalError(error));
    } finally {
      setBusyAction(null);
      setProgress(null);
    }
  };

  const printPortal =
    typeof document !== "undefined" && printDocument
      ? createPortal(
          <div className="practice-print-root" aria-hidden={!previewOpen}>
            <PracticePrintSheet document={printDocument} />
          </div>,
          document.body
        )
      : null;

  return (
    <>
      <button
        type="button"
        data-testid={`practice-export-trigger-${source}`}
        disabled={!canTrigger}
        onClick={() => handleOpenChange(true)}
        className={cn(
          "inline-flex min-h-11 items-center justify-center border px-4 py-2.5 font-mono text-xs transition-colors focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring",
          canTrigger
            ? "border-ink bg-paper-raised text-ink hover:border-accent hover:bg-accent hover:text-ink"
            : "cursor-not-allowed border-line bg-transparent text-ink/35",
          triggerClassName
        )}
      >
        {triggerLabel}
      </button>

      <Dialog open={open} onOpenChange={handleOpenChange}>
        <DialogContent
          data-testid="practice-export-dialog"
          className="w-[min(94vw,38rem)]"
        >
          <DialogHeader>
            <p className="font-mono text-xs text-ink/60">
              <span className="tracking-widest text-accent-text">EXPORT</span>
              <span className="mx-2">/</span>
              {sourceLabel}导出
            </p>
            <DialogTitle className="mt-1.5">导出{sourceLabel}（PDF / Word）</DialogTitle>
            <DialogDescription>
              纯浏览器本地排版生成，公式与代码块完整保真，支持复习版与自测卷双模式。
            </DialogDescription>
          </DialogHeader>

          {/* Scope selector */}
          <div className="mt-5 border border-line bg-paper-raised p-4">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="font-mono text-xs font-medium text-ink">导出范围</span>
              <span
                data-testid="practice-export-count"
                className="font-mono text-xs font-medium text-accent-text"
              >
                本次将导出 {Math.min(activeScope.count, MAX_EXPORT_QUESTIONS)} 道题
              </span>
            </div>

            {lockedBank ? (
              <p className="mt-2 text-sm text-ink">
                {lockedBank.bank_name}
                <span className="ml-2 font-mono text-xs text-ink/60">
                  （{lockedBank.count} 题可用）
                </span>
              </p>
            ) : normalizedBankOptions.length > 0 ? (
              <div className="mt-3 flex flex-wrap gap-2" role="group" aria-label="选择题库范围">
                <button
                  type="button"
                  onClick={() => {
                    setSelectedBankID("");
                    setErrorMessage(null);
                  }}
                  aria-pressed={selectedBankID === ""}
                  className={cn(
                    "min-h-11 border px-3 py-2 font-mono text-xs transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring",
                    selectedBankID === ""
                      ? "border-ink bg-ink text-paper"
                      : "border-ink/25 bg-paper text-ink hover:border-ink"
                  )}
                >
                  全部题库（{normalizedBankOptions.reduce((sum, item) => sum + item.count, 0)}）
                </button>
                {normalizedBankOptions.map((bank) => {
                  const active = selectedBankID === bank.bank_id;
                  return (
                    <button
                      key={bank.bank_id}
                      type="button"
                      onClick={() => {
                        setSelectedBankID(bank.bank_id);
                        setErrorMessage(null);
                      }}
                      aria-pressed={active}
                      className={cn(
                        "min-h-11 border px-3 py-2 font-mono text-xs transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring",
                        active
                          ? "border-ink bg-ink text-paper"
                          : "border-ink/25 bg-paper text-ink hover:border-ink"
                      )}
                    >
                      {bank.bank_name}（{bank.count}）
                    </button>
                  );
                })}
              </div>
            ) : (
              <p className="mt-2 text-xs text-ink/65">当前筛选范围内暂无可导出题目。</p>
            )}

            {activeScope.count > MAX_EXPORT_QUESTIONS && (
              <p className="mt-2.5 font-mono text-xs text-accent-text">
                当前范围共 {activeScope.count} 题，单次最多导出 {MAX_EXPORT_QUESTIONS} 题，建议按题库筛选后分批导出。
              </p>
            )}
          </div>

          {/* Dual mode selector */}
          <fieldset className="mt-4">
            <legend className="font-mono text-xs font-medium text-ink">导出模式</legend>
            <div className="mt-2.5 grid gap-3 sm:grid-cols-2">
              <label
                className={cn(
                  "flex min-h-11 cursor-pointer flex-col border p-3.5 transition-colors",
                  mode === "with_answers"
                    ? "border-ink bg-accent/5"
                    : "border-line bg-paper-raised hover:border-ink/40"
                )}
              >
                <span className="flex items-center gap-2 text-sm font-medium text-ink">
                  <input
                    type="radio"
                    name={`export-mode-${source}`}
                    value="with_answers"
                    checked={mode === "with_answers"}
                    onChange={() => setMode("with_answers")}
                    className="size-4 accent-ink focus-visible:outline-2 focus-visible:outline-focus-ring"
                  />
                  含答案与解析复习版
                </span>
                <span className="mt-1.5 pl-6 text-xs leading-5 text-ink/65">
                  每道题附参考答案与解析，无解析的题目自动省略，适合考前集中复盘。
                </span>
              </label>

              <label
                className={cn(
                  "flex min-h-11 cursor-pointer flex-col border p-3.5 transition-colors",
                  mode === "questions_only"
                    ? "border-ink bg-accent/5"
                    : "border-line bg-paper-raised hover:border-ink/40"
                )}
              >
                <span className="flex items-center gap-2 text-sm font-medium text-ink">
                  <input
                    type="radio"
                    name={`export-mode-${source}`}
                    value="questions_only"
                    checked={mode === "questions_only"}
                    onChange={() => setMode("questions_only")}
                    className="size-4 accent-ink focus-visible:outline-2 focus-visible:outline-focus-ring"
                  />
                  仅题目自测卷版
                </span>
                <span className="mt-1.5 pl-6 text-xs leading-5 text-ink/65">
                  正文只保留题号、题型、题干与选项，不泄露答案，适合打印模拟自测。
                </span>
              </label>
            </div>

            {mode === "questions_only" && (
              <label className="mt-3 flex min-h-11 cursor-pointer items-center gap-2.5 border border-line bg-paper-raised px-3.5 py-2.5 text-xs text-ink">
                <input
                  type="checkbox"
                  data-testid="practice-export-answer-sheet-toggle"
                  checked={includeAnswerSheet}
                  onChange={(e) => setIncludeAnswerSheet(e.target.checked)}
                  className="size-4 accent-ink focus-visible:outline-2 focus-visible:outline-focus-ring"
                />
                <span>在文末另起一页附「参考答案速查区」（取消勾选则导出纯空白卷）</span>
              </label>
            )}
          </fieldset>

          {/* Progress / Errors / Status */}
          {busyAction && (
            <p
              role="status"
              data-testid="practice-export-loading"
              className="mt-4 border border-line bg-paper-raised px-3.5 py-2.5 font-mono text-xs text-ink/70"
            >
              {progress
                ? `正在整理题目（${progress.loaded} / ${progress.total}）…`
                : "正在读取完整题目与解析…"}
            </p>
          )}

          {errorMessage && (
            <p
              role="alert"
              data-testid="practice-export-error"
              className="mt-4 border border-accent bg-accent/5 px-3.5 py-2.5 font-mono text-xs text-accent-text"
            >
              {errorMessage}
            </p>
          )}

          <div role="status" className="mt-3 min-h-5">
            {statusMessage && !busyAction && !errorMessage && (
              <p
                data-testid="practice-export-status"
                className="font-mono text-xs text-ink/70"
              >
                {statusMessage}
              </p>
            )}
          </div>

          {/* Action buttons */}
          <div className="mt-4 flex flex-wrap items-center gap-3 border-t border-line pt-4">
            <button
              type="button"
              data-testid="practice-export-pdf-btn"
              disabled={!canExportScope}
              onClick={() => void handleExport("pdf")}
              className={cn(
                "min-h-11 flex-1 border px-4 py-2.5 font-mono text-xs font-medium transition-colors focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring",
                canExportScope
                  ? "border-ink bg-ink text-paper hover:border-accent hover:bg-accent hover:text-ink"
                  : "cursor-not-allowed border-line text-ink/35"
              )}
            >
              {busyAction === "pdf" ? "正在准备打印…" : "导出 PDF（打印排版）"}
            </button>

            <button
              type="button"
              data-testid="practice-export-docx-btn"
              disabled={!canExportScope}
              onClick={() => void handleExport("docx")}
              className={cn(
                "min-h-11 flex-1 border px-4 py-2.5 font-mono text-xs font-medium transition-colors focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring",
                canExportScope
                  ? "border-accent bg-accent text-ink hover:border-ink hover:bg-ink hover:text-paper"
                  : "cursor-not-allowed border-line text-ink/35"
              )}
            >
              {busyAction === "docx" ? "正在生成 Word…" : "下载 Word（.docx）"}
            </button>

            <button
              type="button"
              data-testid="practice-export-preview-btn"
              disabled={!canExportScope}
              onClick={() => void handleExport("preview")}
              className={cn(
                "min-h-11 w-full border px-4 py-2.5 font-mono text-xs transition-colors sm:w-auto focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring",
                canExportScope
                  ? "border-ink/40 bg-paper-raised text-ink hover:border-ink"
                  : "cursor-not-allowed border-line text-ink/35"
              )}
            >
              {busyAction === "preview" ? "加载预览…" : "预览排版"}
            </button>
          </div>
        </DialogContent>
      </Dialog>

      {/* Print Preview Dialog */}
      <Dialog open={previewOpen} onOpenChange={setPreviewOpen}>
        <DialogContent
          data-testid="practice-print-preview-dialog"
          className="w-[min(96vw,56rem)]"
          bodyClassName="flex flex-col overflow-hidden p-0"
        >
          <div className="shrink-0 flex flex-wrap items-center justify-between gap-3 border-b border-ink bg-paper px-5 py-3.5 pr-16">
            <div>
              <DialogTitle className="text-base">A4 打印排版预览</DialogTitle>
              <DialogDescription className="mt-0.5 text-xs">
                以下版面即为导出 PDF 时的实际印刷效果，已隐藏网站导航与按钮。
              </DialogDescription>
            </div>
            {printDocument && (
              <button
                type="button"
                data-testid="practice-preview-trigger-print"
                onClick={() => runPrint(printDocument)}
                className="min-h-11 border border-ink bg-ink px-4 py-2 font-mono text-xs text-paper transition-colors hover:border-accent hover:bg-accent hover:text-ink focus-visible:outline-2 focus-visible:outline-focus-ring"
              >
                打印 / 另存为 PDF
              </button>
            )}
          </div>
          <div className="min-h-0 flex-1 overflow-y-auto bg-paper p-4 sm:p-6">
            {printDocument && (
              <div className="border border-ink/25 bg-paper-raised p-5 sm:p-8">
                <PracticePrintSheet document={printDocument} preview />
              </div>
            )}
          </div>
        </DialogContent>
      </Dialog>

      {printPortal}
    </>
  );
}
