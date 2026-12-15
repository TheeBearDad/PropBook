package main

// A picture the user put in Documents\PropBook (icon.png / .jpg / .ico) as the window and taskbar
// icon of PropBook's own window. PNG and JPEG are scaled and handed to Windows as PNG icons.

import (
	"bytes"
	"image"
	"image/color"
	_ "image/jpeg"
	"image/png"
	"os"
	"strings"
	"syscall"
	"unsafe"
)

var (
	pCreateIconFromResourceEx = user32.NewProc("CreateIconFromResourceEx")
	pLoadImageW               = user32.NewProc("LoadImageW")
)

// customWindowIcons returns big and small icon handles for the user's picture, or 0, 0.
func customWindowIcons() (big, small uintptr) {
	p, _ := customIcon()
	if p == "" {
		return 0, 0
	}
	if strings.HasSuffix(strings.ToLower(p), ".ico") {
		s, err := syscall.UTF16PtrFromString(p)
		if err != nil {
			return 0, 0
		}
		const imageIcon, lrLoadFromFile = 1, 0x10
		big, _, _ = pLoadImageW.Call(0, uintptr(unsafe.Pointer(s)), imageIcon, 256, 256, lrLoadFromFile)
		small, _, _ = pLoadImageW.Call(0, uintptr(unsafe.Pointer(s)), imageIcon, 32, 32, lrLoadFromFile)
		return big, small
	}
	f, err := os.Open(p)
	if err != nil {
		return 0, 0
	}
	img, _, err := image.Decode(f)
	f.Close()
	if err != nil {
		return 0, 0
	}
	return pngIcon(img, 256), pngIcon(img, 32)
}

func pngIcon(src image.Image, size int) uintptr {
	var buf bytes.Buffer
	if png.Encode(&buf, squareScale(src, size)) != nil {
		return 0
	}
	b := buf.Bytes()
	h, _, _ := pCreateIconFromResourceEx.Call(uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), 1, 0x00030000, uintptr(size), uintptr(size), 0)
	return h
}

// squareScale fits the picture into a size×size square (centred, transparent edges), averaging pixels.
func squareScale(src image.Image, size int) *image.NRGBA {
	r := src.Bounds()
	w, h := r.Dx(), r.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, size, size))
	if w == 0 || h == 0 {
		return dst
	}
	side := w
	if h > side {
		side = h
	}
	offX, offY := (side-w)/2, (side-h)/2 // the picture sits in the middle of a side×side square
	for y := 0; y < size; y++ {
		y0, y1 := y*side/size, (y+1)*side/size
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for x := 0; x < size; x++ {
			x0, x1 := x*side/size, (x+1)*side/size
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var rs, gs, bs, as, n uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					n++
					px, py := sx-offX, sy-offY
					if px < 0 || py < 0 || px >= w || py >= h {
						continue
					}
					c := color.NRGBAModel.Convert(src.At(r.Min.X+px, r.Min.Y+py)).(color.NRGBA)
					a := uint64(c.A)
					rs += uint64(c.R) * a
					gs += uint64(c.G) * a
					bs += uint64(c.B) * a
					as += a
				}
			}
			if as > 0 {
				dst.SetNRGBA(x, y, color.NRGBA{uint8(rs / as), uint8(gs / as), uint8(bs / as), uint8(as / n)})
			}
		}
	}
	return dst
}
