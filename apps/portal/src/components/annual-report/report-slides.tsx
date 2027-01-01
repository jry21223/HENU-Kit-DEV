"use client";

import React from "react";
import Link from "next/link";
import {
  ANNUAL_REPORT_DERIVED,
  ANNUAL_REPORT_SITE,
  PERSONAL_CARD_PREVIEW_SLOTS,
  POSTER_ASSETS,
  formatInteger,
  formatShortDate,
} from "@/data/annual-report-2026";
import { NEW_YEAR_ARTWORK_ASSETS, NEW_YEAR_POSTER_COPY } from "@/lib/new-year-poster";
import {
  DownloadsMonthlyBarChart,
  EsaDailyBarChart,
  LibraryReleaseStepChart,
  QuizHourlyHeatbarChart,
} from "./report-charts";

const TYPE_BAR_FILLS = [
  "bg-ink",
  "bg-accent",
  "bg-ink/75",
  "bg-accent-text",
  "bg-ink/50",
  "bg-ink/30",
  "bg-ink/15",
] as const;

function RegistrationMarks({ dark = false }: { dark?: boolean }) {
  const color = dark ? "text-paper/35" : "text-ink/35";
  const accent = dark ? "text-accent" : "text-accent-text";
  return (
    <>
      <span aria-hidden="true" className={`pointer-events-none absolute left-4 top-16 hidden font-mono text-base ${color} md:left-6 md:block`}>
        +
      </span>
      <span aria-hidden="true" className={`pointer-events-none absolute right-4 top-16 hidden font-mono text-base ${color} md:right-6 md:block`}>
        +
      </span>
      <span aria-hidden="true" className={`pointer-events-none absolute bottom-16 left-4 hidden font-mono text-base ${color} md:left-6 md:block`}>
        +
      </span>
      <span aria-hidden="true" className={`pointer-events-none absolute bottom-16 right-4 hidden font-mono text-base ${accent} md:right-6 md:block`}>
        +
      </span>
    </>
  );
}

/**
 * SLIDE 01 — Cover (Dramatic Ink-Black Swiss Masthead)
 */
export function SlideCover({ onStart }: { onStart: () => void }) {
  return (
    <section
      aria-label="封面：HENU Kit 2026 年度 · 新年铜版画海报"
      className="relative flex h-full w-full flex-col overflow-y-auto bg-paper px-5 pb-20 pt-20 text-ink md:px-10 md:pb-20 md:pt-22"
    >
      <div className="relative z-10 mx-auto grid w-full max-w-site flex-1 gap-8 md:grid-cols-[minmax(13rem,0.72fr)_minmax(20rem,0.92fr)] md:items-center md:gap-16">
        <div className="order-last flex min-h-full flex-col justify-between border-l-2 border-accent pl-5 md:order-none md:py-8">
          <div className="space-y-4">
            <p className="font-mono text-xs text-accent-text"><span className="tracking-widest">NO.2026 · 01.01</span></p>
            <p className="max-w-[18rem] text-sm leading-relaxed text-ink/70">一份只保留真实快照的年度报告，从资料、刷题、访问到共建反馈，按领域逐页展开。</p>
          </div>
          <div className="space-y-4 py-8 md:py-0">
            <p className="font-mono text-xs text-ink/60"><span className="tracking-widest">ANNUAL REPORT / 2026</span></p>
            <h1 className="font-display text-[clamp(2.4rem,8vw,5.4rem)] font-bold leading-[0.9] tracking-[-0.05em] text-ink">HENU KIT</h1>
            <p className="max-w-sm text-lg font-semibold leading-tight text-ink md:text-2xl">2026 年度 · 秋季学期报告</p>
            <p className="max-w-sm text-sm leading-relaxed text-ink/70 md:text-base">从八月开学备考到十二月期末冲刺，把一整个学期的资料沉淀、刷题节律与校园共建，装订成一份可翻阅的数字年鉴。</p>
            <button type="button" onClick={onStart} className="inline-flex min-h-12 items-center gap-3 border border-ink bg-ink px-6 py-3 font-mono text-sm font-semibold text-paper transition-colors hover:border-accent hover:bg-accent hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring">
              <span>开启年度回顾</span><span aria-hidden="true" className="text-base leading-none">→</span>
            </button>
          </div>
          <p className="font-mono text-xs text-ink/60">数据截止 2026.12.31 · 不含 PV / UV 推算</p>
        </div>

        <figure className="relative order-first mx-auto w-full max-w-[34rem] border border-ink/20 bg-paper-raised p-2 shadow-[6px_6px_0_0_rgba(22,21,19,0.12)] md:order-none md:p-3">
          <picture>
            <source srcSet={NEW_YEAR_ARTWORK_ASSETS.obsidian} media="(prefers-color-scheme: dark)" />
            <img src={NEW_YEAR_ARTWORK_ASSETS.paper} alt={NEW_YEAR_POSTER_COPY.artworkAlt} width={864} height={1152} className="block aspect-[3/4] w-full object-cover" />
          </picture>
          <figcaption className="flex items-center justify-between gap-3 border-t border-ink/15 px-1 pt-2 font-mono text-xs text-ink/60">
            <span>新年铜版画海报 · 视觉首页</span><span>01 / 07</span>
          </figcaption>
        </figure>
      </div>
    </section>
  );
}

