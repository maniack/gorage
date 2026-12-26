package media

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
	"time"
)

// solid returns a w×h image: left half red, right half blue.
func halves(w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.RGBA{255, 0, 0, 255}
			if x >= w/2 {
				c = color.RGBA{0, 0, 255, 255}
			}
			img.Set(x, y, c)
		}
	}
	return img
}

func encodeJPEG(t testing.TB, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// exifSegment builds an APP1 Exif segment with IFD0 entries (tag, type,
// count, value) and extra payload bytes appended after the IFD.
func exifSegment(order binary.ByteOrder, entries [][4]uint32, extra []byte) []byte {
	var tiff bytes.Buffer
	if order == binary.LittleEndian {
		tiff.WriteString("II")
	} else {
		tiff.WriteString("MM")
	}
	_ = binary.Write(&tiff, order, uint16(42))
	_ = binary.Write(&tiff, order, uint32(8))
	_ = binary.Write(&tiff, order, uint16(len(entries)))
	for _, e := range entries {
		_ = binary.Write(&tiff, order, uint16(e[0]))
		_ = binary.Write(&tiff, order, uint16(e[1]))
		_ = binary.Write(&tiff, order, e[2])
		if e[1] == 3 { // SHORT: left-aligned in the 4-byte value field
			_ = binary.Write(&tiff, order, uint16(e[3]))
			_ = binary.Write(&tiff, order, uint16(0))
		} else {
			_ = binary.Write(&tiff, order, e[3])
		}
	}
	_ = binary.Write(&tiff, order, uint32(0)) // no next IFD
	tiff.Write(extra)
	payload := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	seg := []byte{0xFF, 0xE1, 0, 0}
	binary.BigEndian.PutUint16(seg[2:], uint16(len(payload)+2))
	return append(seg, payload...)
}

// withSegment inserts a segment right after the JPEG SOI marker.
func withSegment(jpg, seg []byte) []byte {
	out := append([]byte{}, jpg[:2]...)
	out = append(out, seg...)
	return append(out, jpg[2:]...)
}

func orientationSeg(order binary.ByteOrder, o uint32) []byte {
	return exifSegment(order, [][4]uint32{{0x010F, 2, 4, 0}, {0x0112, 3, 1, o}}, nil)
}

func TestOrientationReader(t *testing.T) {
	base := encodeJPEG(t, halves(8, 4))
	for _, tc := range []struct {
		name string
		data []byte
		want int
	}{
		{"no exif", base, 1},
		{"little endian 6", withSegment(base, orientationSeg(binary.LittleEndian, 6)), 6},
		{"big endian 8", withSegment(base, orientationSeg(binary.BigEndian, 8)), 8},
		{"out of range value", withSegment(base, orientationSeg(binary.BigEndian, 9)), 1},
		{"wrong type", withSegment(base, exifSegment(binary.BigEndian, [][4]uint32{{0x0112, 4, 1, 6}}, nil)), 1},
		{"truncated segment", withSegment(base, orientationSeg(binary.LittleEndian, 6))[:20], 1},
		{"not a jpeg", []byte("GIF89a......"), 1},
		{"empty", nil, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Orientation(tc.data); got != tc.want {
				t.Fatalf("Orientation = %d, want %d", got, tc.want)
			}
		})
	}
}

func FuzzReadExif(f *testing.F) {
	base := encodeJPEG(f, halves(8, 4))
	f.Add(base)
	f.Add(withSegment(base, orientationSeg(binary.LittleEndian, 6)))
	f.Add(withSegment(base, orientationSeg(binary.BigEndian, 3)))
	f.Add(withSegment(base, exifSegment(binary.BigEndian, [][4]uint32{{tagMake, typeASCII, 200, 30}, {tagExifIFD, typeLong, 1, 8}}, []byte("Canon\x00"))))
	f.Fuzz(func(t *testing.T, data []byte) {
		e := ReadExif(data)
		if e.Orientation < 1 || e.Orientation > 8 || len(e.Camera) > maxASCII {
			t.Fatalf("out of range: %+v", e)
		}
	})
}

