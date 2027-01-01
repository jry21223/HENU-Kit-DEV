"use client";

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import Link from "next/link";
import {
  fetchLibraryLeaderboard,
  fetchLibraryMaterials,
  fetchSession,
  portalErrorRequestId,
} from "@/lib/api/client";
import type { PortalSession, PublicLibraryLeaderboardData } from "@/lib/api/types";
import type { Material } from "@/lib/library/mock";
import { rememberLibraryMaterials, toMaterial } from "@/lib/library/gateway";
import { MATERIAL_TYPES, type MaterialType } from "@/lib/library/material-types";
import { readableMaterialTitle } from "@/lib/library/material-title";
import { DisclosurePanel } from "@/components/disclosure-panel";
import { InviteCopyButton } from "@/components/invite-copy-button";
import ContributorStrip from "@/components/library/contributor-strip";
import { buildLibraryInviteText } from "@/lib/share-invite";
import LeaderboardDrawer from "@/components/library/leaderboard-drawer";
import MaterialCard from "@/components/library/material-card";
import MaterialPreviewModal from "@/components/library/material-preview-modal";
import SubmissionModal from "@/components/library/submission-modal";
import { Combobox } from "@/components/ui/combobox";
import type { SelectOption } from "@/components/ui/select";
import SubHero from "@/components/site-hero/sub-hero";
import { SceneBooks } from "@/components/site-hero/scenes";
import { useReveal } from "@/components/account/use-reveal";
import { useScrollRestoration } from "@/components/use-scroll-restoration";
import { EmptyBlock, ErrorBanner, LoadingBlock } from "@/components/data-state";
import { cn } from "@/lib/cn";
import { matchesSearchText } from "@/lib/search-text";

const TYPE_KEYS = Object.keys(MATERIAL_TYPES) as MaterialType[];
const PAGE_SIZE = 24;
type LibraryView = {
  query: string;
  type: MaterialType | "all";
  subject: string;
  visibleCount: number;
};
const DEFAULT_VIEW: LibraryView = { query: "", type: "all", subject: "all", visibleCount: PAGE_SIZE };
// 仅 effect 写入：同一标签页内返回目录时立即恢复，不进入服务端共享状态。
let rememberedView = DEFAULT_VIEW;

type LoadState = "loading" | "ready" | "error";
type LibraryStatistics = {
  materialCount: number;
  downloadStarts: number;
};

