import {
  apiFetchRequired,
  PortalApiError,
  PortalHttpError,
} from "../api/client";
import { decodeHeif, isHeifPhoto } from "./heif";
import type { FoodPost } from "../api/types";
import { fileToDataUrl, IMAGE_ACCEPT, IMAGE_MAX_SIZE } from "../image";

/**
 * 站内美食投稿 create 命令(#387)。
 *
 * POST /api/v1/food/posts 由 Portal Gateway 绑定当前 Portal Session 的
 * actor;创建即公开、无审核态。浏览器侧只负责表单校验与幂等 key 保留。
 */

// ---- 输入 / 响应类型(锁定契约 §5,本地定义,不改 types.ts)----

export type FoodPostCampus = "minglun" | "jinming" | "longzihu";

/** 五档定位 wire key(与 FOOD_TIERS 的 tier key 一一对应)。 */
export type FoodPostTierKey = "hang" | "top" | "elite" | "npc" | "bad";

export interface FoodPostDishInput {
  /** 菜名必填;价格与理由可留空。 */
  name: string;
  price?: string;
  reason?: string;
}

export interface FoodPostImageInput {
  content_type: "image/jpeg" | "image/png" | "image/webp";
  /** base64 内容,不含 data: 前缀。 */
  data: string;
}

export interface FoodPostCreateInput {
  venue_name: string;
  campus: FoodPostCampus;
  tier: FoodPostTierKey;
  review_text: string;
  price_reference?: string;
  hours_reference?: string;
  dishes?: FoodPostDishInput[];
  images?: FoodPostImageInput[];
}

/** Gateway 解包后的创建响应:envelope data 展开为 {post, request_id}。 */
export interface FoodPostCreateResponse {
  post: FoodPost;
  request_id: string;
}

export interface FoodPostUpdateInput extends FoodPostCreateInput {
  expected_version: number;
  retained_image_positions: number[];
}

export interface FoodPostEditData extends Omit<FoodPostCreateInput, "images"> {
  id: string;
  version: number;
  dishes: FoodPostDishInput[];
  images: { position: number; url: string }[];
}

export function fetchFoodPostForEdit(
  id: string,
): Promise<{ post: FoodPostEditData; request_id: string }> {
  return apiFetchRequired(`/api/v1/food/posts/${encodeURIComponent(id)}/edit`, {
    cache: "no-store",
    credentials: "include",
  });
}

export function updateFoodPost(
  id: string,
  input: FoodPostUpdateInput,
  key: string,
): Promise<FoodPostCreateResponse> {
  return apiFetchRequired(`/api/v1/food/posts/${encodeURIComponent(id)}`, {
    ...foodPostCommandInit(key, input),
    method: "PUT",
  });
}

// ---- 每日上限 ----

/** Food 每日投稿上限错误码(food.yaml 429 响应,经 Gateway 原样透传)。 */
export const FOOD_POST_DAILY_CAP_CODE = "DAILY_POST_CAP_REACHED";
export const FOOD_POST_PLACEHOLDER_CODE = "PLACEHOLDER_POST";

/** 每日上限的中文提示,直接展示给用户。 */
export function foodPostDailyCapMessage(): string {
  return "今天已经投满 3 条，明天再来吧";
}

/**
 * 是否命中每日投稿上限。
 *
 * 共享 client.ts 的 parseErrorBody 不保留 Food error envelope 的
 * error.code(只把 message 交给 PortalHttpError),而 POST /api/v1/food/posts
 * 的 429 在 food.yaml 中唯一语义即每日上限,因此按 status 判定。
 * client.ts 是锁定文件,本模块不改它。
 */
export function isFoodPostDailyCapError(error: unknown): boolean {
  return error instanceof PortalHttpError && error.status === 429;
}

export function isFoodPostPlaceholderError(error: unknown): boolean {
  return (
    error instanceof PortalHttpError &&
    error.errorCode === FOOD_POST_PLACEHOLDER_CODE
  );
}

export function foodPostPlaceholderMessage(): string {
  return "请把测试店名或测试正文改成真实的店铺与体验后再投稿";
}

// ---- create 命令 ----

function foodPostCommandInit(
  idempotencyKey: string,
  input: FoodPostCreateInput,
): RequestInit {
  const key = idempotencyKey.trim();
  if (key.length < 8 || key.length > 200) {
    throw new PortalApiError("Invalid Food Post idempotency key", {
      code: "PORTAL_INVALID_FOOD_POST_IDEMPOTENCY_KEY",
    });
  }
  return {
    method: "POST",
    cache: "no-store",
    credentials: "include",
    headers: {
      "Content-Type": "application/json",
      "Idempotency-Key": key,
    },
    body: JSON.stringify(input),
  };
}