func TestReadExifCameraAndDate(t *testing.T) {
	order := binary.LittleEndian
	// IFD0: Make, Model, Orientation, ExifIFD pointer; then the strings and the Exif IFD.
	// Layout: header 8 + count 2 + 4 entries*12 + next 4 = 62.
	const strOff = 62
	makeStr, modelStr := "Apple\x00", "Apple iPhone 15 Pro\x00"
	exifIFD := uint32(strOff + len(makeStr) + len(modelStr))
	var extra bytes.Buffer
	extra.WriteString(makeStr + modelStr)
	_ = binary.Write(&extra, order, uint16(1))
	_ = binary.Write(&extra, order, uint16(tagDateTimeOriginal))
	_ = binary.Write(&extra, order, uint16(typeASCII))
	_ = binary.Write(&extra, order, uint32(20))
	_ = binary.Write(&extra, order, exifIFD+18)
	_ = binary.Write(&extra, order, uint32(0))
	extra.WriteString("2026:07:14 18:30:05\x00")
	seg := exifSegment(order, [][4]uint32{
		{tagMake, typeASCII, uint32(len(makeStr)), strOff},
		{tagModel, typeASCII, uint32(len(modelStr)), uint32(strOff + len(makeStr))},
		{tagOrientation, typeShort, 1, 3},
		{tagExifIFD, typeLong, 1, exifIFD},
	}, extra.Bytes())
	got := ReadExif(withSegment(encodeJPEG(t, halves(8, 8)), seg))
	want := Exif{Present: true, Orientation: 3, Camera: "Apple iPhone 15 Pro", TakenAt: time.Date(2026, 7, 14, 18, 30, 5, 0, time.UTC)}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if e := ReadExif(encodeJPEG(t, halves(8, 8))); e.Present || e.Camera != "" || !e.TakenAt.IsZero() {
		t.Errorf("no EXIF: %+v", e)
	}
}

func TestDHashFindsTheSamePhoto(t *testing.T) {
	gradient := image.NewRGBA(image.Rect(0, 0, 300, 200))
	for y := range 200 {
		for x := range 300 {
			gradient.Set(x, y, color.RGBA{uint8(x * 255 / 300), uint8(y * 255 / 200), uint8((x + y) % 256), 255})
		}
	}
	a, err := Process(bytes.NewReader(encodeJPEG(t, gradient)))
	if err != nil {
		t.Fatal(err)
	}
	// The same picture re-uploaded smaller and re-compressed.
	b, err := Process(bytes.NewReader(encodeJPEG(t, fit(gradient, 150))))
	if err != nil {
		t.Fatal(err)
	}
	other, err := Process(bytes.NewReader(encodeJPEG(t, halves(300, 200))))
	if err != nil {
		t.Fatal(err)
	}
	if d := HashDistance(a.Hash, b.Hash); d > 6 {
		t.Errorf("same photo differs by %d bits", d)
	}
	if d := HashDistance(a.Hash, other.Hash); d < 16 {
		t.Errorf("different photos differ by only %d bits", d)
	}
}

