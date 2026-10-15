package capsule

import (
	"bytes"
	"encoding/binary"
	"image"
	"testing"
)

func TestBarFractions_IdleAndSilenceRest(t *testing.T) {
	for _, f := range []Frame{{Recording: false, Level: 1, Time: 2}, {Recording: true, Level: 0, Time: 2}} {
		for i, v := range BarFractions(f) {
			if v != barBaseFrac {
				t.Fatalf("frame %+v bar %d: expected resting height %f, got %f", f, i, barBaseFrac, v)
			}
		}
	}
}

func TestBarFractions_SpeechRaisesBarsWithinPill(t *testing.T) {
	for _, tm := range []float64{0, 0.4, 1.3, 7.7} {
		bars := BarFractions(Frame{Recording: true, Level: 1, Time: tm})
		for i, v := range bars {
			if v <= barBaseFrac {
				t.Fatalf("t=%f bar %d: expected speech to raise bar above rest, got %f", tm, i, v)
			}
			if v >= 0.9 {
				t.Fatalf("t=%f bar %d: bar must stay inside the pill, got %f", tm, i, v)
			}
		}
	}
}

func TestDrawOverlay_TransparentCornersOpaqueCenter(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 64, 26))
	DrawOverlay(img, Frame{Recording: true, Level: 0.7, Time: 1})

	if a := img.RGBAAt(0, 0).A; a != 0 {
		t.Fatalf("expected transparent corner, got alpha %d", a)
	}
	x, y, w, h := OverlayPill(64, 26)
	if a := img.RGBAAt(int(x+w*0.12), int(y+h*0.5)).A; a != 0xff {
		t.Fatalf("expected opaque pill body, got alpha %d", a)
	}
}

func TestIconImage_PixelSizesAreCentered(t *testing.T) {
	for size := range pixelSpecs {
		img := IconImage(size, true)
		minX, maxX := size, -1
		for y := 0; y < size; y++ {
			for x := 0; x < size; x++ {
				if img.RGBAAt(x, y).A > 0 {
					minX, maxX = min(minX, x), max(maxX, x)
				}
			}
		}
		if left, right := minX, size-1-maxX; left-right > 1 || right-left > 1 {
			t.Fatalf("size %d: pill is off-center (left margin %d, right margin %d)", size, left, right)
		}
	}
}

func TestEncodeICO_HeaderListsEverySize(t *testing.T) {
	var imgs []*image.RGBA
	for _, s := range IconSizes {
		imgs = append(imgs, IconImage(s, false))
	}
	data, err := EncodeICO(imgs)
	if err != nil {
		t.Fatal(err)
	}
	var hdr [3]uint16
	if err := binary.Read(bytes.NewReader(data), binary.LittleEndian, &hdr); err != nil {
		t.Fatal(err)
	}
	if hdr[0] != 0 || hdr[1] != 1 || int(hdr[2]) != len(IconSizes) {
		t.Fatalf("unexpected ICO header %v", hdr)
	}
	for i, s := range IconSizes {
		dim := int(data[6+16*i])
		if dim == 0 {
			dim = 256
		}
		if dim != s {
			t.Fatalf("entry %d: expected size %d, got %d", i, s, dim)
		}
	}
}