/**
 * SLIDE 02 — Edges & Traffic (Aliyun ESA)
 */
export function SlideTraffic() {
  const {
    esaDaily,
    esaDateRangeLabel,
    esaDaysCount,
    esaRequestsSum,
    esaTrafficGiB,
    esaPeakDay,
    esaTrafficPeakDay,
  } = ANNUAL_REPORT_DERIVED;

  return (
    <section
      aria-label="边缘流量：阿里云 ESA 十二月请求与带宽"
      className="relative flex h-full w-full flex-col justify-between overflow-y-auto bg-paper px-5 pb-20 pt-20 text-ink md:px-10 md:pb-20 md:pt-22"
    >
      <div aria-hidden="true" className="bg-blueprint pointer-events-none absolute inset-0 opacity-65" />
      <RegistrationMarks />

      <div className="relative z-10 mx-auto flex w-full max-w-site flex-1 flex-col justify-between gap-4 md:gap-5">
        {/* Header + Hero numbers */}
        <div className="grid gap-4 border-b border-ink/15 pb-4 md:grid-cols-12 md:items-end">
          <div className="md:col-span-7">
            <p className="font-mono text-xs text-accent-text">
              <span className="tracking-widest">02 / EDGE TRAFFIC</span>
              <span className="ml-2">边缘请求与带宽</span>
            </p>
            <h2 className="mt-2 font-display text-[clamp(3rem,7.2vw,5.8rem)] font-bold leading-[0.9] tracking-[-0.04em] tabular-nums text-ink">
              {formatInteger(esaRequestsSum)}
            </h2>
            <p className="mt-2 text-sm text-ink/75 md:text-base">
              次边缘节点响应，在期末月稳稳接住每一次查资料、翻范围与打开题库。
            </p>
          </div>

          <div className="grid grid-cols-2 gap-px border border-ink/15 bg-ink/15 md:col-span-5">
            <div className="bg-paper-raised p-3.5 md:p-4">
              <p className="font-mono text-xs text-ink/65">边缘总流量</p>
              <p className="mt-1 font-display text-2xl font-bold tabular-nums text-ink md:text-3xl">
                {esaTrafficGiB}
              </p>
              <p className="mt-1 font-mono text-xs text-ink/60 tabular-nums">
                峰值日 {formatShortDate(esaTrafficPeakDay.date)}
              </p>
            </div>
            <div className="bg-paper-raised p-3.5 md:p-4">
              <p className="font-mono text-xs text-accent-text">单日请求峰值</p>
              <p className="mt-1 font-display text-2xl font-bold tabular-nums text-accent-text md:text-3xl">
                {formatInteger(esaPeakDay.requests)}
              </p>
              <p className="mt-1 font-mono text-xs text-ink/65 tabular-nums">
                {esaPeakDay.date}
              </p>
            </div>
          </div>
        </div>

        {/* Main SVG Daily Bar Chart */}
        <div className="border border-ink/15 bg-paper-raised p-4 md:p-6">
          <EsaDailyBarChart data={esaDaily} peakDate={esaPeakDay.date} />
        </div>

        {/* Honest provenance footnote */}
        <div className="flex flex-wrap items-center justify-between gap-2 border-t border-ink/15 pt-3 font-mono text-xs text-ink/65">
          <span>
            统计口径：阿里云 ESA · {esaDateRangeLabel}（共 {esaDaysCount} 天逐日请求与流量汇总）
          </span>
          <span>12-14 起进入考前冲刺波峰，12-28 至 12-29 连续两日流量破 800 MB</span>
        </div>
      </div>
    </section>
  );
}

/**
 * SLIDE 03 — Library Growth
 */
