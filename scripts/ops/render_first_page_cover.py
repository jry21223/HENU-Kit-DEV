#!/usr/bin/env python3
"""Render only the first page of a material file into a bounded WebP/PNG cover image.

Exit codes:
  0: rendered successfully (JSON summary on stdout)
  2: unsupported format or missing optional converter (graceful skip)
  1: unexpected error
"""

import argparse
import json
import os
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

PDF_EXTS = {".pdf"}
OFFICE_EXTS = {".docx", ".doc", ".pptx", ".ppt"}
IMAGE_EXTS = {".png", ".jpg", ".jpeg", ".webp"}


def is_nearly_blank(img) -> bool:
    """Return True when < 0.4% of pixels contain visible non-white content."""
    sample = img.convert("L").resize((120, 160))
    pixels = sample.getdata()
    non_white = sum(1 for px in pixels if px < 242)
    return (non_white / float(len(pixels))) < 0.004


def save_pil_image(img, out_path: Path, max_width: int, fmt: str) -> tuple[int, int]:
    from PIL import Image, ImageOps

    img = ImageOps.exif_transpose(img)
    if img.mode in ("RGBA", "LA", "P"):
        bg = Image.new("RGB", img.size, (255, 255, 255))
        if img.mode == "P":
            img = img.convert("RGBA")
        bg.paste(img, mask=img.split()[-1] if "A" in img.mode else None)
        img = bg
    elif img.mode != "RGB":
        img = img.convert("RGB")

    if img.height > int(img.width * 1.6):
        img = img.crop((0, 0, img.width, int(img.width * 1.5)))

    if img.width > max_width:
        ratio = max_width / float(img.width)
        new_height = max(1, int(round(img.height * ratio)))
        img = img.resize((max_width, new_height), Image.Resampling.LANCZOS)

    out_path.parent.mkdir(parents=True, exist_ok=True)
    if fmt == "webp":
        img.save(out_path, format="WEBP", quality=84, method=4)
    else:
        img.save(out_path, format="PNG", optimize=True)
    return img.width, img.height


def render_pdf_first_page(pdf_path: Path, out_path: Path, max_width: int, fmt: str) -> tuple[int, int, int]:
    from PIL import Image

    # 1. Prefer PyMuPDF (fitz) for fast, crisp white-background rendering
    try:
        import fitz

        doc = fitz.open(str(pdf_path))
        page_count = len(doc)
        if page_count == 0:
            raise ValueError("PDF has 0 pages")
        for page_idx in range(min(2, page_count)):
            page = doc.load_page(page_idx)
            clip_height = min(page.rect.height, page.rect.width * 1.5)
            clip_rect = fitz.Rect(page.rect.x0, page.rect.y0, page.rect.x1, page.rect.y0 + clip_height)
            zoom = max(1.5, min(3.0, (max_width * 1.5) / max(1.0, page.rect.width)))
            pix = page.get_pixmap(matrix=fitz.Matrix(zoom, zoom), clip=clip_rect, alpha=False)
            img = Image.frombytes("RGB", [pix.width, pix.height], pix.samples)
            if page_idx == 0 and page_count > 1 and is_nearly_blank(img):
                continue
            break
        doc.close()
        w, h = save_pil_image(img, out_path, max_width, fmt)
        return w, h, page_count
    except ImportError:
        pass

    # 2. Fallback to pypdfium2
    try:
        import pypdfium2 as pdfium

        pdf = pdfium.PdfDocument(str(pdf_path))
        page_count = len(pdf)
        if page_count == 0:
            raise ValueError("PDF has 0 pages")
        page = pdf[0]
        bitmap = page.render(scale=2.0)
        img = bitmap.to_pil()
        w, h = save_pil_image(img, out_path, max_width, fmt)
        return w, h, page_count
    except ImportError:
        pass

    # 3. Fallback to pdftoppm
    pdftoppm = shutil.which("pdftoppm")
    if pdftoppm:
        with tempfile.TemporaryDirectory() as tmpdir:
            prefix = Path(tmpdir) / "page"
            subprocess.run(
                [pdftoppm, "-png", "-f", "1", "-l", "1", "-singlefile", "-r", "150", str(pdf_path), str(prefix)],
                check=True,
                stdout=subprocess.DEVNULL,
                stderr=subprocess.PIPE,
            )
            png_file = Path(f"{prefix}.png")
            with Image.open(png_file) as img:
                w, h = save_pil_image(img, out_path, max_width, fmt)
                return w, h, 0

    raise RuntimeError("No PDF renderer available (fitz, pypdfium2, or pdftoppm)")


def render_office_first_page(src_path: Path, out_path: Path, max_width: int, fmt: str) -> tuple[int, int, int]:
    from PIL import Image

    soffice = shutil.which("soffice") or shutil.which("libreoffice")
    if soffice:
        with tempfile.TemporaryDirectory() as tmpdir:
            subprocess.run(
                [soffice, "--headless", "--convert-to", "pdf", "--outdir", tmpdir, str(src_path)],
                check=True,
                stdout=subprocess.DEVNULL,
                stderr=subprocess.PIPE,
            )
            pdf_files = list(Path(tmpdir).glob("*.pdf"))
            if not pdf_files:
                raise RuntimeError("soffice produced no PDF")
            return render_pdf_first_page(pdf_files[0], out_path, max_width, fmt)

    qlmanage = shutil.which("qlmanage")
    if qlmanage and sys.platform == "darwin":
        with tempfile.TemporaryDirectory() as tmpdir:
            subprocess.run(
                [qlmanage, "-t", "-s", str(max(800, max_width)), "-o", tmpdir, str(src_path)],
                check=True,
                stdout=subprocess.DEVNULL,
                stderr=subprocess.PIPE,
            )
            pngs = list(Path(tmpdir).glob("*.png"))
            if not pngs:
                return 0, 0, 0
            with Image.open(pngs[0]) as img:
                w, h = save_pil_image(img, out_path, max_width, fmt)
                return w, h, 0

    return -1, -1, 0


def main() -> int:
    parser = argparse.ArgumentParser(description="Extract page-1 cover image from a material file.")
    parser.add_argument("input", type=Path)
    parser.add_argument("output", type=Path)
    parser.add_argument("--max-width", type=int, default=640)
    parser.add_argument("--format", choices=["webp", "png"], default="webp")
    args = parser.parse_args()

    src = args.input
    if not src.is_file():
        print(json.dumps({"status": "error", "error": f"input not found: {src}"}))
        return 1

    ext = src.suffix.lower()
    try:
        if ext in PDF_EXTS:
            w, h, pages = render_pdf_first_page(src, args.output, args.max_width, args.format)
        elif ext in OFFICE_EXTS:
            w, h, pages = render_office_first_page(src, args.output, args.max_width, args.format)
            if w <= 0:
                print(json.dumps({"status": "skipped", "reason": "office_converter_unavailable"}))
                return 2
        elif ext in IMAGE_EXTS:
            from PIL import Image

            with Image.open(src) as img:
                w, h = save_pil_image(img, args.output, args.max_width, args.format)
                pages = 1
        else:
            print(json.dumps({"status": "skipped", "reason": f"unsupported_format:{ext or 'none'}"}))
            return 2

        size = os.path.getsize(args.output)
        print(json.dumps({
            "status": "ok",
            "output": str(args.output),
            "width": w,
            "height": h,
            "bytes": size,
            "page_count": pages,
        }))
        return 0
    except Exception as exc:
        print(json.dumps({"status": "error", "error": str(exc)}))
        return 1


if __name__ == "__main__":
    sys.exit(main())
