//go:build linux && cgo

package ui

import "gioui.org/io/event"

func platformEvent(event.Event) {}
