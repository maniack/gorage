// Package media turns uploaded photos into safe, predictable JPEGs and
// stores them (DESIGN §10.4).
package media

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png" // registers the PNG decoder
	"io"
	"net/http"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // registers the WebP decoder
)

const (
	// MaxUploadBytes is the largest accepted upload.
	MaxUploadBytes = 10 << 20
	// MaxPixels bounds the decoded image (≈ 50 MP; a 10 MiB file can claim far
	// more and decode into gigabytes).
	MaxPixels = 50_000_000
	// MaxSide rejects absurd aspect ratios that pass the pixel budget.
	MaxSide = 20_000

	ThumbSize = 400  // longest side of the feed thumbnail
	FullSize  = 1600 // longest side of the full photo
	quality   = 82
)

var (
	ErrTooLarge      = errors.New("image is larger than 10 MiB")
	ErrTooManyPixels = errors.New("image dimensions are too large")
	ErrUnsupported   = errors.New("unsupported image type: use JPEG, PNG or WebP")
	ErrCorrupt       = errors.New("image cannot be decoded")
)

// Photo is a processed upload: two re-encoded JPEGs without metadata, plus
// what moderation keeps about the original (never its location).
type Photo struct {
	Thumb, Full   []byte
	Width, Height int // of Full, after orientation
	Hash          int64
	Exif          Exif
}

// Process reads an upload and returns the re-encoded sizes. The pixel budget
// is checked from the image header before the image is decoded.
func Process(r io.Reader) (Photo, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxUploadBytes+1))
	if err != nil {
		return Photo{}, fmt.Errorf("read upload: %w", err)
	}
	if len(data) > MaxUploadBytes {
		return Photo{}, ErrTooLarge
	}
	kind := http.DetectContentType(data)
	switch kind {
	case "image/jpeg", "image/png", "image/webp":
	default:
		return Photo{}, ErrUnsupported
	}

	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return Photo{}, ErrCorrupt
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > MaxSide || cfg.Height > MaxSide ||
		int64(cfg.Width)*int64(cfg.Height) > MaxPixels {
		return Photo{}, ErrTooManyPixels
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return Photo{}, ErrCorrupt
	}

	meta := Exif{Orientation: 1}
	if kind == "image/jpeg" {
		meta = ReadExif(data)
	}
	// Scale first, then orient the small image: "longest side ≤ N" does not
	// depend on rotation, and rotating 1600 px is far cheaper than 50 MP.
	full := orient(fit(src, FullSize), meta.Orientation)
	thumb := fit(full, ThumbSize)

	out := Photo{Hash: DHash(full), Exif: meta}
	if out.Full, err = encode(full); err != nil {
		return Photo{}, err
	}
	if out.Thumb, err = encode(thumb); err != nil {
		return Photo{}, err
	}
	out.Width, out.Height = full.Bounds().Dx(), full.Bounds().Dy()
	return out, nil
}

// fit scales img down so its longest side is at most size (never up) onto
// an opaque white canvas, which also flattens PNG transparency for JPEG.
func fit(img image.Image, size int) *image.RGBA {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if longest := max(w, h); longest > size {
		w, h = max(1, w*size/longest), max(1, h*size/longest)
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Over, nil)
	return dst
}

// orient applies an EXIF orientation so the image displays upright.
func orient(src *image.RGBA, o int) *image.RGBA {
	if o < 2 || o > 8 {
		return src
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	dw, dh := w, h
	if o >= 5 {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := range h {
		for x := range w {
			var dx, dy int
			switch o {
			case 2: // mirror horizontally
				dx, dy = w-1-x, y
			case 3: // rotate 180
				dx, dy = w-1-x, h-1-y
			case 4: // mirror vertically
				dx, dy = x, h-1-y
			case 5: // transpose
				dx, dy = y, x
			case 6: // rotate 90° clockwise
				dx, dy = h-1-y, x
			case 7: // transverse
				dx, dy = h-1-y, w-1-x
			case 8: // rotate 90° counter-clockwise
				dx, dy = y, w-1-x
			}
			si, di := src.PixOffset(x, y), dst.PixOffset(dx, dy)
			copy(dst.Pix[di:di+4], src.Pix[si:si+4])
		}
	}
	return dst
}

// encode writes a baseline JPEG; image/jpeg writes no EXIF or other metadata.
func encode(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		return nil, fmt.Errorf("encode jpeg: %w", err)
	}
	return buf.Bytes(), nil
}
