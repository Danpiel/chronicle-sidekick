package ui

import (
	"unsafe"

	"gioui.org/app"
	"gioui.org/io/event"
	"golang.org/x/sys/windows"
)

var (
	dwmapi                = windows.NewLazySystemDLL("dwmapi.dll")
	procDwmSetWindowAttrs = dwmapi.NewProc("DwmSetWindowAttribute")
)

// DWM window attributes: the dark title bar (Windows 10 20H1 and later) and the caption colours (Windows 11).
const (
	dwmwaUseImmersiveDarkMode = 20
	dwmwaCaptionColor         = 35
	dwmwaTextColor            = 36
)

// platformEvent gives the window a dark title bar in the sidebar's colour once Windows has created it.
func platformEvent(e event.Event) {
	v, ok := e.(app.Win32ViewEvent)
	if !ok || v.HWND == 0 || procDwmSetWindowAttrs.Find() != nil {
		return
	}
	set := func(attr uint32, val uint32) {
		procDwmSetWindowAttrs.Call(v.HWND, uintptr(attr), uintptr(unsafe.Pointer(&val)), unsafe.Sizeof(val))
	}
	set(dwmwaUseImmersiveDarkMode, 1)
	set(dwmwaCaptionColor, colorRef(colSidebar.R, colSidebar.G, colSidebar.B))
	set(dwmwaTextColor, colorRef(colText.R, colText.G, colText.B))
}

func colorRef(r, g, b uint8) uint32 {
	return uint32(r) | uint32(g)<<8 | uint32(b)<<16
}
