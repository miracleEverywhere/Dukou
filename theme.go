package main

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The Dukou palette: pine shadow, warm paper, sun-orange action and one
// chartreuse spark for live states. It is intentionally fixed rather than
// following the operating system, so the product keeps its own identity.
var (
	colInk           = s.Hex("#14271F")
	colInkDeep       = s.Hex("#0F2B26")
	colInkSoft       = s.Hex("#1B4339")
	colInkPressed    = s.Hex("#0B231F")
	colCream         = s.Hex("#F3EEE3")
	colPaper         = s.Hex("#FCFAF5")
	colPaperWarm     = s.Hex("#F5EFE3")
	colPaperHover    = s.Hex("#EFE7D8")
	colLine          = s.Hex("#E3DCCC")
	colLineStrong    = s.Hex("#D3C9B6")
	colText          = s.Hex("#172822")
	colTextSoft      = s.Hex("#4F6259")
	colMuted         = s.Hex("#718178")
	colFaint         = s.Hex("#9AA398")
	colAccent        = s.Hex("#EC6842")
	colAccentHover   = s.Hex("#DA5934")
	colAccentPressed = s.Hex("#C14A28")
	colOnAccent      = s.Hex("#FFF9F0")
	colLime          = s.Hex("#D9F36A")
	colSideText      = s.Hex("#F4EFE2")
	colSideMuted     = s.Hex("#9CB3A8")
	colSuccess       = s.Hex("#22845F")
	colDanger        = s.Hex("#BF4B38")
	colDangerBg      = s.Hex("#FCE8DF")
	colDangerLine    = s.Hex("#F1C1AD")
	colWarning       = s.Hex("#AA6423")
	colWhite         = s.Hex("#FFFFFF")
)

var (
	// A short, crisp settle for press feedback: fast enough to feel immediate,
	// slow enough that the lift, color and shadow read as one gesture. Oklab
	// keeps the warm accent from greying out halfway between two states.
	quick = &ui.Transition{Animation: ui.Animation{
		Duration: 180 * time.Millisecond,
		Ease:     ui.CubicBezier(0.2, 0.8, 0.2, 1),
		Oklab:    true,
	}}
	slow = &ui.Transition{Animation: ui.Animation{
		Duration: 240 * time.Millisecond,
		Ease:     ui.CubicBezier(0.16, 1, 0.3, 1),
		Oklab:    true,
	}}
	// The switch knob gets a little overshoot, like a physical toggle; the
	// background and shadow around it settle on the quieter curve above.
	knobSlide = ui.Animation{Spring: ui.SpringOptions{Duration: 300 * time.Millisecond, Bounce: 0.18}}
)

var (
	sidebarGradient = ui.LinearGradient{Angle: 168, Stops: []ui.GradientStop{
		{Color: s.Hex("#12332D"), At: 0},
		{Color: s.Hex("#0C2420"), At: 1},
	}}
	heroGradient = ui.LinearGradient{Angle: 128, Stops: []ui.GradientStop{
		{Color: s.Hex("#17433A"), At: 0},
		{Color: s.Hex("#0D2924"), At: 0.62},
		{Color: s.Hex("#0B211D"), At: 1},
	}}
)

func installTheme(c *ui.Context) {
	t := *ui.LightTheme()
	t.Background = colCream
	t.Surface = colPaper
	t.SurfaceHover = colPaperHover
	t.SurfacePressed = colPaperHover
	t.Border = colLine
	t.BorderStrong = colLineStrong
	t.Text = colText
	t.TextMuted = colMuted
	t.Accent = colAccent
	t.AccentHover = colAccentHover
	t.AccentPressed = colAccentPressed
	t.AccentText = colOnAccent
	t.Danger = colDanger
	t.Warning = colWarning
	t.Success = colSuccess
	t.Selection = s.RGBA(236, 104, 66, 0.24)
	t.Focus = colAccent
	t.FocusRingWidth = 2
	t.FocusRingOffset = 2
	t.Scrollbar = s.Hex("#C6BBA9")
	t.ScrollbarWidth = 8
	t.Inverse = colInkDeep
	t.InverseText = colSideText
	t.Radius = 10
	t.FontSize = 14
	t.Spacing = 4
	t.TooltipDelay = 450 * time.Millisecond
	c.SetTheme(&t)
}

func cssShadow(y, blur float32, alpha float32) s.BoxShadow {
	return s.BoxShadow{Y: y, Blur: blur, Color: s.RGBA(23, 34, 28, alpha)}
}

