"use client";

import Link from "next/link";
import { useCallback, useEffect, useRef, useState } from "react";
import { EmptyBlock, ErrorBanner, LoadingBlock } from "@/components/data-state";
import { Button } from "@/components/ui/button";
import { PortalHttpError, PortalUnauthorizedError } from "@/lib/api/client";
import { fetchTrainingReviewItems } from "@/lib/api/training";
import type { TrainingReviewItem } from "@/lib/api/generated/training";
import { usePageEnter } from "./transition/use-page-enter";

export default function TrainingReviewItems() {
  usePageEnter(null);
  const [items, setItems] = useState<TrainingReviewItem[]>([]);
  const [cursor, setCursor] = useState("");
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const busy = useRef(false);
  const alive = useRef(true);
  const load = useCallback(async (next?: string, signal?: AbortSignal) => {
    if (busy.current) return;
    busy.current = true;
    setLoading(true);
    setError(null);
    try {
      const response = await fetchTrainingReviewItems(next, signal);
      if (!alive.current || signal?.aborted) return;
      const listening = response.data.items.filter(item => item.kind === "listening");
      setItems(previous => next ? Array.from(new Map([...previous, ...listening].map(item => [item.unit_version_id, item])).values()) : listening);
      setCursor(response.data.next_cursor);
    } catch (cause) {
      if (!alive.current || signal?.aborted) return;
      if (!next && cause instanceof PortalHttpError && cause.status === 404 && cause.errorCode === "NOT_FOUND") {
        setItems([]);
        setCursor("");
        return;
      }
      setError(cause instanceof PortalUnauthorizedError ? "登录状态已失效，请重新登录后查看复习记录。" : "复习记录暂时无法读取，请重试；也可返回目录开始训练。");
    } finally {
      busy.current = false;
      if (alive.current && !signal?.aborted) setLoading(false);
    }
  }, []);

  useEffect(() => {
    alive.current = true;
    const controller = new AbortController();
    const timer = window.setTimeout(() => void load(undefined, controller.signal), 0);
    return () => { alive.current = false; window.clearTimeout(timer); controller.abort(); };
  }, [load]);

  return <main className="mx-auto max-w-site px-5 py-8 md:px-8 md:py-12"><div className="max-w-4xl">
    <p className="font-mono text-xs text-ink/60">
      <span className="tracking-[0.3em] text-accent-text">01</span>
      <span aria-hidden="true" className="mx-2">/</span>
      <span className="tracking-[0.3em]">REVIEW</span>
    </p>
    <h1 className="mt-3 font-display text-4xl font-bold tracking-tight md:text-5xl">待复习训练</h1>
    <p className="mt-3 max-w-2xl text-sm leading-7 text-ink/70">回到整组材料，核对音频依据与练习点。新的独立作答会更新待复习记录，首次答案仍保留。</p>
    {error && <ErrorBanner className="mt-6" message={error} onRetry={() => void load()} />}
    <div className="mt-8 border-t border-line">
      <div className="flex flex-wrap items-center justify-between gap-3 py-3 font-mono text-xs text-ink/60">
        <p>
          <span className="tracking-[0.3em] text-accent-text">02</span>
          <span aria-hidden="true" className="mx-2">/</span>
          <span className="tracking-[0.3em]">RECORDS</span>
        </p>
        {!loading && !error && items.length > 0 && <p className="tabular-nums">{cursor ? `已加载 ${items.length} 组` : `${items.length} 组待复习`}</p>}
      </div>
      {items.length > 0 && <div className="grid items-start gap-5 pt-2 md:grid-cols-2">{items.map((item, index) => <article key={item.unit_version_id} className="border border-ink/20 bg-paper-raised p-5 dark:border-line md:p-6">
        <div className="flex items-start justify-between gap-3 font-mono text-xs">
          <span className="text-accent-text">记录 {String(index + 1).padStart(2, "0")}</span>
          <span className="tabular-nums text-ink/60">{item.review_required_count} 题需要独立复习</span>
        </div>
        <h2 className="mt-3 break-words font-display text-2xl font-bold leading-snug tracking-tight">{item.title}</h2>
        <div className="mt-5 border-t border-line pt-4">
          <Button asChild size="sm" variant="default">
            <Link href={`/practice/training/${item.session_id}`}>
              <span>{item.phase === "completed" ? "打开完整复盘" : "继续未完成训练"}</span>
              <span aria-hidden="true">→</span>
            </Link>
          </Button>
        </div>
      </article>)}</div>}
      {loading ? <div className="py-4"><LoadingBlock label="读取复习记录" /></div> : !error && items.length === 0 ? <div className="py-4"><EmptyBlock label="目前没有需要独立复习的训练。" action={{ label: "选择听力材料", href: "/practice/training" }} /></div> : null}
    </div>
    {cursor && !error && <Button type="button" size="sm" variant="outline" className="mt-5 border-ink/30 bg-paper-raised dark:border-line" disabled={loading} onClick={() => void load(cursor)}>继续读取复习记录</Button>}
    <p className="mt-6 text-xs leading-6 text-ink/70">复习记录跟随当前账号，或当前浏览器保留的匿名身份。重新练习请从目录选择当前发布的材料。</p>
    <div className="mt-3">
      <Button asChild size="sm" variant="outline" className="border-ink/30 bg-paper-raised dark:border-line">
        <Link href="/practice/training">
          <span aria-hidden="true">←</span>
          <span>返回听力目录</span>
        </Link>
      </Button>
    </div>
  </div></main>;
}
