"use client";

import React, { useState } from "react";
import {
  formatInteger,
  formatMonthShort,
  formatShortDate,
  type DownloadMonthlyPoint,
  type EsaDailyPoint,
  type LibraryReleasePoint,
  type QuizHourlyPoint,
} from "@/data/annual-report-2026";

/**
 * Slide 02: 31-day Aliyun ESA daily requests bar chart.
 * Interactive hover/focus readout with static peak callout for 2026-12-14 (56,459).
 */
export function EsaDailyBarChart({
  data,
  peakDate,
}: {
  data: EsaDailyPoint[];
  peakDate: string;
}) {
  const [activeIndex, setActiveIndex] = useState<number | null>(null);
  const maxRequests = Math.max(...data.map((d) => d.requests), 1);
  const width = 760;
  const height = 248;
  const padL = 44;
  const padR = 12;
  const padT = 36;
  const padB = 34;
  const plotW = width - padL - padR;
  const plotH = height - padT - padB;
  const step = plotW / data.length;
  const barW = Math.max(8, step - 6);

  const selected = activeIndex !== null ? data[activeIndex] : null;
  const peakIndex = data.findIndex((d) => d.date === peakDate);
  const peakX = padL + peakIndex * step + step / 2;

  const yTicks = [0, 20000, 40000, 60000];
  const yScaleMax = 60000;

  return (
    <div className="w-full">
      <div className="mb-2 flex flex-wrap items-center justify-between gap-2 text-xs text-ink/70">
        <span className="font-mono tabular-nums">
          {selected
            ? `${selected.date} · ${formatInteger(selected.requests)} 次请求 · ${(selected.traffic_bytes / (1024 * 1024)).toFixed(1)} MB`
            : `单日峰值：${peakDate}（${formatInteger(maxRequests)} 次）`}
        </span>
        <span className="font-mono text-ink/60">悬停柱条查看逐日请求</span>
      </div>

      <svg
        viewBox={`0 0 ${width} ${height}`}
        role="img"
        aria-label={`阿里云 ESA 2026 年 12 月 1 日至 12 月 31 日逐日请求柱状图，峰值 12 月 14 日 ${formatInteger(maxRequests)} 次`}
        className="h-auto w-full select-none"
      >
        {/* Horizontal hairlines */}
        {yTicks.map((tick) => {
          const y = Number((padT + plotH - (tick / yScaleMax) * plotH).toFixed(2));
          return (
            <g key={tick}>
              <line
                x1={padL}
                y1={y}
                x2={width - padR}
                y2={y}
                stroke="rgba(22,21,19,0.14)"
                strokeWidth="1"
                strokeDasharray={tick === 0 ? undefined : "2 4"}
              />
              <text
                x={padL - 8}
                y={y + 4}
                textAnchor="end"
                fontSize="11"
                fontFamily="var(--font-mono)"
                fill="#6B6A66"
              >
                {tick === 0 ? "0" : `${tick / 1000}k`}
              </text>
            </g>
          );
        })}

        {/* Bars */}
        {data.map((point, index) => {
          const barH = Math.max(2, (point.requests / yScaleMax) * plotH);
          const x = Number((padL + index * step + (step - barW) / 2).toFixed(2));
          const y = Number((padT + plotH - barH).toFixed(2));
          const isPeak = point.date === peakDate;
          const isActive = activeIndex === index;
          const isHigh = point.requests >= 35000;
          const fill = isPeak
            ? "#FF4D00"
            : isActive
              ? "#BB3800"
              : isHigh
                ? "#161513"
                : "rgba(22,21,19,0.42)";

          return (
            <g
              key={point.date}
              onMouseEnter={() => setActiveIndex(index)}
              onMouseLeave={() => setActiveIndex(null)}
              className="cursor-pointer"
            >
              {/* Invisible full-column hit target */}
              <rect
                x={padL + index * step}
                y={padT}
                width={step}
                height={plotH}
                fill="transparent"
              />
              <rect x={x} y={y} width={barW} height={barH} fill={fill} />
            </g>
          );
        })}

        {/* Peak marker */}
        {peakIndex >= 0 && (
          <g>
            <line
              x1={peakX}
              y1={20}
              x2={peakX}
              y2={Number((padT + plotH - (maxRequests / yScaleMax) * plotH - 4).toFixed(2))}
              stroke="#BB3800"
              strokeWidth="1.2"
            />
            <text
              x={peakX + 6}
              y={18}
              fontSize="12"
              fontWeight="600"
              fontFamily="var(--font-mono)"
              fill="#BB3800"
            >
              12-14 PEAK · {formatInteger(maxRequests)}
            </text>
          </g>
        )}

        {/* X axis ticks */}
        {[0, 7, 13, 19, 27, 30].map((idx) => {
          const item = data[idx];
          if (!item) return null;
          const x = Number((padL + idx * step + step / 2).toFixed(2));
          return (
            <text
              key={item.date}
              x={x}
              y={height - 10}
              textAnchor="middle"
              fontSize="11"
              fontFamily="var(--font-mono)"
              fill={item.date === peakDate ? "#BB3800" : "#6B6A66"}
              fontWeight={item.date === peakDate ? "600" : "400"}
            >
              {formatShortDate(item.date)}
            </text>
          );
        })}
      </svg>
    </div>
  );
}

