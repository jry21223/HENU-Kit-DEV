export const NEW_YEAR_POSTER_WIDTH = 1080;
export const NEW_YEAR_POSTER_HEIGHT = 1440;
export const NEW_YEAR_POSTER_FILENAME = "henukit-2027-poster.png";
export const NEW_YEAR_SHARE_URL = "https://henukit.cn/";

export type NewYearArtworkTheme = "paper" | "obsidian";

/**
 * 仓库内可审查的新年海报 V2 原图资产（864×1152，3:4 比例）。
 * - paper：暖棉纸铜版画 V2（浅色默认视觉）
 * - obsidian：黑曜石鎏金夜空 V2（深色偏好视觉）
 */
export const NEW_YEAR_ARTWORK_ASSETS: Record<NewYearArtworkTheme, string> = {
  paper: "/images/new-year-2027/paper-v2.jpg",
  obsidian: "/images/new-year-2027/obsidian-v2.jpg",
};

export const NEW_YEAR_POSTER_PALETTE = {
  paper: "#F7F3EA",
  surface: "#FFFFFF",
  ink: "#161513",
  inkMuted: "#6B6A66",
  obsidian: "#0F0F0E",
  accent: "#FF4D00",
  accentText: "#BB3800",
} as const;

export const NEW_YEAR_POSTER_COPY = {
  brandWordmark: "HENU KIT.",
  headlineYear: "2027",
  headlineTitle: "新年快乐",
  blessing: "期末顺利，万事顺意",
  dateLine: "2027.01.01",
  campusLine: "明伦 · 金明",
  domain: "henukit.cn",
  signature: "— HENU Kit",
  shareTitle: "HENU Kit · 2027 新年快乐",
  shareText: "2027 新年快乐！期末顺利，万事顺意 — HENU Kit",
  artworkAlt: "HENU Kit 2027 新年快乐，河大大礼堂铜版画与烟花插画",
} as const;

export function resolveNewYearArtworkTheme(prefersDark: boolean = false): NewYearArtworkTheme {
  return prefersDark ? "obsidian" : "paper";
}

export function resolveNewYearArtworkSrc(prefersDark: boolean = false): string {
  return NEW_YEAR_ARTWORK_ASSETS[resolveNewYearArtworkTheme(prefersDark)];
}

export function detectPrefersDarkScheme(): boolean {
  if (typeof window === "undefined" || typeof window.matchMedia !== "function") {
    return false;
  }
  return window.matchMedia("(prefers-color-scheme: dark)").matches;
}

/**
 * 将纯净的 3:4 V2 视觉母版等比绘制到 1080×1440 导出画布上。
 * 刻意保持画面纯净极简：绝不叠加网页端专属的动态翻牌统计内容。
 */
export function drawNewYearPosterArtwork(
  ctx: CanvasRenderingContext2D,
  artwork: { width: number; height: number } & CanvasImageSource,
  theme: NewYearArtworkTheme = "paper"
): void {
  const targetW = NEW_YEAR_POSTER_WIDTH;
  const targetH = NEW_YEAR_POSTER_HEIGHT;

  ctx.save();
  ctx.fillStyle = theme === "obsidian" ? NEW_YEAR_POSTER_PALETTE.obsidian : NEW_YEAR_POSTER_PALETTE.paper;
  ctx.fillRect(0, 0, targetW, targetH);

  const srcW = artwork.width || targetW;
  const srcH = artwork.height || targetH;
  const scale = Math.max(targetW / srcW, targetH / srcH);
  const drawW = srcW * scale;
  const drawH = srcH * scale;
  const offsetX = (targetW - drawW) / 2;
  const offsetY = (targetH - drawH) / 2;

  ctx.drawImage(artwork, offsetX, offsetY, drawW, drawH);
  ctx.restore();
}

function loadArtworkImage(src: string): Promise<HTMLImageElement> {
  return new Promise((resolve, reject) => {
    const img = new Image();
    img.decoding = "async";
    img.onload = () => resolve(img);
    img.onerror = () => reject(new Error("poster-artwork-load-failed"));
    img.src = src;
  });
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
  theme: NewYearArtworkTheme;
}

export async function generateNewYearPosterPng(options?: {
  theme?: NewYearArtworkTheme;
}): Promise<GeneratedPosterAsset> {
  const theme = options?.theme ?? resolveNewYearArtworkTheme(detectPrefersDarkScheme());
  const artwork = await loadArtworkImage(NEW_YEAR_ARTWORK_ASSETS[theme]);

  const canvas = document.createElement("canvas");
  canvas.width = NEW_YEAR_POSTER_WIDTH;
  canvas.height = NEW_YEAR_POSTER_HEIGHT;

  const ctx = canvas.getContext("2d");
  if (!ctx) {
    throw new Error("当前浏览器暂不支持海报导出，请直接截屏保存祝福卡。");
  }

  drawNewYearPosterArtwork(ctx, artwork, theme);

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
    theme,
  };
}
