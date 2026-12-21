package coverworker

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	library "henukit.dev/library"
)

var (
	ErrInvalidPDF      = errors.New("source file does not have a valid PDF header")
	ErrCorruptedPDF    = errors.New("pdf rendering failed")
	ErrBlankFirstPage  = errors.New("rendered PDF pages are nearly blank")
	ErrOversizedOutput = errors.New("rendered WebP cover exceeds 2 MiB limit")
	ErrRenderTimeout   = errors.New("pdf rendering timed out")
)

// Renderer converts a local PDF file into a bounded, validated static WebP cover.
type Renderer interface {
	CheckTools(ctx context.Context) error
	RenderPDFCover(ctx context.Context, pdfPath string, maxWidth, quality int) ([]byte, error)
}

// PopplerWebPRenderer renders PDF pages using poppler-utils (pdftoppm) and
// encodes bounded static WebP images via cwebp (preferred) or python3+Pillow.
type PopplerWebPRenderer struct {
	PdftoppmBin string
	CWebPBin    string
	Python3Bin  string
}

func NewPopplerWebPRenderer() *PopplerWebPRenderer {
	return &PopplerWebPRenderer{}
}

func (r *PopplerWebPRenderer) resolveTools() (pdftoppm, cwebp, python3 string) {
	pdftoppm = r.PdftoppmBin
	if pdftoppm == "" {
		pdftoppm, _ = exec.LookPath("pdftoppm")
	}
	cwebp = r.CWebPBin
	if cwebp == "" {
		cwebp, _ = exec.LookPath("cwebp")
	}
	python3 = r.Python3Bin
	if python3 == "" {
		python3, _ = exec.LookPath("python3")
	}
	return pdftoppm, cwebp, python3
}

func (r *PopplerWebPRenderer) CheckTools(ctx context.Context) error {
	pdftoppm, cwebp, python3 := r.resolveTools()
	if pdftoppm == "" {
		return errors.New("pdftoppm (poppler-utils) is required on PATH")
	}
	if cwebp != "" {
		return nil
	}
	if python3 == "" {
		return errors.New("either cwebp (webp) or python3 with Pillow WebP support is required")
	}
	cmd := exec.CommandContext(ctx, python3, "-c", "from PIL import features; import sys; sys.exit(0 if features.check('webp') else 1)")
	if err := cmd.Run(); err != nil {
		return errors.New("cwebp is missing and python3 Pillow WebP encoder is unavailable")
	}
	return nil
}

func (r *PopplerWebPRenderer) RenderPDFCover(ctx context.Context, pdfPath string, maxWidth, quality int) ([]byte, error) {
	if err := verifyPDFMagic(pdfPath); err != nil {
		return nil, err
	}
	pdftoppm, cwebp, python3 := r.resolveTools()
	if pdftoppm == "" {
		return nil, errors.New("pdftoppm is not available")
	}
	if maxWidth <= 0 {
		maxWidth = DefaultMaxWidth
	}
	if quality <= 0 {
		quality = DefaultWebPQuality
	}

	tmpDir, err := os.MkdirTemp(filepath.Dir(pdfPath), "render-*")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	img, err := renderNonBlankPage(ctx, pdftoppm, pdfPath, tmpDir)
	if err != nil {
		return nil, err
	}
	normalized := normalizeCoverImage(img, maxWidth)
	normPNG := filepath.Join(tmpDir, "normalized.png")
	if err := writePNGFile(normPNG, normalized); err != nil {
		return nil, err
	}

	qualities := []int{quality}
	for _, fallback := range []int{68, 52} {
		if fallback < quality {
			qualities = append(qualities, fallback)
		}
	}
	var lastOversized bool
	for _, q := range qualities {
		outWebP := filepath.Join(tmpDir, fmt.Sprintf("cover-q%d.webp", q))
		var encodeErr error
		if cwebp != "" {
			encodeErr = encodeWebPViaCWebP(ctx, cwebp, normPNG, outWebP, q)
		} else if python3 != "" {
			encodeErr = encodeWebPViaPillow(ctx, python3, normPNG, outWebP, q)
		} else {
			return nil, errors.New("no WebP encoder available")
		}
		if encodeErr != nil {
			if errors.Is(ctx.Err(), context.Canceled) {
				return nil, context.Canceled
			}
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return nil, ErrRenderTimeout
			}
			return nil, encodeErr
		}
		webpBytes, readErr := os.ReadFile(outWebP)
		if readErr != nil {
			return nil, readErr
		}
		if _, valErr := library.ValidateWebPCover(webpBytes); valErr != nil {
			if errors.Is(valErr, library.ErrCoverTooLarge) {
				lastOversized = true
				continue
			}
			return nil, fmt.Errorf("rendered WebP failed validation: %w", valErr)
		}
		return webpBytes, nil
	}
	if lastOversized {
		return nil, ErrOversizedOutput
	}
	return nil, errors.New("failed to produce a valid WebP cover")
}

