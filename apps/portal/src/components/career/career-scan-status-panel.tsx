"use client";

import {
  careerDigestStatusLabel,
  careerScanFailedMessage,
  careerScanStageLabel,
  careerSearchStatusLabel,
  formatCareerSearchTime,
} from "@/lib/career/career-scan-state";
import type { CareerScanPollState } from "@/lib/career/career-scan-state";
import type { CareerSearch } from "@/lib/api/types";
import { visibleCareerMatches } from "@/lib/career/result";
import { useState } from "react";
import { Input } from "@/components/ui/input";
import { matchesSearchText } from "@/lib/search-text";

/**
 * 异步扫描任务状态区（#402）：active/completed/failed 三态展示。
 *
 * - active：queued/running + stage 中文阶段；提示可关闭页面。
 * - completed：只展示持久化结果（status=completed + 创建时间），绝不本地伪造计数。
 * - failed：稳定可理解文案 + 重新扫描入口，不展示内部细节。
 */
export default function CareerScanStatusPanel({
  state,
  emailEnabled,
  onRetry,
  filterJobs = false,
}: {
  state: CareerScanPollState;
  /** 画像里的邮件简报开关；决定 active 态提示是否承诺邮件通知。 */
  emailEnabled: boolean;
  onRetry: () => void;
  filterJobs?: boolean;
}) {
  if (state.kind === "active") {
    return <ActivePanel search={state.search} pollError={state.pollError} emailEnabled={emailEnabled} />;
  }
  if (state.kind === "completed") {
    return <CompletedPanel key={state.search.id} search={state.search} filterJobs={filterJobs} />;
  }
  return <FailedPanel search={state.search} onRetry={onRetry} />;
}

function ActivePanel({
  search,
  pollError,
  emailEnabled,
}: {
  search: CareerSearch;
  pollError: string | null;
  emailEnabled: boolean;
}) {
  const stageLabel = careerScanStageLabel(search.stage);
  return (
    <div
      data-career-scan-status="running"
      aria-live="polite"
      className="mt-6 max-w-xl border border-ink px-4 py-4"
    >
      <div className="flex items-center justify-between gap-3">
        <p className="font-mono text-xs text-ink/60">正在扫描</p>
        <span className="border border-ink/30 px-2 py-0.5 font-mono text-xs text-ink/60">
          {careerSearchStatusLabel(search.status)}
        </span>
      </div>
      <p className="mt-2 text-sm leading-6 text-ink/75">
        {search.status === "queued"
          ? "任务已进入队列，正在等待后台执行。"
          : stageLabel
            ? `扫描进行中：${stageLabel}。`
            : "扫描进行中，请稍候。"}
      </p>
      <p className="mt-2 text-sm leading-6 text-ink/65">
        {emailEnabled
          ? "可以关闭本页面，扫描会在后台继续，完成后会向你的账户邮箱发送结果简报。"
          : "可以关闭本页面，扫描会在后台继续，稍后回来即可查看结果。"}
      </p>
      <p className="mt-1 font-mono text-xs tracking-[0.15em] text-ink/60">
        #{search.id.slice(0, 8)}
      </p>
      {pollError ? (
        <p
          role="status"
          className="mt-2 border-t border-line pt-2 font-mono text-xs text-accent-text"
        >
          {pollError}
        </p>
      ) : null}
    </div>
  );
}

