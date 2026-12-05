//go:build windows || (linux && cgo)

package ui

import (
	"image"
	"time"

	"gioui.org/gpu/headless"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
)

// Render draws the window off screen at width×height pixels, scale pixels per dp, as it looks at now with s on
// page; open lists the dropdowns to draw open. It is for screenshots and needs a GPU.
func Render(s State, page Page, width, height int, scale float32, now time.Time, open ...string) (*image.RGBA, error) {
	win, err := headless.NewWindow(width, height)
	if err != nil {
		return nil, err
	}
	defer win.Release()
	u := newUI(NoActions{}, page)
	for _, id := range open {
		u.open[id] = true
	}
	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Now:         now,
		Metric:      unit.Metric{PxPerDp: scale, PxPerSp: scale},
		Constraints: layout.Exact(image.Pt(width, height)),
	}
	u.Layout(gtx, s)
	if err := win.Frame(&ops); err != nil {
		return nil, err
	}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	if err := win.Screenshot(img); err != nil {
		return nil, err
	}
	return img, nil
}
