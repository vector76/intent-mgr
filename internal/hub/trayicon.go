package hub

import (
	"image"
	"image/color"
)

// The tray icon (I-HSJ5, R-53W3): a square cut into three horizontal layers stacked
// vertically with small gaps between them, like stacked flat boxes, in a medium-dark green.
// Each layer's colour is set on its own, and each shows a status (I-SHR9, I-WGPA): the top
// layer the inbox, the middle one the steward, the bottom one the workers.

// The layers' colours. The green is the icon's medium-dark green. The red is about as dark as
// the green, so it reads on a light taskbar and a dark one alike. The yellow is a deep amber
// rather than a pale yellow, which would fade into a light taskbar; it stands out on a dark
// one. The grey is a mid grey, plainly not green, that only the bottom layer uses.
var (
	trayGreen  = color.RGBA{R: 0x2e, G: 0x7d, B: 0x32, A: 0xff}
	trayYellow = color.RGBA{R: 0xe8, G: 0xa8, B: 0x00, A: 0xff}
	trayRed    = color.RGBA{R: 0xd3, G: 0x2f, B: 0x2f, A: 0xff}
	trayGrey   = color.RGBA{R: 0x8a, G: 0x8a, B: 0x8a, A: 0xff}
)

// trayLayers are the three layers' colours, top first.
type trayLayers [3]color.RGBA

// plainTrayLayers is the icon with nothing to show: all green.
func plainTrayLayers() trayLayers { return trayLayers{trayGreen, trayGreen, trayGreen} }

// trayState is what the three layers show, read from the hub (Hub.trayState).
type trayState struct {
	// InboxPopup: something waits that brings a popup when it arrives (a question, a held
	// item, a parked item): a trayNeed marked Popup.
	InboxPopup bool
	// InboxWaiting: any section of the inbox holds something (R-ZYGD): questions, held
	// items, proposals to approve, Decided for you, blocked or waiting, waiting to be
	// committed.
	InboxWaiting bool
	// Steward: a steward's turn is running.
	Steward bool
	// Agents: a run other than a steward's turn is running (a worker's run, a review, a
	// commit turn, an item's audit or a global one).
	Agents bool
	// HeldBack: work that would start now waits only for the owner's stop on new runs or the
	// quota throttle.
	HeldBack bool
}

// trayLayersFor maps the state to the layers' colours (I-SHR9, I-WGPA, I-PAP8). Top: red
// while something waits that brings a popup, otherwise yellow while anything else waits in
// the inbox, green when it is empty. Middle: yellow while a steward's turn runs, green
// otherwise. Bottom: yellow while any other run goes; with none, grey when the stop or the
// throttle holds work back, green otherwise. Only the bottom layer is ever grey.
func trayLayersFor(s trayState) trayLayers {
	l := plainTrayLayers()
	switch {
	case s.InboxPopup:
		l[0] = trayRed
	case s.InboxWaiting:
		l[0] = trayYellow
	}
	if s.Steward {
		l[1] = trayYellow
	}
	switch {
	case s.Agents:
		l[2] = trayYellow
	case s.HeldBack:
		l[2] = trayGrey
	}
	return l
}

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
