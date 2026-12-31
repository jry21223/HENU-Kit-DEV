export const NEW_YEAR_POSTER_WIDTH = 1080;
export const NEW_YEAR_POSTER_HEIGHT = 1440;
export const NEW_YEAR_POSTER_FILENAME = "henukit-2027-poster.png";
export const NEW_YEAR_SHARE_URL = "https://henukit.cn/";

export const NEW_YEAR_POSTER_PALETTE = {
  paper: "#F2F0EA",
  surface: "#FFFFFF",
  ink: "#161513",
  inkMuted: "#6B6A66",
  accent: "#FF4500",
  accentText: "#BB3800",
  grid: "rgba(22, 21, 19, 0.048)",
  plateGrid: "rgba(22, 21, 19, 0.04)",
  hairline: "rgba(22, 21, 19, 0.16)",
  hairlineStrong: "rgba(22, 21, 19, 0.32)",
  markMuted: "rgba(22, 21, 19, 0.42)",
  markPlate: "rgba(22, 21, 19, 0.35)",
  orbitHairline: "rgba(22, 21, 19, 0.14)",
  orbitInner: "rgba(22, 21, 19, 0.18)",
  bodyInk: "rgba(22, 21, 19, 0.88)",
  shadow: "rgba(22, 21, 19, 0.10)",
} as const;

export const NEW_YEAR_POSTER_COPY = {
  issueCode: "NO.2027",
  issueDate: "01.01",
  brandWordmark: "henukit",
  brandReg: "®",
  tagline: "KEEP IN TOUCH",
  figureLabel: "FIG. 2027",
  headlineYear: "2027",
  headlineTitle: "新年快乐！",
  blessing: "祝河南大学的你期末顺利、门门高分、万事顺意",
  statsLine: "642 份资料 · 62 学科 · 22 套题库 · 5,592 题",
  domain: "henukit.cn",
  signature: "— HENU Kit",
  shareTitle: "HENU Kit · 2027 新年快乐",
  shareText: "2027 新年快乐！祝河南大学的你期末顺利、门门高分、万事顺意 — HENU Kit",
} as const;

export interface PosterFontStacks {
  display: string;
  body: string;
  mono: string;
}

const CJK_SANS_FALLBACK =
  '"PingFang SC", "Hiragino Sans GB", "Noto Sans CJK SC", "WenQuanYi Micro Hei", "Microsoft YaHei", sans-serif';

export function resolvePosterFontStacks(): PosterFontStacks {
  if (typeof window === "undefined" || typeof document === "undefined") {
    return {
      display: `"Space Grotesk", ${CJK_SANS_FALLBACK}`,
      body: CJK_SANS_FALLBACK,
      mono: '"IBM Plex Mono", ui-monospace, SFMono-Regular, Menlo, monospace',
    };
  }

  const rootStyle = window.getComputedStyle(document.documentElement);
  const spaceVar = rootStyle.getPropertyValue("--font-space-grotesk").trim();
  const monoVar = rootStyle.getPropertyValue("--font-plex-mono").trim();

  const spacePrefix = spaceVar ? `${spaceVar}, "Space Grotesk"` : '"Space Grotesk"';
  const monoPrefix = monoVar ? `${monoVar}, "IBM Plex Mono"` : '"IBM Plex Mono"';

  return {
    display: `${spacePrefix}, ${CJK_SANS_FALLBACK}`,
    body: `${CJK_SANS_FALLBACK}, ${spacePrefix}`,
    mono: `${monoPrefix}, ui-monospace, SFMono-Regular, Menlo, monospace`,
  };
}

function measureSpacedText(
  ctx: CanvasRenderingContext2D,
  text: string,
  letterSpacing: number
): { chars: string[]; widths: number[]; totalWidth: number } {
  const chars = [...text];
  const widths = chars.map((ch) => ctx.measureText(ch).width);
  const totalWidth =
    widths.reduce((sum, w) => sum + w, 0) + letterSpacing * Math.max(0, chars.length - 1);
  return { chars, widths, totalWidth };
}

function drawSpacedText(
  ctx: CanvasRenderingContext2D,
  text: string,
  x: number,
  y: number,
  letterSpacing: number,
  align: "left" | "right" = "left"
) {
  const { chars, widths, totalWidth } = measureSpacedText(ctx, text, letterSpacing);
  if (chars.length === 0) return;

  let cursor = align === "right" ? x - totalWidth : x;
  ctx.textAlign = "left";
  for (let i = 0; i < chars.length; i += 1) {
    ctx.fillText(chars[i], cursor, y);
    cursor += widths[i] + letterSpacing;
  }
}