/**
 * Slide 03: 21-release step growth SVG curve (349 -> 642 materials).
 */
export function LibraryReleaseStepChart({
  releases,
}: {
  releases: LibraryReleasePoint[];
}) {
  const width = 620;
  const height = 296;
  const padL = 42;
  const padR = 20;
  const padT = 36;
  const padB = 34;
  const plotW = width - padL - padR;
  const plotH = height - padT - padB;

  const yMin = 300;
  const yMax = 680;
  const count = releases.length;

  const coords = releases.map((point, idx) => {
    const x = Number((padL + (idx / Math.max(count - 1, 1)) * plotW).toFixed(2));
    const y = Number((padT + plotH - ((point.materials - yMin) / (yMax - yMin)) * plotH).toFixed(2));
    return { ...point, idx, x, y };
  });

  // Build orthogonal step path
  const stepSegments: string[] = [];
  coords.forEach((pt, idx) => {
    if (idx === 0) {
      stepSegments.push(`M ${pt.x} ${pt.y}`);
    } else {
      stepSegments.push(`H ${pt.x} V ${pt.y}`);
    }
  });
  const stepPath = stepSegments.join(" ");
  const last = coords[coords.length - 1];
  const first = coords[0];
  const areaPath = `${stepPath} L ${last.x} ${padT + plotH} L ${first.x} ${padT + plotH} Z`;

  // Biggest single release jump is index 12 (2026-12-13: 509 -> 599)
  const jumpPoint = coords[12];
  const yTicks = [350, 450, 550, 650];

  return (
    <svg
      viewBox={`0 0 ${width} ${height}`}
      role="img"
      aria-label="资料库 21 次发布阶梯增长曲线：从 2026 年 8 月 14 日 349 份增长至 12 月 30 日 642 份"
      className="h-auto w-full select-none"
    >
      {/* Grid */}
      {yTicks.map((tick) => {
        const y = Number((padT + plotH - ((tick - yMin) / (yMax - yMin)) * plotH).toFixed(2));
        return (
          <g key={tick}>
            <line
              x1={padL}
              y1={y}
              x2={width - padR}
              y2={y}
              stroke="rgba(22,21,19,0.12)"
              strokeWidth="1"
              strokeDasharray="2 4"
            />
            <text
              x={padL - 8}
              y={y + 4}
              textAnchor="end"
              fontSize="11"
              fontFamily="var(--font-mono)"
              fill="#6B6A66"
            >
              {tick}
            </text>
          </g>
        );
      })}

      {/* Baseline */}
      <line
        x1={padL}
        y1={padT + plotH}
        x2={width - padR}
        y2={padT + plotH}
        stroke="rgba(22,21,19,0.22)"
        strokeWidth="1"
      />

      {/* Area fill */}
      <path d={areaPath} fill="rgba(255,77,0,0.09)" />

      {/* Step line */}
      <path d={stepPath} fill="none" stroke="#161513" strokeWidth="2.2" />

      {/* Release nodes */}
      {coords.map((pt) => {
        const highlight = pt.idx === 0 || pt.idx === 12 || pt.idx === coords.length - 1;
        return (
          <circle
            key={`${pt.date}-${pt.idx}`}
            cx={pt.x}
            cy={pt.y}
            r={highlight ? 4.2 : 2.3}
            fill={pt.idx === 12 || pt.idx === coords.length - 1 ? "#FF4D00" : "#161513"}
          />
        );
      })}

      {/* Jump callout on 12-13 (+90) */}
      {jumpPoint && (
        <g>
          <line
            x1={jumpPoint.x}
            y1={jumpPoint.y - 6}
            x2={jumpPoint.x}
            y2={20}
            stroke="#BB3800"
            strokeWidth="1"
            strokeDasharray="2 2"
          />
          <text
            x={jumpPoint.x - 4}
            y={16}
            textAnchor="middle"
            fontSize="11"
            fontWeight="600"
            fontFamily="var(--font-mono)"
            fill="#BB3800"
          >
            12-13 +90 → 599
          </text>
        </g>
      )}

      {/* End label */}
      {last && (
        <text
          x={last.x - 4}
          y={last.y - 10}
          textAnchor="end"
          fontSize="12"
          fontWeight="700"
          fontFamily="var(--font-mono)"
          fill="#161513"
        >
          642
        </text>
      )}

      {/* X axis milestone labels */}
      {[0, 6, 10, 12, coords.length - 1].map((idx) => {
        const pt = coords[idx];
        if (!pt) return null;
        return (
          <text
            key={`x-${idx}`}
            x={pt.x}
            y={height - 10}
            textAnchor={idx === 0 ? "start" : idx === coords.length - 1 ? "end" : "middle"}
            fontSize="11"
            fontFamily="var(--font-mono)"
            fill="#6B6A66"
          >
            {formatShortDate(pt.date)}
          </text>
        );
      })}
    </svg>
  );
}

