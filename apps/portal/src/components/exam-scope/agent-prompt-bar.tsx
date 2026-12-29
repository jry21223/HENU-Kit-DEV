"use client";

import Link from "next/link";
import { useState } from "react";
import { DisclosurePanel } from "@/components/disclosure-panel";
import { InviteCopyButton } from "@/components/invite-copy-button";
import {
  buildExamScopeAgentPrompt,
  type ExamScopeAgentPromptInput,
} from "@/lib/exam-scope/submission";
import { cn } from "@/lib/cn";

export function AgentPromptBar({
  variant = "exam-scope",
  promptContext,
  onNavigateAway,
  className,
}: {
  variant?: "exam-scope" | "library";
  promptContext?: ExamScopeAgentPromptInput;
  onNavigateAway?: () => void;
  className?: string;
}) {
  const [previewOpen, setPreviewOpen] = useState(false);
  const promptText = buildExamScopeAgentPrompt(promptContext);
  const previewId =
    variant === "library"
      ? "library-agent-prompt-preview"
      : "exam-scope-agent-prompt-preview";

  const headline =
    variant === "library"
      ? "考试范围可复制提示词让 Agent 通过 MCP 代填；PDF/DOCX 资料文件上传暂需在此人工提交（暂无 MCP 上传工具）。"
      : "有 AI 助手？复制提示词让 Agent 走 MCP 代填";

  return (
    <div
      data-testid={
        variant === "library"
          ? "library-agent-prompt-bar"
          : "exam-scope-agent-prompt-bar"
      }
      className={cn(
        "border border-line border-l-2 border-l-ink bg-paper-raised",
        className
      )}
    >
      <div
        className={cn(
          "flex flex-col gap-1.5 px-3 py-2",
          variant === "exam-scope" &&
            "sm:flex-row sm:items-center sm:justify-between sm:gap-2"
        )}
      >
        <p className="min-w-0 flex-1 text-xs leading-5 text-ink/80">
          <span className="mr-1.5 font-mono font-medium text-accent-text">
            MCP
          </span>
          <span>{headline}</span>
        </p>

        <div className="flex shrink-0 flex-wrap items-center gap-1.5">
          <InviteCopyButton
            getText={() => promptText}
            idleLabel={variant === "library" ? "复制范围提示词" : "复制给 Agent"}
            copiedLabel="已复制"
            ariaLabel={
              variant === "library"
                ? "复制考试范围 Agent MCP 提示词"
                : "复制给 Agent 的 MCP 填写提示词"
            }
            variant="outline"
            className="px-2.5"
          />
          <button
            type="button"
            aria-expanded={previewOpen}
            aria-controls={previewId}
            onClick={() => setPreviewOpen((prev) => !prev)}
            className="wall-btn inline-flex min-h-11 items-center gap-1 px-2 font-mono text-xs text-ink/70 hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100"
          >
            <span>{previewOpen ? "收起" : "预览"}</span>
            <span aria-hidden="true">{previewOpen ? "▴" : "▾"}</span>
          </button>
          {variant === "library" ? (
            <Link
              href="/exam-scope"
              onClick={onNavigateAway}
              className="wall-btn inline-flex min-h-11 items-center px-2 font-mono text-xs text-accent-text hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100"
            >
              范围墙 →
            </Link>
          ) : null}
        </div>
      </div>

      <DisclosurePanel id={previewId} open={previewOpen}>
        <div className="border-t border-line bg-paper px-3 py-2.5">
          <pre
            data-testid={
              variant === "library"
                ? "library-agent-prompt-text"
                : "exam-scope-agent-prompt-text"
            }
            className="max-h-48 overflow-auto whitespace-pre-wrap break-words font-mono text-xs leading-5 text-ink/85"
          >
            {promptText}
          </pre>
        </div>
      </DisclosurePanel>
    </div>
  );
}