function drawHairlineGrid(
  ctx: CanvasRenderingContext2D,
  x: number,
  y: number,
  width: number,
  height: number,
  step: number,
  color: string
) {
  ctx.save();
  ctx.strokeStyle = color;
  ctx.lineWidth = 1;
  for (let gx = x + step; gx < x + width; gx += step) {
    ctx.beginPath();
    ctx.moveTo(gx + 0.5, y);
    ctx.lineTo(gx + 0.5, y + height);
    ctx.stroke();
  }
  for (let gy = y + step; gy < y + height; gy += step) {
    ctx.beginPath();
    ctx.moveTo(x, gy + 0.5);
    ctx.lineTo(x + width, gy + 0.5);
    ctx.stroke();
  }
  ctx.restore();
}

function drawRegistrationMark(
  ctx: CanvasRenderingContext2D,
  cx: number,
  cy: number,
  arm: number,
  color: string
) {
  ctx.save();
  ctx.strokeStyle = color;
  ctx.lineWidth = 2;
  ctx.beginPath();
  ctx.moveTo(cx - arm, cy);
  ctx.lineTo(cx + arm, cy);
  ctx.moveTo(cx, cy - arm);
  ctx.lineTo(cx, cy + arm);
  ctx.stroke();
  ctx.restore();
}

function projectTorusPoint(
  u: number,
  v: number,
  majorRadius: number,
  minorRadius: number,
  cx: number,
  cy: number
): { x: number; y: number; z: number } {
  const cosU = Math.cos(u);
  const sinU = Math.sin(u);
  const cosV = Math.cos(v);
  const sinV = Math.sin(v);

  const rawX = (majorRadius + minorRadius * cosV) * cosU;
  const rawY = (majorRadius + minorRadius * cosV) * sinU;
  const rawZ = minorRadius * sinV;

  // Isometric-inspired tilt mirroring HENU Kit's homepage editorial torus.
  const rotX = 0.64;
  const rotY = -0.34;
  const rotZ = -0.22;

  const y1 = rawY * Math.cos(rotX) - rawZ * Math.sin(rotX);
  const z1 = rawY * Math.sin(rotX) + rawZ * Math.cos(rotX);

  const x2 = rawX * Math.cos(rotY) + z1 * Math.sin(rotY);
  const z2 = -rawX * Math.sin(rotY) + z1 * Math.cos(rotY);

  const x3 = x2 * Math.cos(rotZ) - y1 * Math.sin(rotZ);
  const y3 = x2 * Math.sin(rotZ) + y1 * Math.cos(rotZ);

  const cameraDist = 760;
  const scale = cameraDist / (cameraDist - z2);

  return {
    x: cx + x3 * scale,
    y: cy + y3 * scale,
    z: z2,
  };
}

