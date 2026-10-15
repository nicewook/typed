// Command genicons regenerates the tray icons from the capsule design.
//
//	go run ./cmd/genicons
//
// It writes internal/tray/icon_idle.ico and internal/tray/icon_recording.ico.
// With -preview it also writes an enlarged PNG sheet for visual review.
package main

import (
	"flag"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"log"
	"os"
	"path/filepath"

	"github.com/nicewook/typed/internal/capsule"
)

func main() {
	outDir := flag.String("out", filepath.Join("internal", "tray"), "directory for the .ico files")
	preview := flag.String("preview", "", "optional path for an enlarged PNG preview sheet")
	flag.Parse()

	for _, spec := range []struct {
		name      string
		recording bool
	}{{"icon_idle.ico", false}, {"icon_recording.ico", true}} {
		var imgs []*image.RGBA
		for _, size := range capsule.IconSizes {
			imgs = append(imgs, capsule.IconImage(size, spec.recording))
		}
		data, err := capsule.EncodeICO(imgs)
		if err != nil {
			log.Fatalf("encode %s: %v", spec.name, err)
		}
		path := filepath.Join(*outDir, spec.name)
		if err := os.WriteFile(path, data, 0o644); err != nil {
			log.Fatalf("write %s: %v", path, err)
		}
		log.Printf("wrote %s (%d bytes)", path, len(data))
	}

	if *preview != "" {
		if err := writePreview(*preview); err != nil {
			log.Fatalf("preview: %v", err)
		}
		log.Printf("wrote %s", *preview)
	}
}

// writePreview lays out each small size enlarged 6x with nearest-neighbor
// scaling on dark and light taskbar colors, plus two overlay frames.
func writePreview(path string) error {
	const scale = 6
	sizes := []int{16, 20, 24, 32, 48}
	bgs := []color.RGBA{{0x20, 0x20, 0x20, 0xff}, {0xf3, 0xf3, 0xf3, 0xff}}
	rowH := 48*scale + 20
	sheet := image.NewRGBA(image.Rect(0, 0, 1700, rowH*4+240))
	draw.Draw(sheet, sheet.Bounds(), image.NewUniform(color.RGBA{0x80, 0x80, 0x80, 0xff}), image.Point{}, draw.Src)

	y := 10
	for _, bg := range bgs {
		for _, rec := range []bool{false, true} {
			x := 10
			for _, size := range sizes {
				cell := image.Rect(x, y, x+size*scale, y+size*scale)
				draw.Draw(sheet, cell, image.NewUniform(bg), image.Point{}, draw.Src)
				icon := capsule.IconImage(size, rec)
				for py := 0; py < size; py++ {
					for px := 0; px < size; px++ {
						c := icon.RGBAAt(px, py)
						draw.Draw(sheet, image.Rect(x+px*scale, y+py*scale, x+(px+1)*scale, y+(py+1)*scale),
							image.NewUniform(c), image.Point{}, draw.Over)
					}
				}
				x += size*scale + 20
			}
			y += rowH
		}
	}
	// Overlay frames at levels 0, 0.5, 1: actual size, then 3x enlarged.
	const ow, oh, oz = 64, 26, 3
	for i, bg := range bgs {
		for j, lv := range []float64{0, 0.5, 1} {
			frame := image.NewRGBA(image.Rect(0, 0, ow, oh))
			capsule.DrawOverlay(frame, capsule.Frame{Level: lv, Time: 1.1, Recording: true})
			at := image.Pt(10+j*(ow*oz+120), y+i*(oh*oz+30))
			draw.Draw(sheet, image.Rect(at.X, at.Y, at.X+ow*oz+100, at.Y+oh*oz+20), image.NewUniform(bg), image.Point{}, draw.Src)
			draw.Draw(sheet, image.Rect(at.X+10, at.Y+10, at.X+10+ow, at.Y+10+oh), frame, image.Point{}, draw.Over)
			zx := at.X + ow + 25
			for py := 0; py < oh; py++ {
				for px := 0; px < ow; px++ {
					draw.Draw(sheet, image.Rect(zx+px*oz, at.Y+10+py*oz, zx+(px+1)*oz, at.Y+10+(py+1)*oz),
						image.NewUniform(frame.RGBAAt(px, py)), image.Point{}, draw.Over)
				}
			}
		}
	}

	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, sheet)
}
