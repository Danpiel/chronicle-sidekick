package ui

import (
	"bytes"
	_ "embed"
	"image"
	"image/color"
	"image/png"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/Emyrk/chronicle-sidekick/internal/i18n"
)

// logoPNG is the guild site's icon (cr.danpiel.net/icon.png).
//
//go:embed logo.png
var logoPNG []byte

// UI draws the window's contents. It keeps only widget state (clicks, scroll, open lists); what it shows comes
// from the State given to each Layout.
type UI struct {
	th      *material.Theme
	act     Actions
	page    Page
	clicks  map[string]*widget.Clickable
	pending map[string]pendingBool
	open    map[string]bool
	lists   [3]widget.List
	logo    paint.ImageOp
}

func newUI(act Actions, page Page) *UI {
	u := &UI{
		th:      newTheme(),
		act:     act,
		page:    page,
		clicks:  map[string]*widget.Clickable{},
		pending: map[string]pendingBool{},
		open:    map[string]bool{},
	}
	for i := range u.lists {
		u.lists[i].Axis = layout.Vertical
	}
	if img, err := png.Decode(bytes.NewReader(logoPNG)); err == nil {
		u.logo = paint.NewImageOp(img)
	}
	return u
}

// Layout draws the whole window.
func (u *UI) Layout(gtx C, s State) D {
	paint.Fill(gtx.Ops, colBg)
	return layout.Flex{}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return u.sidebar(gtx, s) }),
		layout.Flexed(1, func(gtx C) D { return u.content(gtx, s) }),
	)
}

func (u *UI) sidebar(gtx C, s State) D {
	w := gtx.Dp(232)
	h := gtx.Constraints.Max.Y
	gtx.Constraints = layout.Exact(image.Pt(w, h))
	fill(gtx, image.Pt(w, h), 0, colSidebar)
	edge := clip.Rect{Min: image.Pt(w-gtx.Dp(1), 0), Max: image.Pt(w, h)}.Push(gtx.Ops)
	paint.Fill(gtx.Ops, colLine)
	edge.Pop()
	L := s.Lang
	layout.Inset{Top: 22, Bottom: 18, Left: 16, Right: 16}.Layout(gtx, func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx C) D { return u.brand(gtx, L) }),
			vspace(28),
			layout.Rigid(func(gtx C) D {
				return u.navItem(gtx, PageLogs, i18n.T(L, "nav.logs"), engineColor(s.Engine.State))
			}),
			vspace(4),
			layout.Rigid(func(gtx C) D {
				return u.navItem(gtx, PageGuild, i18n.T(L, "nav.guild"), guildColor(s.Guild.Conn))
			}),
			vspace(4),
			layout.Rigid(func(gtx C) D {
				var c color.NRGBA
				if s.UpdateVersion != "" {
					c = colGold
				}
				return u.navItem(gtx, PageApp, i18n.T(L, "nav.app"), c)
			}),
			layout.Flexed(1, layout.Spacer{}.Layout),
			layout.Rigid(func(gtx C) D { return u.sidebarFooter(gtx, s) }),
		)
	})
	return D{Size: image.Pt(w, h)}
}

func (u *UI) brand(gtx C, lang string) D {
	return row(gtx, 12,
		func(gtx C) D {
			size := gtx.Dp(46)
			gtx.Constraints = layout.Exact(image.Pt(size, size))
			return widget.Image{Src: u.logo, Fit: widget.Contain}.Layout(gtx)
		},
		func(gtx C) D {
			return column(gtx, 1,
				func(gtx C) D { return u.text(gtx, 18, font.SemiBold, colText, "Sidekick") },
				func(gtx C) D { return u.text(gtx, 12.5, font.SemiBold, colGold, i18n.T(lang, "app.guild")) },
			)
		},
	)
}

func (u *UI) navItem(gtx C, page Page, label string, status color.NRGBA) D {
	c := u.clickable("nav:" + string(rune('0'+page)))
	for c.Clicked(gtx) {
		u.page = page
	}
	return c.Layout(gtx, func(gtx C) D {
		w, h := gtx.Constraints.Max.X, gtx.Dp(40)
		on := u.page == page
		bg, fg := color.NRGBA{}, colMuted
		switch {
		case on:
			bg, fg = colGoldSoft, colGold
		case c.Hovered():
			bg, fg = colHover, colText
		}
		if bg.A > 0 {
			fill(gtx, image.Pt(w, h), gtx.Dp(9), bg)
		}
		if on {
			bar := clip.UniformRRect(image.Rect(0, gtx.Dp(10), gtx.Dp(3), h-gtx.Dp(10)), gtx.Dp(2)).Push(gtx.Ops)
			paint.Fill(gtx.Ops, colGold)
			bar.Pop()
		}
		gtx.Constraints = layout.Exact(image.Pt(w, h))
		layout.Inset{Left: 16, Right: 12}.Layout(gtx, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx C) D {
					return layout.W.Layout(gtx, func(gtx C) D { return u.line(gtx, 14, font.SemiBold, fg, label) })
				}),
				layout.Rigid(func(gtx C) D {
					if status.A == 0 {
						return D{}
					}
					return layout.Center.Layout(gtx, func(gtx C) D {
						s := gtx.Dp(8)
						fill(gtx, image.Pt(s, s), s/2, status)
						return D{Size: image.Pt(s, s)}
					})
				}),
			)
		})
		defer clip.Rect{Max: image.Pt(w, h)}.Push(gtx.Ops).Pop()
		pointer.CursorPointer.Add(gtx.Ops)
		return D{Size: image.Pt(w, h)}
	})
}