function drawWireframeTorus(
  ctx: CanvasRenderingContext2D,
  cx: number,
  cy: number
) {
  const P = NEW_YEAR_POSTER_PALETTE;
  const majorRadius = 136;
  const minorRadius = 52;

  ctx.save();

  // Outer blueprint crosshair & dashed technical orbit rings.
  ctx.strokeStyle = P.orbitHairline;
  ctx.lineWidth = 1.25;
  ctx.setLineDash([4, 8]);
  ctx.beginPath();
  ctx.arc(cx, cy, 192, 0, Math.PI * 2);
  ctx.stroke();

  ctx.beginPath();
  ctx.moveTo(cx - 236, cy);
  ctx.lineTo(cx + 236, cy);
  ctx.moveTo(cx, cy - 196);
  ctx.lineTo(cx, cy + 196);
  ctx.stroke();
  ctx.setLineDash([]);

  // Fine inner compass ring.
  ctx.strokeStyle = P.orbitInner;
  ctx.lineWidth = 1;
  ctx.beginPath();
  ctx.arc(cx, cy, 86, 0, Math.PI * 2);
  ctx.stroke();

  interface Segment {
    x1: number;
    y1: number;
    x2: number;
    y2: number;
    zAvg: number;
    accent: boolean;
  }

  const segments: Segment[] = [];
  const uSteps = 32;
  const vSteps = 16;

  // Meridian rings (around the tube cross-section).
  for (let ui = 0; ui < uSteps; ui += 1) {
    const u = (ui / uSteps) * Math.PI * 2;
    for (let vi = 0; vi < vSteps; vi += 1) {
      const v1 = (vi / vSteps) * Math.PI * 2;
      const v2 = ((vi + 1) / vSteps) * Math.PI * 2;
      const p1 = projectTorusPoint(u, v1, majorRadius, minorRadius, cx, cy);
      const p2 = projectTorusPoint(u, v2, majorRadius, minorRadius, cx, cy);
      segments.push({
        x1: p1.x,
        y1: p1.y,
        x2: p2.x,
        y2: p2.y,
        zAvg: (p1.z + p2.z) * 0.5,
        accent: false,
      });
    }
  }

  // Parallel rings (along the main torus circumference).
  const ringCount = 12;
  const ringSamples = 72;
  for (let vi = 0; vi < ringCount; vi += 1) {
    const v = (vi / ringCount) * Math.PI * 2;
    const isAccentRing = vi === 1;
    for (let ui = 0; ui < ringSamples; ui += 1) {
      const u1 = (ui / ringSamples) * Math.PI * 2;
      const u2 = ((ui + 1) / ringSamples) * Math.PI * 2;
      const p1 = projectTorusPoint(u1, v, majorRadius, minorRadius, cx, cy);
      const p2 = projectTorusPoint(u2, v, majorRadius, minorRadius, cx, cy);
      segments.push({
        x1: p1.x,
        y1: p1.y,
        x2: p2.x,
        y2: p2.y,
        zAvg: (p1.z + p2.z) * 0.5,
        accent: isAccentRing,
      });
    }
  }

  segments.sort((a, b) => a.zAvg - b.zAvg);

  for (const seg of segments) {
    const depthNorm = Math.max(0, Math.min(1, (seg.zAvg + 190) / 380));
    if (seg.accent) {
      ctx.strokeStyle = `rgba(255, 69, 0, ${(0.28 + depthNorm * 0.68).toFixed(3)})`;
      ctx.lineWidth = 1.6 + depthNorm * 1.1;
    } else {
      ctx.strokeStyle = `rgba(22, 21, 19, ${(0.11 + depthNorm * 0.58).toFixed(3)})`;
      ctx.lineWidth = 0.85 + depthNorm * 0.65;
    }
    ctx.beginPath();
    ctx.moveTo(seg.x1, seg.y1);
    ctx.lineTo(seg.x2, seg.y2);
    ctx.stroke();
  }

  // Three international-orange orbital calibration dots matching StaticBlueprint.
  const dotAngles = [-Math.PI * 0.42, Math.PI * 0.08, Math.PI * 0.72];
  ctx.fillStyle = P.accent;
  for (const angle of dotAngles) {
    const dx = cx + Math.cos(angle) * 192;
    const dy = cy + Math.sin(angle) * 192;
    ctx.beginPath();
    ctx.arc(dx, dy, 6.5, 0, Math.PI * 2);
    ctx.fill();
  }

  ctx.restore();
}

function drawWrappedLines(
  ctx: CanvasRenderingContext2D,
  text: string,
  x: number,
  startY: number,
  maxWidth: number,
  lineHeight: number
): number {
  const chars = [...text];
  const lines: string[] = [];
  let current = "";

  for (const ch of chars) {
    const next = current + ch;
    if (current && ctx.measureText(next).width > maxWidth) {
      lines.push(current);
      current = ch;
    } else {
      current = next;
    }
  }
  if (current) lines.push(current);

  lines.forEach((line, index) => {
    ctx.fillText(line, x, startY + index * lineHeight);
  });

  return startY + lines.length * lineHeight;
}