/**
 * 创建一条 Food Post(创建即公开)。调用方必须保留 idempotencyKey 供
 * 双击/重试复用;失败按 PortalApiError 体系抛出:
 * 401 → PortalUnauthorizedError,429(每日上限)→ PortalHttpError。
 */
export async function createFoodPost(
  input: FoodPostCreateInput,
  idempotencyKey: string,
): Promise<FoodPostCreateResponse> {
  return apiFetchRequired<FoodPostCreateResponse>(
    "/api/v1/food/posts",
    foodPostCommandInit(idempotencyKey, input),
  );
}

// ---- 图片转换 ----

/** 只把浏览器能够解码的图片加入投稿，避免坏图在提交时才被 Food 拒绝。 */
export async function foodPostImagePreview(file: File): Promise<string> {
  const preview = await fileToDataUrl(file);
  await decodePhoto(file, preview);
  return preview;
}

async function decodePhoto(file: File, src: string) {
  const image = new Image();
  image.src = src;
  try {
    await image.decode();
  } catch {
    throw new Error("图片无法读取，请重新选择 JPG / PNG / WebP 图片");
  }
  // 浏览器会自动识别真实格式，Food 则要求它与声明的 content_type 一致。
  const header = new Uint8Array(await file.slice(0, 12).arrayBuffer());
  const matchesType = file.type === "image/jpeg"
    ? [0xff, 0xd8, 0xff].every((byte, index) => header[index] === byte)
    : file.type === "image/png"
      ? [0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a].every(
          (byte, index) => header[index] === byte,
        )
      : String.fromCharCode(...header.slice(0, 4)) === "RIFF" &&
        String.fromCharCode(...header.slice(8, 12)) === "WEBP";
  if (!matchesType) {
    throw new Error("图片格式与文件类型不一致，请重新导出 JPG / PNG / WebP 图片");
  }
  return image;
}

// Food allows 26 MP across six photos. Keep each new photo within its share.
const MAX_SOURCE_MIB = 20;
const MAX_PHOTO_SIDE = 2048;

export async function prepareFoodPhoto(file: File) {
  if (file.size > MAX_SOURCE_MIB * 1024 * 1024) {
    throw new Error("原图超过 20MB，请缩小后重新选择");
  }
  const heif = await isHeifPhoto(file);
  if (!heif && !IMAGE_ACCEPT.includes(file.type)) {
    throw new Error("请选择 JPG / PNG / WebP / HEIC / HEIF 图片");
  }

  const url = URL.createObjectURL(file);
  let image: HTMLImageElement | ImageBitmap | undefined;
  try {
    image = heif ? await decodeHeif(file, url) : await decodePhoto(file, url);
    const width = "naturalWidth" in image ? image.naturalWidth : image.width;
    const height = "naturalHeight" in image ? image.naturalHeight : image.height;
    const side = Math.max(width, height);
    if (!heif && file.size <= IMAGE_MAX_SIZE && side <= 5000 && width * height <= 26_000_000 / 6) {
      return { file, preview: await fileToDataUrl(file) };
    }

    const canvas = document.createElement("canvas");
    const scale = Math.min(1, MAX_PHOTO_SIDE / side);
    canvas.width = Math.max(1, Math.round(width * scale));
    canvas.height = Math.max(1, Math.round(height * scale));
    const ctx = canvas.getContext("2d");
    if (ctx) {
      ctx.fillStyle = "#fff";
      ctx.fillRect(0, 0, canvas.width, canvas.height);
      ctx.drawImage(image, 0, 0, canvas.width, canvas.height);
      for (const quality of [0.88, 0.75, 0.6]) {
        const blob = await new Promise<Blob | null>((resolve) =>
          canvas.toBlob(resolve, "image/jpeg", quality),
        );
        if (blob?.size && blob.size <= IMAGE_MAX_SIZE && blob.type === "image/jpeg") {
          const photo = new File([blob], "photo.jpg", { type: blob.type });
          return { file: photo, preview: await fileToDataUrl(photo) };
        }
      }
    }
    throw new Error("图片压缩失败，请缩小图片后重新选择");
  } finally {
    if (image && "close" in image) image.close();
    URL.revokeObjectURL(url);
  }
}

/**
 * File → {content_type, data}:复用 fileToDataUrl 的类型/大小预检
 * (JPG/PNG/WebP、单张 ≤2MiB),再从 dataURL 去掉 data: 前缀得到纯 base64。
 */
export async function foodPostImageFromFile(
  file: File,
): Promise<FoodPostImageInput> {
  const dataUrl = await fileToDataUrl(file);
  const comma = dataUrl.indexOf(",");
  const header = comma >= 0 ? dataUrl.slice(0, comma) : "";
  const contentType = (header.match(/^data:([^;]+)/)?.[1] ??
    file.type) as FoodPostImageInput["content_type"];
  return {
    content_type: contentType,
    data: dataUrl.slice(comma + 1),
  };
}
