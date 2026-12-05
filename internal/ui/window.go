//go:build windows || (linux && cgo)

package ui

import (
	"sync"

	"gioui.org/app"
	"gioui.org/io/event"
	"gioui.org/io/system"
	"gioui.org/op"
	"gioui.org/unit"
)

// Available reports whether this build has the settings window.
const Available = true

// PageKeep asks Show to keep the page the window is on.
const PageKeep Page = -1

// Window is the settings window. It exists only while it is open: closing it frees the GPU surface and every
// widget, and Sidekick goes on in the tray. A closed window costs nothing; an open one redraws only when something
// changes.
type Window struct {
	title string
	state func() State
	act   Actions

	mu   sync.Mutex
	win  *app.Window
	last Page  // the page the window was on when it last closed
	goTo *Page // a page Show asked for while the window is open
}

// NewWindow returns the settings window, closed. state is called for every frame and must be quick.
func NewWindow(title string, state func() State, act Actions) *Window {
	return &Window{title: title, state: state, act: act}
}

// Show opens the window on page, or brings it to the front when it is open. PageKeep keeps the current page.
func (w *Window) Show(page Page) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.win != nil {
		if page != PageKeep {
			w.goTo = &page
		}
		w.win.Perform(system.ActionRaise)
		w.win.Invalidate()
		return
	}
	if page == PageKeep {
		page = w.last
	}
	win := new(app.Window)
	w.win = win
	go w.loop(win, page)
}

// Refresh redraws the window with a fresh State when it is open.
func (w *Window) Refresh() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.win != nil {
		w.win.Invalidate()
	}
}

// IsOpen reports whether the window is open.
func (w *Window) IsOpen() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.win != nil
}

// Close closes the window when it is open.
func (w *Window) Close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.win != nil {
		w.win.Perform(system.ActionClose)
	}
}

func (w *Window) loop(win *app.Window, page Page) {
	win.Option(
		app.Title(w.title),
		app.Size(unit.Dp(1040), unit.Dp(740)),
		app.MinSize(unit.Dp(820), unit.Dp(560)),
	)
	u := newUI(w.act, page)
	var ops op.Ops
	for {
		switch e := win.Event().(type) {
		case app.DestroyEvent:
			w.mu.Lock()
			if w.win == win {
				w.win = nil
			}
			w.last = u.page
			w.mu.Unlock()
			return
		case app.FrameEvent:
			w.mu.Lock()
			if w.goTo != nil {
				u.page, w.goTo = *w.goTo, nil
			}
			w.mu.Unlock()
			gtx := app.NewContext(&ops, e)
			u.Layout(gtx, w.state())
			e.Frame(gtx.Ops)
		default:
			platformEvent(e)
		}
	}
}

var _ event.Event = app.FrameEvent{}
