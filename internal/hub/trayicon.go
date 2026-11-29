package hub

import (
	"image"
	"image/color"
)

// The tray icon (I-HSJ5, R-53W3): a square cut into three horizontal layers stacked
// vertically with small gaps between them, like stacked flat boxes, in a medium-dark green.
// Each layer's colour is set on its own, since the layers are to show status; which status
// isn't settled yet, so the tray draws all three in trayGreen for now.

// trayGreen is the icon's medium-dark green.
var trayGreen = color.RGBA{R: 0x2e, G: 0x7d, B: 0x32, A: 0xff}

// trayLayers are the three layers' colours, top first.
type trayLayers [3]color.RGBA

// plainTrayLayers is the icon as it is until the layers are given a meaning: all green.
func plainTrayLayers() trayLayers { return trayLayers{trayGreen, trayGreen, trayGreen} }

// trayLayerRects are where the three layers go in an icon size pixels square, top first, laid
// out on whole pixels so the icon stays sharp at any tray size (16, 20, 24, 32, 48 ...). The
// margin and the gaps are a sixteenth of the size, and at least a pixel.
func trayLayerRects(size int) [3]image.Rectangle {
	unit := size / 16
	if unit < 1 {
		unit = 1
	}
	inner := size - 2*unit
	h := (inner - 2*unit) / 3
	// What doesn't divide evenly goes to the margins, so the shape stays a centred square.
	side := 3*h + 2*unit
	top := (size - side) / 2
	var r [3]image.Rectangle
	for i := range r {
		y := top + i*(h+unit)
		r[i] = image.Rect(top, y, top+side, y+h)
	}
	return r
}

// trayIconImage draws the icon at size pixels square: the layers in their colours, the
// margins and gaps transparent.
func trayIconImage(size int, layers trayLayers) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	for i, r := range trayLayerRects(size) {
		c := layers[i]
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				img.SetRGBA(x, y, c)
			}
		}
	}
	return img
}