export default function LibraryHomePage() {
  const [view, setView] = useState(rememberedView);
  const { query, type, subject, visibleCount } = view;
  const [materials, setMaterials] = useState<Material[]>([]);
  const [statistics, setStatistics] = useState<LibraryStatistics | null>(null);
  const [loadState, setLoadState] = useState<LoadState>("loading");
  const [error, setError] = useState<{ message: string; requestId: string | null } | null>(null);
  const [leaderboard, setLeaderboard] = useState<PublicLibraryLeaderboardData | null>(null);
  const [leaderboardState, setLeaderboardState] = useState<"loading" | "ready" | "unavailable">("loading");
  const [session, setSession] = useState<PortalSession | null | undefined>(undefined);
  const [leaderboardOpen, setLeaderboardOpen] = useState(false);
  const [submitModalOpen, setSubmitModalOpen] = useState(false);
  const [submitTab, setSubmitTab] = useState<"upload" | "mine">("upload");
  const [rulesOpen, setRulesOpen] = useState(false);
  const [previewMaterial, setPreviewMaterial] = useState<Material | null>(null);
  const filtersRef = useRef<HTMLDivElement>(null);
  useReveal();
  useScrollRestoration(loadState === "ready");

  useEffect(() => {
    const params = new URLSearchParams(window.location.search);
    const rawQuery = params.get("q");
    const nextQuery = rawQuery?.trim() ?? "";
    const shouldOpenSubmit = params.get("submit") === "1" || params.get("submit") === "true";
    if (!nextQuery && !shouldOpenSubmit) return;
    const timer = window.setTimeout(() => {
      if (nextQuery) {
        const nextView: LibraryView = { ...DEFAULT_VIEW, query: nextQuery };
        rememberedView = nextView;
        setView(nextView);
      }
      if (shouldOpenSubmit) {
        setSubmitTab("upload");
        setSubmitModalOpen(true);
        params.delete("submit");
        const nextSearch = params.toString();
        window.history.replaceState(null, "", nextSearch ? `/library?${nextSearch}` : "/library");
      }
    }, 0);
    return () => window.clearTimeout(timer);
  }, []);

  useEffect(() => { rememberedView = view; }, [view]);

  function clearSearchParamFromUrl() {
    const params = new URLSearchParams(window.location.search);
    if (!params.has("q")) return;
    params.delete("q");
    const nextSearch = params.toString();
    window.history.replaceState(null, "", nextSearch ? `/library?${nextSearch}` : "/library");
  }

  function changeFilters(filters: Partial<Pick<LibraryView, "query" | "type" | "subject">>) {
    if ("query" in filters) clearSearchParamFromUrl();
    setView((current) => ({ ...current, ...filters, visibleCount: PAGE_SIZE }));
  }

  const load = useCallback(async () => {
    setLoadState("loading");
    setError(null);
    setMaterials([]);
    setStatistics(null);
    try {
      const resp = await fetchLibraryMaterials();
      if (
        resp.statistics.materialCount !== resp.materials.length ||
        resp.statistics.materialCount < 0 ||
        resp.statistics.downloadStarts < 0
      ) {
        throw new Error("资料库返回了不一致的目录统计，请稍后重试。");
      }
      setMaterials(resp.materials.map(toMaterial));
      // 列表每次都实时读取；顺手更新共享目录，点进详情时“相关资料”不再下载一遍（#546）。
      rememberLibraryMaterials(resp.materials);
      setStatistics({
        materialCount: resp.statistics.materialCount,
        downloadStarts: resp.statistics.downloadStarts,
      });
      setLoadState("ready");
      return;
    } catch (loadError) {
      setError({ message: "资料库暂时无法加载，请稍后重试。", requestId: portalErrorRequestId(loadError) });
      setLoadState("error");
    }
  }, []);

  const loadLeaderboard = useCallback(async () => {
    setLeaderboardState("loading");
    try {
      const resp = await fetchLibraryLeaderboard();
      setLeaderboard(resp.data);
      setLeaderboardState("ready");
    } catch {
      setLeaderboard(null);
      setLeaderboardState("unavailable");
    }
  }, []);

  useEffect(() => {
    const timer = window.setTimeout(() => {
      void load();
      void loadLeaderboard();
      void fetchSession()
        .then((resolved) => setSession(resolved))
        .catch(() => setSession(null));
    }, 0);
    return () => window.clearTimeout(timer);
  }, [load, loadLeaderboard]);

  const { subjects, subjectOptions } = useMemo(() => {
    const counts = new Map<string, number>();
    for (const material of materials) {
      counts.set(material.subject, (counts.get(material.subject) ?? 0) + 1);
    }
    const list = Array.from(counts.keys());
    const options: SelectOption[] = [
      {
        value: "all",
        label: "全部科目",
        badge: materials.length > 0 ? materials.length : undefined,
      },
      ...list.map((name) => ({
        value: name,
        label: name,
        badge: counts.get(name) ?? 0,
      })),
    ];
    return { subjects: list, subjectOptions: options };
  }, [materials]);

  const items = materials.filter(
    (m) =>
      (type === "all" || m.type === type) &&
      (subject === "all" || m.subject === subject) &&
      matchesSearchText(
        query,
        m.title,
        readableMaterialTitle(m),
        m.subject,
        m.author,
        m.intro,
        ...(m.tags ?? [])
      )
  );
  const hasActiveFilter = query.trim() !== "" || type !== "all" || subject !== "all";
  const clearFilters = () => {
    clearSearchParamFromUrl();
    setView(DEFAULT_VIEW);
    // 清除筛选按钮会随空状态一起消失；焦点交给刚复位的搜索与筛选区，键盘和读屏用户不丢位置。
    // 不直接聚焦搜索框：手机上会弹出输入法，挡住刚恢复的书架。
    filtersRef.current?.focus();
  };
  const hasElectronicTextbooks = materials.some((material) => material.type === "textbook");
  const emptyLabel =
    materials.length === 0 && !hasActiveFilter
      ? "资料库当前暂无公开资料"
      : type === "textbook" && !hasElectronicTextbooks
        ? "电子版教材暂未收录；通过公开资料审核后会在此展示"
        : "无匹配资料";

  return (
    // 主体至少一屏高：资料是挂载后才拉取的，加载中的短页面会让页脚露在首屏底部，
    // 资料一到就把页脚挤出去，手机上这一下就是 0.12 的布局偏移（#548）。
    <main className="min-h-svh">
      <SubHero
        index="01"
        en="LIBRARY"
        title="资料库"
        slogan="公开免费资料，可按科目和类型浏览；累计下载从本资料库启用下载后开始统计。"
        counters={[
          {
            label: "收录资料",
            value: loadState === "ready" ? statistics?.materialCount ?? null : null,
            busy: loadState === "loading",
          },
          {
            label: "累计下载",
            value: loadState === "ready" ? statistics?.downloadStarts ?? null : null,
            busy: loadState === "loading",
          },
        ]}
        fig={{ code: "FIG.02", name: "书脊", en: "SPINES" }}
        scene={<SceneBooks />}
        action={
          <InviteCopyButton
            getText={() =>
              buildLibraryInviteText({
                materialCount: loadState === "ready" ? statistics?.materialCount ?? null : null,
                subjectCount: loadState === "ready" ? subjects.length : null,
                origin: typeof window !== "undefined" ? window.location.origin : undefined,
              })
            }
            idleLabel="邀请共建"
            copiedLabel="已复制邀请"
            ariaLabel="复制资料库邀请共建文案"
            variant="outline"
            className="px-3"
          />
        }
        compactOnMobile
      />

      <div className="mx-auto max-w-site px-5 py-2 md:px-8 md:py-6 lg:py-10">
        {loadState === "error" && error && (
          <ErrorBanner
            message={error.message}
            requestId={error.requestId}
            onRetry={() => void load()}
            className="mb-4 md:mb-6"
          />
        )}

        <ContributorStrip
          leaderboard={leaderboard}
          leaderboardState={leaderboardState}
          isSignedIn={Boolean(session)}
          onOpenLeaderboard={() => setLeaderboardOpen(true)}
          onOpenSubmit={() => {
            setSubmitTab("upload");
            setSubmitModalOpen(true);
          }}
          onOpenMySubmissions={() => {
            setSubmitTab("mine");
            setSubmitModalOpen(true);
          }}
        />

        <div className="mb-6 hidden border border-line bg-paper-raised px-4 py-1.5 md:block">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <p className="font-mono text-xs text-ink/75">
              {loadState === "ready" && subjects.length > 0
                ? `已覆盖 ${subjects.length} 个科目 · 期末复习可先看重点章节与不考项`
                : "期末复习先看重点章节与不考项"}
            </p>
            <div className="flex items-center gap-4">
              <button
                type="button"
                aria-expanded={rulesOpen}
                aria-controls="library-rules-panel"
                onClick={() => setRulesOpen((prev) => !prev)}
                className="inline-flex min-h-11 items-center gap-1 font-mono text-xs text-ink/75 transition-colors hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
              >
                <span>{rulesOpen ? "收起投稿规则" : "投稿规则"}</span>
                <span aria-hidden="true">{rulesOpen ? "▴" : "▾"}</span>
              </button>
              <Link
                href="/exam-scope"
                className="inline-flex min-h-11 items-center font-mono text-xs font-medium text-accent-text underline-offset-4 transition-colors hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
              >
                期末范围墙 · 查范围 / 投稿 →
              </Link>
            </div>
          </div>
          <DisclosurePanel id="library-rules-panel" open={rulesOpen}>
            <p className="border-t border-line py-2.5 text-xs leading-6 text-ink/75">
              支持 pdf、pptx、ppt、docx、md、txt、zip 格式（单个上限 100 MB）；需使用 @henu.edu.cn 校园邮箱登录投递，审核通过并上架后自动署名致谢并计入贡献榜。请勿上传含个人隐私或未经授权的教材文件。
            </p>
          </DisclosurePanel>
        </div>

        {/* 搜索 + 筛选行 */}
        <div
          ref={filtersRef}
          data-enter
          role="search"
          aria-label="资料搜索与筛选"
          tabIndex={-1}
          className="space-y-2 focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-focus-ring md:space-y-4"
        >
          <div className="flex max-w-3xl items-end gap-3">
            <div className="min-w-0 flex-1">
              <label htmlFor="library-query" className="mb-0.5 block font-mono text-xs text-ink/70 md:mb-1">搜索资料</label>
              <input
                id="library-query"
                type="search"
                value={query}
                onChange={(e) => changeFilters({ query: e.target.value })}
                placeholder="如：真题 / 高数 / 课件"
                className="min-h-11 w-full border-b border-ink/30 bg-transparent py-2 font-mono text-base outline-none placeholder:text-ink/60 focus:border-focus-ring md:text-sm"
              />
            </div>
            <div className="max-w-[45%] min-w-28">
              <label htmlFor="library-subject" className="mb-0.5 block font-mono text-xs text-ink/70 md:mb-1">科目</label>
              <Combobox
                id="library-subject"
                aria-label="按科目筛选"
                value={subject}
                onValueChange={(next) => changeFilters({ subject: next })}
                options={subjectOptions}
                searchPlaceholder="搜索科目…"
                emptyMessage="无匹配科目"
                triggerClassName="border-line bg-paper text-xs text-ink/70 hover:border-ink hover:text-ink"
              />
            </div>
          </div>
          {/* 公开目录只收免费资料（契约 price 恒为 0），不提供价格筛选。 */}
          <div role="group" aria-label="资料类型" className="flex flex-wrap gap-1.5 md:gap-2">
            {(["all", ...TYPE_KEYS] as const).map((t) => (
              <button
                key={t}
                type="button"
                onClick={() => changeFilters({ type: t })}
                aria-pressed={type === t}
                className={cn(
                  "min-h-11 min-w-11 border px-2 py-1 font-mono text-xs transition-[transform,color,background-color,border-color] duration-150 ease-out active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring motion-reduce:transform-none motion-reduce:transition-none motion-reduce:active:scale-100 md:px-3 md:py-1.5",
                  type === t ? "border-ink bg-ink text-paper" : "border-line text-ink/60 hover:border-ink/40"
                )}
              >
                {t === "all" ? "全部" : MATERIAL_TYPES[t].name}
              </button>
            ))}
          </div>
        </div>

        {/* 书架网格 */}
        <div data-enter className="mt-2 md:mt-8">
          {loadState === "loading" ? (
            <LoadingBlock label="加载资料" />
          ) : loadState === "error" ? null : items.length === 0 ? (
            <EmptyBlock
              label={emptyLabel}
              action={hasActiveFilter ? { label: "清除筛选", onClick: clearFilters } : undefined}
            />
          ) : (
            <>
              <div className="mb-1.5 flex items-center justify-between gap-2 md:mb-3">
                <p role="status" className="font-mono text-xs tabular-nums text-ink/60">
                  已显示 {Math.min(visibleCount, items.length)} / {items.length} 份
                </p>
                <Link
                  href="/exam-scope"
                  className="inline-flex min-h-11 items-center px-1 font-mono text-xs font-medium text-accent-text underline-offset-4 transition-colors hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring md:hidden"
                >
                  期末范围墙 →
                </Link>
              </div>
              <div className="grid gap-2 sm:grid-cols-2 md:gap-5 lg:grid-cols-4">
                {items.slice(0, visibleCount).map((m) => (
                  <MaterialCard
                    key={m.id}
                    material={m}
                    onPreview={(target) => setPreviewMaterial(target)}
                  />
                ))}
              </div>
              {visibleCount < items.length && (
                <button
                  type="button"
                  onClick={() => setView((current) => ({ ...current, visibleCount: current.visibleCount + PAGE_SIZE }))}
                  className="mt-5 inline-flex min-h-11 items-center border border-ink px-5 font-mono text-sm transition-colors hover:bg-ink hover:text-paper focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
                >
                  加载更多资料
                </button>
              )}
            </>
          )}
        </div>

        <div className="mt-6 flex flex-wrap items-center justify-between gap-2 border border-line bg-paper-raised px-4 py-2.5 md:hidden">
          <p className="font-mono text-xs text-ink/75">
            期末复习先看重点章节与不考项
          </p>
          <Link
            href="/exam-scope"
            className="inline-flex min-h-11 items-center font-mono text-xs font-medium text-accent-text underline-offset-4 transition-colors hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
          >
            期末范围墙 · 查范围 / 投稿 →
          </Link>
        </div>
      </div>

      <LeaderboardDrawer
        open={leaderboardOpen}
        onOpenChange={setLeaderboardOpen}
        leaderboard={leaderboard}
        leaderboardState={leaderboardState}
        onRetry={() => void loadLeaderboard()}
        onStartSubmit={() => {
          setLeaderboardOpen(false);
          setSubmitTab("upload");
          setSubmitModalOpen(true);
        }}
      />

      <SubmissionModal
        open={submitModalOpen}
        activeTab={submitTab}
        onTabChange={setSubmitTab}
        subjects={subjects}
        session={session}
        onSessionResolved={setSession}
        onOpenChange={setSubmitModalOpen}
      />

      <MaterialPreviewModal
        material={previewMaterial}
        onClose={() => setPreviewMaterial(null)}
        showDetailLink
      />
    </main>
  );
}
