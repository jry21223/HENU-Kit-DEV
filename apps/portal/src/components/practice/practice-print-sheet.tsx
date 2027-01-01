"use client";

import QuestionMarkdown from "@/components/practice/question-markdown";
import {
  EXPORT_FOOTER_TEXT,
  EXPORT_WATERMARK_PRIMARY,
  EXPORT_WATERMARK_SECONDARY,
  formatReferenceAnswer,
  hasQuestionAnalysis,
  optionLetter,
  questionTypeLabel,
  type ReviewExportDocument,
} from "@/lib/practice/review-export";

function WatermarkStamp({ x, y }: { x: number; y: number }) {
  return (
    <g transform={`translate(${x} ${y}) rotate(-26)`}>
      <text
        x="0"
        y="0"
        textAnchor="middle"
        fill="currentColor"
        fillOpacity="0.078"
        fontSize="14"
        fontWeight="600"
        letterSpacing="0.06em"
        fontFamily='"IBM Plex Mono", "Space Grotesk", "PingFang SC", "Microsoft YaHei", sans-serif'
      >
        {EXPORT_WATERMARK_PRIMARY}
      </text>
      <text
        x="0"
        y="19"
        textAnchor="middle"
        fill="currentColor"
        fillOpacity="0.06"
        fontSize="12"
        fontWeight="400"
        fontFamily='"PingFang SC", "Microsoft YaHei", sans-serif'
      >
        {EXPORT_WATERMARK_SECONDARY}
      </text>
    </g>
  );
}