/**
 * Slide 04: Monthly downloads bar chart (2026-08 to 2027-01).
 */
export function DownloadsMonthlyBarChart({
  data,
}: {
  data: DownloadMonthlyPoint[];
}) {
  const width = 460;
  const height = 212;
  const padL = 38;
  const padR = 12;
  const padT = 28;
  const padB = 34;
  const plotW = width - padL - padR;
  const plotH = height - padT - padB;
  const maxVal = 3800;
  const step = plotW / data.length;
  const barW = Math.min(44, step - 16);

  return (
    <svg
      viewBox={`0 0 ${width} ${height}`}
      role="img"
      aria-label="2026 年 8 月至 2027 年 1 月资料月度下载柱状图，12 月下载 3,508 次"
      className="h-auto w-full select-none"
    >
      {[0, 1000, 2000, 3000].map((tick) => {
        const y = Number((padT + plotH - (tick / maxVal) * plotH).toFixed(2));
        return (
          <g key={tick}>
            <line
              x1={padL}
              y1={y}
              x2={width - padR}
              y2={y}
              stroke="rgba(22,21,19,0.12)"
              strokeWidth="1"
              strokeDasharray={tick === 0 ? undefined : "2 4"}
            />
            <text
              x={padL - 8}
              y={y + 4}
              textAnchor="end"
              fontSize="11"
              fontFamily="var(--font-mono)"
              fill="#6B6A66"
            >
              {tick === 0 ? "0" : `${tick / 1000}k`}
            </text>
          </g>
        );
      })}

      {data.map((row, idx) => {
        const barH = Math.max(3, (row.downloads / maxVal) * plotH);
        const x = Number((padL + idx * step + (step - barW) / 2).toFixed(2));
        const y = Number((padT + plotH - barH).toFixed(2));
        const isDec = row.month === "2026-12";

        return (
          <g key={row.month}>
            <rect
              x={x}
              y={y}
              width={barW}
              height={barH}
              fill={isDec ? "#FF4D00" : "#161513"}
              fillOpacity={isDec ? 1 : 0.78}
            />
            <text
              x={Number((x + barW / 2).toFixed(2))}
              y={Math.max(16, y - 6)}
              textAnchor="middle"
              fontSize="11"
              fontWeight={isDec ? "700" : "500"}
              fontFamily="var(--font-mono)"
              fill={isDec ? "#BB3800" : "#161513"}
            >
              {formatInteger(row.downloads)}
            </text>
            <text
              x={Number((x + barW / 2).toFixed(2))}
              y={height - 10}
              textAnchor="middle"
              fontSize="12"
              fontWeight={isDec ? "700" : "400"}
              fill={isDec ? "#BB3800" : "#6B6A66"}
            >
              {formatMonthShort(row.month)}
            </text>
          </g>
        );
      })}
    </svg>
  );
}

/**
 * Slide 05 (Ink-Black): 24-hour QuizCraft activity heatbar SVG highlighting 14:00 (6,062).
 */