export function drawNewYearPoster(
  ctx: CanvasRenderingContext2D,
  fonts: PosterFontStacks = resolvePosterFontStacks()
): void {
  const width = NEW_YEAR_POSTER_WIDTH;
  const height = NEW_YEAR_POSTER_HEIGHT;
  const P = NEW_YEAR_POSTER_PALETTE;
  const C = NEW_YEAR_POSTER_COPY;

  // 1. Warm paper base + subtle Swiss engineering hairline grid.
  ctx.fillStyle = P.paper;
  ctx.fillRect(0, 0, width, height);
  drawHairlineGrid(ctx, 0, 0, width, height, 48, P.grid);

  // 2. Outer registration marks (+).
  drawRegistrationMark(ctx, 24, 24, 8, P.markMuted);
  drawRegistrationMark(ctx, width - 24, 24, 8, P.markMuted);
  drawRegistrationMark(ctx, 24, height - 24, 8, P.markMuted);
  drawRegistrationMark(ctx, width - 24, height - 24, 8, P.accent);

  // 3. Main architectural print frame (0px sharp corners) + international orange top bar.
  const frameX = 48;
  const frameY = 48;
  const frameW = width - frameX * 2;
  const frameH = height - frameY * 2;

  ctx.strokeStyle = P.hairlineStrong;
  ctx.lineWidth = 1.5;
  ctx.strokeRect(frameX + 0.5, frameY + 0.5, frameW - 1, frameH - 1);

  ctx.fillStyle = P.accent;
  ctx.fillRect(frameX, frameY, frameW, 12);

  // 4. Top metadata strip: ■ NO.2027 / 01.01
  const contentLeft = 88;
  const contentRight = width - 88;
  const contentWidth = contentRight - contentLeft;
  const stripBottom = 136;

  ctx.strokeStyle = P.hairline;
  ctx.lineWidth = 1.5;
  ctx.beginPath();
  ctx.moveTo(frameX, stripBottom);
  ctx.lineTo(frameX + frameW, stripBottom);
  ctx.stroke();

  ctx.fillStyle = P.accent;
  ctx.fillRect(contentLeft, 92, 14, 14);

  ctx.textBaseline = "middle";
  ctx.font = `500 22px ${fonts.mono}`;
  ctx.fillStyle = P.accentText;
  drawSpacedText(ctx, `${C.issueCode} / ${C.issueDate}`, contentLeft + 28, 99, 2.2, "left");

  // 5. Masthead band: henukit®  |  [KEEP IN TOUCH]
  const mastheadBaseline = 226;
  ctx.textBaseline = "alphabetic";
  ctx.textAlign = "left";
  ctx.font = `700 72px ${fonts.display}`;
  ctx.fillStyle = P.ink;
  ctx.fillText(C.brandWordmark, contentLeft, mastheadBaseline);
  const wordmarkW = ctx.measureText(C.brandWordmark).width;

  ctx.font = `600 32px ${fonts.display}`;
  ctx.fillStyle = P.accent;
  ctx.fillText(C.brandReg, contentLeft + wordmarkW + 4, mastheadBaseline - 32);

  ctx.font = `500 19px ${fonts.mono}`;
  const tagSpacing = 3.2;
  const { totalWidth: tagTextW } = measureSpacedText(ctx, C.tagline, tagSpacing);
  const tagBoxW = Math.round(tagTextW + 38);
  const tagBoxH = 44;
  const tagBoxX = contentRight - tagBoxW;
  const tagBoxY = mastheadBaseline - 40;

  ctx.fillStyle = P.surface;
  ctx.fillRect(tagBoxX, tagBoxY, tagBoxW, tagBoxH);
  ctx.strokeStyle = P.ink;
  ctx.lineWidth = 1.5;
  ctx.strokeRect(tagBoxX + 0.5, tagBoxY + 0.5, tagBoxW - 1, tagBoxH - 1);

  ctx.textBaseline = "middle";
  ctx.fillStyle = P.ink;
  drawSpacedText(ctx, C.tagline, tagBoxX + 19, tagBoxY + tagBoxH / 2 + 1, tagSpacing, "left");

  const mastheadRuleY = 276;
  ctx.strokeStyle = P.hairline;
  ctx.lineWidth = 1.5;
  ctx.beginPath();
  ctx.moveTo(frameX, mastheadRuleY);
  ctx.lineTo(frameX + frameW, mastheadRuleY);
  ctx.stroke();

  // 6. Editorial blueprint plate with wireframe geometric torus.
  const plateX = contentLeft;
  const plateY = 316;
  const plateW = contentWidth;
  const plateH = 474;

  ctx.fillStyle = P.shadow;
  ctx.fillRect(plateX + 10, plateY + 10, plateW, plateH);

  ctx.fillStyle = P.surface;
  ctx.fillRect(plateX, plateY, plateW, plateH);

  ctx.save();
  ctx.beginPath();
  ctx.rect(plateX, plateY, plateW, plateH);
  ctx.clip();
  drawHairlineGrid(ctx, plateX, plateY, plateW, plateH, 38, P.plateGrid);
  drawWireframeTorus(ctx, plateX + plateW / 2, plateY + plateH / 2 + 8);
  ctx.restore();

  ctx.strokeStyle = P.ink;
  ctx.lineWidth = 2;
  ctx.strokeRect(plateX + 0.5, plateY + 0.5, plateW - 1, plateH - 1);

  ctx.textBaseline = "top";
  ctx.font = `500 16px ${fonts.mono}`;
  ctx.fillStyle = P.inkMuted;
  drawSpacedText(ctx, C.figureLabel, plateX + 24, plateY + 20, 2.2, "left");

  drawRegistrationMark(ctx, plateX + 24, plateY + plateH - 24, 6, P.markPlate);
  drawRegistrationMark(ctx, plateX + plateW - 24, plateY + plateH - 24, 6, P.accent);

  // 7. Bold greeting block.
  const greetingTop = 842;
  ctx.fillStyle = P.accent;
  ctx.fillRect(contentLeft, greetingTop, 64, 6);

  ctx.textBaseline = "alphabetic";
  ctx.textAlign = "left";
  ctx.font = `700 94px ${fonts.display}`;
  ctx.fillStyle = P.ink;
  const headlineY = greetingTop + 104;
  ctx.fillText(C.headlineYear, contentLeft, headlineY);
  const yearW = ctx.measureText(C.headlineYear).width;

  ctx.font = `700 72px ${fonts.body}`;
  ctx.fillText(C.headlineTitle, contentLeft + yearW + 24, headlineY - 6);

  ctx.font = `500 32px ${fonts.body}`;
  ctx.fillStyle = P.bodyInk;
  drawWrappedLines(ctx, C.blessing, contentLeft, headlineY + 66, contentWidth, 50);

  // 8. Compact verified public stats strip.
  const statsY = 1082;
  const statsH = 74;
  ctx.fillStyle = P.surface;
  ctx.fillRect(contentLeft, statsY, contentWidth, statsH);
  ctx.strokeStyle = P.hairlineStrong;
  ctx.lineWidth = 1.5;
  ctx.strokeRect(contentLeft + 0.5, statsY + 0.5, contentWidth - 1, statsH - 1);

  ctx.fillStyle = P.accent;
  ctx.fillRect(contentLeft, statsY, 6, statsH);

  ctx.textBaseline = "middle";
  ctx.textAlign = "left";
  ctx.font = `500 25px ${fonts.body}`;
  ctx.fillStyle = P.ink;
  ctx.fillText(C.statsLine, contentLeft + 30, statsY + statsH / 2 + 1);

  // 9. Bottom rule + domain + signature colophon (strictly "— HENU Kit").
  const footerRuleY = 1236;
  ctx.fillStyle = P.ink;
  ctx.fillRect(contentLeft, footerRuleY, contentWidth, 2.5);

  ctx.textBaseline = "middle";
  ctx.textAlign = "left";
  ctx.font = `700 38px ${fonts.display}`;
  ctx.fillStyle = P.ink;
  ctx.fillText(C.domain, contentLeft, footerRuleY + 72);

  ctx.textAlign = "right";
  ctx.font = `600 32px ${fonts.display}`;
  ctx.fillStyle = P.ink;
  ctx.fillText(C.signature, contentRight, footerRuleY + 72);
}

