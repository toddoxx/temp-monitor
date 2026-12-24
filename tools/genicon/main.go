// genicon draws the app icon and writes it as PNG (for Windows) and .icns (for Mac).
package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
)

// box is the signed distance to a rounded box; a capsule is one with full rounding.
func box(x, y, cx, cy, halfW, halfH, r float64) float64 {
	dx, dy := math.Abs(x-cx)-halfW+r, math.Abs(y-cy)-halfH+r
	return math.Hypot(math.Max(dx, 0), math.Max(dy, 0)) + math.Min(math.Max(dx, dy), 0) - r
}

func draw(size int, margin float64) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	px := 1 / float64(size)
	for j := 0; j < size; j++ {
		for i := 0; i < size; i++ {
			x, y := (float64(i)+.5)*px, (float64(j)+.5)*px
			scale := 1 - 2*margin
			x, y = (x-margin)/scale, (y-margin)/scale
			cover := func(d float64) float64 { return math.Max(0, math.Min(1, .5-d*scale/px)) }
			c := [4]float64{}
			paint := func(rgb [3]float64, a float64) {
				out := a + c[3]*(1-a)
				if out == 0 {
					return
				}
				for k := range rgb {
					c[k] = (rgb[k]*a + c[k]*c[3]*(1-a)) / out
				}
				c[3] = out
			}
			tile := cover(box(x, y, .5, .5, .5, .5, .225))
			glass := math.Min(box(x, y, .5, .40, .105, .27, .105), math.Hypot(x-.5, y-.70)-.17)
			fluid := math.Min(box(x, y, .5, .52, .045, .20, .045), math.Hypot(x-.5, y-.70)-.11)
			paint([3]float64{0x1f, 0x2a, 0x37}, tile)
			paint([3]float64{255, 255, 255}, cover(glass))
			paint([3]float64{0xdc, 0x3c, 0x3d}, cover(fluid))
			img.SetNRGBA(i, j, color.NRGBA{uint8(c[0] + .5), uint8(c[1] + .5), uint8(c[2] + .5), uint8(c[3]*255 + .5)})
		}
	}
	return img
}

func encode(img image.Image) []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		panic(err)
	}
	return b.Bytes()
}

func main() {
	out := os.Args[1]
	var body bytes.Buffer
	for _, e := range []struct {
		kind string
		size int
	}{{"ic11", 32}, {"ic12", 64}, {"ic07", 128}, {"ic08", 256}, {"ic09", 512}, {"ic10", 1024}} {
		p := encode(draw(e.size, .0977)) // Apple's icon grid leaves this margin
		body.WriteString(e.kind)
		binary.Write(&body, binary.BigEndian, uint32(8+len(p)))
		body.Write(p)
	}
	head := append([]byte("icns"), binary.BigEndian.AppendUint32(nil, uint32(8+body.Len()))...)
	for name, b := range map[string][]byte{"icon.icns": append(head, body.Bytes()...), "icon.png": encode(draw(256, .02))} {
		if err := os.WriteFile(out+"/"+name, b, 0o644); err != nil {
			panic(err)
		}
	}
}
