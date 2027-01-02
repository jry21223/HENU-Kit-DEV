"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import Link from "next/link";
import { EmptyBlock, ErrorBanner, LoadingBlock } from "@/components/data-state";
import { Button } from "@/components/ui/button";
import { PortalUnauthorizedError } from "@/lib/api/client";
import { createTrainingSession, fetchTrainingCatalog } from "@/lib/api/training";
import type { TrainingCatalogItem } from "@/lib/api/generated/training";
import { quizCraftCatalogEnabled } from "@/lib/api/env";
import { createIdempotencyKey } from "@/lib/practice/session-handoff";
import TrainingAttributionList from "./training-attribution";
import { usePageEnter } from "./transition/use-page-enter";

export default function TrainingCatalog() {
  usePageEnter(null);
  const router = useRouter();
  const [units, setUnits] = useState<TrainingCatalogItem[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [retryUnit, setRetryUnit] = useState<TrainingCatalogItem | null>(null);
  const [starting, setStarting] = useState<string | null>(null);
  const keys = useRef<Record<string, string>>({});
  const busy = useRef(false);
  const load = useCallback(async (signal?: AbortSignal) => {
    setLoading(true);
    setError(null);
    try {
      if (!quizCraftCatalogEnabled()) { setUnits([]); return; }
      const response = await fetchTrainingCatalog(signal);
      if (!signal?.aborted) setUnits(response.data.units.filter(unit => unit.kind === "listening"));
    } catch {
      if (!signal?.aborted) setError("听力材料暂时加载不出来，请稍后重试。");
    } finally {
      if (!signal?.aborted) setLoading(false);
    }
  }, []);
  useEffect(() => {
    const controller = new AbortController();
    const timer = window.setTimeout(() => void load(controller.signal), 0);
    return () => { window.clearTimeout(timer); controller.abort(); };
  }, [load]);

  async function start(unit: TrainingCatalogItem) {
    if (busy.current) return;
    busy.current = true;
    setStarting(unit.unit_version_id);
    setRetryUnit(null);
    setError(null);
    const storageKey = `training-start:${unit.unit_version_id}`;
    let remembered: string | null = null;
    try { remembered = sessionStorage.getItem(storageKey); } catch { /* Retry also works in this mounted page. */ }
    const key = keys.current[unit.unit_version_id] ??= remembered && /^[A-Za-z0-9._:-]{16,160}$/.test(remembered) ? remembered : createIdempotencyKey("training-create");
    try { sessionStorage.setItem(storageKey, key); } catch { /* Storage is optional. */ }
    try {
      const response = await createTrainingSession({ unit_id: unit.unit_id, unit_version_id: unit.unit_version_id }, key);
      try { sessionStorage.removeItem(storageKey); } catch { /* No learning facts are cached here. */ }
      router.push(`/practice/training/${response.data.session_id}`);
    } catch (cause) {
      setError(cause instanceof PortalUnauthorizedError ? "登录状态已失效，请重新登录后重试。" : "训练暂时无法开始，请重试。重试会继续这次操作。");
      setRetryUnit(unit);
      setStarting(null);
      busy.current = false;
    }
  }

  return (
    <main className="mx-auto max-w-site px-5 py-8 md:px-8 md:py-12">
      <div className="max-w-4xl">
        <p className="font-mono text-xs text-ink/60">
          <span className="tracking-[0.3em] text-accent-text">01</span>
          <span aria-hidden="true" className="mx-2">/</span>
          <span className="tracking-[0.3em]">LISTENING</span>
        </p>
        <h1 className="mt-3 font-display text-4xl font-bold tracking-tight md:text-5xl">英语听力训练</h1>
        <p className="mt-3 max-w-2xl text-sm leading-7 text-ink/70">通用英语练习：听完录音并提交整组答案后，可逐句复听，查看英文原文和中文译文。训练结果单独记录。</p>
        <div className="mt-5">
          <Button asChild variant="outline" size="sm" className="border-ink/30 bg-paper-raised dark:border-line">
            <Link href="/practice/training/review">
              <span>待复习训练</span>
              <span aria-hidden="true">→</span>
            </Link>
          </Button>
        </div>
        {error && <ErrorBanner message={error} className="mt-6" onRetry={starting ? undefined : retryUnit ? () => void start(retryUnit) : () => void load()} />}
        <div className="mt-8 border-t border-line">
          <div className="flex flex-wrap items-center justify-between gap-3 py-3 font-mono text-xs text-ink/60">
            <p>
              <span className="tracking-[0.3em] text-accent-text">02</span>
              <span aria-hidden="true" className="mx-2">/</span>
              <span className="tracking-[0.3em]">MATERIALS</span>
            </p>
            {!loading && !error && units.length > 0 && (
              <p className="tabular-nums">{units.length} 组材料</p>
            )}
          </div>
          {loading ? <div className="py-4"><LoadingBlock label="加载听力材料" /></div> : units.length === 0 && !error ? <div className="py-4"><EmptyBlock label="暂时没有可练习的听力材料。" action={{ label: "返回题库", href: "/practice" }} /></div> : (
            <div className="grid items-start gap-5 pt-2 md:grid-cols-2">
              {units.map((unit, index) => (
                <article
                  key={unit.unit_version_id}
                  className="border border-ink/20 bg-paper-raised p-5 dark:border-line md:p-6"
                >
                  <div className="flex items-start justify-between gap-3 font-mono text-xs">
                    <span className="text-accent-text">听力 {String(index + 1).padStart(2, "0")}</span>
                    <span className="tabular-nums text-ink/60">{unit.question_count} 题</span>
                  </div>
                  <h2 className="mt-3 break-words font-display text-2xl font-bold leading-snug tracking-tight">{unit.title}</h2>
                  <div className="mt-5 border-t border-line pt-4">
                    <Button
                      size="sm"
                      variant="default"
                      disabled={starting !== null}
                      onClick={() => void start(unit)}
                    >
                      <span>{starting === unit.unit_version_id ? "正在开始…" : "开始听力训练"}</span>
                      <span aria-hidden="true">→</span>
                    </Button>
                  </div>
                  <TrainingAttributionList records={unit.attributions} />
                </article>
              ))}
            </div>
          )}
        </div>
      </div>
    </main>
  );
}