export function SlideLibrary() {
  const {
    snapshot,
    materialTypes,
    releaseStart,
    releaseAddedCount,
  } = ANNUAL_REPORT_DERIVED;
  const s = snapshot.summary;

  return (
    <section
      aria-label="资料库成长：642 份资料与 21 次发布曲线"
      className="relative flex h-full w-full flex-col justify-between overflow-y-auto bg-paper px-5 pb-20 pt-20 text-ink md:px-10 md:pb-20 md:pt-22"
    >
      <div aria-hidden="true" className="bg-blueprint pointer-events-none absolute inset-0 opacity-55" />
      <RegistrationMarks />

      <div className="relative z-10 mx-auto flex w-full max-w-site flex-1 flex-col justify-between gap-4">
        {/* Top metrics band */}
        <div className="grid gap-4 border-b border-ink/15 pb-4 md:grid-cols-12 md:items-end">
          <div className="md:col-span-5">
            <p className="font-mono text-xs text-accent-text">
              <span className="tracking-widest">03 / LIBRARY ARCHIVE</span>
              <span className="ml-2">资料库成长</span>
            </p>
            <div className="mt-1 flex items-baseline gap-3">
              <h2 className="font-display text-[clamp(3rem,6.8vw,5.4rem)] font-bold leading-[0.9] tracking-[-0.04em] tabular-nums text-ink">
                {formatInteger(s.materials)}
              </h2>
              <span className="font-display text-lg font-semibold text-ink/75 md:text-xl">
                份复习资料
              </span>
            </div>
          </div>

          <div className="grid grid-cols-3 gap-px border border-ink/15 bg-ink/15 md:col-span-7">
            <div className="bg-paper-raised p-3 md:p-4">
              <p className="font-mono text-xs text-ink/65">覆盖学科</p>
              <p className="mt-1 font-display text-2xl font-bold tabular-nums md:text-3xl">
                {s.subjects}
              </p>
            </div>
            <div className="bg-paper-raised p-3 md:p-4">
              <p className="font-mono text-xs text-ink/65">归档总容量</p>
              <p className="mt-1 font-display text-2xl font-bold tabular-nums md:text-3xl">
                {s.materials_gb} GB
              </p>
            </div>
            <div className="bg-paper-raised p-3 md:p-4">
              <p className="font-mono text-xs text-accent-text">版本发布</p>
              <p className="mt-1 font-display text-2xl font-bold tabular-nums text-accent-text md:text-3xl">
                {s.releases} 次
              </p>
            </div>
          </div>
        </div>

        {/* Two-column editorial grid */}
        <div className="grid flex-1 gap-4 md:grid-cols-12">
          {/* Left: 21-release step growth curve */}
          <div className="flex flex-col justify-between border border-ink/15 bg-paper-raised p-4 md:col-span-7 md:p-5">
            <div className="mb-2 flex flex-wrap items-baseline justify-between gap-2">
              <h3 className="font-display text-base font-semibold text-ink">
                21 次发布阶梯增长曲线
              </h3>
              <span className="font-mono text-xs text-accent-text tabular-nums">
                {formatShortDate(releaseStart.date)} {releaseStart.materials} 份 → 12-30 {s.materials} 份（+{releaseAddedCount}）
              </span>
            </div>
            <LibraryReleaseStepChart releases={snapshot.lib_releases_growth} />
          </div>

          {/* Right: Proportional stacked bar + Exam Scope Wall */}
          <div className="flex flex-col justify-between gap-4 md:col-span-5">
            <div className="flex flex-1 flex-col justify-between border border-ink/15 bg-paper-raised p-4 md:p-5">
              <div>
                <div className="flex items-baseline justify-between gap-2">
                  <h3 className="font-display text-base font-semibold text-ink">
                    七类资料结构占比
                  </h3>
                  <span className="font-mono text-xs text-ink/65 tabular-nums">
                    共 {s.materials} 份
                  </span>
                </div>

                {/* Proportional stacked bar */}
                <div
                  aria-hidden="true"
                  className="mt-3 flex h-6 w-full gap-0.5 overflow-hidden bg-paper"
                >
                  {materialTypes.map((item, idx) => (
                    <div
                      key={item.key}
                      style={{ width: `${item.sharePct}%` }}
                      className={TYPE_BAR_FILLS[idx % TYPE_BAR_FILLS.length]}
                    />
                  ))}
                </div>

                {/* Compact tabular legend */}
                <div className="mt-4 grid grid-cols-2 gap-x-5 gap-y-2.5 text-xs sm:grid-cols-3 md:grid-cols-2">
                  {materialTypes.map((item, idx) => (
                    <div
                      key={item.key}
                      className="flex items-center justify-between border-b border-ink/10 pb-1.5"
                    >
                      <span className="inline-flex items-center gap-2 text-ink">
                        <span
                          aria-hidden="true"
                          className={`inline-block h-2.5 w-2.5 ${TYPE_BAR_FILLS[idx % TYPE_BAR_FILLS.length]}`}
                        />
                        <span>{item.label}</span>
                      </span>
                      <span className="font-mono font-semibold tabular-nums text-ink">
                        {item.count}
                      </span>
                    </div>
                  ))}
                </div>
              </div>

              <p className="mt-4 border-t border-ink/10 pt-3 font-mono text-xs text-ink/65">
                课件与讲义占比 55.5%，笔记与历年真题合计 183 份，覆盖期末高频刚需。
              </p>
            </div>

            {/* 17-course Exam Scope Wall callout */}
            <div className="flex items-center justify-between gap-4 border border-ink bg-ink p-4 text-paper">
              <div>
                <p className="font-mono text-xs text-accent">
                  <span className="tracking-widest">EXAM SCOPE WALL</span>
                </p>
                <p className="mt-1 font-display text-lg font-semibold text-paper">
                  {s.exam_scopes} 门期末范围墙上线
                </p>
                <p className="mt-0.5 text-xs text-paper/75">
                  把零散考纲、章节重点与真题依据收进同一张索引墙。
                </p>
              </div>
              <span className="shrink-0 font-display text-4xl font-bold tabular-nums text-accent">
                {s.exam_scopes}
              </span>
            </div>
          </div>
        </div>
      </div>
    </section>
  );
}

/**
 * SLIDE 04 — Downloads Rush
 */
