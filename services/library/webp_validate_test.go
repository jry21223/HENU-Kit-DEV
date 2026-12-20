package library

import (
	"encoding/binary"
	"errors"
	"testing"
)

func buildTestVP8WebP(width, height int) []byte {
	vp8 := make([]byte, 16)
	vp8[0] = 0x00 // keyframe
	vp8[3], vp8[4], vp8[5] = 0x9d, 0x01, 0x2a
	binary.LittleEndian.PutUint16(vp8[6:8], uint16(width))
	binary.LittleEndian.PutUint16(vp8[8:10], uint16(height))
	return wrapRIFFWebP("VP8 ", vp8)
}

func buildTestVP8LWebP(width, height int) []byte {
	vp8l := make([]byte, 8)
	vp8l[0] = 0x2f
	bits := uint32(width-1) | (uint32(height-1) << 14)
	binary.LittleEndian.PutUint32(vp8l[1:5], bits)
	return wrapRIFFWebP("VP8L", vp8l)
}

func buildTestVP8XWebP(width, height int, animated bool) []byte {
	vp8x := make([]byte, 10)
	if animated {
		vp8x[0] = 0x02
	}
	w := uint32(width - 1)
	h := uint32(height - 1)
	vp8x[4], vp8x[5], vp8x[6] = byte(w), byte(w>>8), byte(w>>16)
	vp8x[7], vp8x[8], vp8x[9] = byte(h), byte(h>>8), byte(h>>16)

	vp8l := make([]byte, 8)
	vp8l[0] = 0x2f
	bits := uint32(width-1) | (uint32(height-1) << 14)
	binary.LittleEndian.PutUint32(vp8l[1:5], bits)

	var body []byte
	body = append(body, []byte("WEBP")...)
	body = appendChunk(body, "VP8X", vp8x)
	body = appendChunk(body, "VP8L", vp8l)
	out := make([]byte, 8+len(body))
	copy(out[0:4], "RIFF")
	binary.LittleEndian.PutUint32(out[4:8], uint32(len(body)))
	copy(out[8:], body)
	return out
}

func wrapRIFFWebP(fourCC string, payload []byte) []byte {
	var body []byte
	body = append(body, []byte("WEBP")...)
	body = appendChunk(body, fourCC, payload)
	out := make([]byte, 8+len(body))
	copy(out[0:4], "RIFF")
	binary.LittleEndian.PutUint32(out[4:8], uint32(len(body)))
	copy(out[8:], body)
	return out
}

func appendChunk(dst []byte, fourCC string, payload []byte) []byte {
	dst = append(dst, []byte(fourCC)...)
	var size [4]byte
	binary.LittleEndian.PutUint32(size[:], uint32(len(payload)))
	dst = append(dst, size[:]...)
	dst = append(dst, payload...)
	if len(payload)%2 == 1 {
		dst = append(dst, 0)
	}
	return dst
}

func TestValidateWebPCoverAcceptsStaticVariants(t *testing.T) {
	cases := []struct {
		name    string
		data    []byte
		variant string
		w, h    int
	}{
		{"vp8 lossy", buildTestVP8WebP(640, 900), "VP8", 640, 900},
		{"vp8l lossless", buildTestVP8LWebP(480, 640), "VP8L", 480, 640},
		{"vp8x static", buildTestVP8XWebP(640, 960, false), "VP8X", 640, 960},
		{"min bounds 32x32", buildTestVP8WebP(MinCoverWidth, MinCoverHeight), "VP8", MinCoverWidth, MinCoverHeight},
		{"max bounds 1600x2400", buildTestVP8WebP(MaxCoverWidth, MaxCoverHeight), "VP8", MaxCoverWidth, MaxCoverHeight},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			info, err := ValidateWebPCover(tc.data)
			if err != nil {
				t.Fatalf("ValidateWebPCover failed: %v", err)
			}
			if info.Variant != tc.variant || info.Width != tc.w || info.Height != tc.h || info.Bytes != len(tc.data) {
				t.Fatalf("got %+v, want variant=%s %dx%d bytes=%d", info, tc.variant, tc.w, tc.h, len(tc.data))
			}
		})
	}
}

func TestValidateWebPCoverExact2MiBBoundary(t *testing.T) {
	// Pad a valid VP8X static WebP with a valid auxiliary EXIF chunk to exactly MaxCoverBytes.
	base := buildTestVP8XWebP(640, 900, false)
	exifPayloadLen := MaxCoverBytes - len(base) - 8
	if exifPayloadLen <= 0 || exifPayloadLen%2 != 0 {
		t.Fatalf("unexpected exif payload length %d", exifPayloadLen)
	}
	body := append([]byte(nil), base[8:]...)
	body = appendChunk(body, "EXIF", make([]byte, exifPayloadLen))
	exact := make([]byte, 8+len(body))
	copy(exact[0:4], "RIFF")
	binary.LittleEndian.PutUint32(exact[4:8], uint32(len(body)))
	copy(exact[8:], body)
	if len(exact) != MaxCoverBytes {
		t.Fatalf("exact buffer length = %d, want %d", len(exact), MaxCoverBytes)
	}
	info, err := ValidateWebPCover(exact)
	if err != nil {
		t.Fatalf("exact 2 MiB WebP rejected: %v", err)
	}
	if info.Bytes != MaxCoverBytes || info.Width != 640 || info.Height != 900 {
		t.Fatalf("unexpected info: %+v", info)
	}
}

func TestValidateWebPCoverRejectsInvalidAndOversizedInputs(t *testing.T) {
	oversized := make([]byte, MaxCoverBytes+1)
	copy(oversized, buildTestVP8WebP(640, 900))

	trailing := append(buildTestVP8WebP(640, 900), []byte("junk")...)

	cases := []struct {
		name    string
		data    []byte
		wantErr error
	}{
		{"empty", nil, ErrCoverInvalidFormat},
		{"oversized", oversized, ErrCoverTooLarge},
		{"png masquerading as webp", []byte("\x89PNG\r\n\x1a\n0123456789abcdef"), ErrCoverInvalidFormat},
		{"jpeg masquerading as webp", []byte("\xff\xd8\xff\xe0\x00\x10JFIF\x000123456789"), ErrCoverInvalidFormat},
		{"plain text", []byte("not a webp image at all!"), ErrCoverInvalidFormat},
		{"pdf bytes", []byte("%PDF-1.4\n1 0 obj\n<<>>\nendobj\n"), ErrCoverInvalidFormat},
		{"animated vp8x", buildTestVP8XWebP(640, 900, true), ErrCoverInvalidFormat},
		{"trailing bytes", trailing, ErrCoverInvalidFormat},
		{"too small dimensions", buildTestVP8WebP(16, 16), ErrCoverInvalidBounds},
		{"too wide dimensions", buildTestVP8WebP(2000, 900), ErrCoverInvalidBounds},
		{"too tall dimensions", buildTestVP8WebP(640, 3000), ErrCoverInvalidBounds},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ValidateWebPCover(tc.data)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("got err=%v, want %v", err, tc.wantErr)
			}
		})
	}
}
