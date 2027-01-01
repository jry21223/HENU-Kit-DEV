"use client";

import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { isPoliticalPracticeBank } from "@/lib/practice/bank-lookup";

export const POLITICAL_QUIZ_NOTICE_TEST_ID = "political-quiz-attribution-dialog";

export function PoliticalQuizAttributionDialog({
  bankName,
  open,
  onOpenChange,
}: {
  bankName: string;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  if (!isPoliticalPracticeBank(bankName)) return null;

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        data-testid={POLITICAL_QUIZ_NOTICE_TEST_ID}
        className="w-[min(92vw,34rem)]"
      >
        <DialogHeader>
          <p className="font-mono text-[0.68rem] tracking-[0.24em] text-accent-text">
            SOURCE / NOTICE
          </p>
          <DialogTitle className="mt-2">刷题前先说明题库来源</DialogTitle>
          <DialogDescription>
            当前题库：{bankName}。请先了解下面的来源与下架安排，再开始练习。
          </DialogDescription>
        </DialogHeader>

        <div className="mt-5 space-y-4 text-sm leading-7 text-ink/80">
          <p className="border-l-2 border-accent bg-paper-raised px-4 py-3">
            本题库中的思政题目，绝大部分来源于「河南大学考试墙」与「河南大学小过儿」提供的资料文件，答案为本站自行整理。
          </p>

          <div className="border border-line px-4 py-3">
            <p className="font-mono text-xs text-ink/60">资料来源联系</p>
            <div className="mt-2 grid gap-2 sm:grid-cols-2">
              <p>
                河南大学考试墙 QQ <span className="font-mono font-medium select-all">2139034270</span>
              </p>
              <p>
                河南大学小过儿 QQ <span className="font-mono font-medium select-all">2221565155</span>
              </p>
            </div>
          </div>

          <p className="text-ink/65">
            本学期考试结束后，这些思政题目将下架。题目与答案仅作复习参考，请结合教材、课堂要求和老师发布的范围自行核对。
          </p>
        </div>

        <button
          type="button"
          data-testid="political-quiz-attribution-dismiss"
          onClick={() => onOpenChange(false)}
          className="mt-6 min-h-11 w-full border border-ink bg-ink px-4 py-3 font-mono text-sm text-paper transition-colors hover:border-accent hover:bg-accent hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
        >
          我已了解，开始刷题
        </button>
      </DialogContent>
    </Dialog>
  );
}
