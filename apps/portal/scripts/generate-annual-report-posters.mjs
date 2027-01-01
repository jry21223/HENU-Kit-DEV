import { copyFileSync, mkdirSync, readFileSync, statSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { chromium } from "playwright-core";
import QRCode from "qrcode";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const PORTAL_DIR = path.resolve(__dirname, "..");
const DATA_PATH = path.join(PORTAL_DIR, "src/data/annual-report-2026.json");
const OUTPUT_DIR =
  process.env.ANNUAL_REPORT_POSTER_OUT_DIR ||
  "/Users/jerry/Documents/Codex/2027-01-01/hk-annual-report-169/posters";
const PUBLIC_POSTERS_DIR = path.join(PORTAL_DIR, "public/report/2026/posters");

const snapshot = JSON.parse(readFileSync(DATA_PATH, "utf8"));
const s = snapshot.summary;

// Derived verified values directly from JSON
const esaDaily = [...snapshot.esa_daily].sort((a, b) => a.date.localeCompare(b.date));
const esaMinDate = esaDaily[0].date;
const esaMaxDate = esaDaily[esaDaily.length - 1].date;
const esaReqSum = esaDaily.reduce((acc, r) => acc + r.requests, 0);
const esaBytesSum = esaDaily.reduce((acc, r) => acc + r.traffic_bytes, 0);
const esaGiB = (esaBytesSum / 1024 ** 3).toFixed(2);
const esaPeak = esaDaily.reduce((best, r) => (r.requests > best.requests ? r : best), esaDaily[0]);
const esaTrafficPeak = esaDaily.reduce(
  (best, r) => (r.traffic_bytes > best.traffic_bytes ? r : best),
  esaDaily[0]
);

const hourlyMap = new Map(snapshot.quiz_hourly.map((h) => [h.hour, h.attempts]));
const quizHourly24 = Array.from({ length: 24 }, (_, hour) => ({
  hour,
  attempts: hourlyMap.get(hour) ?? 0,
}));
const quizPeakHour = quizHourly24.reduce(
  (best, h) => (h.attempts > best.attempts ? h : best),
  quizHourly24[0]
);

const dlDecPct = ((s.downloads_dec / s.downloads_total) * 100).toFixed(1);
const quizDecPct = ((s.attempts_dec / s.attempts_total) * 100).toFixed(1);
const feedbackPct = ((s.feedbacks_resolved / s.feedbacks_total) * 100).toFixed(1);

const fmt = (n) => new Intl.NumberFormat("en-US", { maximumFractionDigits: 0 }).format(n);
const shortDate = (iso) => iso.slice(5);

const materialTypes = [
  { label: "课件", count: s.material_types.slides, color: "#161513" },
  { label: "讲义", count: s.material_types.handout, color: "#FF4D00" },
  { label: "笔记", count: s.material_types.note, color: "#3C3A36" },
  { label: "真题", count: s.material_types.exam, color: "#BB3800" },
  { label: "习题", count: s.material_types.exercise, color: "#6B6A66" },
  { label: "教材", count: s.material_types.textbook, color: "#9C9A93" },
  { label: "答案", count: s.material_types.answer, color: "#C9C6BD" },
];

const repoSplit = [
  { repo: "HENU-Kit-DEV", commits: s.github_commits_split["HENU-Kit-DEV"], prs: s.github_prs_split["HENU-Kit-DEV"], color: "#161513" },
  { repo: "HENU-Final-Review", commits: s.github_commits_split["HENU-Final-Review"], prs: s.github_prs_split["HENU-Final-Review"], color: "#FF4D00" },
  { repo: "henubot", commits: s.github_commits_split.henubot, prs: s.github_prs_split.henubot, color: "#6B6A66" },
];

function buildTorusSvg(size = 560, dark = true) {
  const strokePrimary = dark ? "rgba(242,240,234,0.28)" : "rgba(22,21,19,0.22)";
  const strokeSoft = dark ? "rgba(242,240,234,0.12)" : "rgba(22,21,19,0.10)";
  const cx = 240;
  const cy = 240;
  const majorR = 122;
  const rx = 62;
  const ry = 28;
  const rings = Array.from({ length: 24 }, (_, idx) => {
    const deg = (idx * 360) / 24;
    const rad = (deg * Math.PI) / 180;
    const ex = (cx + Math.cos(rad) * majorR).toFixed(2);
    const ey = (cy + Math.sin(rad) * majorR).toFixed(2);
    const isAccent = idx % 6 === 0;
    return `<ellipse cx="${ex}" cy="${ey}" rx="${rx}" ry="${ry}" transform="rotate(${(deg + 90).toFixed(1)} ${ex} ${ey})" stroke="${isAccent ? "#FF4D00" : strokePrimary}" stroke-width="${isAccent ? "1.6" : "0.95"}" />`;
  }).join("");

  return `
  <svg width="${size}" height="${size}" viewBox="0 0 480 480" fill="none" xmlns="http://www.w3.org/2000/svg">
    <circle cx="${cx}" cy="${cy}" r="218" stroke="${strokeSoft}" stroke-width="1" stroke-dasharray="4 8"/>
    <circle cx="${cx}" cy="${cy}" r="186" stroke="${strokeSoft}" stroke-width="1"/>
    <circle cx="${cx}" cy="${cy}" r="60" stroke="${strokePrimary}" stroke-width="1" stroke-dasharray="4 5"/>
    <line x1="16" y1="${cy}" x2="464" y2="${cy}" stroke="${strokeSoft}" stroke-width="1" stroke-dasharray="2 6"/>
    <line x1="${cx}" y1="16" x2="${cx}" y2="464" stroke="${strokeSoft}" stroke-width="1" stroke-dasharray="2 6"/>
    <rect x="44" y="44" width="392" height="392" stroke="${strokeSoft}" stroke-width="1"/>
    <path d="M44 62V44H62M436 62V44H418M44 418V436H62M436 418V436H418" stroke="#FF4D00" stroke-width="2"/>
    ${rings}
    <circle cx="${cx}" cy="${cy}" r="5" fill="#FF4D00"/>
    <circle cx="240" cy="54" r="4.5" fill="#FF4D00"/>
    <circle cx="426" cy="240" r="4.5" fill="#FF4D00"/>
    <circle cx="109" cy="371" r="4" fill="${dark ? "#F2F0EA" : "#161513"}"/>
  </svg>`;
}

function buildLibraryStepSvg() {
  const w = 900;
  const h = 230;
  const padL = 50;
  const padR = 24;
  const padT = 36;
  const padB = 34;
  const plotW = w - padL - padR;
  const plotH = h - padT - padB;
  const yMin = 300;
  const yMax = 680;
  const rel = snapshot.lib_releases_growth;
  const pts = rel.map((r, i) => ({
    ...r,
    i,
    x: padL + (i / (rel.length - 1)) * plotW,
    y: padT + plotH - ((r.materials - yMin) / (yMax - yMin)) * plotH,
  }));
  const d = pts
    .map((p, i) => (i === 0 ? `M ${p.x.toFixed(1)} ${p.y.toFixed(1)}` : `H ${p.x.toFixed(1)} V ${p.y.toFixed(1)}`))
    .join(" ");
  const last = pts[pts.length - 1];
  const first = pts[0];
  const area = `${d} L ${last.x.toFixed(1)} ${(padT + plotH).toFixed(1)} L ${first.x.toFixed(1)} ${(padT + plotH).toFixed(1)} Z`;
  const jump = pts[12]; // 12-13 -> 599

  const grid = [350, 450, 550, 650]
    .map((t) => {
      const y = (padT + plotH - ((t - yMin) / (yMax - yMin)) * plotH).toFixed(1);
      return `<line x1="${padL}" y1="${y}" x2="${w - padR}" y2="${y}" stroke="rgba(22,21,19,0.12)" stroke-width="1" stroke-dasharray="3 5"/>
      <text x="${padL - 10}" y="${Number(y) + 4}" text-anchor="end" font-size="14" font-family="SFMono-Regular, Menlo, monospace" fill="#6B6A66">${t}</text>`;
    })
    .join("");

  const dots = pts
    .map((p) => {
      const big = p.i === 0 || p.i === 12 || p.i === pts.length - 1;
      return `<circle cx="${p.x.toFixed(1)}" cy="${p.y.toFixed(1)}" r="${big ? 5.5 : 2.8}" fill="${p.i === 12 || p.i === pts.length - 1 ? "#FF4D00" : "#161513"}"/>`;
    })
    .join("");

  const xTicks = [0, 6, 10, 12, pts.length - 1]
    .map((idx) => {
      const p = pts[idx];
      const anchor = idx === 0 ? "start" : idx === pts.length - 1 ? "end" : "middle";
      return `<text x="${p.x.toFixed(1)}" y="${h - 8}" text-anchor="${anchor}" font-size="14" font-family="SFMono-Regular, Menlo, monospace" fill="#6B6A66">${shortDate(p.date)}</text>`;
    })
    .join("");

  return `
  <svg width="100%" viewBox="0 0 ${w} ${h}" fill="none" xmlns="http://www.w3.org/2000/svg">
    ${grid}
    <line x1="${padL}" y1="${padT + plotH}" x2="${w - padR}" y2="${padT + plotH}" stroke="rgba(22,21,19,0.25)" stroke-width="1.2"/>
    <path d="${area}" fill="rgba(255,77,0,0.11)"/>
    <path d="${d}" stroke="#161513" stroke-width="3" fill="none"/>
    ${dots}
    <line x1="${jump.x.toFixed(1)}" y1="${(jump.y - 8).toFixed(1)}" x2="${jump.x.toFixed(1)}" y2="24" stroke="#BB3800" stroke-width="1.5" stroke-dasharray="3 3"/>
    <text x="${jump.x.toFixed(1)}" y="18" text-anchor="middle" font-size="15" font-weight="700" font-family="SFMono-Regular, Menlo, monospace" fill="#BB3800">12-13 SINGLE RELEASE +90 → 599</text>
    <text x="${(last.x - 2).toFixed(1)}" y="${(last.y - 12).toFixed(1)}" text-anchor="end" font-size="16" font-weight="700" font-family="SFMono-Regular, Menlo, monospace" fill="#161513">642</text>
    ${xTicks}
  </svg>`;
}

function buildQuizHourlySvg() {
  const w = 900;
  const h = 300;
  const padL = 52;
  const padR = 14;
  const padT = 44;
  const padB = 38;
  const plotW = w - padL - padR;
  const plotH = h - padT - padB;
  const scaleMax = 6500;
  const step = plotW / 24;
  const barW = step - 10;

  const grid = [0, 2000, 4000, 6000]
    .map((t) => {
      const y = (padT + plotH - (t / scaleMax) * plotH).toFixed(1);
      return `<line x1="${padL}" y1="${y}" x2="${w - padR}" y2="${y}" stroke="rgba(242,240,234,0.16)" stroke-width="1" ${t === 0 ? "" : 'stroke-dasharray="3 5"'}/>
      <text x="${padL - 10}" y="${Number(y) + 5}" text-anchor="end" font-size="14" font-family="SFMono-Regular, Menlo, monospace" fill="rgba(242,240,234,0.7)">${t === 0 ? "0" : `${t / 1000}k`}</text>`;
    })
    .join("");

  const bars = quizHourly24
    .map((pt) => {
      const bh = pt.attempts === 0 ? 3 : Math.max(6, (pt.attempts / scaleMax) * plotH);
      const x = (padL + pt.hour * step + (step - barW) / 2).toFixed(1);
      const y = (padT + plotH - bh).toFixed(1);
      const isPeak = pt.hour === quizPeakHour.hour;
      const isEvening = pt.hour >= 16 && pt.hour <= 23;
      const fill = isPeak
        ? "#FF4D00"
        : pt.attempts === 0
          ? "rgba(242,240,234,0.14)"
          : isEvening
            ? "rgba(255,77,0,0.68)"
            : "rgba(242,240,234,0.52)";
      return `<rect x="${x}" y="${y}" width="${barW.toFixed(1)}" height="${bh.toFixed(1)}" fill="${fill}"/>`;
    })
    .join("");

  const peakX = (padL + quizPeakHour.hour * step + step / 2).toFixed(1);
  const peakTop = (padT + plotH - (quizPeakHour.attempts / scaleMax) * plotH).toFixed(1);

  const xTicks = [0, 4, 8, 12, 14, 18, 22]
    .map((hr) => {
      const x = (padL + hr * step + step / 2).toFixed(1);
      const isPeak = hr === quizPeakHour.hour;
      return `<text x="${x}" y="${h - 10}" text-anchor="middle" font-size="14" font-weight="${isPeak ? 700 : 400}" font-family="SFMono-Regular, Menlo, monospace" fill="${isPeak ? "#FF4D00" : "rgba(242,240,234,0.72)"}">${String(hr).padStart(2, "0")}:00</text>`;
    })
    .join("");

  return `
  <svg width="100%" viewBox="0 0 ${w} ${h}" fill="none" xmlns="http://www.w3.org/2000/svg">
    ${grid}
    ${bars}
    <line x1="${peakX}" y1="24" x2="${peakX}" y2="${(Number(peakTop) - 5).toFixed(1)}" stroke="#FF4D00" stroke-width="1.8"/>
    <text x="${(Number(peakX) + 8).toFixed(1)}" y="21" font-size="16" font-weight="700" font-family="SFMono-Regular, Menlo, monospace" fill="#FF4D00">14:00 PEAK · ${fmt(quizPeakHour.attempts)} ATTEMPTS</text>
    ${xTicks}
  </svg>`;
}

function buildEsaDailySvg() {
  const w = 900;
  const h = 300;
  const padL = 52;
  const padR = 14;
  const padT = 44;
  const padB = 38;
  const plotW = w - padL - padR;
  const plotH = h - padT - padB;
  const scaleMax = 60000;
  const step = plotW / esaDaily.length;
  const barW = step - 7;

  const grid = [0, 20000, 40000, 60000]
    .map((t) => {
      const y = (padT + plotH - (t / scaleMax) * plotH).toFixed(1);
      return `<line x1="${padL}" y1="${y}" x2="${w - padR}" y2="${y}" stroke="rgba(22,21,19,0.13)" stroke-width="1" ${t === 0 ? "" : 'stroke-dasharray="3 5"'}/>
      <text x="${padL - 10}" y="${Number(y) + 5}" text-anchor="end" font-size="14" font-family="SFMono-Regular, Menlo, monospace" fill="#6B6A66">${t === 0 ? "0" : `${t / 1000}k`}</text>`;
    })
    .join("");

  const bars = esaDaily
    .map((pt, idx) => {
      const bh = Math.max(4, (pt.requests / scaleMax) * plotH);
      const x = (padL + idx * step + (step - barW) / 2).toFixed(1);
      const y = (padT + plotH - bh).toFixed(1);
      const isPeak = pt.date === esaPeak.date;
      const isHigh = pt.requests >= 35000;
      const fill = isPeak ? "#FF4D00" : isHigh ? "#161513" : "rgba(22,21,19,0.42)";
      return `<rect x="${x}" y="${y}" width="${barW.toFixed(1)}" height="${bh.toFixed(1)}" fill="${fill}"/>`;
    })
    .join("");

  const peakIdx = esaDaily.findIndex((d) => d.date === esaPeak.date);
  const peakX = (padL + peakIdx * step + step / 2).toFixed(1);
  const peakTop = (padT + plotH - (esaPeak.requests / scaleMax) * plotH).toFixed(1);

  const xTicks = [0, 7, 13, 19, 27, 30]
    .map((idx) => {
      const item = esaDaily[idx];
      const x = (padL + idx * step + step / 2).toFixed(1);
      const isPeak = item.date === esaPeak.date;
      return `<text x="${x}" y="${h - 10}" text-anchor="middle" font-size="14" font-weight="${isPeak ? 700 : 400}" font-family="SFMono-Regular, Menlo, monospace" fill="${isPeak ? "#BB3800" : "#6B6A66"}">${shortDate(item.date)}</text>`;
    })
    .join("");

  return `
  <svg width="100%" viewBox="0 0 ${w} ${h}" fill="none" xmlns="http://www.w3.org/2000/svg">
    ${grid}
    ${bars}
    <line x1="${peakX}" y1="24" x2="${peakX}" y2="${(Number(peakTop) - 6).toFixed(1)}" stroke="#BB3800" stroke-width="1.8"/>
    <text x="${(Number(peakX) + 8).toFixed(1)}" y="21" font-size="16" font-weight="700" font-family="SFMono-Regular, Menlo, monospace" fill="#BB3800">12-14 PEAK · ${fmt(esaPeak.requests)} REQUESTS</text>
    ${xTicks}
  </svg>`;
}

function buildDecDualRhythmSvg() {
  // 31 days of Dec 2026: quiz_dec_daily & dl_dec_daily aligned by day 01..31
  const dlMap = new Map(snapshot.dl_dec_daily.map((d) => [d.date, d.downloads]));
  const quizMap = new Map(snapshot.quiz_dec_daily.map((d) => [d.date, d.attempts]));
  const days = Array.from({ length: 31 }, (_, i) => {
    const day = String(i + 1).padStart(2, "0");
    const date = `2026-12-${day}`;
    return { date, dl: dlMap.get(date) ?? 0, quiz: quizMap.get(date) ?? 0 };
  });

  const w = 900;
  const h = 216;
  const padL = 14;
  const padR = 14;
  const padT = 34;
  const padB = 30;
  const plotW = w - padL - padR;
  const plotH = h - padT - padB;
  const maxQuiz = 5600;
  const maxDl = 660;

  const quizPoints = days
    .map((d, i) => {
      const x = padL + (i / 30) * plotW;
      const y = padT + plotH - (d.quiz / maxQuiz) * plotH;
      return `${x.toFixed(1)},${y.toFixed(1)}`;
    })
    .join(" ");

  const dlPoints = days
    .map((d, i) => {
      const x = padL + (i / 30) * plotW;
      const y = padT + plotH - (d.dl / maxDl) * plotH;
      return `${x.toFixed(1)},${y.toFixed(1)}`;
    })
    .join(" ");

  const x19 = (padL + (18 / 30) * plotW).toFixed(1);
  const y19 = (padT + plotH - (5369 / maxQuiz) * plotH).toFixed(1);
  const x20 = (padL + (19 / 30) * plotW).toFixed(1);
  const y20 = (padT + plotH - (623 / maxDl) * plotH).toFixed(1);

  return `
  <svg width="100%" viewBox="0 0 ${w} ${h}" fill="none" xmlns="http://www.w3.org/2000/svg">
    <line x1="${padL}" y1="${padT + plotH}" x2="${w - padR}" y2="${padT + plotH}" stroke="rgba(22,21,19,0.2)" stroke-width="1"/>
    <line x1="${padL}" y1="${padT + plotH / 2}" x2="${w - padR}" y2="${padT + plotH / 2}" stroke="rgba(22,21,19,0.1)" stroke-width="1" stroke-dasharray="3 5"/>
    <polyline points="${dlPoints}" fill="none" stroke="#161513" stroke-width="2.4"/>
    <polyline points="${quizPoints}" fill="none" stroke="#FF4D00" stroke-width="2.8"/>
    <circle cx="${x19}" cy="${y19}" r="5.5" fill="#FF4D00"/>
    <circle cx="${x20}" cy="${y20}" r="5.5" fill="#161513"/>
    <text x="${Number(x19) - 10}" y="18" text-anchor="end" font-size="13" font-weight="700" font-family="SFMono-Regular, Menlo, monospace" fill="#BB3800">12-19 刷题 5,369</text>
    <text x="${Number(x20) + 10}" y="18" text-anchor="start" font-size="13" font-weight="700" font-family="SFMono-Regular, Menlo, monospace" fill="#161513">12-20 下载 623</text>
    <text x="${padL}" y="${h - 6}" font-size="13" font-family="SFMono-Regular, Menlo, monospace" fill="#6B6A66">12-01</text>
    <text x="${(padL + plotW * 0.5).toFixed(1)}" y="${h - 6}" text-anchor="middle" font-size="13" font-family="SFMono-Regular, Menlo, monospace" fill="#6B6A66">12-16</text>
    <text x="${w - padR}" y="${h - 6}" text-anchor="end" font-size="13" font-family="SFMono-Regular, Menlo, monospace" fill="#6B6A66">12-31</text>
  </svg>`;
}

const SHARED_CSS = `
  * { box-sizing: border-box; margin: 0; padding: 0; }
  html, body {
    width: 1080px;
    height: 1440px;
    overflow: hidden;
    -webkit-font-smoothing: antialiased;
    font-feature-settings: "tnum" 1;
    font-variant-numeric: tabular-nums;
  }
  :root {
    --paper: #F2F0EA;
    --raised: #FFFFFF;
    --ink: #161513;
    --muted: #5F5E5A;
    --accent: #FF4D00;
    --accent-text: #BB3800;
    --line: rgba(22, 21, 19, 0.15);
    --line-dark: rgba(242, 240, 234, 0.17);
    --display: "Helvetica Neue", "PingFang SC", "Noto Sans CJK SC", sans-serif;
    --sans: "PingFang SC", "Noto Sans CJK SC", "Helvetica Neue", sans-serif;
    --mono: "SFMono-Regular", "SF Mono", "Menlo", "PingFang SC", monospace;
  }
  .canvas {
    position: relative;
    width: 1080px;
    height: 1440px;
    padding: 56px 56px 48px;
    display: flex;
    flex-direction: column;
    justify-content: space-between;
    font-family: var(--sans);
  }
  .bg-paper { background: var(--paper); color: var(--ink); }
  .bg-ink { background: var(--ink); color: var(--paper); }
  .grid-light {
    position: absolute; inset: 0; pointer-events: none;
    background-image:
      linear-gradient(rgba(22,21,19,0.08) 1px, transparent 1px),
      linear-gradient(90deg, rgba(22,21,19,0.08) 1px, transparent 1px);
    background-size: 72px 72px;
  }
  .grid-dark {
    position: absolute; inset: 0; pointer-events: none;
    background-image:
      linear-gradient(rgba(242,240,234,0.085) 1px, transparent 1px),
      linear-gradient(90deg, rgba(242,240,234,0.085) 1px, transparent 1px);
    background-size: 72px 72px;
  }
  .reg {
    position: absolute;
    font-family: var(--mono);
    font-size: 20px;
    line-height: 1;
    pointer-events: none;
    z-index: 4;
  }
  .reg-tl { top: 20px; left: 22px; }
  .reg-tr { top: 20px; right: 22px; }
  .reg-bl { bottom: 20px; left: 22px; }
  .reg-br { bottom: 20px; right: 22px; }
  .layer { position: relative; z-index: 2; }
  .mono { font-family: var(--mono); }
  .display { font-family: var(--display); }
  .track { letter-spacing: 0.14em; }
  .topbar {
    display: flex; align-items: center; justify-content: space-between;
    padding-bottom: 20px;
    font-family: var(--mono); font-size: 16px;
  }
  .footer {
    display: flex; align-items: center; justify-content: space-between;
    padding-top: 18px;
    font-family: var(--mono); font-size: 15px;
  }
  .badge-orange {
    display: inline-flex; align-items: center;
    background: var(--accent); color: var(--ink);
    padding: 7px 14px; font-weight: 700; font-family: var(--mono); font-size: 16px;
  }
  .badge-ink {
    display: inline-flex; align-items: center;
    background: var(--ink); color: var(--paper);
    padding: 7px 14px; font-weight: 700; font-family: var(--mono); font-size: 16px;
  }
`;

function wrapHtml(bodyHtml) {
  return `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8" />
<style>${SHARED_CSS}</style>
</head>
<body>${bodyHtml}</body>
</html>`;
}

function regMarks(dark = false) {
  const c = dark ? "rgba(242,240,234,0.38)" : "rgba(22,21,19,0.36)";
  const a = dark ? "#FF4D00" : "#BB3800";
  return `
    <span class="reg reg-tl" style="color:${c}">+</span>
    <span class="reg reg-tr" style="color:${c}">+</span>
    <span class="reg reg-bl" style="color:${c}">+</span>
    <span class="reg reg-br" style="color:${a}">+</span>
  `;
}

function poster01Cover() {
  return wrapHtml(`
  <div class="canvas bg-ink">
    <div class="grid-dark"></div>
    ${regMarks(true)}
    <div style="position:absolute; right:-54px; top:128px; opacity:0.9; pointer-events:none; z-index:1;">
      ${buildTorusSvg(590, true)}
    </div>

    <div class="layer topbar" style="border-bottom:1px solid var(--line-dark);">
      <div style="display:flex; align-items:center; gap:16px;">
        <span class="badge-orange track">NO.2026 · 01.01</span>
        <span class="track" style="color:rgba(242,240,234,0.72);">ANNUAL ARCHIVE</span>
      </div>
      <span class="track" style="color:#FF4D00; font-weight:700;">01 / 06</span>
    </div>

    <div class="layer" style="margin:auto 0; padding:12px 0 20px;">
      <p class="mono track" style="font-size:18px; color:#FF4D00; margin-bottom:20px; font-weight:700;">EDITION 2026 · AUTUMN SEMESTER</p>
      <h1 class="display" style="font-size:154px; font-weight:800; line-height:0.86; letter-spacing:-0.05em; color:#F2F0EA;">
        HENU<br/>KIT
      </h1>
      <div style="width:128px; height:8px; background:#FF4D00; margin:34px 0 28px;"></div>
      <h2 style="font-size:48px; font-weight:700; line-height:1.22; color:#F2F0EA;">
        2026 年度 · 秋季学期报告
      </h2>
      <p style="margin-top:20px; max-width:680px; font-size:22px; line-height:1.65; color:rgba(242,240,234,0.78);">
        从八月开学备考到十二月期末冲刺，把一整个学期的资料沉淀、深夜刷题、校园共建与代码提交，装订成一份真实可查的数字年鉴。
      </p>
    </div>

    <div class="layer">
      <div style="display:grid; grid-template-columns:repeat(4,1fr); gap:1px; background:var(--line-dark); border:1px solid var(--line-dark);">
        <div style="background:#161513; padding:22px 20px;">
          <div class="mono" style="font-size:14px; color:rgba(242,240,234,0.68);">十二月边缘请求</div>
          <div class="display" style="font-size:38px; font-weight:800; margin-top:8px; color:#F2F0EA;">${fmt(esaReqSum)}</div>
        </div>
        <div style="background:#161513; padding:22px 20px;">
          <div class="mono" style="font-size:14px; color:rgba(242,240,234,0.68);">资料库累计收录</div>
          <div class="display" style="font-size:38px; font-weight:800; margin-top:8px; color:#F2F0EA;">${fmt(s.materials)}</div>
        </div>
        <div style="background:#161513; padding:22px 20px;">
          <div class="mono" style="font-size:14px; color:rgba(242,240,234,0.68);">刷题累计作答</div>
          <div class="display" style="font-size:38px; font-weight:800; margin-top:8px; color:#FF4D00;">${fmt(s.attempts_total)}</div>
        </div>
        <div style="background:#161513; padding:22px 20px;">
          <div class="mono" style="font-size:14px; color:rgba(242,240,234,0.68);">三仓代码提交</div>
          <div class="display" style="font-size:38px; font-weight:800; margin-top:8px; color:#F2F0EA;">${fmt(s.github_commits)}</div>
        </div>
      </div>

      <div class="footer" style="border-top:1px solid var(--line-dark); margin-top:26px; color:rgba(242,240,234,0.72);">
        <span class="track">HENU KIT</span>
        <span>向右滑动翻阅年度数据 →</span>
        <span class="track" style="color:#FF4D00; font-weight:700;">henukit.cn</span>
      </div>
    </div>
  </div>
  `);
}

function poster02LibraryDownloads() {
  const maxSub = s.top_dl_subjects[0].count;
  const stackedSegments = materialTypes
    .map((t) => `<div style="width:${((t.count / s.materials) * 100).toFixed(2)}%; background:${t.color}; height:100%;"></div>`)
    .join("");
  const typeLegend = materialTypes
    .map(
      (t) => `<div style="display:flex; align-items:center; gap:8px; font-size:15px;">
        <span style="display:inline-block; width:12px; height:12px; background:${t.color}; flex-shrink:0;"></span>
        <span style="color:#161513;">${t.label}</span>
        <span class="mono" style="font-weight:700; color:#161513;">${t.count}</span>
      </div>`
    )
    .join("");

  const topSubjects = s.top_dl_subjects
    .map((sub, i) => {
      const pct = Math.round((sub.count / maxSub) * 100);
      return `<div style="margin-bottom:14px;">
        <div style="display:flex; justify-content:space-between; align-items:baseline; font-size:17px; margin-bottom:6px;">
          <span style="font-weight:600;"><span class="mono" style="color:#BB3800; margin-right:8px;">0${i + 1}</span>${sub.name}</span>
          <span class="mono" style="font-weight:700;">${fmt(sub.count)}</span>
        </div>
        <div style="height:12px; width:100%; background:#F2F0EA;">
          <div style="height:100%; width:${pct}%; background:${i === 0 ? "#FF4D00" : "#161513"};"></div>
        </div>
      </div>`;
    })
    .join("");

  const topFiles = s.top_dl_files
    .map(
      (f, i) => `<div style="display:flex; align-items:flex-start; justify-content:space-between; gap:14px; padding:18px 0; ${i < 2 ? "border-bottom:1px solid rgba(22,21,19,0.12);" : ""}">
        <div style="display:flex; gap:12px; align-items:flex-start; min-width:0;">
          <span class="mono" style="display:inline-flex; width:30px; height:30px; align-items:center; justify-content:center; font-size:14px; font-weight:700; flex-shrink:0; background:${i === 0 ? "#FF4D00" : "#161513"}; color:${i === 0 ? "#161513" : "#F2F0EA"};">0${i + 1}</span>
          <span style="font-size:15px; font-weight:600; line-height:1.45; color:#161513;">${f.title}</span>
        </div>
        <span class="mono" style="font-size:16px; font-weight:700; color:#BB3800; flex-shrink:0;">${f.count} 次</span>
      </div>`
    )
    .join("");

  return wrapHtml(`
  <div class="canvas bg-paper">
    <div class="grid-light"></div>
    ${regMarks(false)}

    <div class="layer topbar" style="border-bottom:1px solid var(--line);">
      <div>
        <span class="track" style="color:#BB3800; font-weight:700;">LIBRARY & DOWNLOADS</span>
        <span style="margin-left:12px; color:#5F5E5A;">资料库成长与下载热潮</span>
      </div>
      <span class="track" style="color:#161513; font-weight:700;">02 / 06</span>
    </div>

    <!-- Hero Dual Metric Split -->
    <div class="layer" style="display:grid; grid-template-columns:1fr 1fr; gap:20px; margin-top:20px;">
      <div style="border:1.5px solid #161513; background:#FFFFFF; padding:24px 26px;">
        <div class="mono" style="font-size:15px; color:#5F5E5A;">资料库累计收录</div>
        <div style="display:flex; align-items:baseline; gap:12px; margin-top:8px;">
          <span class="display" style="font-size:96px; font-weight:800; line-height:0.9; letter-spacing:-0.04em;">${s.materials}</span>
          <span style="font-size:24px; font-weight:700;">份资料</span>
        </div>
        <div class="mono" style="margin-top:16px; font-size:15px; color:#161513; white-space:nowrap;">
          ${s.subjects} 学科 · ${s.materials_gb} GB · ${s.releases} 次发布 · ${s.exam_scopes} 门范围墙
        </div>
      </div>

      <div style="border:1.5px solid #161513; background:#FFFFFF; padding:24px 26px; display:flex; flex-direction:column; justify-content:space-between;">
        <div>
          <div class="mono" style="font-size:15px; color:#BB3800; font-weight:700;">全学期累计下载</div>
          <div style="display:flex; align-items:baseline; gap:12px; margin-top:8px;">
            <span class="display" style="font-size:96px; font-weight:800; line-height:0.9; letter-spacing:-0.04em; color:#BB3800;">${fmt(s.downloads_total)}</span>
            <span style="font-size:24px; font-weight:700;">次</span>
          </div>
        </div>
        <div style="margin-top:12px; display:flex; align-items:center; justify-content:space-between; background:#FF4D00; color:#161513; padding:8px 14px; font-family:var(--mono); font-size:15px; font-weight:700;">
          <span>12 月独占 ${dlDecPct}%（${fmt(s.downloads_dec)} 次）</span>
          <span>峰值 12-20: ${s.downloads_peak_day.count}</span>
        </div>
      </div>
    </div>

    <!-- Step Growth Curve + Proportional Type Bar -->
    <div class="layer" style="border:1.5px solid #161513; background:#FFFFFF; padding:22px 26px; margin-top:20px;">
      <div style="display:flex; justify-content:space-between; align-items:baseline; margin-bottom:10px;">
        <h3 style="font-size:22px; font-weight:700;">21 次发布阶梯增长与七类资料占比</h3>
        <span class="mono" style="font-size:15px; color:#BB3800; font-weight:700;">08-14 349 份 → 12-30 642 份（+293）</span>
      </div>
      ${buildLibraryStepSvg()}
      <div style="margin-top:14px; display:flex; height:22px; width:100%; gap:2px; background:#F2F0EA;">
        ${stackedSegments}
      </div>
      <div style="margin-top:14px; display:flex; flex-wrap:wrap; justify-content:space-between; gap:10px;">
        ${typeLegend}
      </div>
    </div>

    <!-- Lower Dual Panels: TOP 5 Subjects + TOP 3 Single Files -->
    <div class="layer" style="display:grid; grid-template-columns:1.05fr 0.95fr; gap:20px; margin-top:20px; flex:1;">
      <div style="border:1.5px solid #161513; background:#FFFFFF; padding:22px 24px;">
        <div style="display:flex; justify-content:space-between; align-items:baseline; border-bottom:1px solid var(--line); padding-bottom:12px; margin-bottom:16px;">
          <h3 style="font-size:21px; font-weight:700;">热门下载学科前五</h3>
          <span class="mono track" style="font-size:14px; color:#BB3800; font-weight:700;">TOP 05</span>
        </div>
        ${topSubjects}
      </div>

      <div style="border:1.5px solid #161513; background:#FFFFFF; padding:22px 24px; display:flex; flex-direction:column; justify-content:space-between;">
        <div>
          <div style="display:flex; justify-content:space-between; align-items:baseline; border-bottom:1px solid var(--line); padding-bottom:12px; margin-bottom:8px;">
            <h3 style="font-size:21px; font-weight:700;">单文件下载领奖台</h3>
            <span class="mono track" style="font-size:14px; color:#BB3800; font-weight:700;">TOP 03</span>
          </div>
          ${topFiles}
        </div>
        <div style="margin-top:12px; background:#161513; color:#F2F0EA; padding:12px 16px; display:flex; justify-content:space-between; align-items:center;">
          <span style="font-size:15px; font-weight:600;">新增期末范围墙索引</span>
          <span class="mono" style="font-size:18px; font-weight:700; color:#FF4D00;">17 门课程</span>
        </div>
      </div>
    </div>

    <div class="layer footer" style="border-top:1px solid var(--line); margin-top:20px; color:#5F5E5A;">
      <span class="track" style="color:#161513; font-weight:700;">HENU KIT</span>
      <span>2026 年度 · 秋季学期报告</span>
      <span class="track" style="color:#BB3800; font-weight:700;">henukit.cn</span>
    </div>
  </div>
  `);
}

function poster03Quizcraft() {
  const maxBank = s.top_quiz_banks[0].count;
  const banksHtml = s.top_quiz_banks
    .map((b, i) => {
      const pct = Math.max(8, Math.round((b.count / maxBank) * 100));
      return `<div style="margin-bottom:14px;">
        <div style="display:flex; justify-content:space-between; align-items:baseline; font-size:18px; margin-bottom:6px;">
          <span style="font-weight:600; color:#F2F0EA;"><span class="mono" style="color:#FF4D00; margin-right:10px;">0${i + 1}</span>${b.name}</span>
          <span class="mono" style="font-weight:700; color:#F2F0EA;">${fmt(b.count)} 次</span>
        </div>
        <div style="height:12px; width:100%; background:rgba(242,240,234,0.14);">
          <div style="height:100%; width:${pct}%; background:${i === 0 ? "#FF4D00" : "rgba(242,240,234,0.85)"};"></div>
        </div>
      </div>`;
    })
    .join("");

  return wrapHtml(`
  <div class="canvas bg-ink">
    <div class="grid-dark"></div>
    ${regMarks(true)}

    <div class="layer topbar" style="border-bottom:1px solid var(--line-dark);">
      <div>
        <span class="track" style="color:#FF4D00; font-weight:700;">QUIZCRAFT GRIND</span>
        <span style="margin-left:12px; color:rgba(242,240,234,0.75);">刷题时刻与 24 小时节律</span>
      </div>
      <span class="track" style="color:#FF4D00; font-weight:700;">03 / 06</span>
    </div>

    <!-- Hero Monumental Attempts -->
    <div class="layer" style="margin-top:16px;">
      <div style="display:flex; align-items:baseline; justify-content:space-between;">
        <div style="display:flex; align-items:baseline; gap:16px;">
          <span class="display" style="font-size:132px; font-weight:800; line-height:0.86; letter-spacing:-0.05em; color:#FF4D00;">${fmt(s.attempts_total)}</span>
          <span style="font-size:32px; font-weight:700; color:#F2F0EA;">次作答</span>
        </div>
        <div style="text-align:right;">
          <div class="mono" style="font-size:15px; color:rgba(242,240,234,0.68);">最高峰时段</div>
          <div class="display" style="font-size:48px; font-weight:800; color:#F2F0EA; line-height:1;">14:00</div>
        </div>
      </div>

      <!-- 3-cell dark strip -->
      <div style="margin-top:20px; display:grid; grid-template-columns:repeat(3,1fr); gap:1px; background:var(--line-dark); border:1px solid var(--line-dark);">
        <div style="background:#161513; padding:18px 20px;">
          <div class="mono" style="font-size:14px; color:rgba(242,240,234,0.68);">练习总场次</div>
          <div class="display" style="font-size:40px; font-weight:800; margin-top:4px;">${fmt(s.sessions_total)}</div>
        </div>
        <div style="background:#161513; padding:18px 20px;">
          <div class="mono" style="font-size:14px; color:rgba(242,240,234,0.68);">整体正确率（${fmt(s.correct_attempts)} 对）</div>
          <div class="display" style="font-size:40px; font-weight:800; margin-top:4px;">${s.accuracy_pct.toFixed(1)}%</div>
        </div>
        <div style="background:#161513; padding:18px 20px;">
          <div class="mono" style="font-size:14px; color:rgba(242,240,234,0.68);">题库与总题量</div>
          <div class="display" style="font-size:40px; font-weight:800; margin-top:4px;">${s.banks} 库 · ${fmt(s.questions)} 题</div>
        </div>
      </div>

      <!-- Electric Orange Punchline Banner -->
      <div style="margin-top:16px; background:#FF4D00; color:#161513; padding:12px 20px; display:flex; justify-content:space-between; align-items:center; font-family:var(--mono); font-size:17px; font-weight:700;">
        <span>12 月独占 ${quizDecPct}%（${fmt(s.attempts_dec)} 次作答）</span>
        <span>单日峰值 12-19：${fmt(s.attempts_peak_day.count)} 次</span>
      </div>
    </div>

    <!-- 24-Hour Heatbar SVG -->
    <div class="layer" style="border:1px solid var(--line-dark); background:rgba(242,240,234,0.04); padding:22px 24px; margin-top:18px;">
      <div style="display:flex; justify-content:space-between; align-items:baseline; margin-bottom:8px;">
        <h3 style="font-size:21px; font-weight:700; color:#F2F0EA;">24 小时作答热力柱图</h3>
        <span class="mono" style="font-size:15px; color:rgba(242,240,234,0.72);">午后 14:00 爆冲 · 深夜 00–02 点仍有 1,128 次夜读</span>
      </div>
      ${buildQuizHourlySvg()}
    </div>

    <!-- TOP 5 Banks -->
    <div class="layer" style="border:1px solid var(--line-dark); background:rgba(242,240,234,0.04); padding:22px 26px; margin-top:18px; flex:1;">
      <div style="display:flex; justify-content:space-between; align-items:baseline; border-bottom:1px solid var(--line-dark); padding-bottom:12px; margin-bottom:16px;">
        <h3 style="font-size:21px; font-weight:700; color:#F2F0EA;">刷题量前五题库</h3>
        <span class="mono track" style="font-size:14px; color:#FF4D00; font-weight:700;">TOP 05 BANKS</span>
      </div>
      ${banksHtml}
    </div>

    <div class="layer footer" style="border-top:1px solid var(--line-dark); margin-top:18px; color:rgba(242,240,234,0.72);">
      <span class="track">HENU KIT · QUIZCRAFT</span>
      <span>2026 年度 · 秋季学期报告</span>
      <span class="track" style="color:#FF4D00; font-weight:700;">henukit.cn</span>
    </div>
  </div>
  `);
}

function poster04DecemberRush() {
  return wrapHtml(`
  <div class="canvas bg-paper">
    <div class="grid-light"></div>
    ${regMarks(false)}

    <div class="layer topbar" style="border-bottom:1px solid var(--line);">
      <div>
        <span class="track" style="color:#BB3800; font-weight:700;">DECEMBER FINALS SURGE</span>
        <span style="margin-left:12px; color:#5F5E5A;">十二月期末冲刺曲线</span>
      </div>
      <span class="track" style="color:#161513; font-weight:700;">04 / 06</span>
    </div>

    <!-- Hero ESA Numbers -->
    <div class="layer" style="margin-top:18px; display:flex; justify-content:space-between; align-items:flex-end; border-bottom:2px solid #161513; padding-bottom:22px;">
      <div>
        <div class="mono" style="font-size:16px; color:#BB3800; font-weight:700;">阿里云 ESA · ${esaMinDate}–${esaMaxDate}（${esaDaily.length} 天）</div>
        <div style="display:flex; align-items:baseline; gap:14px; margin-top:8px;">
          <span class="display" style="font-size:122px; font-weight:800; line-height:0.86; letter-spacing:-0.05em; color:#161513;">${fmt(esaReqSum)}</span>
          <span style="font-size:28px; font-weight:700;">次请求</span>
        </div>
      </div>
      <div style="text-align:right; border-left:1.5px solid var(--line); padding-left:28px;">
        <div class="mono" style="font-size:15px; color:#5F5E5A;">边缘总流量</div>
        <div class="display" style="font-size:56px; font-weight:800; line-height:1; color:#BB3800; margin-top:6px;">${esaGiB} GB</div>
        <div class="mono" style="font-size:14px; color:#5F5E5A; margin-top:6px;">峰值日 ${shortDate(esaTrafficPeak.date)} · 810 MB</div>
      </div>
    </div>

    <!-- Main 31-day ESA Bar Chart -->
    <div class="layer" style="border:1.5px solid #161513; background:#FFFFFF; padding:24px 26px; margin-top:20px;">
      <div style="display:flex; justify-content:space-between; align-items:baseline; margin-bottom:10px;">
        <h3 style="font-size:22px; font-weight:700;">十二月逐日边缘请求波形</h3>
        <span class="mono" style="font-size:15px; color:#5F5E5A;">12-14 起进入考前持续高位</span>
      </div>
      ${buildEsaDailySvg()}
    </div>

    <!-- Three Peak Dates Stamp Row -->
    <div class="layer" style="display:grid; grid-template-columns:repeat(3,1fr); gap:16px; margin-top:20px;">
      <div style="border:2px solid #161513; background:#FF4D00; color:#161513; padding:22px;">
        <div class="mono track" style="font-size:15px; font-weight:700;">PEAK 01 · 12-14</div>
        <div class="display" style="font-size:54px; font-weight:800; line-height:1; margin-top:10px;">${fmt(esaPeak.requests)}</div>
        <div style="font-size:17px; font-weight:700; margin-top:8px;">单日边缘请求峰值</div>
        <div style="font-size:14px; margin-top:4px; color:rgba(22,21,19,0.82);">期末复习潮正式引爆</div>
      </div>
      <div style="border:2px solid #161513; background:#161513; color:#F2F0EA; padding:22px;">
        <div class="mono track" style="font-size:15px; color:#FF4D00; font-weight:700;">PEAK 02 · 12-19</div>
        <div class="display" style="font-size:54px; font-weight:800; line-height:1; margin-top:10px; color:#FF4D00;">${fmt(s.attempts_peak_day.count)}</div>
        <div style="font-size:17px; font-weight:700; margin-top:8px;">单日刷题作答峰值</div>
        <div style="font-size:14px; margin-top:4px; color:rgba(242,240,234,0.75);">公共课与专业课集中开刷</div>
      </div>
      <div style="border:2px solid #161513; background:#FFFFFF; color:#161513; padding:22px;">
        <div class="mono track" style="font-size:15px; color:#BB3800; font-weight:700;">PEAK 03 · 12-20</div>
        <div class="display" style="font-size:54px; font-weight:800; line-height:1; margin-top:10px; color:#161513;">${fmt(s.downloads_peak_day.count)}</div>
        <div style="font-size:17px; font-weight:700; margin-top:8px;">单日资料下载峰值</div>
        <div style="font-size:14px; margin-top:4px; color:#5F5E5A;">讲义与模拟卷集中领走</div>
      </div>
    </div>

    <!-- Dual Rhythm Comparison (Downloads + Quiz in Dec) -->
    <div class="layer" style="border:1.5px solid #161513; background:#FFFFFF; padding:20px 26px; margin-top:20px; flex:1; display:flex; flex-direction:column; justify-content:space-between;">
      <div style="display:flex; justify-content:space-between; align-items:center;">
        <h3 style="font-size:20px; font-weight:700;">十二月刷题与下载共振曲线</h3>
        <div class="mono" style="display:flex; gap:20px; font-size:14px;">
          <span style="color:#BB3800; font-weight:700;">━━ 刷题作答（23,838）</span>
          <span style="color:#161513; font-weight:700;">━━ 资料下载（3,508）</span>
        </div>
      </div>
      ${buildDecDualRhythmSvg()}
    </div>

    <div class="layer footer" style="border-top:1px solid var(--line); margin-top:20px; color:#5F5E5A;">
      <span class="track" style="color:#161513; font-weight:700;">HENU KIT · 阿里云 ESA ${esaMinDate}–${esaMaxDate}</span>
      <span class="track" style="color:#BB3800; font-weight:700;">henukit.cn</span>
    </div>
  </div>
  `);
}

function poster05CocreationCode() {
  const maxCommits = repoSplit[0].commits;
  const repoBars = repoSplit
    .map((r) => {
      const pct = Math.max(10, Math.round((r.commits / maxCommits) * 100));
      return `<div style="margin-bottom:20px;">
        <div style="display:flex; justify-content:space-between; align-items:baseline; margin-bottom:8px;">
          <span class="mono" style="font-size:21px; font-weight:700; color:#161513;">${r.repo}</span>
          <span class="mono" style="font-size:18px; font-weight:700; color:#161513;">${fmt(r.commits)} commits · <span style="color:#BB3800;">${r.prs} PRs</span></span>
        </div>
        <div style="height:18px; width:100%; background:#E5E2D9;">
          <div style="height:100%; width:${pct}%; background:${r.color};"></div>
        </div>
      </div>`;
    })
    .join("");

  return wrapHtml(`
  <div class="canvas" style="padding:0; background:#F2F0EA; color:#161513;">
    ${regMarks(false)}

    <!-- TOP HALF: Bold Full-Bleed International Orange Editorial Field (ink text = 5.49:1) -->
    <div style="position:relative; background:#FF4D00; color:#161513; padding:56px 56px 40px; border-bottom:3px solid #161513; flex:0 0 676px; display:flex; flex-direction:column; justify-content:space-between;">
      <div class="topbar" style="border-bottom:1.5px solid rgba(22,21,19,0.28);">
        <div>
          <span class="track" style="font-weight:800;">CO-CREATION & FEEDBACK</span>
          <span style="margin-left:12px; font-weight:600;">校园共建与反馈闭环</span>
        </div>
        <span class="track" style="font-weight:800;">05 / 06</span>
      </div>

      <div style="margin:auto 0;">
        <span style="display:inline-block; border:1.5px solid #161513; padding:5px 14px; font-family:var(--mono); font-size:15px; font-weight:700; letter-spacing:0.12em;">FEEDBACK RESOLUTION · ${feedbackPct}%</span>
        <div style="display:flex; align-items:baseline; gap:18px; margin-top:18px;">
          <span class="display" style="font-size:144px; font-weight:800; line-height:0.84; letter-spacing:-0.05em; color:#161513;">${s.feedbacks_resolved}</span>
          <span class="display" style="font-size:56px; font-weight:800; color:rgba(22,21,19,0.78);">/ ${s.feedbacks_total}</span>
        </div>
        <h2 style="font-size:38px; font-weight:800; margin-top:16px; line-height:1.2;">
          条纠错与建议已解决，年末仅剩 1 条待处理
        </h2>
        <p style="margin-top:10px; font-size:20px; color:rgba(22,21,19,0.86);">
          另有 ${s.feedbacks_archived} 条归档沉淀——每一次点下“纠错”，都让题库和资料更准一点。
        </p>
      </div>

      <!-- 4-column ink-bordered community row -->
      <div style="display:grid; grid-template-columns:repeat(4,1fr); gap:1.5px; background:#161513; border:1.5px solid #161513;">
        <div style="background:#FF4D00; padding:18px 18px;">
          <div class="mono" style="font-size:14px; font-weight:600;">资料共建者</div>
          <div class="display" style="font-size:44px; font-weight:800; margin-top:4px;">${s.contributors}</div>
        </div>
        <div style="background:#FF4D00; padding:18px 18px;">
          <div class="mono" style="font-size:14px; font-weight:600;">学生投稿</div>
          <div class="display" style="font-size:44px; font-weight:800; margin-top:4px;">${s.submissions}</div>
        </div>
        <div style="background:#FF4D00; padding:18px 18px;">
          <div class="mono" style="font-size:14px; font-weight:600;">题目收藏</div>
          <div class="display" style="font-size:44px; font-weight:800; margin-top:4px;">${fmt(s.favorites)}</div>
        </div>
        <div style="background:#FF4D00; padding:18px 18px;">
          <div class="mono" style="font-size:14px; font-weight:600;">美食 / 互助</div>
          <div class="display" style="font-size:44px; font-weight:800; margin-top:4px;">${s.food_posts}/${s.campus_items}</div>
        </div>
      </div>
    </div>

    <!-- BOTTOM HALF: Warm Paper Engineering Ledger -->
    <div style="position:relative; padding:40px 56px 48px; flex:1; display:flex; flex-direction:column; justify-content:space-between; background:#F2F0EA;">
      <div class="grid-light"></div>

      <div class="layer">
        <div style="display:flex; justify-content:space-between; align-items:flex-end; border-bottom:1.5px solid #161513; padding-bottom:22px;">
          <div>
            <div class="mono track" style="font-size:15px; color:#BB3800; font-weight:700;">BEHIND THE SCENES · 3 REPOS</div>
            <div style="display:flex; align-items:baseline; gap:14px; margin-top:8px;">
              <span class="display" style="font-size:102px; font-weight:800; line-height:0.86; letter-spacing:-0.05em;">${fmt(s.github_commits)}</span>
              <span style="font-size:26px; font-weight:700;">Commits</span>
            </div>
          </div>
          <div style="text-align:right;">
            <div class="mono" style="font-size:15px; color:#5F5E5A;">累计合并 Pull Requests</div>
            <div class="display" style="font-size:84px; font-weight:800; line-height:0.9; color:#BB3800; margin-top:6px;">${fmt(s.github_merged_prs)}</div>
          </div>
        </div>

        <div style="margin-top:26px;">
          ${repoBars}
        </div>

        <div style="margin-top:24px; display:grid; grid-template-columns:repeat(3,1fr); gap:1px; background:var(--line); border:1px solid var(--line);">
          <div style="background:#FFFFFF; padding:16px 18px;">
            <div class="mono" style="font-size:13px; color:#BB3800; font-weight:700;">PORTAL & SERVICES</div>
            <div style="font-size:15px; font-weight:600; margin-top:6px; color:#161513;">主站、资料库与刷题重构迭代</div>
          </div>
          <div style="background:#FFFFFF; padding:16px 18px;">
            <div class="mono" style="font-size:13px; color:#BB3800; font-weight:700;">MATERIALS PIPELINE</div>
            <div style="font-size:15px; font-weight:600; margin-top:6px; color:#161513;">642 份资料与 21 次增量发布</div>
          </div>
          <div style="background:#FFFFFF; padding:16px 18px;">
            <div class="mono" style="font-size:13px; color:#BB3800; font-weight:700;">CAMPUS BOT</div>
            <div style="font-size:15px; font-weight:600; margin-top:6px; color:#161513;">通知、查资料与日常答疑协同</div>
          </div>
        </div>
      </div>

      <div class="layer footer" style="border-top:1px solid var(--line); color:#5F5E5A;">
        <span class="track" style="color:#161513; font-weight:700;">HENU KIT · ENGINEERING ARCHIVE</span>
        <span>2026 年度 · 秋季学期报告</span>
        <span class="track" style="color:#BB3800; font-weight:700;">henukit.cn</span>
      </div>
    </div>
  </div>
  `);
}

async function poster06Finale2027() {
  const qrSvg = await QRCode.toString("https://henukit.cn/report/2026", {
    type: "svg",
    margin: 1,
    width: 176,
    color: {
      dark: "#161513",
      light: "#FFFFFF",
    },
  });

  return wrapHtml(`
  <div class="canvas bg-ink">
    <div class="grid-dark"></div>
    ${regMarks(true)}

    <div style="position:absolute; left:50%; top:43%; transform:translate(-50%,-50%); opacity:0.34; pointer-events:none; z-index:1;">
      ${buildTorusSvg(680, true)}
    </div>

    <div class="layer topbar" style="border-bottom:1px solid var(--line-dark);">
      <div style="display:flex; align-items:center; gap:16px;">
        <span class="badge-orange track">NO.2027 · 01.01</span>
        <span class="track" style="color:rgba(242,240,234,0.72);">NEW YEAR EDITION</span>
      </div>
      <span class="track" style="color:#FF4D00; font-weight:700;">06 / 06</span>
    </div>

    <div class="layer" style="margin:auto 0; text-align:center; padding:12px 20px;">
      <p class="mono track" style="font-size:18px; color:#FF4D00; font-weight:700; margin-bottom:16px;">THANK YOU FOR EVERY VISIT IN 2026</p>
      <div class="display" style="font-size:236px; font-weight:800; line-height:0.84; letter-spacing:-0.055em; color:#F2F0EA;">
        2027
      </div>
      <div style="width:140px; height:8px; background:#FF4D00; margin:34px auto 28px;"></div>
      <h2 style="font-size:66px; font-weight:800; line-height:1.15; color:#F2F0EA;">
        新年快乐
      </h2>
      <p style="margin:26px auto 0; max-width:740px; font-size:24px; line-height:1.7; color:rgba(242,240,234,0.82);">
        感谢这一学期每一次查资料、翻范围、深夜刷题与随手纠错。<br/>新的一年，资料库、题库与校园工具继续陪你把学习过得更顺手。
      </p>
      <div style="margin-top:34px; display:inline-flex; align-items:center; gap:16px; border:2px solid #FF4D00; background:#FF4D00; color:#161513; padding:14px 32px; font-family:var(--mono); font-size:26px; font-weight:800; letter-spacing:0.08em;">
        henukit.cn
      </div>
    </div>

    <!-- Bottom Swiss Colophon + Crisp Vector QR Card -->
    <div class="layer" style="border-top:1px solid var(--line-dark); padding-top:26px; display:flex; align-items:center; justify-content:space-between; gap:24px;">
      <div>
        <div class="display" style="font-size:34px; font-weight:800; color:#F2F0EA;">— HENU Kit</div>
        <div class="mono" style="margin-top:8px; font-size:16px; color:rgba(242,240,234,0.72);">
          2026 年度 · 秋季学期报告完整互动版
        </div>
        <div class="mono" style="margin-top:6px; font-size:15px; color:#FF4D00;">
          https://henukit.cn/report/2026
        </div>
      </div>

      <div style="display:flex; align-items:center; gap:18px; border:1.5px solid rgba(242,240,234,0.3); background:#FFFFFF; padding:10px 14px 10px 10px; color:#161513;">
        <div style="width:124px; height:124px; display:flex; align-items:center; justify-content:center;">
          ${qrSvg.replace("<svg ", '<svg width="124" height="124" ')}
        </div>
        <div style="max-width:168px;">
          <div class="mono track" style="font-size:13px; color:#BB3800; font-weight:700;">SCAN REPORT</div>
          <div style="font-size:16px; font-weight:700; line-height:1.4; margin-top:6px;">扫码翻阅完整<br/>年度互动报告</div>
        </div>
      </div>
    </div>
  </div>
  `);
}

async function main() {
  mkdirSync(OUTPUT_DIR, { recursive: true });
  mkdirSync(PUBLIC_POSTERS_DIR, { recursive: true });

  const jobs = [
    { filename: "poster-01-cover.png", html: poster01Cover() },
    { filename: "poster-02-library-downloads.png", html: poster02LibraryDownloads() },
    { filename: "poster-03-quizcraft.png", html: poster03Quizcraft() },
    { filename: "poster-04-december-rush.png", html: poster04DecemberRush() },
    { filename: "poster-05-cocreation-code.png", html: poster05CocreationCode() },
    { filename: "poster-06-finale-2027.png", html: await poster06Finale2027() },
  ];

  // Hard guard: never allow forbidden phrase in any generated poster HTML
  for (const job of jobs) {
    if (job.html.includes("学生自主运营")) {
      throw new Error(`Forbidden phrase found in ${job.filename}`);
    }
  }

  const browser = await chromium.launch({ headless: true });
  try {
    const context = await browser.newContext({
      viewport: { width: 1080, height: 1440 },
      deviceScaleFactor: 1,
    });
    const page = await context.newPage();

    for (const job of jobs) {
      await page.setContent(job.html, { waitUntil: "load" });
      await page.evaluate(() => document.fonts.ready);

      const dims = await page.evaluate(() => ({
        scrollWidth: document.documentElement.scrollWidth,
        scrollHeight: document.documentElement.scrollHeight,
      }));
      if (dims.scrollWidth > 1080 || dims.scrollHeight > 1440) {
        throw new Error(
          `Poster ${job.filename} overflowed 1080x1440: ${dims.scrollWidth}x${dims.scrollHeight}`
        );
      }

      const outPath = path.join(OUTPUT_DIR, job.filename);
      await page.screenshot({
        path: outPath,
        clip: { x: 0, y: 0, width: 1080, height: 1440 },
      });
      copyFileSync(outPath, path.join(PUBLIC_POSTERS_DIR, job.filename));
      const sizeKb = (statSync(outPath).size / 1024).toFixed(1);
      console.log(`Generated ${job.filename} (${sizeKb} KB) -> ${outPath}`);
    }
  } finally {
    await browser.close();
  }
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
