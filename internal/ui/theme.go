package ui

import (
	"image/color"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"gioui.org/font"
	"gioui.org/font/gofont"
	"gioui.org/font/opentype"
	"gioui.org/text"
	"gioui.org/widget/material"
)

// The guild site's night palette (internal/web/static/style.css on cr.danpiel.net): night purple, gold, and the
// status colours of its dial.
var (
	colBg       = rgb(0x0d0a1c)
	colSidebar  = rgb(0x110d22)
	colPanel    = rgb(0x141027)
	colPanel2   = rgb(0x1b1636)
	colLine     = rgb(0x2a2350)
	colLine2    = rgb(0x3a3168)
	colText     = rgb(0xece8f5)
	colMuted    = rgb(0xa69fbf)
	colDim      = rgb(0x7f78a0)
	colGold     = rgb(0xf2c351)
	colGold2    = rgb(0xffe3a1)
	colGoldSoft = color.NRGBA{R: 0xf2, G: 0xc3, B: 0x51, A: 0x14}
	colGoldInk  = rgb(0x2b1a00)
	colGood     = rgb(0x3fd0a0)
	colWarn     = rgb(0xffb648)
	colBad      = rgb(0xff6b6b)
	colBlue     = rgb(0x5cc8ff)
	colPurple   = rgb(0xc39bff)
	colChip     = rgb(0x231c44)
	colHover    = rgb(0x221b40)
)

func rgb(v uint32) color.NRGBA {
	return color.NRGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 0xff}
}

func alpha(c color.NRGBA, a uint8) color.NRGBA {
	c.A = a
	return c
}

// The typefaces: Segoe UI and Consolas where Windows has them, Go's fonts otherwise (they cover Cyrillic too).
const (
	faceSans = font.Typeface("Sans")
	faceMono = font.Typeface("Mono")
)

var (
	shaperOnce sync.Once
	shaper     *text.Shaper
)

// newTheme returns the window's theme; the fonts are read once, when the first window opens.
func newTheme() *material.Theme {
	shaperOnce.Do(func() {
		shaper = text.NewShaper(text.WithCollection(fontCollection()), text.NoSystemFonts())
	})
	th := material.NewTheme()
	th.Shaper = shaper
	th.Face = faceSans
	th.TextSize = 14
	th.Palette = material.Palette{Bg: colBg, Fg: colText, ContrastBg: colGold, ContrastFg: colGoldInk}
	return th
}

func fontCollection() []font.FontFace {
	var faces []font.FontFace
	if runtime.GOOS == "windows" {
		dir := filepath.Join(os.Getenv("WINDIR"), "Fonts")
		for _, f := range []struct {
			file   string
			face   font.Typeface
			weight font.Weight
		}{
			{"segoeui.ttf", faceSans, font.Normal},
			{"seguisb.ttf", faceSans, font.SemiBold},
			{"segoeuib.ttf", faceSans, font.Bold},
			{"consola.ttf", faceMono, font.Normal},
			{"consolab.ttf", faceMono, font.Bold},
		} {
			b, err := os.ReadFile(filepath.Join(dir, f.file))
			if err != nil {
				continue
			}
			face, err := opentype.Parse(b)
			if err != nil {
				continue
			}
			faces = append(faces, font.FontFace{Font: font.Font{Typeface: f.face, Weight: f.weight}, Face: face})
		}
	}
	// Go's fonts as the fallback under the same names, so the window looks right where Segoe UI is missing.
	for _, ff := range gofont.Collection() {
		name := strings.ToLower(string(ff.Font.Typeface))
		switch {
		case strings.Contains(name, "smallcaps"):
			continue
		case strings.Contains(name, "mono"):
			ff.Font.Typeface = faceMono
		default:
			ff.Font.Typeface = faceSans
		}
		faces = append(faces, ff)
	}
	return faces
}