export function SlideDownloads() {
  const { snapshot, dlDecSharePct } = ANNUAL_REPORT_DERIVED;
  const s = snapshot.summary;
  const maxSubject = s.top_dl_subjects[0]?.count ?? 1;

  return (
    <section
      aria-label="下载热潮：5,290 次下载与热门学科榜单"
      className="relative flex h-full w-full flex-col justify-between overflow-y-auto bg-paper px-5 pb-20 pt-20 text-ink md:px-10 md:pb-20 md:pt-22"
    >
      <div aria-hidden="true" className="bg-blueprint pointer-events-none absolute inset-0 opacity-55" />
      <RegistrationMarks />

      <div className="relative z-10 mx-auto flex w-full max-w-site flex-1 flex-col justify-between gap-4">
        {/* Top headline */}
        <div className="flex flex-wrap items-end justify-between gap-4 border-b border-ink/15 pb-3.5">
          <div>
            <p className="font-mono text-xs text-accent-text">
              <span className="tracking-widest">04 / DOWNLOADS RUSH</span>
              <span className="ml-2">期末下载冲刺</span>
            </p>
            <div className="mt-1 flex flex-wrap items-baseline gap-x-3 gap-y-1">
              <h2 className="font-display text-[clamp(3rem,6.5vw,5.2rem)] font-bold leading-[0.9] tracking-[-0.04em] tabular-nums text-ink">
                {formatInteger(s.downloads_total)}
              </h2>
              <span className="font-display text-lg font-semibold text-ink/75">
                次资料下载
              </span>
            </div>
          </div>

          <div className="flex flex-wrap gap-2">
            <div className="border border-ink bg-accent px-3.5 py-2 text-ink">
              <p className="font-mono text-xs font-semibold tabular-nums">
                12 月独占 {dlDecSharePct}%（{formatInteger(s.downloads_dec)} 次）
              </p>
            </div>
            <div className="border border-ink/20 bg-paper-raised px-3.5 py-2 text-ink">
              <p className="font-mono text-xs tabular-nums">
                单日峰值 {formatShortDate(s.downloads_peak_day.date)}：{s.downloads_peak_day.count} 次
              </p>
            </div>
          </div>
        </div>

        {/* Main Asymmetric Grid */}
        <div className="grid flex-1 gap-4 md:grid-cols-12">
          {/* Left: Monthly chart + TOP 3 Single Files */}
          <div className="flex flex-col justify-between gap-4 md:col-span-6">
            <div className="border border-ink/15 bg-paper-raised p-4">
              <div className="mb-1 flex items-center justify-between text-xs">
                <h3 className="font-display text-sm font-semibold text-ink">
                  月度下载趋势
                </h3>
                <span className="font-mono text-ink/65">2026.08 — 2027.01</span>
              </div>
              <DownloadsMonthlyBarChart data={snapshot.dl_monthly} />
            </div>

            {/* TOP 3 Single Files Podium */}
            <div className="flex flex-1 flex-col justify-between border border-ink/15 bg-paper-raised p-4">
              <div className="mb-2.5 flex items-center justify-between">
                <h3 className="font-display text-sm font-semibold text-ink">
                  最受欢迎单文件前三
                </h3>
                <span className="font-mono text-xs tracking-widest text-accent-text">
                  TOP 03
                </span>
              </div>
              <ol className="space-y-2">
                {s.top_dl_files.map((file, idx) => (
                  <li
                    key={file.title}
                    className="flex items-center justify-between gap-3 border-b border-ink/10 pb-2 last:border-b-0 last:pb-0"
                  >
                    <div className="flex min-w-0 items-center gap-2.5">
                      <span
                        className={`inline-flex h-6 w-6 shrink-0 items-center justify-center font-mono text-xs font-bold ${
                          idx === 0 ? "bg-accent text-ink" : "bg-ink text-paper"
                        }`}
                      >
                        0{idx + 1}
                      </span>
                      <span className="truncate text-xs font-medium text-ink md:text-sm">
                        {file.title}
                      </span>
                    </div>
                    <span className="shrink-0 font-mono text-xs font-bold tabular-nums text-accent-text md:text-sm">
                      {file.count} 次
                    </span>
                  </li>
                ))}
              </ol>
            </div>
          </div>

          {/* Right: TOP 5 Subjects horizontal bars */}
          <div className="flex flex-col justify-between border border-ink/15 bg-paper-raised p-4 md:col-span-6 md:p-5">
            <div>
              <div className="mb-4 flex items-center justify-between border-b border-ink/10 pb-2.5">
                <h3 className="font-display text-base font-semibold text-ink">
                  热门下载学科前五
                </h3>
                <span className="font-mono text-xs tracking-widest text-accent-text">
                  SUBJECTS TOP 05
                </span>
              </div>

              <ol className="space-y-3.5">
                {s.top_dl_subjects.map((subject, idx) => {
                  const pct = Math.round((subject.count / maxSubject) * 100);
                  return (
                    <li key={subject.name} className="space-y-1.5">
                      <div className="flex items-baseline justify-between gap-2 text-sm">
                        <span className="flex items-baseline gap-2.5 font-medium text-ink">
                          <span className="font-mono text-xs text-accent-text">
                            0{idx + 1}
                          </span>
                          <span>{subject.name}</span>
                        </span>
                        <span className="font-mono text-sm font-bold tabular-nums text-ink">
                          {formatInteger(subject.count)}
                        </span>
                      </div>
                      <div className="h-3 w-full bg-paper">
                        <div
                          style={{ width: `${pct}%` }}
                          className={`h-full ${idx === 0 ? "bg-accent" : "bg-ink"}`}
                        />
                      </div>
                    </li>
                  );
                })}
              </ol>
            </div>

            <p className="mt-4 border-t border-ink/10 pt-3 font-mono text-xs text-ink/65">
              实验报告、线代、Python 与数据结构霸榜前四，高数紧随其后。
            </p>
          </div>
        </div>
      </div>
    </section>
  );
}