function CompletedPanel({ search, filterJobs }: { search: CareerSearch; filterJobs: boolean }) {
  const [query, setQuery] = useState("");
  const [selectedSource, setSelectedSource] = useState<string | null>(null);
  const jobs = search.result ? visibleCareerMatches(search.result) : [];
  const jobSources = [...new Set(jobs.map((job) => job.source_key?.trim()).filter(Boolean))];
  const matches = jobs.filter((job) =>
    (!selectedSource || selectedSource === job.source_key?.trim()) &&
    matchesSearchText(query, job.title, job.company, job.location ?? "", ...job.match_reasons)
  );
  const includesOtherJobs = search.result?.matched_count === 0 || matches.some((job) => job.match_score <= 0);
  const sources = search.result?.sources ?? [];
  const digestStatus = careerDigestStatusLabel(search) ?? "历史任务无邮件状态";
  return (
    <div
      data-career-scan-status="completed"
      aria-live="polite"
      className="mt-6 max-w-3xl border border-ink px-4 py-4"
    >
      <div className="flex items-center justify-between gap-3">
        <p className="font-mono text-xs text-ink/60">扫描完成</p>
        <span className="border border-ink/40 px-2 py-0.5 font-mono text-xs text-ink/70">
          {careerSearchStatusLabel(search.status)}
        </span>
      </div>
      <p className="mt-2 text-sm leading-6 text-ink/75">
        {search.result?.summary ?? "扫描已完成，结果已保存。"}
      </p>
      <p className="mt-1 font-mono text-xs text-ink/60">
        {formatCareerSearchTime(search.created_at)}
        {` · ${digestStatus}`}
      </p>
      {search.result ? (
        <div className="mt-4 grid grid-cols-3 border-y border-line py-3 text-center font-mono text-xs text-ink/60">
          <p>来源<br /><strong className="text-base text-ink">{search.result.source_count}</strong></p>
          <p>岗位<br /><strong className="text-base text-ink">{search.result.job_count}</strong></p>
          <p>相关岗位<br /><strong className="text-base text-accent-text">{search.result.matched_count}</strong></p>
        </div>
      ) : null}
      {sources.length ? (
        <div className="mt-4">
          <p className="font-mono text-xs text-ink/60">招聘来源状态</p>
          <ul className="mt-2 grid gap-2 sm:grid-cols-2">
            {sources.map((source) => (
              <li key={source.key} className="flex items-center justify-between gap-3 border border-line px-3 py-2 text-xs">
                <span className="font-mono text-ink/70">{source.key.replace(/^getwork\./, "")}</span>
                <span className={source.status === "success" ? "text-ink/60" : "text-accent-text"}>
                  {source.status === "success"
                    ? `已响应 · 收录 ${source.found} 个岗位`
                    : "暂时不可用"}
                </span>
              </li>
            ))}
          </ul>
        </div>
      ) : null}
      {filterJobs && jobs.length > 0 ? (
        <div className="mt-4 space-y-3">
          <label className="block text-xs text-ink/70">
            搜索岗位
            <Input type="search" value={query} onChange={(event) => setQuery(event.target.value)} placeholder="岗位、公司或城市" className="mt-1" />
          </label>
          {jobSources.length > 0 && (
            <div role="group" aria-label="岗位来源" className="flex flex-wrap gap-2">
              {[null, ...jobSources].map((source) => (
                <button type="button" key={source === null ? "all-sources" : `source:${source}`} aria-pressed={selectedSource === source} onClick={() => setSelectedSource(source)} className="min-h-11 min-w-11 border border-line px-3 text-xs aria-pressed:border-ink aria-pressed:bg-ink aria-pressed:text-paper focus-visible:outline-2 focus-visible:outline-focus-ring">
                  {source === null ? "全部来源" : source.replace(/^getwork\./, "") || source}
                </button>
              ))}
            </div>
          )}
        </div>
      ) : null}
      {matches.length ? (
        <div className="mt-4">
          <p className="text-xs leading-5 text-ink/60">
            {includesOtherJobs ? `展示共 ${matches.length} 个岗位` : `以下共 ${matches.length} 个匹配岗位`}，已按与你求职画像的相关性由高到低排序。
          </p>
          <ol className="mt-3 space-y-3">
          {matches.map((job) => (
            <li key={`${job.source_key}:${job.url}`} className="border border-line p-3">
              <div className="flex items-start justify-between gap-3">
                <div>
                  <p className="font-display text-lg font-bold">{job.title}</p>
                  <p className="mt-1 text-xs text-ink/60">{job.company} · {job.location || "地点待确认"}</p>
                </div>
                <span className="border border-accent px-2 py-1 font-mono text-xs text-accent-text">相关度 {job.match_score}</span>
              </div>
              {job.match_reasons.length ? (
                <p className="mt-2 text-xs leading-5 text-ink/60">{job.match_reasons.join("；")}</p>
              ) : (
                <p className="mt-2 text-xs leading-5 text-ink/60">暂未命中画像关键词，仍可查看官方岗位。</p>
              )}
              {/* 一行小字只有 16px 高：点击区撑到 44px（DESIGN_SYSTEM §13）。 */}
              <a href={job.url} target="_blank" rel="noreferrer" className="mt-1 inline-flex min-h-11 items-center font-mono text-xs text-accent-text hover:underline">
                查看官方岗位 →
              </a>
            </li>
          ))}
          </ol>
        </div>
      ) : jobs.length ? (
        <p className="mt-3 text-sm text-ink/70">没有符合当前筛选条件的岗位。</p>
      ) : search.result ? (
        <p className="mt-3 text-xs leading-5 text-ink/60">
          {search.result.job_count === 0
            ? "本次扫描已完成，但没有发现岗位。"
            : "本次各来源未返回可展示的岗位，可根据上方来源状态稍后重试。"}
        </p>
      ) : null}
    </div>
  );
}

function FailedPanel({ search, onRetry }: { search: CareerSearch; onRetry: () => void }) {
  return (
    <div
      data-career-scan-status="failed"
      aria-live="polite"
      className="mt-6 max-w-xl border border-accent px-4 py-4"
    >
      <div className="flex items-center justify-between gap-3">
        <p className="font-mono text-xs text-accent-text">扫描未完成</p>
        <span className="border border-accent/60 px-2 py-0.5 font-mono text-xs text-accent-text">
          {careerSearchStatusLabel(search.status)}
        </span>
      </div>
      <p className="mt-2 text-sm leading-6 text-ink/75">{careerScanFailedMessage(search.error_code)}。</p>
      <p className="mt-2 text-sm leading-6 text-ink/65">
        {search.error_code === "JOB_SOURCE_DISABLED"
          ? "来源恢复后可以重新发起扫描，之前的扫描记录不会丢失。"
          : "你可以重新发起一次扫描，之前的扫描记录不会丢失。"}
      </p>
      <button
        type="button"
        onClick={onRetry}
        className="mt-4 inline-flex min-h-11 items-center justify-center border border-ink px-5 py-2 font-mono text-xs transition-colors hover:bg-ink hover:text-paper"
      >
        重新扫描 →
      </button>
    </div>
  );
}