func verifyPDFMagic(pdfPath string) error {
	f, err := os.Open(pdfPath)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	var header [1024]byte
	n, err := f.Read(header[:])
	if err != nil && n == 0 {
		return ErrInvalidPDF
	}
	if !bytes.Contains(header[:n], []byte("%PDF-")) {
		return ErrInvalidPDF
	}
	return nil
}

func renderNonBlankPage(ctx context.Context, pdftoppm, pdfPath, tmpDir string) (image.Image, error) {
	page1, err := renderSinglePDFPagePNG(ctx, pdftoppm, pdfPath, tmpDir, 1)
	if err != nil {
		return nil, err
	}
	if !isNearlyBlankImage(page1) {
		return page1, nil
	}
	// If page 1 is nearly blank, try page 2 before skipping.
	page2, err2 := renderSinglePDFPagePNG(ctx, pdftoppm, pdfPath, tmpDir, 2)
	if err2 != nil {
		return nil, err2
	}
	if !isNearlyBlankImage(page2) {
		return page2, nil
	}
	return nil, ErrBlankFirstPage
}

func renderSinglePDFPagePNG(ctx context.Context, pdftoppm, pdfPath, tmpDir string, page int) (image.Image, error) {
	prefix := filepath.Join(tmpDir, fmt.Sprintf("page-%d", page))
	pageStr := strconv.Itoa(page)
	cmd := exec.CommandContext(ctx, pdftoppm, "-png", "-f", pageStr, "-l", pageStr, "-singlefile", "-r", "150", pdfPath, prefix)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return nil, context.Canceled
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, ErrRenderTimeout
		}
		// Poppler rejects -f 2 on a one-page document with this range diagnostic.
		if page == 2 && strings.Contains(stderr.String(), "Wrong page range given: the first page (2) can not be after the last page (1)") {
			return nil, ErrBlankFirstPage
		}
		return nil, fmt.Errorf("%w: %s", ErrCorruptedPDF, strings.TrimSpace(stderr.String()))
	}
	pngPath := prefix + ".png"
	f, err := os.Open(pngPath)
	if err != nil {
		return nil, ErrCorruptedPDF
	}
	defer func() { _ = f.Close() }()
	img, err := png.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("%w: decode png: %v", ErrCorruptedPDF, err)
	}
	return img, nil
}

// isNearlyBlankImage matches scripts/ops/render_first_page_cover.py:
// returns true when < 0.4% of sampled pixels have luminance < 242.
func isNearlyBlankImage(img image.Image) bool {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return true
	}
	const sampleW, sampleH = 120, 160
	nonWhite := 0
	total := sampleW * sampleH
	for sy := 0; sy < sampleH; sy++ {
		srcY := b.Min.Y + (sy*h)/sampleH
		for sx := 0; sx < sampleW; sx++ {
			srcX := b.Min.X + (sx*w)/sampleW
			r, g, bl, a := img.At(srcX, srcY).RGBA()
			// Composite over white if translucent.
			alpha := float64(a) / 65535.0
			rf := (float64(r)/257.0)*alpha + 255.0*(1.0-alpha)
			gf := (float64(g)/257.0)*alpha + 255.0*(1.0-alpha)
			bf := (float64(bl)/257.0)*alpha + 255.0*(1.0-alpha)
			luma := 0.299*rf + 0.587*gf + 0.114*bf
			if luma < 242.0 {
				nonWhite++
			}
		}
	}
	return (float64(nonWhite) / float64(total)) < 0.004
}

