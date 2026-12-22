// Classic same-origin worker. No blob workers, dynamic code generation or WASM.
// libheif-js (LGPL-3.0), https://github.com/catdad-experiments/libheif-js
// License texts at /libheif/LICENSE and /libheif/LICENSE-js.
importScripts("/libheif/libheif.js");

self.onmessage = async ({ data: file }) => {
  try {
    const decoder = new (self.libheif().HeifDecoder)();
    const images = decoder.decode(await file.arrayBuffer());
    const photo = images.find((image) => image.is_primary()) ?? images[0];
    const width = photo.get_width();
    const height = photo.get_height();
    // Bound RGBA allocation before decoding, allowing 48 MP camera originals.
    if (width <= 0 || height <= 0 || width * height > 50_000_000) {
      throw new Error("Invalid image dimensions");
    }
    photo.display(new ImageData(width, height), (pixels) => {
      if (!pixels) self.postMessage(null);
      else self.postMessage(pixels, [pixels.data.buffer]);
    });
  } catch {
    self.postMessage(null);
  }
};
