package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

const iconSize = 32

var (
	iconFill = map[level]color.NRGBA{ok: {0x1f, 0x2a, 0x37, 255}, warm: {0xfb, 0xb3, 0x15, 255}, hot: {0xdc, 0x3c, 0x3d, 255}}
	iconInk  = map[level]color.NRGBA{ok: {255, 255, 255, 255}, warm: {11, 11, 11, 255}, hot: {255, 255, 255, 255}}
	boldFont = func() *opentype.Font {
		f, err := opentype.Parse(gobold.TTF)
		if err != nil {
			panic(err)
		}
		return f
	}()
)

// drawIcon draws the number as large as fits on a rounded tile, dark normally,
// amber when warm and red when hot.
func drawIcon(text string, l level) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, iconSize, iconSize))
	const r = 6
	for y := 0; y < iconSize; y++ {
		for x := 0; x < iconSize; x++ {
			dx, dy := max(r-x, x-(iconSize-1-r), 0), max(r-y, y-(iconSize-1-r), 0)
			if dx*dx+dy*dy <= r*r {
				img.SetNRGBA(x, y, iconFill[l])
			}
		}
	}
	for size := 28.0; size > 6; size-- {
		face, err := opentype.NewFace(boldFont, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
		if err != nil {
			break
		}
		b, _ := font.BoundString(face, text)
		if w := (b.Max.X - b.Min.X).Ceil(); w > iconSize-2 {
			continue
		}
		d := font.Drawer{Dst: img, Src: image.NewUniform(iconInk[l]), Face: face}
		mid := fixed.I(iconSize) / 2
		d.Dot = fixed.Point26_6{X: mid - (b.Min.X+b.Max.X)/2, Y: mid - (b.Min.Y+b.Max.Y)/2}
		d.DrawString(text)
		break
	}
	return img
}

// trayIcon is drawIcon as a Windows .ico file.
func trayIcon(text string, l level) []byte {
	img := drawIcon(text, l)
	const pixels, mask = iconSize * iconSize * 4, iconSize * 4
	var b bytes.Buffer
	put := func(v ...any) {
		for _, x := range v {
			binary.Write(&b, binary.LittleEndian, x)
		}
	}
	put(uint16(0), uint16(1), uint16(1)) // one icon
	put(uint8(iconSize), uint8(iconSize), uint16(0), uint16(1), uint16(32), uint32(40+pixels+mask), uint32(22))
	put(uint32(40), int32(iconSize), int32(iconSize*2), uint16(1), uint16(32), uint32(0), uint32(pixels+mask), [16]byte{})
	for y := iconSize - 1; y >= 0; y-- { // bottom row first, blue-green-red-alpha
		for x := 0; x < iconSize; x++ {
			c := img.NRGBAAt(x, y)
			b.Write([]byte{c.B, c.G, c.R, c.A})
		}
	}
	b.Write(make([]byte, mask))
	return b.Bytes()
}