/**
 * SLIDE 05 — QuizCraft Grind (Dramatic Ink-Black Inverted Editorial Slide)
 */
export function SlideQuizcraft() {
  const { snapshot, quizHourly24, quizPeakHour, quizDecSharePct } =
    ANNUAL_REPORT_DERIVED;
  const s = snapshot.summary;
  const maxBank = s.top_quiz_banks[0]?.count ?? 1;

  return (
    <section
      aria-label="刷题时刻：26,056 次作答与 24 小时热力分布"
      className="relative flex h-full w-full flex-col justify-between overflow-y-auto bg-ink px-5 pb-20 pt-20 text-paper md:px-10 md:pb-20 md:pt-22"
    >
      <div aria-hidden="true" className="bg-blueprint-dark pointer-events-none absolute inset-0 opacity-60" />
      <RegistrationMarks dark />

      <div className="relative z-10 mx-auto flex w-full max-w-site flex-1 flex-col justify-between gap-4">
        {/* Top Hero Strip */}
        <div className="grid gap-4 border-b border-line-dark pb-4 md:grid-cols-12 md:items-end">
          <div className="md:col-span-6">
            <p className="font-mono text-xs text-accent">
              <span className="tracking-widest">05 / QUIZCRAFT GRIND</span>
              <span className="ml-2 text-paper/80">刷题与冲刺节律</span>
            </p>
            <div className="mt-1 flex flex-wrap items-baseline gap-x-3">
              <h2 className="font-display text-[clamp(3rem,6.8vw,5.4rem)] font-bold leading-[0.88] tracking-[-0.04em] tabular-nums text-accent">
                {formatInteger(s.attempts_total)}
              </h2>
              <span className="font-display text-lg font-semibold text-paper">
                次作答
              </span>
            </div>
            <p className="mt-1.5 font-mono text-xs text-paper/75 tabular-nums">
              12 月独占 {quizDecSharePct}%（{formatInteger(s.attempts_dec)} 次）· 单日峰值 {formatShortDate(s.attempts_peak_day.date)}：{formatInteger(s.attempts_peak_day.count)} 次
            </p>
          </div>

          <div className="grid grid-cols-3 gap-px border border-line-dark bg-line-dark md:col-span-6">
            <div className="bg-ink p-3 md:p-4">
              <p className="font-mono text-xs text-paper/65">练习场次</p>
              <p className="mt-1 font-display text-2xl font-bold tabular-nums text-paper md:text-3xl">
                {formatInteger(s.sessions_total)}
              </p>
            </div>
            <div className="bg-ink p-3 md:p-4">
              <p className="font-mono text-xs text-paper/65">整体正确率</p>
              <p className="mt-1 font-display text-2xl font-bold tabular-nums text-paper md:text-3xl">
                {s.accuracy_pct.toFixed(1)}%
              </p>
            </div>
            <div className="bg-ink p-3 md:p-4">
              <p className="font-mono text-xs text-accent">最高峰时段</p>
              <p className="mt-1 font-display text-2xl font-bold tabular-nums text-accent md:text-3xl">
                {String(quizPeakHour.hour).padStart(2, "0")}:00
              </p>
            </div>
          </div>
        </div>

        {/* Main dark data visualization grid */}
        <div className="grid flex-1 gap-4 md:grid-cols-12">
          {/* 24-hour heatbar */}
          <div className="flex flex-col justify-between border border-line-dark bg-paper/5 p-4 md:col-span-7 md:p-5">
            <QuizHourlyHeatbarChart
              data={quizHourly24}
              peakHour={quizPeakHour.hour}
            />
            <div className="mt-3 flex flex-wrap items-center justify-between gap-2 border-t border-line-dark pt-2.5 font-mono text-xs text-paper/70">
              <span>{s.banks} 个题库 · {formatInteger(s.questions)} 道精选题目</span>
              <span>午后 14:00 爆冲 {formatInteger(quizPeakHour.attempts)} 次，深夜 00–02 点仍有 1,128 次夜读</span>
            </div>
          </div>

          {/* TOP 5 Banks */}
          <div className="flex flex-col justify-between border border-line-dark bg-paper/5 p-4 md:col-span-5 md:p-5">
            <div>
              <div className="mb-3 flex items-center justify-between border-b border-line-dark pb-2">
                <h3 className="font-display text-base font-semibold text-paper">
                  刷题量前五题库
                </h3>
                <span className="font-mono text-xs tracking-widest text-accent">
                  TOP 05 BANKS
                </span>
              </div>
              <ol className="space-y-3">
                {s.top_quiz_banks.map((bank, idx) => {
                  const pct = Math.max(8, Math.round((bank.count / maxBank) * 100));
                  return (
                    <li key={bank.name} className="space-y-1">
                      <div className="flex items-baseline justify-between gap-2 text-xs md:text-sm">
                        <span className="truncate font-medium text-paper">
                          <span className="mr-2 font-mono text-xs text-accent">
                            0{idx + 1}
                          </span>
                          {bank.name}
                        </span>
                        <span className="shrink-0 font-mono font-bold tabular-nums text-paper">
                          {formatInteger(bank.count)}
                        </span>
                      </div>
                      <div className="h-2.5 w-full bg-paper/15">
                        <div
                          style={{ width: `${pct}%` }}
                          className={`h-full ${idx === 0 ? "bg-accent" : "bg-paper/80"}`}
                        />
                      </div>
                    </li>
                  );
                })}
              </ol>
            </div>
          </div>
        </div>
      </div>
    </section>
  );
}