async function waitForDocumentFonts(): Promise<void> {
  if (typeof document === "undefined" || !("fonts" in document)) return;
  try {
    await Promise.race([
      document.fonts.ready,
      new Promise<void>((resolve) => {
        window.setTimeout(resolve, 1500);
      }),
    ]);
  } catch {
    // Fallback gracefully to system fonts if FontFaceSet rejects.
  }
}

function dataUrlToBlob(dataUrl: string): Blob {
  const [header, base64 = ""] = dataUrl.split(",");
  const mimeMatch = /data:([^;]+)/.exec(header);
  const mime = mimeMatch ? mimeMatch[1] : "image/png";
  const binary = window.atob(base64);
  const bytes = new Uint8Array(binary.length);
  for (let i = 0; i < binary.length; i += 1) {
    bytes[i] = binary.charCodeAt(i);
  }
  return new Blob([bytes], { type: mime });
}

export interface GeneratedPosterAsset {
  blob: Blob;
  dataUrl: string;
  filename: string;
}

export async function generateNewYearPosterPng(): Promise<GeneratedPosterAsset> {
  await waitForDocumentFonts();

  const canvas = document.createElement("canvas");
  canvas.width = NEW_YEAR_POSTER_WIDTH;
  canvas.height = NEW_YEAR_POSTER_HEIGHT;

  const ctx = canvas.getContext("2d");
  if (!ctx) {
    throw new Error("当前浏览器暂不支持海报绘制，请截屏保存祝福卡。");
  }

  drawNewYearPoster(ctx, resolvePosterFontStacks());

  const dataUrl = canvas.toDataURL("image/png");
  const blob = await new Promise<Blob>((resolve) => {
    if (typeof canvas.toBlob !== "function") {
      resolve(dataUrlToBlob(dataUrl));
      return;
    }
    canvas.toBlob((result) => {
      resolve(result ?? dataUrlToBlob(dataUrl));
    }, "image/png");
  });

  return {
    blob,
    dataUrl,
    filename: NEW_YEAR_POSTER_FILENAME,
  };
}
