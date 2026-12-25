import type { ExamScopeScoreItem } from "@/data/exam-scope";
import { cn } from "@/lib/cn";

const SEGMENT_TONES = [
  "bg-ink",
  "bg-ink/70",
  "bg-ink/45",
  "bg-accent",
  "bg-ink/25",
  "bg-mid",
] as const;

export function ScoreBreakdownBar({
  items,
  scoreNote,
}: {
  items: readonly ExamScopeScoreItem[];
  scoreNote?: string;
}) {
  if (items.length === 0) {
    return (
      <div className="border border-line bg-paper px-3.5 py-3 text-xs leading-5 text-ink/70">
        {scoreNote ?? "暂未收录完整题型分值结构，可按下方核心章节主线复习。"}
      </div>
    );
  }

  const total = items.reduce((sum, item) => sum + item.points, 0) || 100;

  return (
    <div className="space-y-2.5">
      <div className="flex items-baseline justify-between gap-2">
        <span className="font-mono text-xs text-ink/70">题型与分值占比</span>
        <span className="font-mono text-xs tabular-nums text-ink/70">
          合计 {total} 分
        </span>
      </div>

      {/* 瑞士网格分值占比条：0px 锐利直角 + 1px 间距 */}
      <div
        role="img"
        aria-label={`分值分布：${items.map((item) => `${item.type}${item.points}分`).join("，")}`}
        className="flex h-2.5 w-full gap-0.5 bg-paper p-0.5 ring-1 ring-line"
      >
        {items.map((item, index) => (
          <div
            key={`${item.type}-${index}`}
            style={{ width: `${(item.points / total) * 100}%` }}
            className={cn(
              "h-full",
              SEGMENT_TONES[index % SEGMENT_TONES.length]
            )}
          />
        ))}
      </div>

      <ul className="flex flex-wrap gap-x-4 gap-y-1.5 font-mono text-xs leading-5 text-ink/80">
        {items.map((item, index) => (
          <li
            key={`${item.type}-${index}`}
            className="inline-flex items-center gap-1.5"
          >
            <span
              aria-hidden="true"
              className={cn(
                "size-2 shrink-0",
                SEGMENT_TONES[index % SEGMENT_TONES.length]
              )}
            />
            <span>{item.type}</span>
            <span className="tabular-nums text-accent-text">
              {item.approximate ? "约 " : ""}
              {item.points}%
            </span>
          </li>
        ))}
      </ul>
    </div>
  );
}

export function ScoreBreakdownTable({
  items,
  scoreNote,
}: {
  items: readonly ExamScopeScoreItem[];
  scoreNote?: string;
}) {
  if (items.length === 0) {
    return null;
  }

  const total = items.reduce((sum, item) => sum + item.points, 0);

  return (
    <div className="space-y-2">
      <div className="overflow-x-auto border border-line bg-paper">
        <table className="w-full border-collapse text-left text-xs leading-5">
          <thead>
            <tr className="border-b border-ink bg-paper-raised font-mono text-ink">
              <th scope="col" className="px-2.5 py-2 font-medium sm:px-3">
                题型
              </th>
              <th scope="col" className="px-2.5 py-2 font-medium sm:px-3">
                题量与说明
              </th>
              <th scope="col" className="whitespace-nowrap px-2.5 py-2 text-right font-medium sm:px-3">
                分值
              </th>
            </tr>
          </thead>
          <tbody>
            {items.map((item, index) => (
              <tr
                key={`${item.type}-${index}`}
                className="border-b border-line last:border-b-0"
              >
                <td className="px-2.5 py-2 font-medium text-ink sm:px-3">{item.type}</td>
                <td className="px-2.5 py-2 text-ink/75 sm:px-3">
                  <span>{item.detail}</span>
                  {item.note ? (
                    <span className="mt-0.5 block text-ink/65">
                      注：{item.note}
                    </span>
                  ) : null}
                </td>
                <td className="whitespace-nowrap px-2.5 py-2 text-right font-mono tabular-nums text-ink sm:px-3">
                  {item.approximate ? "约 " : ""}
                  {item.points} 分
                </td>
              </tr>
            ))}
          </tbody>
          <tfoot>
            <tr className="border-t border-ink bg-paper-raised font-mono font-medium text-ink">
              <td colSpan={2} className="px-2.5 py-2 sm:px-3">
                合计
              </td>
              <td className="whitespace-nowrap px-2.5 py-2 text-right tabular-nums text-accent-text sm:px-3">
                {total} 分
              </td>
            </tr>
          </tfoot>
        </table>
      </div>
      {scoreNote ? (
        <p className="text-xs leading-5 text-ink/65">{scoreNote}</p>
      ) : null}
    </div>
  );
}