/**
 * SLIDE 06 — Co-Creation & Behind the Scenes (Bold International Orange Feature Block + Engineering Ledger)
 */
export function SlideCocreation() {
  const { snapshot, feedbackResolvedPct, repoSplit } = ANNUAL_REPORT_DERIVED;
  const s = snapshot.summary;
  const maxRepoCommits = repoSplit[0]?.commits ?? 1;

  return (
    <section
      aria-label="共建与幕后：反馈解决、校园共建与 1,494 次代码提交"
      className="relative flex h-full w-full flex-col justify-between overflow-y-auto bg-paper px-5 pb-20 pt-20 text-ink md:px-10 md:pb-20 md:pt-22"
    >
      <div aria-hidden="true" className="bg-blueprint pointer-events-none absolute inset-0 opacity-55" />
      <RegistrationMarks />

      <div className="relative z-10 mx-auto flex w-full max-w-site flex-1 flex-col justify-between gap-4">
        <div className="flex flex-wrap items-baseline justify-between gap-2 border-b border-ink/15 pb-3">
          <p className="font-mono text-xs text-accent-text">
            <span className="tracking-widest">06 / CO-CREATION & CODE</span>
            <span className="ml-2">共建与幕后工程</span>
          </p>
          <span className="font-mono text-xs text-ink/65">
            每一条纠错、每一次投稿、每一行提交都在推动平台更好用
          </span>
        </div>

        {/* Split High-Impact Grid: Bold International-Orange Block (ink text = 5.49:1!) + Crisp Paper Ledger */}
        <div className="grid flex-1 gap-4 md:grid-cols-12">
          {/* LEFT: Bold International-Orange Feature Block */}
          <div className="flex flex-col justify-between border-2 border-ink bg-accent p-5 text-ink md:col-span-6 md:p-6">
            <div>
              <span className="inline-block border border-ink px-2.5 py-0.5 font-mono text-xs font-semibold tracking-widest text-ink">
                FEEDBACK LOOP
              </span>
              <div className="mt-4 flex flex-wrap items-baseline gap-2">
                <h2 className="font-display text-[clamp(3.1rem,6.4vw,5.2rem)] font-bold leading-[0.88] tracking-[-0.04em] tabular-nums text-ink">
                  {s.feedbacks_resolved}
                </h2>
                <span className="font-display text-2xl font-bold tabular-nums text-ink md:text-3xl">
                  / {s.feedbacks_total}
                </span>
              </div>
              <p className="mt-2 font-display text-lg font-semibold text-ink md:text-xl">
                条纠错与反馈已解决（{feedbackResolvedPct}%）
              </p>
              <p className="mt-1 text-sm text-ink">
                另有 {s.feedbacks_archived} 条已归档，截至年末仅剩{" "}
                <strong className="underline decoration-2 underline-offset-4">
                  {s.feedbacks_pending} 条待处理
                </strong>
                。
              </p>
            </div>

            {/* Proportional feedback resolution bar */}
            <div className="my-5 border border-ink bg-ink/10 p-3.5">
              <div className="flex flex-wrap items-center justify-between gap-2 font-mono text-xs font-semibold text-ink">
                <span>已解决 {s.feedbacks_resolved} 条（{feedbackResolvedPct}%）</span>
                <span>已归档 {s.feedbacks_archived} · 待处理 {s.feedbacks_pending}</span>
              </div>
              <div
                aria-hidden="true"
                className="mt-2.5 flex h-3.5 w-full gap-0.5 border border-ink bg-accent p-0.5"
              >
                <div style={{ width: `${feedbackResolvedPct}%` }} className="h-full bg-ink" />
                <div style={{ width: "10.7%" }} className="h-full bg-ink/45" />
                <div style={{ width: "0.5%" }} className="h-full bg-paper" />
              </div>
            </div>

            {/* Co-creation 4-up subgrid inside Orange Block */}
            <div className="grid grid-cols-2 gap-px border border-ink bg-ink sm:grid-cols-4">
              <div className="bg-accent p-3">
                <p className="font-mono text-xs font-semibold text-ink">共建者</p>
                <p className="mt-1 font-display text-2xl font-bold tabular-nums text-ink">
                  {s.contributors}
                </p>
              </div>
              <div className="bg-accent p-3">
                <p className="font-mono text-xs font-semibold text-ink">资料投稿</p>
                <p className="mt-1 font-display text-2xl font-bold tabular-nums text-ink">
                  {s.submissions}
                </p>
              </div>
              <div className="bg-accent p-3">
                <p className="font-mono text-xs font-semibold text-ink">题目收藏</p>
                <p className="mt-1 font-display text-2xl font-bold tabular-nums text-ink">
                  {formatInteger(s.favorites)}
                </p>
              </div>
              <div className="bg-accent p-3">
                <p className="font-mono text-xs font-semibold text-ink">美食 / 互助</p>
                <p className="mt-1 font-display text-2xl font-bold tabular-nums text-ink">
                  {s.food_posts}/{s.campus_items}
                </p>
              </div>
            </div>
          </div>

          {/* RIGHT: Behind the Scenes Engineering Ledger */}
          <div className="flex flex-col justify-between border border-ink bg-paper-raised p-5 text-ink md:col-span-6 md:p-6">
            <div>
              <div className="flex items-center justify-between gap-2">
                <span className="border border-ink/20 bg-paper px-2.5 py-0.5 font-mono text-xs font-medium tracking-widest text-ink">
                  GITHUB REPOS × 03
                </span>
                <span className="font-mono text-xs text-accent-text">幕后持续迭代</span>
              </div>

              <div className="mt-4 grid grid-cols-2 gap-4 border-b border-ink/15 pb-4">
                <div>
                  <p className="font-mono text-xs text-ink/65">累计代码提交</p>
                  <p className="mt-1 font-display text-[clamp(2.4rem,4.5vw,3.6rem)] font-bold leading-none tabular-nums text-ink">
                    {formatInteger(s.github_commits)}
                  </p>
                </div>
                <div>
                  <p className="font-mono text-xs text-accent-text">合并 Pull Requests</p>
                  <p className="mt-1 font-display text-[clamp(2.4rem,4.5vw,3.6rem)] font-bold leading-none tabular-nums text-accent-text">
                    {formatInteger(s.github_merged_prs)}
                  </p>
                </div>
              </div>

              {/* 3-repo breakdown bars */}
              <div className="mt-4 space-y-3.5">
                {repoSplit.map((item, idx) => {
                  const pct = Math.max(10, Math.round((item.commits / maxRepoCommits) * 100));
                  return (
                    <div key={item.repo} className="space-y-1.5">
                      <div className="flex flex-wrap items-baseline justify-between gap-2 text-xs md:text-sm">
                        <span className="font-mono font-semibold text-ink">
                          {item.repo}
                        </span>
                        <span className="font-mono tabular-nums text-ink/75">
                          {formatInteger(item.commits)} commits · {item.prs} PRs
                        </span>
                      </div>
                      <div className="h-2.5 w-full bg-paper">
                        <div
                          style={{ width: `${pct}%` }}
                          className={`h-full ${idx === 0 ? "bg-ink" : idx === 1 ? "bg-accent" : "bg-ink/55"}`}
                        />
                      </div>
                    </div>
                  );
                })}
              </div>
            </div>

            <div className="mt-4 border-t border-ink/15 pt-3 font-mono text-xs text-ink/65">
              主站架构重构、资料增量构建、刷题系统与机器人协同演进，全年保持高频交付。
            </div>
          </div>
        </div>
      </div>
    </section>
  );
}