export function QuizHourlyHeatbarChart({
  data,
  peakHour,
}: {
  data: QuizHourlyPoint[];
  peakHour: number;
}) {
  const [activeHour, setActiveHour] = useState<number | null>(null);
  const maxAttempts = Math.max(...data.map((d) => d.attempts), 1);
  const width = 620;
  const height = 228;
  const padL = 40;
  const padR = 12;
  const padT = 36;
  const padB = 34;
  const plotW = width - padL - padR;
  const plotH = height - padT - padB;
  const step = plotW / 24;
  const barW = Math.max(10, step - 6);
  const scaleMax = 6500;

  const selected = activeHour !== null ? data[activeHour] : null;
  const peakX = Number((padL + peakHour * step + step / 2).toFixed(2));

  return (
    <div className="w-full">
      <div className="mb-2 flex flex-wrap items-center justify-between gap-2 text-xs text-paper/75">
        <span className="font-mono tabular-nums">
          {selected
            ? `${String(selected.hour).padStart(2, "0")}:00–${String(selected.hour).padStart(2, "0")}:59 · ${formatInteger(selected.attempts)} 次作答`
            : `全天最高峰：14:00 时段 ${formatInteger(maxAttempts)} 次作答`}
        </span>
        <span className="font-mono text-paper/60">24 小时作答热力分布</span>
      </div>

      <svg
        viewBox={`0 0 ${width} ${height}`}
        role="img"
        aria-label={`刷题 24 小时作答分布柱状图，14 点达到全天峰值 ${formatInteger(maxAttempts)} 次`}
        className="h-auto w-full select-none"
      >
        {[0, 2000, 4000, 6000].map((tick) => {
          const y = Number((padT + plotH - (tick / scaleMax) * plotH).toFixed(2));
          return (
            <g key={tick}>
              <line
                x1={padL}
                y1={y}
                x2={width - padR}
                y2={y}
                stroke="rgba(242,240,234,0.16)"
                strokeWidth="1"
                strokeDasharray={tick === 0 ? undefined : "2 4"}
              />
              <text
                x={padL - 8}
                y={y + 4}
                textAnchor="end"
                fontSize="11"
                fontFamily="var(--font-mono)"
                fill="rgba(242,240,234,0.68)"
              >
                {tick === 0 ? "0" : `${tick / 1000}k`}
              </text>
            </g>
          );
        })}

        {data.map((point) => {
          const barH = point.attempts === 0 ? 2 : Math.max(4, (point.attempts / scaleMax) * plotH);
          const x = Number((padL + point.hour * step + (step - barW) / 2).toFixed(2));
          const y = Number((padT + plotH - barH).toFixed(2));
          const isPeak = point.hour === peakHour;
          const isEvening = point.hour >= 16 && point.hour <= 23;
          const isActive = activeHour === point.hour;
          const fill = isPeak
            ? "#FF4D00"
            : isActive
              ? "#F2F0EA"
              : point.attempts === 0
                ? "rgba(242,240,234,0.14)"
                : isEvening
                  ? "rgba(255,77,0,0.62)"
                  : "rgba(242,240,234,0.48)";

          return (
            <g
              key={point.hour}
              onMouseEnter={() => setActiveHour(point.hour)}
              onMouseLeave={() => setActiveHour(null)}
              className="cursor-pointer"
            >
              <rect
                x={padL + point.hour * step}
                y={padT}
                width={step}
                height={plotH}
                fill="transparent"
              />
              <rect x={x} y={y} width={barW} height={barH} fill={fill} />
            </g>
          );
        })}

        {/* 14:00 peak annotation */}
        <g>
          <line
            x1={peakX}
            y1={20}
            x2={peakX}
            y2={Number((padT + plotH - (maxAttempts / scaleMax) * plotH - 4).toFixed(2))}
            stroke="#FF4D00"
            strokeWidth="1.2"
          />
          <text
            x={peakX + 6}
            y={18}
            fontSize="12"
            fontWeight="700"
            fontFamily="var(--font-mono)"
            fill="#FF4D00"
          >
            14:00 PEAK · {formatInteger(maxAttempts)}
          </text>
        </g>

        {/* Hour labels */}
        {[0, 4, 8, 12, 14, 18, 22].map((hr) => {
          const x = Number((padL + hr * step + step / 2).toFixed(2));
          return (
            <text
              key={hr}
              x={x}
              y={height - 10}
              textAnchor="middle"
              fontSize="11"
              fontFamily="var(--font-mono)"
              fill={hr === peakHour ? "#FF4D00" : "rgba(242,240,234,0.68)"}
              fontWeight={hr === peakHour ? "700" : "400"}
            >
              {String(hr).padStart(2, "0")}:00
            </text>
          );
        })}
      </svg>
    </div>
  );
}
