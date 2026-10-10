package capsule

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/png"
	"math"
)

// IconSizes are the sizes written into each .ico file. Windows picks the
// one that matches the tray's DPI scale (16px at 100%, 20 at 125%, 24 at 150%,
// 32 at 200%) and uses the larger ones in settings and file views.
var IconSizes = []int{16, 20, 24, 32, 40, 48, 64, 256}

// pixelSpec is a hand-tuned, pixel-aligned layout for small icon sizes,
// where anti-aliased fractional edges would look blurry.
type pixelSpec struct {
	pillX, pillY, pillW, pillH int
	bars, barW, gap            int
}

var pixelSpecs = map[int]pixelSpec{
	16: {1, 4, 14, 8, 3, 2, 1},
	20: {1, 5, 18, 10, 3, 2, 2},
	24: {1, 6, 22, 12, 5, 2, 1},
	32: {2, 7, 28, 18, 5, 2, 2},
	40: {2, 9, 36, 22, 5, 4, 2},
	48: {3, 11, 42, 26, 5, 4, 3},
}

// Static bar shapes for the tray: a frozen "mid-sentence" moment.
var (
	recShape5 = []float64{0.42, 0.66, 0.84, 0.6, 0.38}
	recShape3 = []float64{0.5, 0.84, 0.6}
)

// IconImage renders one tray icon at the given square size.
func IconImage(size int, recording bool) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	from, to := gradientColors(recording)

	spec, ok := pixelSpecs[size]
	if !ok {
		drawSmoothIcon(img, size, recording)
		return img
	}

	px, py, pw, ph := float64(spec.pillX), float64(spec.pillY), float64(spec.pillW), float64(spec.pillH)
	fillRoundRect(img, newLinearGradient(img.Bounds(), px, py, px+pw, py+ph, from, to), px, py, pw, ph, ph/2)

	shape := recShape5
	if spec.bars == 3 {
		shape = recShape3
	}
	group := spec.bars*spec.barW + (spec.bars-1)*spec.gap
	left := spec.pillX + (spec.pillW-group)/2
	for i := 0; i < spec.bars; i++ {
		frac := 0.25
		if recording {
			frac = shape[i]
		}
		bh := snapParity(frac*float64(spec.pillH), spec.pillH)
		bx := float64(left + i*(spec.barW+spec.gap))
		by := float64(spec.pillY + (spec.pillH-bh)/2)
		radius := 0.0
		if spec.barW > 2 {
			radius = float64(spec.barW) / 2
		}
		fillRoundRect(img, barWhite, bx, by, float64(spec.barW), float64(bh), radius)
	}
	return img
}

// drawSmoothIcon uses the proportions of the design mock-up for large sizes.
func drawSmoothIcon(img *image.RGBA, size int, recording bool) {
	s := float64(size)
	x, y, w, h := s*0.06, s*0.22, s*0.88, s*0.56
	from, to := gradientColors(recording)
	fillRoundRect(img, newLinearGradient(img.Bounds(), x, y, x+w, y+h, from, to), x, y, w, h, h/2)
	bw, step := h*barWidthFrac, h*barStepFrac
	for i := 0; i < BarCount; i++ {
		frac := barBaseFrac
		if recording {
			frac = recShape5[i]
		}
		bh := h * frac
		bx := s/2 + float64(i-BarCount/2)*step - bw/2
		fillRoundRect(img, barWhite, bx, y+h/2-bh/2, bw, bh, bw/2)
	}
}

// snapParity rounds v to an integer with the same parity as ref, so a bar
// stays exactly centered inside a pill of height ref. Minimum 2 pixels.
func snapParity(v float64, ref int) int {
	n := int(math.Round(v))
	if (ref-n)%2 != 0 {
		n++
	}
	if n < 2 {
		n = 2
	}
	if n > ref-2 {
		n = ref - 2
	}
	return n
}

// EncodeICO packs square RGBA images into a Windows .ico file. Sizes below
// 256 use the classic 32-bit DIB format for compatibility with LoadImage;
// 256 is stored as PNG, as Windows expects.
func EncodeICO(images []*image.RGBA) ([]byte, error) {
	type entry struct {
		size int
		data []byte
	}
	entries := make([]entry, 0, len(images))
	for _, img := range images {
		b := img.Bounds()
		if b.Dx() != b.Dy() || b.Dx() > 256 {
			return nil, fmt.Errorf("icon image must be square and at most 256px, got %dx%d", b.Dx(), b.Dy())
		}
		var data []byte
		if b.Dx() == 256 {
			var buf bytes.Buffer
			if err := png.Encode(&buf, img); err != nil {
				return nil, err
			}
			data = buf.Bytes()
		} else {
			data = encodeDIB(img)
		}
		entries = append(entries, entry{b.Dx(), data})
	}

	var out bytes.Buffer
	le := binary.LittleEndian
	binary.Write(&out, le, [3]uint16{0, 1, uint16(len(entries))})
	offset := 6 + 16*len(entries)
	for _, e := range entries {
		dim := uint8(e.size)
		if e.size == 256 {
			dim = 0
		}
		out.Write([]byte{dim, dim, 0, 0})
		binary.Write(&out, le, uint16(1))  // planes
		binary.Write(&out, le, uint16(32)) // bits per pixel
		binary.Write(&out, le, uint32(len(e.data)))
		binary.Write(&out, le, uint32(offset))
		offset += len(e.data)
	}
	for _, e := range entries {
		out.Write(e.data)
	}
	return out.Bytes(), nil
}

// encodeDIB writes a BITMAPINFOHEADER, bottom-up straight-alpha BGRA pixels,
// and an all-zero AND mask (alpha carries the transparency).
func encodeDIB(img *image.RGBA) []byte {
	n := img.Bounds().Dx()
	maskStride := ((n + 31) / 32) * 4
	var out bytes.Buffer
	le := binary.LittleEndian
	binary.Write(&out, le, uint32(40))
	binary.Write(&out, le, int32(n))
	binary.Write(&out, le, int32(n*2)) // XOR + AND masks
	binary.Write(&out, le, uint16(1))
	binary.Write(&out, le, uint16(32))
	binary.Write(&out, le, [6]uint32{0, uint32(n * n * 4), 0, 0, 0, 0})
	for y := n - 1; y >= 0; y-- {
		for x := 0; x < n; x++ {
			i := img.PixOffset(x, y)
			r, g, b, a := img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3]
			if a != 0 && a != 0xff { // image.RGBA is premultiplied; ICO wants straight alpha
				r = uint8(math.Min(255, math.Round(float64(r)*255/float64(a))))
				g = uint8(math.Min(255, math.Round(float64(g)*255/float64(a))))
				b = uint8(math.Min(255, math.Round(float64(b)*255/float64(a))))
			}
			out.Write([]byte{b, g, r, a})
		}
	}
	out.Write(make([]byte, maskStride*n))
	return out.Bytes()
}