/**
 * SLIDE 07 — Personal Semester Card Preview + Poster Set Export & Return CTAs
 */
export function SlidePersonalShare({
  onDownloadAllPosters,
  downloadingPosters,
}: {
  onDownloadAllPosters: () => void;
  downloadingPosters: boolean;
}) {
  return (
    <section
      aria-label="个人学期卡预览与分享海报下载"
      className="relative flex h-full w-full flex-col justify-between overflow-y-auto bg-paper px-5 pb-20 pt-20 text-ink md:px-10 md:pb-20 md:pt-22"
    >
      <div aria-hidden="true" className="bg-blueprint pointer-events-none absolute inset-0 opacity-55" />
      <RegistrationMarks />

      <div className="relative z-10 mx-auto flex w-full max-w-site flex-1 flex-col justify-between gap-4">
        <div className="flex flex-wrap items-baseline justify-between gap-2 border-b border-ink/15 pb-3">
          <p className="font-mono text-xs text-accent-text">
            <span className="tracking-widest">07 / PERSONAL CARD & SHARE</span>
            <span className="ml-2">个人学期卡预览与套图分享</span>
          </p>
          <span className="font-mono text-xs tracking-widest text-ink/65">
            {ANNUAL_REPORT_SITE}
          </span>
        </div>

        <div className="grid flex-1 gap-5 md:grid-cols-12">
          {/* Left: Logged-out Personal Semester Card Preview */}
          <div className="flex flex-col justify-between border-2 border-ink bg-paper-raised p-5 md:col-span-6 md:p-6">
            <div>
              <div className="flex items-center justify-between gap-2 border-b border-dashed border-ink/25 pb-3">
                <span className="bg-ink px-2.5 py-1 font-mono text-xs tracking-widest text-paper">
                  SEMESTER PASS · PREVIEW
                </span>
                <span className="font-mono text-xs text-accent-text">未登录预览态</span>
              </div>

              <h2 className="mt-4 font-display text-2xl font-bold leading-snug text-ink md:text-3xl">
                登录后解锁你的 2026 个人学期卡
              </h2>
              <p className="mt-1.5 text-sm text-ink/70">
                绑定账号后，这里将基于你的个人练习记录生成专属学期卡片，不展示任何估算或占位数字。
              </p>

              {/* 4 honest planned slots */}
              <div className="mt-4 grid grid-cols-2 gap-2.5">
                {PERSONAL_CARD_PREVIEW_SLOTS.map((slot) => (
                  <div
                    key={slot.code}
                    className="border border-dashed border-ink/30 bg-paper/70 p-2.5 md:p-3.5"
                  >
                    <div className="flex items-center justify-between font-mono text-xs">
                      <span className="tracking-widest text-accent-text">{slot.code}</span>
                      <span className="text-ink/65">{slot.placeholder}</span>
                    </div>
                    <p className="mt-1 font-display text-sm font-semibold text-ink md:text-base">
                      {slot.label}
                    </p>
                    <p className="mt-0.5 text-xs text-ink/65">{slot.hint}</p>
                  </div>
                ))}
              </div>
            </div>

            <div className="mt-5 flex flex-wrap items-center gap-3 border-t border-ink/15 pt-4">
              <Link
                href="/account"
                className="inline-flex min-h-11 items-center gap-2 border border-ink bg-ink px-5 py-2.5 font-mono text-xs font-semibold text-paper transition-colors hover:border-accent hover:bg-accent hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
              >
                <span>前往登录解锁个人卡</span>
                <span aria-hidden="true">→</span>
              </Link>
              <span className="font-mono text-xs text-ink/65">
                仅在登录后读取你的个人记录
              </span>
            </div>
          </div>

          {/* Right: 6-Poster Share Pack + Navigation CTAs */}
          <div className="flex flex-col justify-between gap-4 md:col-span-6">
            <div className="flex flex-1 flex-col justify-between border border-ink/20 bg-paper-raised p-5">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div>
                  <p className="font-mono text-xs text-accent-text">
                    <span className="tracking-widest">3:4 PRINT SERIES</span>
                    <span className="ml-2">1080 × 1440 高清海报</span>
                  </p>
                  <h3 className="mt-1 font-display text-xl font-bold text-ink">
                    6 张编辑部级分享海报套图
                  </h3>
                </div>
                <button
                  type="button"
                  onClick={onDownloadAllPosters}
                  disabled={downloadingPosters}
                  className="inline-flex min-h-11 cursor-pointer items-center gap-2 border border-ink bg-accent px-4 py-2 font-mono text-xs font-semibold text-ink transition-colors hover:bg-ink hover:text-paper disabled:cursor-wait disabled:opacity-60 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
                >
                  <span>{downloadingPosters ? "正在触发下载…" : "下载全套 6 张海报"}</span>
                </button>
              </div>

              {/* 6 compact poster download tiles */}
              <div className="mt-4 grid grid-cols-2 gap-2.5 sm:grid-cols-3">
                {POSTER_ASSETS.map((poster) => (
                  <a
                    key={poster.id}
                    href={poster.href}
                    download={poster.filename}
                    className={`group flex min-h-18 flex-col justify-between border p-3 transition-colors focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring md:min-h-26 ${
                      poster.theme === "ink"
                        ? "border-ink bg-ink text-paper hover:bg-ink/90"
                        : poster.theme === "orange"
                          ? "border-ink bg-accent text-ink hover:bg-accent/90"
                          : "border-ink/20 bg-paper text-ink hover:border-ink"
                    }`}
                  >
                    <div className="flex items-center justify-between font-mono text-xs">
                      <span className="tracking-widest">{poster.index}</span>
                      <span aria-hidden="true">↓</span>
                    </div>
                    <div className="mt-2">
                      <p className="text-xs font-semibold leading-snug">
                        {poster.title}
                      </p>
                      <p
                        className={`mt-0.5 hidden text-xs md:block ${
                          poster.theme === "ink"
                            ? "text-paper/70"
                            : poster.theme === "orange"
                              ? "text-ink"
                              : "text-ink/65"
                        }`}
                      >
                        {poster.subtitle}
                      </p>
                    </div>
                  </a>
                ))}
              </div>
            </div>

            {/* Bottom Return CTAs + 2027 Colophon */}
            <div className="border border-ink bg-ink p-5 text-paper">
              <div className="flex flex-wrap items-baseline justify-between gap-2">
                <p className="font-display text-lg font-bold text-paper">
                  2027 新年快乐，下一程继续同行
                </p>
                <span className="font-mono text-xs tracking-widest text-accent">
                  — HENU KIT
                </span>
              </div>
              <div className="mt-4 flex flex-wrap gap-2.5">
                <Link
                  href="/"
                  className="inline-flex min-h-11 items-center border border-paper/35 bg-transparent px-4 py-2 font-mono text-xs font-medium text-paper transition-colors hover:border-accent hover:bg-accent hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
                >
                  返回首页
                </Link>
                <Link
                  href="/library"
                  className="inline-flex min-h-11 items-center border border-paper/35 bg-transparent px-4 py-2 font-mono text-xs font-medium text-paper transition-colors hover:border-accent hover:bg-accent hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
                >
                  去资料库
                </Link>
                <Link
                  href="/practice"
                  className="inline-flex min-h-11 items-center border border-accent bg-accent px-4 py-2 font-mono text-xs font-semibold text-ink transition-colors hover:border-paper hover:bg-paper hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
                >
                  去刷题
                </Link>
              </div>
            </div>
          </div>
        </div>
      </div>
    </section>
  );
}