// Button looks. ButtonBase brings focus, hover and keyboard behaviour; these
// bundles only paint it.
var (
	btnBase = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Gap(8),
		s.Height(40), s.Padding(0, 16), s.Radius(11),
		s.FontSize(13), s.FontWeight(s.Semibold), s.Cursor(s.CursorPointer),
		ui.Animate(quick),
	)
	btnAccent = s.Of(btnBase,
		s.Background(colAccent), s.TextColor(colOnAccent),
		s.Shadow(cssShadow(6, 16, 0.18)),
		s.Hover(s.Background(colAccentHover), s.Y(-2), s.Scale(1.015), s.Shadow(cssShadow(10, 22, 0.24))),
		s.Pressed(s.Background(colAccentPressed), s.Y(0), s.Scale(0.97), s.Shadow(cssShadow(2, 5, 0.12))),
		s.Disabled(s.Opacity(0.46), s.Y(0), s.Scale(1), s.Shadow(cssShadow(0, 0, 0))),
	)
	btnInk = s.Of(btnBase,
		s.Background(colInkDeep), s.TextColor(colSideText),
		s.Shadow(cssShadow(5, 14, 0.14)),
		s.Hover(s.Background(colInkSoft), s.Y(-2), s.Scale(1.015), s.Shadow(cssShadow(9, 20, 0.19))),
		s.Pressed(s.Background(colInkPressed), s.Y(0), s.Scale(0.97), s.Shadow(cssShadow(2, 5, 0.10))),
		s.Disabled(s.Opacity(0.45), s.Y(0), s.Scale(1), s.Shadow(cssShadow(0, 0, 0))),
	)
	btnSoft = s.Of(btnBase,
		s.Background(colPaper), s.TextColor(colInk), s.BorderWidth(1), s.BorderColor(colLineStrong),
		s.Shadow(cssShadow(1, 3, 0.04)),
		s.Hover(s.Background(colPaperHover), s.Y(-1), s.Scale(1.01), s.Shadow(cssShadow(4, 10, 0.10))),
		s.Pressed(s.Background(s.Hex("#E8DFCF")), s.Y(0), s.Scale(0.97), s.Shadow(cssShadow(1, 2, 0.04))),
		s.Disabled(s.Opacity(0.45), s.Y(0), s.Scale(1), s.Shadow(cssShadow(0, 0, 0))),
	)
	btnHeroGhost = s.Of(btnBase,
		s.Background(s.RGBA(255, 255, 255, 0.09)), s.TextColor(colSideText),
		s.BorderWidth(1), s.BorderColor(s.RGBA(255, 255, 255, 0.14)),
		s.Hover(s.Background(s.RGBA(255, 255, 255, 0.16)), s.BorderColor(s.RGBA(255, 255, 255, 0.22)), s.Y(-1), s.Scale(1.01)),
		s.Pressed(s.Background(s.RGBA(255, 255, 255, 0.07)), s.Y(0), s.Scale(0.97)),
		s.Disabled(s.Opacity(0.4), s.Y(0), s.Scale(1)),
	)
	btnHeroLime = s.Of(btnBase,
		s.Background(colLime), s.TextColor(colInkDeep),
		s.Shadow(cssShadow(3, 8, 0.12)),
		s.Hover(s.Background(s.Hex("#E3FA7E")), s.Y(-1), s.Scale(1.015), s.Shadow(cssShadow(6, 13, 0.2))),
		s.Pressed(s.Background(s.Hex("#C8E45C")), s.Y(0), s.Scale(0.97), s.Shadow(cssShadow(1, 3, 0.08))),
		s.Disabled(s.Opacity(0.4), s.Y(0), s.Scale(1)),
	)
	btnBareIcon = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center),
		s.Width(36), s.Height(36), s.Padding(0), s.Radius(10), s.Cursor(s.CursorPointer),
		s.Background(s.Transparent), s.TextColor(colMuted),
		s.Hover(s.Background(s.RGBA(20, 39, 31, 0.07)), s.TextColor(colInk), s.Y(-1), s.Scale(1.06)),
		s.Pressed(s.Background(s.RGBA(20, 39, 31, 0.12)), s.Y(0), s.Scale(0.90)),
		s.Disabled(s.Opacity(0.35), s.Y(0), s.Scale(1)),
		ui.Animate(quick),
	)
)
