package library

import (
	"encoding/binary"
	"errors"
	"fmt"
)

const (
	MaxCoverBytes  = 2 << 20 // 2 MiB
	MinCoverWidth  = 32
	MaxCoverWidth  = 1600
	MinCoverHeight = 32
	MaxCoverHeight = 2400
	MaxCoverPixels = 4_000_000
)

var (
	ErrCoverTooLarge      = errors.New("cover image exceeds 2 MiB limit")
	ErrCoverInvalidFormat = errors.New("cover image is not a valid static WebP")
	ErrCoverInvalidBounds = errors.New("cover image dimensions are out of allowed bounds")
)

type CoverImageInfo struct {
	Width   int
	Height  int
	Bytes   int
	Variant string
}

// ValidateWebPCover independently verifies that data is a bounded, static,
// structurally valid RFC 9649 WebP image (VP8, VP8L, or non-animated VP8X)
// without trusting file extensions or HTTP Content-Type headers.
func ValidateWebPCover(data []byte) (CoverImageInfo, error) {
	if len(data) == 0 {
		return CoverImageInfo{}, fmt.Errorf("%w: empty payload", ErrCoverInvalidFormat)
	}
	if len(data) > MaxCoverBytes {
		return CoverImageInfo{}, ErrCoverTooLarge
	}
	if len(data) < 20 {
		return CoverImageInfo{}, fmt.Errorf("%w: truncated RIFF header", ErrCoverInvalidFormat)
	}
	if string(data[0:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return CoverImageInfo{}, fmt.Errorf("%w: missing RIFF/WEBP signature", ErrCoverInvalidFormat)
	}
	riffSize := binary.LittleEndian.Uint32(data[4:8])
	if riffSize < 12 || int64(riffSize)+8 != int64(len(data)) {
		return CoverImageInfo{}, fmt.Errorf("%w: RIFF container size mismatch", ErrCoverInvalidFormat)
	}

	fourCC := string(data[12:16])
	chunkSize := int(binary.LittleEndian.Uint32(data[16:20]))
	paddedSize := chunkSize + (chunkSize & 1)
	if chunkSize <= 0 || 20+paddedSize > len(data) {
		return CoverImageInfo{}, fmt.Errorf("%w: invalid primary chunk size", ErrCoverInvalidFormat)
	}
	payload := data[20 : 20+chunkSize]

	var width, height int
	var variant string
	switch fourCC {
	case "VP8 ":
		if 20+paddedSize != len(data) {
			return CoverImageInfo{}, fmt.Errorf("%w: unexpected trailing data after VP8 chunk", ErrCoverInvalidFormat)
		}
		var err error
		width, height, err = parseVP8LossyDimensions(payload)
		if err != nil {
			return CoverImageInfo{}, err
		}
		variant = "VP8"
	case "VP8L":
		if 20+paddedSize != len(data) {
			return CoverImageInfo{}, fmt.Errorf("%w: unexpected trailing data after VP8L chunk", ErrCoverInvalidFormat)
		}
		var err error
		width, height, err = parseVP8LosslessDimensions(payload)
		if err != nil {
			return CoverImageInfo{}, err
		}
		variant = "VP8L"
	case "VP8X":
		var err error
		width, height, err = validateVP8XContainer(data, payload, 20+paddedSize)
		if err != nil {
			return CoverImageInfo{}, err
		}
		variant = "VP8X"
	default:
		return CoverImageInfo{}, fmt.Errorf("%w: unsupported WebP chunk %q", ErrCoverInvalidFormat, fourCC)
	}

	if width < MinCoverWidth || width > MaxCoverWidth || height < MinCoverHeight || height > MaxCoverHeight || int64(width)*int64(height) > MaxCoverPixels {
		return CoverImageInfo{}, fmt.Errorf("%w: %dx%d", ErrCoverInvalidBounds, width, height)
	}
	return CoverImageInfo{
		Width:   width,
		Height:  height,
		Bytes:   len(data),
		Variant: variant,
	}, nil
}

func parseVP8LossyDimensions(payload []byte) (int, int, error) {
	if len(payload) < 10 {
		return 0, 0, fmt.Errorf("%w: truncated VP8 frame header", ErrCoverInvalidFormat)
	}
	// Bit 0 of frame tag is 0 for keyframe.
	if payload[0]&0x01 != 0 {
		return 0, 0, fmt.Errorf("%w: VP8 frame is not a keyframe", ErrCoverInvalidFormat)
	}
	if payload[3] != 0x9d || payload[4] != 0x01 || payload[5] != 0x2a {
		return 0, 0, fmt.Errorf("%w: invalid VP8 start code", ErrCoverInvalidFormat)
	}
	width := int(binary.LittleEndian.Uint16(payload[6:8]) & 0x3fff)
	height := int(binary.LittleEndian.Uint16(payload[8:10]) & 0x3fff)
	if width <= 0 || height <= 0 {
		return 0, 0, fmt.Errorf("%w: zero VP8 dimensions", ErrCoverInvalidFormat)
	}
	return width, height, nil
}

func parseVP8LosslessDimensions(payload []byte) (int, int, error) {
	if len(payload) < 5 {
		return 0, 0, fmt.Errorf("%w: truncated VP8L header", ErrCoverInvalidFormat)
	}
	if payload[0] != 0x2f {
		return 0, 0, fmt.Errorf("%w: invalid VP8L signature", ErrCoverInvalidFormat)
	}
	bits := binary.LittleEndian.Uint32(payload[1:5])
	width := int(bits&0x3fff) + 1
	height := int((bits>>14)&0x3fff) + 1
	return width, height, nil
}

func validateVP8XContainer(data, vp8xPayload []byte, nextOffset int) (int, int, error) {
	if len(vp8xPayload) != 10 {
		return 0, 0, fmt.Errorf("%w: invalid VP8X chunk size", ErrCoverInvalidFormat)
	}
	flags := vp8xPayload[0]
	// Reject animation flag (bit 1) and reserved bits (bits 0, 6, 7).
	if flags&0x02 != 0 {
		return 0, 0, fmt.Errorf("%w: animated WebP is not allowed", ErrCoverInvalidFormat)
	}
	if flags&0xc1 != 0 || vp8xPayload[1] != 0 || vp8xPayload[2] != 0 || vp8xPayload[3] != 0 {
		return 0, 0, fmt.Errorf("%w: invalid VP8X header flags", ErrCoverInvalidFormat)
	}
	canvasWidth := int(uint32(vp8xPayload[4])|uint32(vp8xPayload[5])<<8|uint32(vp8xPayload[6])<<16) + 1
	canvasHeight := int(uint32(vp8xPayload[7])|uint32(vp8xPayload[8])<<8|uint32(vp8xPayload[9])<<16) + 1

	offset := nextOffset
	imageChunks := 0
	for offset < len(data) {
		if offset+8 > len(data) {
			return 0, 0, fmt.Errorf("%w: truncated extended WebP chunk header", ErrCoverInvalidFormat)
		}
		chunkID := string(data[offset : offset+4])
		size := int(binary.LittleEndian.Uint32(data[offset+4 : offset+8]))
		padded := size + (size & 1)
		if size < 0 || offset+8+padded > len(data) {
			return 0, 0, fmt.Errorf("%w: truncated chunk %q", ErrCoverInvalidFormat, chunkID)
		}
		chunkPayload := data[offset+8 : offset+8+size]
		switch chunkID {
		case "VP8 ":
			w, h, err := parseVP8LossyDimensions(chunkPayload)
			if err != nil {
				return 0, 0, err
			}
			if w != canvasWidth || h != canvasHeight {
				return 0, 0, fmt.Errorf("%w: VP8X canvas/bitstream dimension mismatch", ErrCoverInvalidFormat)
			}
			imageChunks++
		case "VP8L":
			w, h, err := parseVP8LosslessDimensions(chunkPayload)
			if err != nil {
				return 0, 0, err
			}
			if w != canvasWidth || h != canvasHeight {
				return 0, 0, fmt.Errorf("%w: VP8X canvas/bitstream dimension mismatch", ErrCoverInvalidFormat)
			}
			imageChunks++
		case "ALPH", "ICCP", "EXIF", "XMP ":
			// Allowed static image auxiliary chunks per RFC 9649.
		case "ANIM", "ANMF":
			return 0, 0, fmt.Errorf("%w: animated WebP is not allowed", ErrCoverInvalidFormat)
		default:
			return 0, 0, fmt.Errorf("%w: unexpected WebP chunk %q", ErrCoverInvalidFormat, chunkID)
		}
		offset += 8 + padded
	}
	if imageChunks != 1 {
		return 0, 0, fmt.Errorf("%w: extended WebP must contain exactly one image chunk", ErrCoverInvalidFormat)
	}
	return canvasWidth, canvasHeight, nil
}
