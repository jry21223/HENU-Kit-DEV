const readError = "HEIC / HEIF 图片无法读取，请重新选择或转为 JPG 后上传";
const brands = ["heic", "heix", "hevc", "hevx", "mif1", "msf1"];

export async function isHeifPhoto(file: File) {
  const declared = /^image\/hei[cf](-sequence)?$/.test(file.type) || /\.hei[cf]$/i.test(file.name);
  if (!declared && file.type) return false;

  const bytes = new Uint8Array(await file.slice(0, 16).arrayBuffer());
  const length = bytes.length >= 16 ? new DataView(bytes.buffer).getUint32(0) : 0;
  const valid = length >= 16 && length <= file.size && length % 4 === 0 &&
    String.fromCharCode(...bytes.subarray(4, 8)) === "ftyp" &&
    brands.includes(String.fromCharCode(...bytes.subarray(8, 12)));
  if (declared && !valid) throw new Error(readError);
  return valid;
}

export async function decodeHeif(file: File, url: string) {
  const image = new Image();
  image.src = url;
  try {
    await image.decode();
    return image;
  } catch {
    // Safari can decode HEIC directly. Other browsers need the fallback.
  }

  let worker: Worker | undefined;
  let timer: number | undefined;
  try {
    const decoder = new Worker("/food-heif-worker.js");
    worker = decoder;
    const pixels = await new Promise<ImageData>((resolve, reject) => {
      timer = window.setTimeout(reject, 30_000);
      decoder.onerror = decoder.onmessageerror = reject;
      decoder.onmessage = ({ data }) => data ? resolve(data) : reject();
      decoder.postMessage(file);
    });
    return await createImageBitmap(pixels);
  } catch {
    throw new Error(readError);
  } finally {
    window.clearTimeout(timer);
    worker?.terminate();
  }
}
