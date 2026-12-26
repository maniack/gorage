package media

import (
	"image"
	"math/bits"

	"golang.org/x/image/draw"
)

// DHash is a 64-bit difference hash: the image is shrunk to 9×8 grey pixels
// and each bit says whether a pixel is brighter than its right neighbour.
// Re-encoding, resizing and mild edits change only a few bits, so equal or
// near-equal hashes reveal the same photo posted again (a common scam:
// pictures taken from someone else's listing or the internet).
func DHash(img image.Image) int64 {
	small := image.NewGray(image.Rect(0, 0, 9, 8))
	draw.ApproxBiLinear.Scale(small, small.Bounds(), img, img.Bounds(), draw.Src, nil)
	var h uint64
	for y := range 8 {
		for x := range 8 {
			h <<= 1
			if small.GrayAt(x, y).Y > small.GrayAt(x+1, y).Y {
				h |= 1
			}
		}
	}
	return int64(h) //nolint:gosec // stored as a bigint; only the bit pattern matters
}

// HashDistance is the number of differing bits; ≤ 10 means "probably the
// same picture".
func HashDistance(a, b int64) int {
	return bits.OnesCount64(uint64(a ^ b)) //nolint:gosec // bit pattern
}