func TestProcessStripsMetadata(t *testing.T) {
	gps := exifSegment(binary.LittleEndian,
		[][4]uint32{{0x0112, 3, 1, 1}, {0x8825, 4, 1, 26}}, // GPS IFD pointer
		[]byte("GPS 55.7558N 37.6173E SECRET-LOCATION"))
	in := withSegment(encodeJPEG(t, halves(64, 48)), gps)
	if !bytes.Contains(in, []byte("SECRET-LOCATION")) {
		t.Fatal("test input has no marker")
	}
	p, err := Process(bytes.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	for name, out := range map[string][]byte{"full": p.Full, "thumb": p.Thumb} {
		if bytes.Contains(out, []byte("Exif")) || bytes.Contains(out, []byte("SECRET-LOCATION")) {
			t.Errorf("%s still carries metadata", name)
		}
		if _, err := jpeg.Decode(bytes.NewReader(out)); err != nil {
			t.Errorf("%s is not a valid JPEG: %v", name, err)
		}
	}
}

func TestProcessAppliesOrientation6(t *testing.T) {
	// A landscape image whose EXIF says "rotate 90° clockwise to display".
	in := withSegment(encodeJPEG(t, halves(80, 40)), orientationSeg(binary.BigEndian, 6))
	p, err := Process(bytes.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if p.Width != 40 || p.Height != 80 {
		t.Fatalf("size %dx%d, want 40x80 (portrait)", p.Width, p.Height)
	}
	img, err := jpeg.Decode(bytes.NewReader(p.Full))
	if err != nil {
		t.Fatal(err)
	}
	// Rotating clockwise moves the left (red) half to the top.
	isRed := func(c color.Color) bool { r, g, b, _ := c.RGBA(); return r > 0xC000 && g < 0x4000 && b < 0x4000 }
	isBlue := func(c color.Color) bool { r, g, b, _ := c.RGBA(); return b > 0xC000 && r < 0x4000 && g < 0x4000 }
	if !isRed(img.At(20, 10)) || !isBlue(img.At(20, 70)) {
		t.Errorf("top %v bottom %v, want red on top and blue below", img.At(20, 10), img.At(20, 70))
	}
}

func TestProcessSizes(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		w, h                     int
		fullW, fullH, thumbLongs int
	}{
		{"large landscape", 3000, 2000, 1600, 1066, 400},
		{"small is not upscaled", 300, 200, 300, 200, 300},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := Process(bytes.NewReader(encodeJPEG(t, halves(tc.w, tc.h))))
			if err != nil {
				t.Fatal(err)
			}
			if p.Width != tc.fullW || p.Height != tc.fullH {
				t.Errorf("full %dx%d, want %dx%d", p.Width, p.Height, tc.fullW, tc.fullH)
			}
			cfg, err := jpeg.DecodeConfig(bytes.NewReader(p.Thumb))
			if err != nil {
				t.Fatal(err)
			}
			if max(cfg.Width, cfg.Height) != tc.thumbLongs {
				t.Errorf("thumb %dx%d", cfg.Width, cfg.Height)
			}
		})
	}
}

func TestProcessPNGWithTransparency(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 10, 10)) // fully transparent
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	p, err := Process(&buf)
	if err != nil {
		t.Fatal(err)
	}
	out, err := jpeg.Decode(bytes.NewReader(p.Full))
	if err != nil {
		t.Fatal(err)
	}
	if r, _, _, _ := out.At(5, 5).RGBA(); r < 0xF000 {
		t.Errorf("transparent pixels became %v, want white", out.At(5, 5))
	}
}

// pngHeaderOnly claims w×h pixels but carries no image data: decoding it
// fully would fail (or, with data, allocate w*h*4 bytes).
func pngHeaderOnly(w, h uint32) []byte {
	chunk := func(typ string, data []byte) []byte {
		var b bytes.Buffer
		_ = binary.Write(&b, binary.BigEndian, uint32(len(data)))
		b.WriteString(typ)
		b.Write(data)
		_ = binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(append([]byte(typ), data...)))
		return b.Bytes()
	}
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], w)
	binary.BigEndian.PutUint32(ihdr[4:], h)
	ihdr[8], ihdr[9] = 8, 6 // 8-bit RGBA
	out := []byte("\x89PNG\r\n\x1a\n")
	out = append(out, chunk("IHDR", ihdr)...)
	return append(out, chunk("IEND", nil)...)
}

func TestProcessRejects(t *testing.T) {
	for _, tc := range []struct {
		name string
		data []byte
		want error
	}{
		{"pixel bomb is rejected from the header", pngHeaderOnly(15000, 15000), ErrTooManyPixels},
		{"absurd side", pngHeaderOnly(30000, 10), ErrTooManyPixels},
		{"too large", append(encodeJPEG(t, halves(8, 8)), make([]byte, MaxUploadBytes)...), ErrTooLarge},
		{"gif", []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;"), ErrUnsupported},
		{"text", []byte(strings.Repeat("hello ", 100)), ErrUnsupported},
		{"svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`), ErrUnsupported},
		{"truncated jpeg", encodeJPEG(t, halves(64, 64))[:200], ErrCorrupt},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Process(bytes.NewReader(tc.data))
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}
