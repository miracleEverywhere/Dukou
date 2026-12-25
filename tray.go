package main

import (
	"fmt"
	"io"
	"runtime"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	brand "dukou/resources"
)

// installTray adds Dukou's notification-area icon. On Windows and macOS a
// right click opens the custom-drawn menu anchored to the icon; Linux's
// StatusNotifierItem API only offers panel-drawn menus, so there the same
// three actions are supplied as a native tray menu.
func (a *app) installTray(stderr io.Writer) {
	opts := mygo.TrayOptions{
		ID:      "dukou.main",
		Icon:    brand.TrayPNG,
		ToolTip: "渡口 · 本地文件服务器",
	}
	if runtime.GOOS == "linux" {
		opts.Menu = mygo.NewMenu([]*mygo.MenuItem{
			{Label: "打开", Click: func(*mygo.MenuItem, *mygo.Window) { a.showMainWindow() }},
			{Label: "关于", Click: func(*mygo.MenuItem, *mygo.Window) { a.openAboutFromTray() }},
			mygo.Separator(),
			{Label: "退出", Click: func(*mygo.MenuItem, *mygo.Window) { a.quitApplication() }},
		})
	}
	tray, err := mygo.NewTray(opts)
	if err != nil {
		fmt.Fprintln(stderr, "系统栏图标不可用："+err.Error())
		return
	}
	a.tray = tray
	if runtime.GOOS != "linux" {
		// With no native menu attached, a left click reaches OnClick and a
		// right click reaches OnRightClick. The right click shows our own
		// rounded flyout menu instead of a stock Win32 popup.
		tray.OnClick(a.showMainWindow)
		tray.OnRightClick(a.openTrayMenu)
	}
}

func (a *app) closeTrayMenu() {
	if a.trayMenu == nil {
		return
	}
	menu := a.trayMenu
	a.trayMenu = nil
	menu.Close()
}

func (a *app) openTrayMenu() {
	if a.tray == nil {
		return
	}
	if a.trayMenu != nil {
		a.closeTrayMenu()
		return
	}
	menu := mygo.NewFlyout(mygo.FlyoutOptions{
		Tray:            a.tray,
		Placement:       mygo.PlacementBottomEnd,
		Gap:             6,
		Width:           310,
		Height:          292,
		Focusable:       true,
		Shadow:          true,
		BackgroundColor: "#FCFAF5",
		Content:         ui.View(a.trayMenuView),
	})
	a.trayMenu = menu
	menu.OnClosed(func() {
		if a.trayMenu == menu {
			a.trayMenu = nil
		}
	})
}

// trayMenuView is the right-click menu. It is a MyGo flyout rather than a
// native popup so it can use Dukou's paper/pine palette, rounded motion, and
// hover/press feedback. Escape closes it, as does clicking elsewhere.
func (a *app) trayMenuView() {
	c := ui.Current()
	installTheme(c)
	c.Root().Style(s.Background(colPaper))
	ui.Column().Style(
		s.Width(s.Fill), s.Height(s.Fill), s.Background(colPaper),
		s.Direction(s.Vertical), s.Gap(0), s.Overflow(s.Clip),
	).Children(func() {
		a.trayMenuHeader()
		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(colLine))
		ui.Column().Style(
			s.Width(s.Fill), s.Padding(7, 8, 7, 8), s.Gap(2),
		).Children(func() {
			a.trayMenuAction("打开", "回到渡口，继续分享", iconWindow, false, a.showMainWindow)
			a.trayMenuAction("关于", "版本、理念与致谢", iconInfo, false, a.openAboutFromTray)
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(colLine), s.Margin(4, 6, 4, 6))
			a.trayMenuAction("退出", "停止全部共享并退出应用", iconPower, true, a.quitApplication)
		})
		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(colLine))
		ui.Row().Style(
			s.Width(s.Fill), s.Height(36), s.Padding(0, 14), s.Gap(6), s.Align(s.Center),
			s.Background(s.Hex("#F8F4EC")),
		).Children(func() {
			ui.Icon(iconLock).Style(s.Width(11), s.Height(11), s.TextColor(colFaint), s.NoShrink(true))
			ui.Text("本地只读 · 数据不离开这台电脑").Style(s.FontSize(10.2), s.TextColor(colMuted), s.NoWrap(true))
			ui.Spacer()
			ui.Box().Style(
				s.Height(19), s.Padding(0, 6), s.Align(s.Center), s.Justify(s.Center), s.Radius(6),
				s.Background(colWhite), s.BorderWidth(1), s.BorderColor(colLine),
			).Children(func() {
				ui.Text("Esc").Style(s.Font("monospace"), s.FontSize(8.5), s.FontWeight(s.Medium), s.TextColor(colFaint))
			})
		})
	})
}

