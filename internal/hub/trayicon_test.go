package hub

import (
	"image"
	"image/color"
	"testing"
)

// The tray icon (I-HSJ5): three horizontal layers of a square, with gaps, each coloured on its own.

func TestTrayIconLayersColouredSeparately(t *testing.T) {
	red := color.RGBA{R: 0xd0, A: 0xff}
	for _, size := range []int{16, 20, 24, 32, 48, 64} {
		layers := plainTrayLayers()
		layers[1] = red
		img := trayIconImage(size, layers)
		rects := trayLayerRects(size)
		for i, r := range rects {
			want := trayGreen
			if i == 1 {
				want = red
			}
			for y := r.Min.Y; y < r.Max.Y; y++ {
				for x := r.Min.X; x < r.Max.X; x++ {
					if got := img.RGBAAt(x, y); got != want {
						t.Fatalf("size %d layer %d at %d,%d: %v, want %v", size, i, x, y, got, want)
					}
				}
			}
		}
		// Everything outside the layers (margins and gaps) is transparent.
		inLayer := func(p image.Point) bool {
			for _, r := range rects {
				if p.In(r) {
					return true
				}
			}
			return false
		}
		for y := 0; y < size; y++ {
			for x := 0; x < size; x++ {
				if !inLayer(image.Pt(x, y)) && img.RGBAAt(x, y).A != 0 {
					t.Fatalf("size %d: %d,%d outside the layers is drawn", size, x, y)
				}
			}
		}
	}
}

func TestTrayIconShape(t *testing.T) {
	for _, size := range []int{16, 20, 24, 32, 40, 48, 64} {
		r := trayLayerRects(size)
		side := r[2].Max.Y - r[0].Min.Y
		if w := r[0].Dx(); w != side {
			t.Errorf("size %d: %dx%d, not a square", size, w, side)
		}
		for i := 0; i < 3; i++ {
			if r[i].Dy() < 3 || r[i].Dy() != r[0].Dy() {
				t.Errorf("size %d: layer %d is %d high (layer 0: %d)", size, i, r[i].Dy(), r[0].Dy())
			}
			if r[i].Min.X < 1 || r[i].Max.X > size-1 || r[i].Min.Y < 1 || r[i].Max.Y > size-1 {
				t.Errorf("size %d: layer %d %v touches the edge", size, i, r[i])
			}
		}
		for i := 0; i < 2; i++ {
			if gap := r[i+1].Min.Y - r[i].Max.Y; gap < 1 || gap > size/8 {
				t.Errorf("size %d: gap %d after layer %d", size, gap, i)
			}
		}
	}
	for i, c := range plainTrayLayers() {
		if c != trayGreen {
			t.Errorf("layer %d isn't green until the layers mean something: %v", i, c)
		}
	}
}
