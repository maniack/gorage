package media

import (
	"encoding/binary"
	"strings"
	"time"
)

// Exif is the little we keep from a photo's EXIF block. GPS coordinates are
// deliberately never read: they usually point at the seller's home.
type Exif struct {
	Present     bool      // the file had an EXIF block at all
	Orientation int       // 1–8; 1 when absent or invalid
	Camera      string    // "Make Model", trimmed, printable ASCII, ≤ 64 chars
	TakenAt     time.Time // DateTimeOriginal (camera local time, zone unknown); zero if absent
}

// EXIF/TIFF tags read by ReadExif.
const (
	tagMake             = 0x010F
	tagModel            = 0x0110
	tagOrientation      = 0x0112
	tagExifIFD          = 0x8769
	tagDateTimeOriginal = 0x9003

	typeASCII = 2
	typeShort = 3
	typeLong  = 4

	maxIFDEntries = 512 // real IFD0s have a few dozen; bounds the walk
	maxASCII      = 64
)

// ReadExif extracts orientation, camera and capture time from a JPEG's APP1
// "Exif" segment. Every offset is checked against the buffer; on anything
// unexpected the field is left empty. A full EXIF library would mean parsing
// far more untrusted structure (maker notes, thumbnails, GPS) than we need.
func ReadExif(jpeg []byte) Exif {
	out := Exif{Orientation: 1}
	tiff := exifPayload(jpeg)
	if tiff == nil {
		return out
	}
	out.Present = true
	t, ok := newTIFF(tiff)
	if !ok {
		return out
	}
	var maker, model string
	t.walk(t.ifd0, func(tag, typ uint16, count uint32, value []byte) {
		switch tag {
		case tagOrientation:
			if typ == typeShort && count == 1 {
				if o := int(t.bo.Uint16(value)); o >= 1 && o <= 8 {
					out.Orientation = o
				}
			}
		case tagMake:
			maker = t.ascii(typ, count, value)
		case tagModel:
			model = t.ascii(typ, count, value)
		case tagExifIFD:
			if typ == typeLong && count == 1 {
				t.walk(int64(t.bo.Uint32(value)), func(tag, typ uint16, count uint32, value []byte) {
					if tag == tagDateTimeOriginal {
						if ts, err := time.Parse("2006:01:02 15:04:05", t.ascii(typ, count, value)); err == nil {
							out.TakenAt = ts
						}
					}
				})
			}
		}
	})
	// Models often repeat the maker ("Apple" + "Apple iPhone 15 Pro").
	camera := strings.Join(strings.Fields(maker+" "+strings.TrimPrefix(model, maker)), " ")
	if len(camera) > maxASCII {
		camera = camera[:maxASCII]
	}
	out.Camera = strings.TrimSpace(camera)
	return out
}

// Orientation is ReadExif(jpeg).Orientation.
func Orientation(jpeg []byte) int { return ReadExif(jpeg).Orientation }

// exifPayload returns the TIFF structure inside the first APP1 "Exif"
// segment, or nil.
func exifPayload(jpeg []byte) []byte {
	if len(jpeg) < 4 || jpeg[0] != 0xFF || jpeg[1] != 0xD8 {
		return nil
	}
	i := 2
	for i+4 <= len(jpeg) {
		if jpeg[i] != 0xFF {
			return nil
		}
		marker := jpeg[i+1]
		switch {
		case marker == 0xFF: // fill byte
			i++
			continue
		case marker == 0xD8 || marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7):
			i += 2 // markers without a length
			continue
		case marker == 0xDA || marker == 0xD9: // start of scan / end of image: no metadata after this
			return nil
		}
		size := int(binary.BigEndian.Uint16(jpeg[i+2:]))
		if size < 2 || i+2+size > len(jpeg) {
			return nil
		}
		seg := jpeg[i+4 : i+2+size]
		if marker == 0xE1 && len(seg) >= 6 && string(seg[:6]) == "Exif\x00\x00" {
			return seg[6:]
		}
		i += 2 + size
	}
	return nil
}

type tiff struct {
	b    []byte
	bo   binary.ByteOrder
	ifd0 int64
}

func newTIFF(b []byte) (tiff, bool) {
	if len(b) < 8 {
		return tiff{}, false
	}
	t := tiff{b: b}
	switch string(b[:2]) {
	case "II":
		t.bo = binary.LittleEndian
	case "MM":
		t.bo = binary.BigEndian
	default:
		return tiff{}, false
	}
	if t.bo.Uint16(b[2:]) != 42 {
		return tiff{}, false
	}
	t.ifd0 = int64(t.bo.Uint32(b[4:]))
	return t, true
}

// walk calls fn for each entry of the IFD at offset; value is the 4-byte
// value field.
func (t tiff) walk(offset int64, fn func(tag, typ uint16, count uint32, value []byte)) {
	if offset < 8 || offset+2 > int64(len(t.b)) {
		return
	}
	n := min(int64(t.bo.Uint16(t.b[offset:])), maxIFDEntries)
	for e := range n {
		off := offset + 2 + e*12
		if off+12 > int64(len(t.b)) {
			return
		}
		fn(t.bo.Uint16(t.b[off:]), t.bo.Uint16(t.b[off+2:]), t.bo.Uint32(t.b[off+4:]), t.b[off+8:off+12])
	}
}

// ascii reads an ASCII value (inline if ≤ 4 bytes, else at an offset),
// keeping printable characters only.
func (t tiff) ascii(typ uint16, count uint32, value []byte) string {
	if typ != typeASCII || count == 0 {
		return ""
	}
	var raw []byte
	if count <= 4 {
		raw = value[:count]
	} else {
		start := int64(t.bo.Uint32(value))
		end := start + int64(min(count, maxASCII*2))
		if start < 0 || end > int64(len(t.b)) {
			return ""
		}
		raw = t.b[start:end]
	}
	var sb strings.Builder
	for _, c := range raw {
		if c == 0 {
			break
		}
		if c >= 0x20 && c < 0x7F {
			sb.WriteByte(c)
		}
	}
	s := strings.TrimSpace(sb.String())
	if len(s) > maxASCII {
		s = s[:maxASCII]
	}
	return s
}