func (a *app) trayMenuHeader() {
	ui.Row().Style(
		s.Width(s.Fill), s.Padding(15, 16, 13, 16), s.Gap(11), s.Align(s.Center),
	).Children(func() {
		ui.Image(appLogoBitmap()).Fit(ui.Contain).Style(s.Width(38), s.Height(38), s.NoShrink(true))
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Text("渡口").Style(s.FontSize(17), s.FontWeight(s.Bold), s.TextColor(colInkDeep), s.LetterSpacing(0.4))
				ui.Text("DUKOU").Style(s.FontSize(8), s.FontWeight(s.Bold), s.LetterSpacing(1.25), s.TextColor(colFaint))
			})
			ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
				ui.Box().Style(
					s.Width(6), s.Height(6), s.Radius(3),
					s.Background(func() s.Color {
						if a.running.Get() {
							return colSuccess
						}
						return colFaint
					}),
					ui.Animate(quick),
				)
				ui.Text(func() string {
					if a.running.Get() {
						return "服务运行中 · 正在分享"
					}
					return "服务尚未启动"
				}).Style(s.FontSize(10.5), s.TextColor(colMuted), s.SingleLine(true))
			})
		})
		ui.Text("v"+appVersion).Style(s.Font("monospace"), s.FontSize(9.5), s.TextColor(colFaint))
	})
}

func (a *app) trayMenuAction(title, desc string, ic *ui.SVG, danger bool, action func()) {
	titleColor := colText
	iconBg, iconBgHover, iconColor := s.Hex("#FCE8D9"), s.Hex("#F8D9C4"), colAccentHover
	chevronColor := colFaint
	if title == "关于" {
		iconBg, iconBgHover, iconColor = s.Hex("#F0EBE2"), colPaperWarm, colTextSoft
	}
	if danger {
		iconBg, iconBgHover, iconColor, chevronColor = s.Hex("#F8E5DF"), s.Hex("#F1D4CB"), colDanger, colDanger
	}

	hover := s.Background(colPaperWarm)
	titleHover := titleColor
	if danger {
		hover = s.Background(s.RGBA(191, 75, 56, 0.085))
		titleHover = colDanger
	}
	ui.ButtonBase().Label(title).Tooltip(desc).OnClick(action).Group().Style(
		s.Width(s.Fill), s.Height(52), s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Start),
		s.Gap(11), s.Padding(0, 10), s.Radius(12), s.NoShrink(true),
		s.Background(s.Transparent), s.TextColor(titleColor), s.Cursor(s.CursorPointer),
		ui.Animate(quick), s.Hover(hover, s.X(2)), s.Pressed(s.X(2), s.Scale(0.985)),
		s.FocusVisible(s.Shadow(s.BoxShadow{Blur: 0, Spread: 3, Color: s.RGBA(236, 104, 66, 0.24)})),
	).Children(func() {
		ui.Box().Style(
			s.Width(34), s.Height(34), s.Radius(10), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
			s.Background(iconBg), ui.Animate(quick), s.GroupHover(s.Background(iconBgHover)),
		).Children(func() {
			ui.Icon(ic).Style(
				s.Width(17), s.Height(17), s.TextColor(iconColor), ui.Animate(quick),
				s.GroupHover(s.TextColor(func() s.Color {
					if danger {
						return colDanger
					}
					if title == "关于" {
						return colInk
					}
					return colAccentHover
				}())),
			)
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
			ui.Text(title).Style(
				s.FontSize(13.5), s.FontWeight(s.Semibold), s.TextColor(titleColor),
				ui.Animate(quick), s.GroupHover(s.TextColor(titleHover)),
			)
			ui.Text(desc).Style(
				s.FontSize(10.4), s.TextColor(colMuted), s.SingleLine(true), s.NoWrap(true),
			)
		})
		ui.Icon(iconArrowRight).Style(
			s.Width(14), s.Height(14), s.TextColor(chevronColor), s.NoShrink(true), ui.Animate(quick),
			s.GroupHover(s.X(2)),
		)
	})
}