func normalizeCoverImage(src image.Image, maxWidth int) *image.RGBA {
	b := src.Bounds()
	srcW, srcH := b.Dx(), b.Dy()
	cropH := srcH
	if cropH > int(float64(srcW)*1.6) {
		cropH = int(float64(srcW) * 1.5)
	}
	if cropH < 1 {
		cropH = 1
	}

	dstW, dstH := srcW, cropH
	if dstW > maxWidth {
		ratio := float64(maxWidth) / float64(dstW)
		dstW = maxWidth
		dstH = max(1, int(math.Round(float64(cropH)*ratio)))
	}
	if dstH > library.MaxCoverHeight {
		dstH = library.MaxCoverHeight
	}
	if dstW < library.MinCoverWidth {
		dstW = library.MinCoverWidth
	}
	if dstH < library.MinCoverHeight {
		dstH = library.MinCoverHeight
	}

	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	scaleX := float64(srcW) / float64(dstW)
	scaleY := float64(cropH) / float64(dstH)

	for dy := 0; dy < dstH; dy++ {
		y0 := int(math.Floor(float64(dy) * scaleY))
		y1 := int(math.Ceil(float64(dy+1) * scaleY))
		if y1 <= y0 {
			y1 = y0 + 1
		}
		if y1 > cropH {
			y1 = cropH
		}
		for dx := 0; dx < dstW; dx++ {
			x0 := int(math.Floor(float64(dx) * scaleX))
			x1 := int(math.Ceil(float64(dx+1) * scaleX))
			if x1 <= x0 {
				x1 = x0 + 1
			}
			if x1 > srcW {
				x1 = srcW
			}
			var sumR, sumG, sumB float64
			count := 0
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					r, g, bl, a := src.At(b.Min.X+sx, b.Min.Y+sy).RGBA()
					alpha := float64(a) / 65535.0
					sumR += (float64(r)/257.0)*alpha + 255.0*(1.0-alpha)
					sumG += (float64(g)/257.0)*alpha + 255.0*(1.0-alpha)
					sumB += (float64(bl)/257.0)*alpha + 255.0*(1.0-alpha)
					count++
				}
			}
			if count == 0 {
				dst.SetRGBA(dx, dy, color.RGBA{255, 255, 255, 255})
				continue
			}
			dst.SetRGBA(dx, dy, color.RGBA{
				R: clampByte(sumR / float64(count)),
				G: clampByte(sumG / float64(count)),
				B: clampByte(sumB / float64(count)),
				A: 255,
			})
		}
	}
	return dst
}

func clampByte(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(math.Round(v))
}

func writePNGFile(path string, img image.Image) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func encodeWebPViaCWebP(ctx context.Context, cwebpBin, inPNG, outWebP string, quality int) error {
	cmd := exec.CommandContext(ctx, cwebpBin, "-q", strconv.Itoa(quality), "-m", "4", "-quiet", inPNG, "-o", outWebP)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("cwebp encode failed: %s", strings.TrimSpace(stderr.String()))
	}
	return nil
}

const pillowEncodeScript = `
import sys
from PIL import Image
src, dst, quality = sys.argv[1], sys.argv[2], int(sys.argv[3])
with Image.open(src) as img:
    if img.mode != "RGB":
        img = img.convert("RGB")
    img.save(dst, format="WEBP", quality=quality, method=4)
`

func encodeWebPViaPillow(ctx context.Context, python3Bin, inPNG, outWebP string, quality int) error {
	cmd := exec.CommandContext(ctx, python3Bin, "-c", pillowEncodeScript, inPNG, outWebP, strconv.Itoa(quality))
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("pillow webp encode failed: %s", strings.TrimSpace(stderr.String()))
	}
	return nil
}