func (u *UI) sidebarFooter(gtx C, s State) D {
	L := s.Lang
	return column(gtx, 10,
		func(gtx C) D {
			if s.UpdateVersion == "" {
				return D{}
			}
			label := i18n.T(L, "app.update", s.UpdateVersion)
			if s.Updating {
				label = i18n.T(L, "app.updating")
			}
			return u.wideButton(gtx, "side:update", btnPrimary, label, !s.Updating, u.act.InstallUpdate)
		},
		func(gtx C) D {
			return u.text(gtx, 12, font.Normal, colDim, i18n.T(L, "app.version", versionText(L, s.Version)))
		},
	)
}

// colGlow is the night glow behind the page title, as on the site.
var colGlow = rgb(0x1d1440)

func (u *UI) content(gtx C, s State) D {
	w, h := gtx.Constraints.Max.X, gtx.Constraints.Max.Y
	glow := gtx.Dp(240)
	top := clip.Rect{Max: image.Pt(w, glow)}.Push(gtx.Ops)
	paint.LinearGradientOp{Stop1: f32.Pt(0, 0), Color1: colGlow, Stop2: f32.Pt(0, float32(glow)), Color2: colBg}.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	top.Pop()

	var title, sub string
	var cards []layout.Widget
	L := s.Lang
	switch u.page {
	case PageGuild:
		title, sub, cards = i18n.T(L, "guild.title"), i18n.T(L, "guild.subtitle", s.Guild.Server), u.guildPage(s)
	case PageApp:
		title, sub, cards = i18n.T(L, "app.title"), i18n.T(L, "app.subtitle"), u.appPage(s)
	default:
		title, sub, cards = i18n.T(L, "logs.title"), i18n.T(L, "logs.subtitle"), u.logsPage(s)
	}
	header := func(gtx C) D {
		return column(gtx, 6,
			func(gtx C) D { return u.text(gtx, 24, font.SemiBold, colText, title) },
			func(gtx C) D { return u.text(gtx, 13.5, font.Normal, colMuted, sub) },
		)
	}
	widgets := append([]layout.Widget{header}, cards...)

	ls := material.List(u.th, &u.lists[u.page])
	ls.AnchorStrategy = material.Overlay
	ls.Indicator.Color = colLine2
	ls.Indicator.HoverColor = colGold
	ls.Track.Color = color.NRGBA{}
	gtx.Constraints = layout.Exact(image.Pt(w, h))
	return ls.Layout(gtx, len(widgets), func(gtx C, i int) D {
		in := layout.Inset{Left: 34, Right: 34, Bottom: 14}
		if i == 0 {
			in.Top, in.Bottom = 30, 22
		}
		if i == len(widgets)-1 {
			in.Bottom = 30
		}
		return in.Layout(gtx, func(gtx C) D {
			avail := gtx.Constraints.Max.X
			max := gtx.Dp(800)
			if avail > max {
				defer op.Offset(image.Pt((avail-max)/2, 0)).Push(gtx.Ops).Pop()
				gtx.Constraints.Max.X = max
			}
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return widgets[i](gtx)
		})
	})
}

func engineColor(s EngineState) color.NRGBA {
	switch s {
	case EngineNoLog:
		return colBad
	case EngineWaiting:
		return colWarn
	case EngineRecording, EngineUploaded:
		return colGood
	case EngineFinalizing:
		return colPurple
	case EngineUploading:
		return colBlue
	case EngineReconnect:
		return colGold
	}
	return colDim
}

func guildColor(c GuildConn) color.NRGBA {
	switch c {
	case GuildConnected:
		return colGood
	case GuildPairing:
		return colWarn
	case GuildNotOfficer:
		return colWarn
	case GuildError:
		return colBad
	}
	return colDim
}

func versionText(lang, v string) string {
	if v == "" || v == "dev" {
		return i18n.T(lang, "app.devbuild")
	}
	return v
}
