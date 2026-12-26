package devmode

import (
	"bytes"
	"fmt"
	"hash/fnv"
	"image"
	"image/color"
	"image/jpeg"
	"strings"

	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

var placeholderFace = func() font.Face {
	f, err := opentype.Parse(gobold.TTF)
	if err != nil {
		panic(err)
	}
	face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: 72, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		panic(err)
	}
	return face
}()

// placeholderColors are soft backgrounds; the title picks one.
var placeholderColors = []color.RGBA{
	{0xE0, 0x7A, 0x2F, 0xFF}, {0x3F, 0x7C, 0xAC, 0xFF}, {0x5B, 0x8E, 0x55, 0xFF},
	{0x9C, 0x5B, 0xA8, 0xFF}, {0xC0, 0x4E, 0x5E, 0xFF}, {0x2E, 0x8C, 0x8C, 0xFF},
}

// Placeholder draws a 1200×900 JPEG with the title on a coloured canvas, so
// the dev seed needs no network downloads. variant shifts the colour for a
// listing's second photo.
func Placeholder(title string, variant int) ([]byte, error) {
	const w, h = 1200, 900
	sum := fnv.New32a()
	_, _ = sum.Write([]byte(title))
	bg := placeholderColors[(int(sum.Sum32())+variant)%len(placeholderColors)]
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), image.NewUniform(bg), image.Point{}, draw.Src)

	d := &font.Drawer{Dst: img, Src: image.NewUniform(color.White), Face: placeholderFace}
	lines := wrap(d, title, w-160)
	lineHeight := 90
	y := (h-len(lines)*lineHeight)/2 + 60
	for _, line := range lines {
		d.Dot = fixed.P((w-d.MeasureString(line).Round())/2, y)
		d.DrawString(line)
		y += lineHeight
	}
	if variant > 0 {
		d.Dot = fixed.P(60, h-60)
		d.DrawString(fmt.Sprintf("#%d", variant+1))
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		return nil, fmt.Errorf("encode placeholder: %w", err)
	}
	return buf.Bytes(), nil
}

// wrap breaks text into lines no wider than width pixels (at most 4 lines).
func wrap(d *font.Drawer, text string, width int) []string {
	var lines []string
	line := ""
	for _, word := range strings.Fields(text) {
		next := strings.TrimSpace(line + " " + word)
		if line != "" && d.MeasureString(next).Round() > width {
			lines = append(lines, line)
			line = word
			continue
		}
		line = next
	}
	if line != "" {
		lines = append(lines, line)
	}
	if len(lines) > 4 {
		lines = append(lines[:3], "…")
	}
	return lines
}