export default function PracticePrintSheet({
  document: doc,
  preview = false,
}: {
  document: ReviewExportDocument;
  preview?: boolean;
}) {
  const watermarkPatternId = preview
    ? "hk-practice-watermark-preview"
    : "hk-practice-watermark-print";

  return (
    <article
      data-testid={preview ? "practice-print-preview-sheet" : "practice-print-sheet"}
      className="practice-print-sheet relative mx-auto max-w-[210mm] overflow-hidden bg-paper-raised text-ink"
    >
      {/* Repeating diagonal vector watermark: repeats on every printed PDF page via fixed print layer */}
      <div
        aria-hidden="true"
        data-testid={preview ? "practice-print-preview-watermark" : "practice-print-watermark"}
        className="practice-print-watermark pointer-events-none select-none text-ink"
      >
        <svg className="h-full w-full" width="100%" height="100%" focusable="false">
          <defs>
            <pattern
              id={watermarkPatternId}
              width="460"
              height="300"
              patternUnits="userSpaceOnUse"
            >
              <WatermarkStamp x={115} y={80} />
              <WatermarkStamp x={345} y={230} />
            </pattern>
          </defs>
          <rect width="100%" height="100%" fill={`url(#${watermarkPatternId})`} />
        </svg>
      </div>

      <div className="practice-print-content relative z-10">
      {/* Print Header */}
      <header className="border-b-2 border-ink pb-4">
        <div className="flex flex-wrap items-baseline justify-between gap-3">
          <h1 className="font-display text-2xl font-bold tracking-tight text-ink">
            {doc.title}
          </h1>
          <span className="border border-ink px-2 py-0.5 font-mono text-xs font-medium text-ink">
            {doc.modeLabel}
          </span>
        </div>
        <div className="mt-2.5 flex flex-wrap gap-x-5 gap-y-1 font-mono text-xs text-ink/70">
          <span>题库范围：{doc.scopeLabel}</span>
          <span>
            共 {doc.totalCount} 题
            {doc.truncated ? `（总计 ${doc.totalAvailable} 题，已导出前 ${doc.totalCount} 题）` : ""}
          </span>
          <span>导出日期：{doc.exportedDate}</span>
          <span>出处：henukit.cn</span>
        </div>
      </header>

      {/* Questions List */}
      <ol className="mt-6 space-y-6">
        {doc.items.map((item, index) => {
          const numberText = String(index + 1).padStart(2, "0");
          const answerText = formatReferenceAnswer(item);
          const showAnalysis = hasQuestionAnalysis(item);
          const metaLabel = [item.bank_name, item.chapter].filter(Boolean).join(" · ");

          return (
            <li
              key={item.question_id}
              data-testid="practice-print-question"
              className="practice-print-question border-b border-line pb-5 last:border-b-0"
            >
              <div className="mb-2 flex flex-wrap items-center gap-2">
                <span className="font-mono text-sm font-bold text-ink">{numberText}.</span>
                <span className="border border-ink/50 px-1.5 py-0.5 font-mono text-xs text-ink">
                  {questionTypeLabel(item.type)}
                </span>
                {metaLabel && (
                  <span className="font-mono text-xs text-ink/60">{metaLabel}</span>
                )}
              </div>

              <div className="text-sm leading-7 text-ink">
                <QuestionMarkdown content={item.content} />
              </div>

              {(item.type === "single" || item.type === "multi") &&
                item.options &&
                item.options.length > 0 && (
                  <ul className="mt-3 space-y-1.5 pl-4 text-sm leading-6 text-ink">
                    {item.options.map((option, optIndex) => (
                      <li key={optIndex} className="flex items-start gap-2">
                        <span className="shrink-0 font-mono text-xs font-bold leading-6 text-ink">
                          {optionLetter(optIndex)}.
                        </span>
                        <div className="min-w-0 flex-1">
                          <QuestionMarkdown content={option} option />
                        </div>
                      </li>
                    ))}
                  </ul>
                )}

              {item.type === "judge" && (
                <p className="mt-3 pl-4 font-mono text-xs text-ink/80">
                  A. 正确<span className="mx-4" aria-hidden>·</span>B. 错误
                </p>
              )}

              {item.type === "blank" && doc.mode === "questions_only" && (
                <p className="mt-3 pl-4 font-mono text-xs text-ink/65">
                  答：________________________________________
                </p>
              )}

              {doc.mode === "with_answers" && (
                <div
                  data-testid="practice-print-answer-block"
                  className="mt-3.5 border-l-2 border-ink bg-paper/50 px-3.5 py-2.5 text-sm leading-6"
                >
                  <div className="flex flex-wrap items-baseline gap-1.5">
                    <span className="shrink-0 font-mono text-xs font-bold text-ink">
                      参考答案：
                    </span>
                    <div className="min-w-0 flex-1 font-medium text-ink">
                      {answerText ? (
                        <QuestionMarkdown content={answerText} option />
                      ) : (
                        <span>—</span>
                      )}
                    </div>
                  </div>
                  {showAnalysis && (
                    <div className="mt-2 border-t border-line pt-2 text-xs leading-6 text-ink/85">
                      <span className="font-mono font-bold text-ink/70">解析：</span>
                      <QuestionMarkdown content={item.analysis} className="mt-1" />
                    </div>
                  )}
                </div>
              )}
            </li>
          );
        })}
      </ol>

      {/* Optional Answer Sheet for questions_only mode */}
      {doc.mode === "questions_only" && doc.includeAnswerSheet && doc.items.length > 0 && (
        <section
          data-testid="practice-print-answer-sheet"
          className="practice-print-answer-sheet mt-8 border-t-2 border-ink pt-5"
        >
          <h2 className="font-display text-lg font-bold tracking-tight text-ink">
            参考答案速查区
          </h2>
          <p className="mt-1 font-mono text-xs text-ink/65">
            {doc.scopeLabel} · 共 {doc.totalCount} 题
          </p>
          <ol className="mt-4 grid grid-cols-2 gap-2 sm:grid-cols-3 md:grid-cols-4">
            {doc.items.map((item, idx) => {
              const answerText = formatReferenceAnswer(item);
              return (
                <li
                  key={item.question_id}
                  className="flex items-baseline gap-2 border border-line px-2.5 py-2 text-xs"
                >
                  <span className="shrink-0 font-mono font-bold text-ink">
                    {String(idx + 1).padStart(2, "0")}.
                  </span>
                  <div className="min-w-0 flex-1 text-ink">
                    {answerText ? (
                      <QuestionMarkdown content={answerText} option />
                    ) : (
                      <span>—</span>
                    )}
                  </div>
                </li>
              );
            })}
          </ol>
        </section>
      )}

      <footer className="mt-8 border-t border-line pt-3 text-center font-mono text-xs text-ink/60">
        {EXPORT_FOOTER_TEXT}
      </footer>
      </div>
    </article>
  );
}
