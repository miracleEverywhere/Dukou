package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"dukou/internal/fileserver"
)

var tabTitles = map[string]string{
	tabOverview: "把这一隅，分享出去。",
	tabFiles:    "文件，各有归处。",
	tabLogs:     "每一次靠岸，都有迹可循。",
	tabSettings: "把常用选项，放在顺手处。",
}

var tabSubtitles = map[string]string{
	tabOverview: "选一个文件夹，定一个端口。剩下的，交给渡口。",
	tabFiles:    "共享目录里的内容。点开文件，就会交给默认浏览器。",
	tabLogs:     "本机收到的每一次请求，都会实时出现在这里。",
	tabSettings: "连接、共享协议与关闭行为，都可以在这里调整。",
}

var cardStyle = s.Of(
	s.Background(colPaper),
	s.BorderWidth(1), s.BorderColor(colLine),
	s.Radius(19),
	s.Shadow(s.BoxShadow{Y: 3, Blur: 16, Color: s.RGBA(23, 34, 28, 0.055)}),
)

func actionButton(text string, ic *ui.SVG, variant s.Attr, label, tip string, onClick func()) ui.Element {
	el := ui.ButtonBase().Label(label).Tooltip(tip).OnClick(onClick).Style(variant)
	el.Children(func() {
		if ic != nil {
			ui.Icon(ic).Style(s.Width(16), s.Height(16), s.NoShrink(true))
		}
		ui.Text(text).Style(s.NoWrap(true))
	})
	return el
}

func (a *app) view() {
	c := ui.Current()
	a.ctx = c
	installTheme(c)
	go a.pumpLogs(c)
	ui.OnCleanup(a.detach)

	ui.Shortcut(ui.Cmd, ui.KeyEnter, a.toggleServer)
	ui.Shortcut(ui.Cmd, ui.KeyB, a.openBrowser)
	ui.Shortcut(ui.Cmd, ui.KeyO, a.pickRoot)
	ui.Shortcut(ui.Cmd, ui.Key1, func() { a.selectTab(tabOverview) })
	ui.Shortcut(ui.Cmd, ui.Key2, func() { a.selectTab(tabFiles) })
	ui.Shortcut(ui.Cmd, ui.Key3, func() { a.selectTab(tabLogs) })
	ui.Shortcut(ui.Cmd, ui.KeyComma, func() { a.selectTab(tabSettings) })

	ui.Row().Style(
		s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch),
		s.Background(colCream), s.TextColor(colText), s.FontSize(14),
	).Children(func() {
		a.sidebar()
		ui.Column().Style(
			s.Grow(1), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0),
			s.Padding(20, 30, 14, 30), s.Gap(11),
		).Children(func() {
			a.pageHeader()
			ui.Show(func() bool { return a.lastError.Get() != "" }, a.errorBanner)
			ui.Show(func() bool { return a.tab.Get() == tabOverview }, a.overview)
			ui.Show(func() bool { return a.tab.Get() == tabFiles }, a.filesBody)
			ui.Show(func() bool { return a.tab.Get() == tabLogs }, a.logsBody)
			ui.Show(func() bool { return a.tab.Get() == tabSettings }, a.settingsBody)
		})
	})

	a.qrDialog()
	a.closeDialog()
	a.aboutDialog()
}

// ---------------------------------------------------------------------------
// Sidebar

func (a *app) sidebar() {
	ui.Column().Style(
		s.Width(236), s.Height(s.Fill), s.NoShrink(true),
		s.Padding(25, 20, 18, 20), s.Gap(0),
		s.Background(colInkDeep), ui.GradientFill(sidebarGradient),
	).Children(func() {
		ui.Row().Style(s.Gap(11), s.Align(s.Center)).Children(func() {
			ui.Image(appLogoBitmap()).Fit(ui.Contain).Style(s.Width(44), s.Height(44), s.NoShrink(true))
			ui.Column().Style(s.Gap(2)).Children(func() {
				ui.Text("渡口").Style(s.FontSize(24), s.FontWeight(s.Bold), s.TextColor(colSideText), s.LetterSpacing(1.2))
				ui.Text("LOCAL FILE HARBOR").Style(s.FontSize(8.5), s.FontWeight(s.Semibold), s.LetterSpacing(1.55), s.TextColor(s.RGBA(156, 179, 168, 0.76)))
			})
		})

		ui.Box().Style(s.Height(35))

		ui.Text("工 作 台").Style(s.FontSize(10), s.FontWeight(s.Bold), s.LetterSpacing(1.5), s.TextColor(s.RGBA(156, 179, 168, 0.66)), s.MarginLeft(12))
		ui.Column().Style(s.Width(s.Fill), s.Gap(6), s.MarginTop(10)).Children(func() {
			a.navItem(tabOverview, "总览", iconDashboard)
			a.navItem(tabFiles, "文件", iconFolder)
			a.navItem(tabLogs, "访问记录", iconActivity)
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(s.RGBA(255, 255, 255, 0.075)), s.Margin(5, 8, 5, 8))
			a.navItem(tabSettings, "设置", iconSettings)
		})

		ui.Spacer()

		ui.Column().Style(
			s.Width(s.Fill), s.Padding(14, 14, 13, 14), s.Gap(6), s.Radius(16),
			s.Background(s.RGBA(255, 255, 255, 0.055)),
			s.BorderWidth(1), s.BorderColor(s.RGBA(255, 255, 255, 0.075)),
		).Children(func() {
			ui.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
				ui.Icon(iconFolder).Style(s.Width(13), s.Height(13), s.TextColor(colLime))
				ui.Text("正在分享").Style(s.FontSize(10.5), s.FontWeight(s.Medium), s.TextColor(colSideMuted), s.LetterSpacing(0.4))
			})
			ui.Text(func() string { return fileserver.DisplayName(a.root.Get()) }).Style(
				s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(colSideText), s.SingleLine(true), s.MarginTop(2),
			)
			ui.Text(a.root).Style(s.FontSize(10), s.Font("monospace"), s.TextColor(s.RGBA(156, 179, 168, 0.72)), s.SingleLine(true))
		})

		ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center), s.MarginTop(14)).Children(func() {
			ui.Icon(iconLock).Style(s.Width(12), s.Height(12), s.TextColor(s.RGBA(156, 179, 168, 0.84)), s.NoShrink(true))
			ui.Text("只读共享 · 数据不离机").Style(s.FontSize(10), s.TextColor(s.RGBA(156, 179, 168, 0.82)), s.Grow(1), s.SingleLine(true))
			ui.Text("v"+appVersion).Style(s.FontSize(9.5), s.Font("monospace"), s.TextColor(s.RGBA(156, 179, 168, 0.56)))
		})
	})
}

func (a *app) navItem(id, label string, ic *ui.SVG) {
	ui.ButtonBase().Label(label).
		Checked(func() bool { return a.tab.Get() == id }).
		OnClick(func() { a.selectTab(id) }).
		Style(
			s.Width(s.Fill), s.Height(44), s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Start),
			s.Gap(11), s.Padding(0, 14), s.Radius(12), s.NoShrink(true),
			s.Background(s.Transparent), s.TextColor(colSideMuted),
			s.FontSize(13.5), s.FontWeight(s.Medium), s.Cursor(s.CursorPointer), ui.Animate(quick),
			s.Hover(s.Background(s.RGBA(255, 255, 255, 0.06)), s.TextColor(colSideText), s.X(2)),
			s.Pressed(s.Background(s.RGBA(255, 255, 255, 0.08)), s.X(2), s.Scale(0.98)),
			s.Checked(s.Background(s.RGBA(255, 255, 255, 0.10)), s.TextColor(colLime), s.Shadow(cssShadow(4, 10, 0.12))),
		).Children(func() {
		ui.Icon(ic).Style(s.Width(18), s.Height(18), s.NoShrink(true))
		ui.Text(label).Style(s.Grow(1), s.TextAlign(s.Start), s.NoWrap(true), s.FontWeight(s.Medium))
		ui.Show(func() bool { return a.tab.Get() == id }, func() {
			ui.Box().Style(s.Width(5), s.Height(5), s.Radius(3), s.Background(colLime))
		})
	})
}

// ---------------------------------------------------------------------------
// Header and error banner

func (a *app) pageHeader() {
	shortcut := ui.ShortcutText(ui.Cmd, ui.KeyEnter)
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(18)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
			ui.Text(func() string { return tabTitles[a.tab.Get()] }).Style(
				s.FontSize(29), s.FontWeight(s.Bold), s.TextColor(colInkDeep), s.LetterSpacing(-0.6), s.SingleLine(true),
			)
			ui.Text(func() string { return tabSubtitles[a.tab.Get()] }).Style(
				s.FontSize(13), s.TextColor(colMuted), s.SingleLine(true),
			)
		})

		ui.Row().Style(s.Gap(10), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			ui.Row().Style(
				s.Height(34), s.Padding(0, 12), s.Gap(7), s.Align(s.Center), s.Radius(999),
				s.Background(func() s.Color {
					if a.running.Get() {
						return s.Hex("#E4EFD9")
					}
					return s.Hex("#EAE3D6")
				}),
				ui.Animate(quick),
			).Children(func() {
				ui.Box().Style(
					s.Width(7), s.Height(7), s.Radius(4),
					s.Background(func() s.Color {
						if a.running.Get() {
							return colSuccess
						}
						return colFaint
					}),
				)
				ui.Text(func() string {
					if !a.running.Get() {
						return "服务未启动"
					}
					if a.lan.Get() {
						return "局域网可访问"
					}
					return "仅本机可访问"
				}).Style(
					s.FontSize(12), s.FontWeight(s.Semibold), s.NoWrap(true),
					s.TextColor(func() s.Color {
						if a.running.Get() {
							return s.Hex("#23694F")
						}
						return colMuted
					}),
				)
			})

			ui.ButtonBase().
				Label(func() string {
					if a.running.Get() {
						return "停止服务"
					}
					return "启动服务"
				}).
				Tooltip("启动或停止服务 · "+shortcut).
				OnClick(a.toggleServer).
				Style(btnAccent, s.Height(42), s.Padding(0, 18), s.Radius(12)).
				Children(func() {
					ui.Show(func() bool { return !a.running.Get() }, func() {
						ui.Icon(iconPlay).Style(s.Width(14), s.Height(14), s.NoShrink(true))
					})
					ui.Show(a.running, func() {
						ui.Icon(iconStop).Style(s.Width(14), s.Height(14), s.NoShrink(true))
					})
					ui.Text(func() string {
						if a.running.Get() {
							return "停止服务"
						}
						return "启动服务"
					}).Style(s.NoWrap(true))
				})
		})
	})
}

func (a *app) errorBanner() {
	ui.Row().Style(
		s.Width(s.Fill), s.Padding(11, 12), s.Gap(10), s.Align(s.Start), s.Radius(13),
		s.Background(colDangerBg), s.BorderWidth(1), s.BorderColor(colDangerLine),
	).Children(func() {
		ui.Icon(iconAlert).Style(s.Width(17), s.Height(17), s.TextColor(colDanger), s.MarginTop(2), s.NoShrink(true))
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
			ui.Text("出了点小状况").Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(colDanger))
			ui.Text(a.lastError).Style(s.FontSize(12.5), s.TextColor(s.Hex("#6B3529")))
		})
		ui.ButtonBase().Label("关闭提示").Tooltip("关闭提示").OnClick(a.clearError).Style(
			s.Width(28), s.Height(28), s.Padding(0), s.Radius(8), s.Align(s.Center), s.Justify(s.Center),
			s.Background(s.Transparent), s.TextColor(colDanger), s.Cursor(s.CursorPointer), s.NoShrink(true),
			s.Hover(s.Background(s.RGBA(191, 75, 56, 0.11)), s.Y(-1), s.Scale(1.06)),
			s.Pressed(s.Scale(0.9)),
			ui.Animate(quick),
		).Children(func() {
			ui.Icon(iconClose).Style(s.Width(14), s.Height(14))
		})
	})
}

// ---------------------------------------------------------------------------
// Overview

func (a *app) overview() {
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Gap(12)).Children(func() {
		a.heroCard()
		a.directoryCard()
		a.activityCard(false, "实时访问")
	})
}

func (a *app) heroCard() {
	ui.Box().Style(
		s.Width(s.Fill), s.Padding(22, 28, 21, 28), s.Radius(22), s.Overflow(s.Clip),
		s.Background(colInkDeep), ui.GradientFill(heroGradient),
		s.Shadow(s.BoxShadow{Y: 12, Blur: 30, Color: s.RGBA(9, 31, 26, 0.17)}),
	).Children(func() {
		ui.Image(harborArt).Style(
			s.Width(405), s.Height(175), s.Position(s.Absolute), s.Right(0), s.Bottom(0),
		)
		ui.Column().Style(s.Width(s.Fill), s.ZIndex(1), s.Align(s.Start), s.Gap(0)).Children(func() {
			ui.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
				ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(colLime))
				ui.Text("浏览器访问地址").Style(s.FontSize(11), s.FontWeight(s.Semibold), s.LetterSpacing(0.55), s.TextColor(s.RGBA(244, 239, 226, 0.72)))
			})

			ui.Text(func() string { return a.localURL() }).Style(
				s.Font("monospace"), s.FontSize(30), s.FontWeight(s.Bold), s.LetterSpacing(-0.8),
				s.MarginTop(8), s.MarginBottom(13), s.SingleLine(true),
				s.TextColor(func() s.Color {
					if a.running.Get() {
						return colSideText
					}
					return s.RGBA(244, 239, 226, 0.44)
				}),
				ui.Animate(quick),
			)

			ui.Row().Style(s.Width(s.Fill), s.Gap(9), s.Align(s.Center)).Children(func() {
				openBtn := actionButton("打开浏览器", iconExternal, btnAccent, "打开浏览器", "在默认浏览器中打开展示页", a.openBrowser)
				openBtn.Style(s.Height(38), s.Padding(0, 15), s.FontSize(12.5)).Disabled(func() bool { return !a.running.Get() })

				ui.ButtonBase().Label("复制访问地址").Tooltip("复制访问地址").OnClick(a.copyLocalAddress).
					Disabled(func() bool { return !a.running.Get() }).
					Style(btnHeroGhost, s.Height(38), s.Padding(0, 15), s.FontSize(12.5)).
					Children(func() {
						ui.Show(func() bool { return a.copied.Get() != "local" }, func() {
							ui.Icon(iconCopy).Style(s.Width(15), s.Height(15), s.NoShrink(true))
						})
						ui.Show(func() bool { return a.copied.Get() == "local" }, func() {
							ui.Icon(iconCheck).Style(s.Width(15), s.Height(15), s.NoShrink(true))
						})
						ui.Text(func() string {
							if a.copied.Get() == "local" {
								return "已复制"
							}
							return "复制地址"
						}).Style(s.NoWrap(true))
					})
			})

			ui.Show(func() bool { return a.lan.Get() }, func() {
				ui.Row().Style(s.Width(s.Fill), s.MaxWidth(570), s.MarginTop(14), s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Show(func() bool { return !a.running.Get() }, func() {
						ui.Text("启动后，同一 Wi‑Fi 下的设备即可访问。").Style(s.FontSize(11.5), s.TextColor(s.RGBA(244, 239, 226, 0.62)))
					})
					ui.Show(func() bool { return a.running.Get() && len(a.lanURLs.Get()) > 0 }, func() {
						ui.Row().Style(
							s.Height(28), s.Padding(0, 9), s.Gap(5), s.Align(s.Center), s.Radius(8), s.NoShrink(true),
							s.Background(s.RGBA(217, 243, 106, 0.105)),
						).Children(func() {
							ui.Icon(iconWifi).Style(s.Width(13), s.Height(13), s.TextColor(colLime))
							ui.Text("同一 Wi‑Fi").Style(s.FontSize(10.5), s.FontWeight(s.Semibold), s.TextColor(colLime), s.NoWrap(true))
						})
						ui.Text(func() string {
							urls := a.lanURLs.Get()
							if len(urls) == 0 {
								return ""
							}
							return urls[0]
						}).Style(s.Font("monospace"), s.FontSize(12), s.TextColor(s.RGBA(244, 239, 226, 0.86)), s.Grow(1), s.MinWidth(0), s.SingleLine(true))

						ui.ButtonBase().Label("复制局域网地址").Tooltip("复制局域网地址").OnClick(a.copyLANAddress).
							Style(btnHeroGhost, s.Height(28), s.Padding(0, 10), s.Gap(5), s.Radius(8), s.FontSize(11)).
							Children(func() {
								ui.Show(func() bool { return a.copied.Get() != "lan" }, func() {
									ui.Icon(iconCopy).Style(s.Width(12), s.Height(12), s.NoShrink(true))
								})
								ui.Show(func() bool { return a.copied.Get() == "lan" }, func() {
									ui.Icon(iconCheck).Style(s.Width(12), s.Height(12), s.NoShrink(true))
								})
								ui.Text(func() string {
									if a.copied.Get() == "lan" {
										return "已复制"
									}
									return "复制"
								}).Style(s.NoWrap(true))
							})

						qrBtn := actionButton("手机扫码", iconQR, btnHeroLime, "手机扫码", "生成二维码，用手机扫码打开", a.showQRCode)
						qrBtn.Style(s.Height(28), s.Padding(0, 10), s.Gap(5), s.Radius(8), s.FontSize(11))
					})
					ui.Show(func() bool { return a.running.Get() && len(a.lanURLs.Get()) == 0 }, func() {
						ui.Text("已允许局域网访问，但没有检测到可用的局域网地址。").Style(s.FontSize(11.5), s.TextColor(s.Hex("#FFD2A6")))
					})
				})
			})
		})
	})
}

func cardHeader(index, title string, trailing func()) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Text(index).Style(s.Font("monospace"), s.FontSize(10.5), s.FontWeight(s.Bold), s.TextColor(colAccent), s.LetterSpacing(0.5))
		ui.Text(title).Style(s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(colInkDeep))
		ui.Spacer()
		trailing()
	})
}

func (a *app) directoryCard() {
	ui.Column().Style(cardStyle, s.Width(s.Fill), s.MinWidth(0), s.Padding(16, 20, 17, 20), s.Gap(10)).Children(func() {
		cardHeader("01", "共享目录", func() {
			ui.Row().Style(
				s.Padding(3, 8), s.Gap(4), s.Align(s.Center), s.Radius(7), s.Background(colPaperWarm),
			).Children(func() {
				ui.Icon(iconLock).Style(s.Width(10), s.Height(10), s.TextColor(colMuted))
				ui.Text("只读共享").Style(s.FontSize(10), s.FontWeight(s.Semibold), s.TextColor(colMuted))
			})
		})

		ui.Row().Style(s.Width(s.Fill), s.Gap(13), s.Align(s.Start)).Children(func() {
			ui.Box().Style(
				s.Width(52), s.Height(52), s.Radius(15), s.NoShrink(true),
				s.Background(s.Hex("#FCE8D9")), s.Align(s.Center), s.Justify(s.Center),
			).Children(func() {
				ui.Icon(iconFolderOpen).Style(s.Width(25), s.Height(25), s.TextColor(colAccentHover))
			})
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
				ui.Text(func() string { return fileserver.DisplayName(a.root.Get()) }).Style(
					s.FontSize(21), s.FontWeight(s.Bold), s.TextColor(colInkDeep), s.LetterSpacing(-0.3), s.SingleLine(true),
				)
				ui.Text(a.root).Style(s.Font("monospace"), s.FontSize(11), s.TextColor(colMuted), s.SingleLine(true))
				ui.Text(func() string {
					st := a.dirSummary.Get()
					if !st.OK {
						return "暂时无法读取这个文件夹"
					}
					return fmt.Sprintf("%d 个文件夹 · %d 个文件 · %s", st.Dirs, st.Files, fileserver.FormatBytes(st.TotalSize))
				}).Style(s.FontSize(11.5), s.TextColor(colTextSoft), s.SingleLine(true), s.MarginTop(2))
			})
		})

		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			openLocal := actionButton("在资源管理器中打开", iconFolderOpen, btnSoft, "在资源管理器中打开", "在文件管理器中打开共享目录", a.openRootFolder)
			openLocal.Style(s.Height(36), s.Padding(0, 12), s.FontSize(12), s.Gap(6))
			ui.Spacer()
			pick := actionButton("更换目录", iconFolder, btnInk, "更换目录", "选择另一个要共享的文件夹", a.pickRoot)
			pick.Style(s.Height(36), s.Padding(0, 14), s.FontSize(12))
		})
	})
}

func (a *app) connectionCard() {
	ui.Column().Style(cardStyle, s.Width(s.Fill), s.Padding(16, 20, 18, 20), s.Gap(12)).Children(func() {
		cardHeader("01", "连接设置", func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Box().Style(s.Width(5), s.Height(5), s.Radius(3), s.Background(colSuccess))
				ui.Text("实时生效").Style(s.FontSize(10.5), s.FontWeight(s.Medium), s.TextColor(colFaint))
			})
		})

		ui.Row().Style(s.Width(s.Fill), s.Gap(18), s.Align(s.Stretch)).Children(func() {
			ui.Column().Style(s.Width(252), s.NoShrink(true), s.Gap(6)).Children(func() {
				ui.Text("监听端口").Style(s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(colTextSoft))
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.End)).Children(func() {
					ui.TextInput(a.portText).Placeholder("8080").MaxLength(5).OnSubmit(a.applyPort).Label("端口").Style(
						s.Grow(1), s.MinWidth(0), s.Height(40), s.Padding(0, 12), s.Radius(10),
						s.Background(colPaperWarm), s.BorderWidth(1), s.BorderColor(colLine),
						s.Font("monospace"), s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(colInkDeep),
						s.Focused(s.BorderColor(colAccent), s.Background(colPaper)), ui.Animate(quick),
					)
					apply := actionButton("应用", nil, btnSoft, "应用端口", "应用端口（Enter）", a.applyPort)
					apply.Style(s.Height(40), s.Padding(0, 15), s.FontSize(12), s.NoShrink(true))
				})
				ui.Text("填 0 让系统自动选择空闲端口；运行中也能随时切换。").Style(
					s.FontSize(10.4), s.TextColor(colMuted), s.SingleLine(true),
				)
			})

			ui.Box().Style(s.Width(1), s.MinHeight(70), s.Background(colLine))

			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(8)).Children(func() {
				a.settingToggle("允许局域网访问", func() string {
					if !a.lan.Get() {
						return "默认仅本机可访问，更安全"
					}
					if !a.running.Get() {
						return "启动后，同一 Wi‑Fi 下的设备可访问"
					}
					if len(a.lanURLs.Get()) == 0 {
						return "已允许，但未检测到局域网地址"
					}
					return "同一 Wi‑Fi 下的手机、平板可访问"
				}, a.lan, "允许局域网访问", a.applyLAN)

				ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(colLine))

				a.settingToggle("显示隐藏文件", func() string {
					if a.showHidden.Get() {
						return "以 . 开头的隐藏文件也会显示"
					}
					return "不列出以 . 开头的文件和文件夹"
				}, a.showHidden, "显示隐藏文件", a.applyShowHidden)
			})
		})
	})
}

func (a *app) settingToggle(title string, desc func() string, on *ui.Signal[bool], label string, onChange func()) {
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(35), s.Gap(12), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
			ui.Text(title).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(colText))
			ui.Text(desc).Style(s.FontSize(10.8), s.TextColor(colMuted), s.SingleLine(true))
		})
		a.toggleSwitch(on, label, onChange)
	})
}

func (a *app) toggleSwitch(on *ui.Signal[bool], label string, onChange func()) ui.Element {
	// The knob is a live animated value: each flip glides 18 DIP with a slight
	// spring overshoot, while the track, shadow and press scale use the shared
	// UI transition. Reduced-motion desktops jump the knob to its target.
	slide := ui.AnimateTo(func() float32 {
		if on.Get() {
			return 18
		}
		return 0
	}, knobSlide)
	return ui.SwitchBase(on).Label(label).OnChange(onChange).Style(
		s.Width(46), s.Height(28), s.Padding(4), s.Radius(14), s.NoShrink(true), s.Align(s.Center),
		s.Background(func() s.Color {
			if on.Get() {
				return colAccent
			}
			return s.Hex("#C9C1B2")
		}),
		s.Shadow(cssShadow(1, 3, 0.10)), s.Hover(s.Scale(1.03), s.Shadow(cssShadow(3, 8, 0.16))),
		s.Pressed(s.Scale(0.95)), s.Cursor(s.CursorPointer), ui.Animate(quick),
		s.FocusVisible(s.Shadow(s.BoxShadow{Blur: 0, Spread: 3, Color: s.RGBA(236, 104, 66, 0.24)})),
	).Children(func() {
		ui.Box().Style(
			s.Position(s.Absolute), s.Left(4), s.Top(4), s.Width(20), s.Height(20), s.Radius(10), s.Background(colWhite),
			s.Shadow(s.BoxShadow{Y: 1, Blur: 4, Color: s.RGBA(15, 43, 38, 0.32)}),
		).Style(ui.LivePose(ui.AnimatedPose{X: slide}))
	})
}

// ---------------------------------------------------------------------------
// Network sharing protocols

func (a *app) protocolCard() {
	ui.Column().Style(
		cardStyle, s.Width(s.Fill), s.Padding(8, 20, 9, 20), s.Gap(4),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text("02").Style(s.Font("monospace"), s.FontSize(10.5), s.FontWeight(s.Bold), s.TextColor(colAccent), s.LetterSpacing(0.5))
			ui.Text("共享协议").Style(s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(colInkDeep))
			ui.Spacer()
			ui.Text("只读 · 仅局域网").Style(s.FontSize(10.5), s.FontWeight(s.Medium), s.TextColor(colFaint))
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Stretch)).Children(func() {
			a.protocolTile("NFS", "nfs", iconServer, "启用 NFS 共享", a.nfs, a.applyNFS, func() string {
				if !a.nfs.Get() {
					return "给播放器、NAS 与电脑提供只读挂载"
				}
				if !a.running.Get() {
					return "已启用 · 启动服务后开放"
				}
				if a.nfsWarning.Get() != "" {
					return "NFSv4 已开启 · 111 自动发现未启动"
				}
				if target := a.nfsURL.Get(); target != "" {
					return target
				}
				return "已开启只读 NFS 共享"
			})
			a.protocolTile("DLNA / UPnP", "dlna", iconCast, "启用 DLNA / UPnP 媒体共享", a.dlna, a.applyDLNA, func() string {
				if !a.dlna.Get() {
					return "让电视与播放器自动发现照片、音乐和视频"
				}
				if !a.running.Get() {
					return "已启用 · 启动服务后广播"
				}
				return "已广播 · 同一局域网内的播放器可发现"
			})
		})
	})
}

func (a *app) protocolTile(title, copyKey string, ic *ui.SVG, label string, on *ui.Signal[bool], onChange func(), desc func() string) {
	ui.Row().Style(
		s.Grow(1), s.MinWidth(0), s.Padding(4, 11), s.Gap(10), s.Radius(12), s.Align(s.Center),
		s.Background(colPaperWarm), s.BorderWidth(1),
		s.BorderColor(func() s.Color {
			if on.Get() && a.running.Get() {
				return s.Hex("#F1D4BE")
			}
			return colLine
		}),
		ui.Animate(quick),
	).Children(func() {
		ui.Box().Style(
			s.Width(33), s.Height(33), s.Radius(10), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center),
			s.Background(func() s.Color {
				if on.Get() && a.running.Get() {
					return s.Hex("#FCE8D9")
				}
				return s.Hex("#EEE7DA")
			}), ui.Animate(quick),
		).Children(func() {
			ui.Icon(ic).Style(s.Width(18), s.Height(18), s.TextColor(func() s.Color {
				if on.Get() && a.running.Get() {
					return colAccentHover
				}
				return colMuted
			}), ui.Animate(quick))
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
			ui.Text(title).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(colText), s.SingleLine(true))
			ui.Text(func() string { return desc() }).Style(s.FontSize(10.2), s.TextColor(colMuted), s.SingleLine(true))
		})
		ui.Show(func() bool {
			return copyKey == "nfs" && on.Get() && a.running.Get() && a.nfsURL.Get() != ""
		}, func() {
			ui.ButtonBase().Label("复制 NFS 挂载地址").Tooltip("复制 NFS 挂载地址").OnClick(a.copyNFSAddress).
				Style(
					s.Width(28), s.Height(28), s.Padding(0), s.Radius(8), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center),
					s.Background(s.Transparent), s.TextColor(colMuted), s.Cursor(s.CursorPointer),
					s.Hover(s.Background(s.Hex("#F4E7D8")), s.TextColor(colAccentHover)), ui.Animate(quick),
				).Children(func() {
				ui.Show(func() bool { return a.copied.Get() != copyKey }, func() {
					ui.Icon(iconCopy).Style(s.Width(14), s.Height(14))
				})
				ui.Show(func() bool { return a.copied.Get() == copyKey }, func() {
					ui.Icon(iconCheck).Style(s.Width(14), s.Height(14), s.TextColor(colSuccess))
				})
			})
		})
		a.toggleSwitch(on, label, onChange)
	})
}

// ---------------------------------------------------------------------------
// Settings

func (a *app) settingsBody() {
	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
		ui.Column().Style(
			s.Width(s.Fill), s.MinWidth(0), s.Padding(0, 2, 14, 2), s.Gap(12),
		).Children(func() {
			a.connectionCard()
			a.protocolCard()
			a.behaviorCard()
		})
	})
}

func (a *app) behaviorCard() {
	ui.Column().Style(cardStyle, s.Width(s.Fill), s.Padding(16, 20, 18, 20), s.Gap(10)).Children(func() {
		cardHeader("03", "窗口与托盘", func() {
			ui.Text("保存到本机").Style(s.FontSize(10.5), s.FontWeight(s.Medium), s.TextColor(colFaint))
		})
		ui.Text("点击窗口关闭按钮时").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(colTextSoft))

		ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Stretch)).Children(func() {
			a.closeModeCard(closeAsk, "每次询问", "弹出选择框", iconWindow)
			a.closeModeCard(closeToTray, "最小化到系统栏", "后台继续分享", iconMinimize)
			a.closeModeCard(closeQuit, "关闭并退出", "停止全部共享", iconPower)
		})

		ui.Row().Style(s.Width(s.Fill), s.Gap(9), s.Align(s.Center), s.MarginTop(1)).Children(func() {
			ui.Icon(iconLock).Style(s.Width(13), s.Height(13), s.TextColor(colFaint), s.NoShrink(true))
			ui.Text(func() string {
				switch a.closeAction.Get() {
				case closeToTray:
					return "最小化后分享继续在后台运行；右键系统栏图标可重新打开或退出。"
				case closeQuit:
					return "关闭窗口会停止全部共享并退出渡口。"
				default:
					return "关闭时会弹出选择框，可在其中勾选「保存该配置」；现在也会立即保存。"
				}
			}).Style(s.Grow(1), s.MinWidth(0), s.FontSize(10.4), s.TextColor(colMuted), s.SingleLine(true))
			about := actionButton("关于渡口", iconInfo, btnSoft, "关于渡口", "查看版本与项目信息", a.openAboutDialog)
			about.Style(s.Height(32), s.Padding(0, 12), s.Gap(5), s.Radius(9), s.FontSize(11), s.NoShrink(true))
		})
	})
}

func (a *app) closeModeCard(mode, title, desc string, ic *ui.SVG) {
	selected := func() bool { return a.closeAction.Get() == mode }
	ui.ButtonBase().Label(title).Tooltip(title+"："+desc).Checked(selected).
		OnClick(func() { a.setCloseAction(mode) }).
		Style(
			s.Grow(1), s.MinWidth(0), s.Height(70), s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Start),
			s.Gap(10), s.Padding(0, 12), s.Radius(14), s.BorderWidth(1), s.NoShrink(false), s.Cursor(s.CursorPointer),
			ui.Animate(quick),
			s.Background(func() s.Color {
				if selected() {
					return colInkDeep
				}
				return colPaperWarm
			}),
			s.BorderColor(func() s.Color {
				if selected() {
					return colInkDeep
				}
				return colLine
			}),
			s.Hover(s.Y(-2), s.Shadow(cssShadow(7, 16, 0.13))),
			s.Pressed(s.Y(0), s.Scale(0.975)),
			s.Checked(s.Background(colInkDeep), s.BorderColor(colInkDeep), s.Shadow(cssShadow(5, 14, 0.13))),
			s.FocusVisible(s.Shadow(s.BoxShadow{Blur: 0, Spread: 3, Color: s.RGBA(236, 104, 66, 0.24)})),
		).Children(func() {
		ui.Box().Style(
			s.Width(32), s.Height(32), s.Radius(10), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
			s.Background(func() s.Color {
				if selected() {
					return colLime
				}
				return s.Hex("#FBF7EF")
			}), ui.Animate(quick),
		).Children(func() {
			ui.Icon(ic).Style(
				s.Width(17), s.Height(17), ui.Animate(quick),
				s.TextColor(func() s.Color {
					if selected() {
						return colInkDeep
					}
					return colAccentHover
				}),
			)
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(title).Style(
				s.FontSize(12.5), s.FontWeight(s.Semibold), s.SingleLine(true), ui.Animate(quick),
				s.TextColor(func() s.Color {
					if selected() {
						return colSideText
					}
					return colInkDeep
				}),
			)
			ui.Text(desc).Style(
				s.FontSize(9.8), s.SingleLine(true), ui.Animate(quick),
				s.TextColor(func() s.Color {
					if selected() {
						return colSideMuted
					}
					return colMuted
				}),
			)
		})
		ui.Box().Style(
			s.Width(18), s.Height(18), s.Radius(9), s.BorderWidth(1.5), s.Align(s.Center), s.Justify(s.Center),
			s.NoShrink(true), ui.Animate(quick),
			s.BorderColor(func() s.Color {
				if selected() {
					return colLime
				}
				return colLineStrong
			}),
		).Children(func() {
			ui.Show(selected, func() {
				ui.Box().Style(
					// 18px ring minus an even 8px dot leaves exactly 5px on
					// every side, so the selected dot stays optically centred.
					s.Width(8), s.Height(8), s.Radius(4), s.Background(colLime),
					s.Enter(s.Scale(0.2), s.Opacity(0)), ui.Animate(quick),
				)
			})
		})
	})
}

// ---------------------------------------------------------------------------
// Activity (overview preview and the full access log)

func (a *app) logsBody() {
	a.activityCard(true, "访问记录")
}

func (a *app) activityCard(expanded bool, title string) {
	ui.Column().Style(
		cardStyle, s.Grow(1), s.MinHeight(0), s.MinWidth(0), s.Padding(0), s.Gap(0), s.Overflow(s.Clip),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(14, 20, 12, 20), s.Gap(12), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text(title).Style(s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(colInkDeep))
					ui.Row().Style(
						s.Height(20), s.Padding(0, 7), s.Gap(5), s.Align(s.Center), s.Radius(6),
						s.Background(func() s.Color {
							if a.running.Get() {
								return s.RGBA(34, 132, 95, 0.10)
							}
							return s.RGBA(23, 40, 31, 0.06)
						}),
						ui.Animate(quick),
					).Children(func() {
						ui.Box().Style(s.Width(5), s.Height(5), s.Radius(3), s.Background(func() s.Color {
							if a.running.Get() {
								return colSuccess
							}
							return colFaint
						}))
						ui.Text(func() string {
							if a.running.Get() {
								return "实时"
							}
							return "已暂停"
						}).Style(s.FontSize(10), s.FontWeight(s.Semibold), s.TextColor(func() s.Color {
							if a.running.Get() {
								return colSuccess
							}
							return colMuted
						}))
					})
				})
				ui.Show(expanded, func() {
					ui.Text("只记录本次运行；重启服务后会重新计数。").Style(s.FontSize(11.5), s.TextColor(colMuted))
				})
			})

			ui.Spacer()

			ui.Text(func() string {
				return fmt.Sprintf("%d 次响应 · %s", a.requests.Get(), fileserver.FormatBytes(a.bytesOut.Get()))
			}).Style(s.FontSize(11.5), s.TextColor(colTextSoft), s.NoWrap(true))

			ui.ButtonBase().Label("清空访问记录").Tooltip("清空访问记录").Disabled(func() bool { return a.requests.Get() == 0 }).OnClick(a.clearLogs).
				Style(btnBareIcon, s.Width(32), s.Height(32), s.Radius(9)).Children(func() {
				ui.Icon(iconTrash).Style(s.Width(15), s.Height(15))
			})
		})

		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(colLine))

		ui.Box().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Overflow(s.Clip)).Children(func() {
			ui.Show(func() bool { return len(a.logs.Get()) == 0 }, func() {
				ui.Column().Style(
					s.Width(s.Fill), s.Height(s.Fill), s.Padding(12, 20), s.Gap(4), s.Align(s.Center), s.Justify(s.Center),
				).Children(func() {
					ui.Box().Style(
						s.Width(38), s.Height(38), s.Radius(12), s.Background(colPaperWarm), s.Align(s.Center), s.Justify(s.Center),
					).Children(func() {
						ui.Icon(iconActivity).Style(s.Width(18), s.Height(18), s.TextColor(colFaint))
					})
					ui.Text("这里还很安静").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(colTextSoft), s.MarginTop(2))
					ui.Text(func() string {
						if a.running.Get() {
							return "在浏览器中打开地址后，每一次访问都会出现在这里。"
						}
						return "启动服务并打开页面后，访问记录会出现在这里。"
					}).Style(s.FontSize(11.5), s.TextColor(colMuted), s.TextAlign(s.Center))
				})
			})

			ui.Show(func() bool { return len(a.logs.Get()) > 0 }, func() {
				ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Padding(0, 10, 4, 10), s.Gap(0)).Children(func() {
						ui.For(a.logs, func(it logItem) int64 { return it.ID }, func(it logItem) {
							a.logRow(it.Entry, expanded)
						})
					})
				})
			})
		})
	})
}

func (a *app) logRow(e fileserver.LogEntry, expanded bool) {
	ui.Row().Style(
		s.Width(s.Fill), s.Height(45), s.Padding(0, 10), s.Gap(10), s.Align(s.Center),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.RGBA(227, 220, 204, 0.72)),
		s.Hover(s.Background(colPaperWarm)), ui.Animate(quick),
	).Children(func() {
		ui.Box().Style(
			s.Width(38), s.Height(21), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
			s.Background(statusBackground(e.Status)),
		).Children(func() {
			ui.Text(strconv.Itoa(e.Status)).Style(s.Font("monospace"), s.FontSize(10.5), s.FontWeight(s.Bold), s.TextColor(statusForeground(e.Status)))
		})
		ui.Text(e.Method).Style(s.Width(34), s.Font("monospace"), s.FontSize(10), s.FontWeight(s.Semibold), s.TextColor(colFaint), s.NoWrap(true))
		ui.Text(e.Path).Style(s.Grow(1), s.MinWidth(0), s.Font("monospace"), s.FontSize(12), s.TextColor(colText), s.SingleLine(true))
		if expanded {
			ui.Text(e.Client).Style(s.Width(110), s.Font("monospace"), s.FontSize(11), s.TextColor(colMuted), s.SingleLine(true))
		}
		ui.Text(fileserver.FormatBytes(e.Bytes)).Style(s.Width(70), s.TextAlign(s.End), s.Font("monospace"), s.FontSize(11), s.TextColor(colTextSoft), s.NoWrap(true))
		ui.Text(e.Time.Local().Format("15:04:05")).Style(s.Width(60), s.TextAlign(s.End), s.Font("monospace"), s.FontSize(11), s.TextColor(colMuted), s.NoWrap(true))
	})
}

func statusBackground(code int) s.Color {
	switch {
	case code >= 500:
		return s.RGBA(191, 75, 56, 0.15)
	case code >= 400:
		return s.RGBA(236, 104, 66, 0.14)
	case code >= 300:
		return s.RGBA(190, 137, 43, 0.16)
	default:
		return s.RGBA(34, 132, 95, 0.11)
	}
}

func statusForeground(code int) s.Color {
	switch {
	case code >= 500:
		return s.Hex("#A3362A")
	case code >= 400:
		return s.Hex("#C15431")
	case code >= 300:
		return s.Hex("#96651D")
	default:
		return s.Hex("#1F7959")
	}
}

// ---------------------------------------------------------------------------
// File explorer

func (a *app) filesBody() {
	filtered := ui.NewMemoFunc(func() []fileserver.Entry {
		return fileserver.FilterEntries(a.browseEntries.Get(), a.query.Get())
	}, slices.Equal)

	ui.Column().Style(
		cardStyle, s.Grow(1), s.MinHeight(0), s.MinWidth(0), s.Padding(0), s.Gap(0), s.Overflow(s.Clip),
	).Children(func() {
		// Toolbar: breadcrumbs, live filter and refresh.
		ui.Row().Style(s.Width(s.Fill), s.Padding(15, 16, 14, 16), s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Row().Style(
				s.Grow(1), s.MinWidth(0), s.Height(40), s.Padding(0, 8), s.Gap(1), s.Align(s.Center),
				s.Radius(11), s.Background(colPaperWarm), s.BorderWidth(1), s.BorderColor(colLine), s.Overflow(s.Clip),
			).Children(func() {
				ui.For(func() []crumbItem { return a.crumbItems() }, func(c crumbItem) string { return c.Key }, func(c crumbItem) {
					if c.Gap {
						ui.Text("…").Style(s.FontSize(13), s.TextColor(colFaint), s.Padding(0, 5), s.NoShrink(true))
						ui.Icon(iconChevron).Style(s.Width(11), s.Height(11), s.TextColor(colFaint), s.NoShrink(true))
						return
					}
					if c.Current {
						ui.Box().Style(s.Height(30), s.Padding(0, 8), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(false), s.MinWidth(0)).Children(func() {
							ui.Text(c.Label).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(colInkDeep), s.SingleLine(true))
						})
						return
					}
					ui.ButtonBase().Label("返回 "+c.Label).Tooltip("回到「"+c.Label+"」").OnClick(func() { a.browseTo(c.Target) }).Style(
						s.Height(30), s.Padding(0, 8), s.Radius(8), s.Background(s.Transparent), s.TextColor(colMuted),
						s.FontSize(12.5), s.FontWeight(s.Medium), s.Cursor(s.CursorPointer), ui.Animate(quick),
						s.Hover(s.Background(s.RGBA(23, 40, 31, 0.06)), s.TextColor(colInk), s.Y(-1), s.Scale(1.02)),
						s.Pressed(s.Y(0), s.Scale(0.96)),
					).Children(func() {
						ui.Text(c.Label).Style(s.SingleLine(true), s.MaxWidth(145))
					})
					ui.Icon(iconChevron).Style(s.Width(11), s.Height(11), s.TextColor(colFaint), s.NoShrink(true))
				})
			})

			ui.Row().Style(
				s.Width(200), s.Height(40), s.Padding(0, 10), s.Gap(6), s.Align(s.Center), s.NoShrink(true),
				s.Radius(11), s.Background(colPaperWarm), s.BorderWidth(1), s.BorderColor(colLine),
			).Children(func() {
				ui.Icon(iconSearch).Style(s.Width(15), s.Height(15), s.TextColor(colMuted), s.NoShrink(true))
				ui.TextInput(a.query).Placeholder("筛选当前目录…").Label("筛选当前目录").Style(
					s.Grow(1), s.MinWidth(0), s.Height(36), s.Padding(0), s.Background(s.Transparent), s.BorderWidth(0),
					s.FontSize(12.5), s.TextColor(colText),
				)
			})

			ui.ButtonBase().Label("刷新文件列表").Tooltip("刷新文件列表").OnClick(a.refreshFiles).Style(
				btnBareIcon, s.Width(40), s.Height(40), s.Radius(11), s.Background(colPaperWarm),
				s.BorderWidth(1), s.BorderColor(colLine),
				s.Hover(s.Background(colPaperHover)),
			).Children(func() {
				ui.Icon(iconRefresh).Style(s.Width(16), s.Height(16))
			})
		})

		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(colLine))

		// Column headings line up with the fixed columns of each row.
		ui.Row().Style(s.Width(s.Fill), s.Height(35), s.Padding(0, 19, 0, 8), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text("名称").Style(s.Grow(1), s.MinWidth(0), s.FontSize(10.5), s.FontWeight(s.Semibold), s.LetterSpacing(0.7), s.TextColor(colFaint))
			ui.Text("修改时间").Style(s.Width(136), s.FontSize(10.5), s.FontWeight(s.Semibold), s.LetterSpacing(0.7), s.TextColor(colFaint))
			ui.Text("大小").Style(s.Width(84), s.TextAlign(s.End), s.FontSize(10.5), s.FontWeight(s.Semibold), s.LetterSpacing(0.7), s.TextColor(colFaint))
			ui.Box().Style(s.Width(34))
		})
		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(colLine))

		ui.Box().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Overflow(s.Clip)).Children(func() {
			ui.Show(func() bool { return a.browseErr.Get() != "" }, func() {
				a.folderState(iconFolder, "打不开这个文件夹", a.browseErr, "返回共享目录", a.resetBrowse)
			})
			ui.Show(func() bool {
				return a.browseErr.Get() == "" && len(a.browseEntries.Get()) == 0
			}, func() {
				a.folderState(iconFolderOpen, "这个文件夹是空的", "把文件放进这个文件夹，再点右上角的刷新按钮。", "刷新", a.refreshFiles)
			})
			ui.Show(func() bool {
				return a.browseErr.Get() == "" && len(a.browseEntries.Get()) > 0 && len(filtered.Get()) == 0
			}, func() {
				a.folderState(iconSearch, "没有找到匹配的文件", "试试别的关键词，或者清空筛选查看全部内容。", "清空筛选", func() { a.query.Set("") })
			})
			ui.Show(func() bool {
				return a.browseErr.Get() == "" && len(filtered.Get()) > 0
			}, func() {
				ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Padding(6, 8, 8, 8), s.Gap(0)).Children(func() {
						ui.For(filtered, func(e fileserver.Entry) string { return e.Name }, func(e fileserver.Entry) {
							a.fileRow(e)
						})
					})
				})
			})
		})

		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(colLine))
		ui.Row().Style(s.Width(s.Fill), s.Height(42), s.Padding(0, 20), s.Gap(10), s.Align(s.Center), s.Background(colPaperWarm)).Children(func() {
			ui.Text(func() string {
				entries := a.browseEntries.Get()
				if a.browseErr.Get() != "" {
					return "无法列出内容"
				}
				if len(entries) == 0 {
					return "空文件夹"
				}
				q := strings.TrimSpace(a.query.Get())
				if q != "" {
					return fmt.Sprintf("显示 %d / %d 项", len(fileserver.FilterEntries(entries, q)), len(entries))
				}
				dirs, files := 0, 0
				for _, e := range entries {
					if e.IsDir {
						dirs++
					} else {
						files++
					}
				}
				return fmt.Sprintf("共 %d 项 · %d 个文件夹 · %d 个文件", len(entries), dirs, files)
			}).Style(s.FontSize(11.5), s.TextColor(colMuted), s.Grow(1), s.SingleLine(true))
			ui.Icon(iconLock).Style(s.Width(11), s.Height(11), s.TextColor(colFaint))
			ui.Text("只读 · 不会修改文件").Style(s.FontSize(11), s.TextColor(colMuted), s.NoWrap(true))
		})
	})
}

func (a *app) resetBrowse() {
	a.query.Set("")
	a.browseTo("")
}

func (a *app) folderState(ic *ui.SVG, title string, desc any, action string, onAction func()) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(20, 24), s.Gap(5), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		ui.Box().Style(s.Width(52), s.Height(52), s.Radius(16), s.Background(colPaperWarm), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Icon(ic).Style(s.Width(25), s.Height(25), s.TextColor(colFaint))
		})
		ui.Text(title).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(colText), s.MarginTop(4))
		switch d := desc.(type) {
		case string:
			ui.Text(d).Style(s.FontSize(12), s.TextColor(colMuted), s.TextAlign(s.Center))
		case *ui.Signal[string]:
			ui.Text(d).Style(s.FontSize(12), s.TextColor(colMuted), s.TextAlign(s.Center))
		}
		btn := actionButton(action, nil, btnSoft, action, action, onAction)
		btn.Style(s.Height(34), s.Padding(0, 15), s.FontSize(12), s.MarginTop(8))
	})
}

func (a *app) fileRow(e fileserver.Entry) {
	label := "打开文件 " + e.Name
	if e.IsDir {
		label = "进入文件夹 " + e.Name
	}
	ui.Row().Style(
		s.Width(s.Fill), s.Height(52), s.Gap(8), s.Align(s.Center), s.Radius(11),
		s.Hover(s.Background(colPaperWarm)), ui.Animate(quick),
	).Children(func() {
		ui.ButtonBase().Label(label).
			Tooltip(func() string {
				if e.IsDir {
					return "打开文件夹「" + e.Name + "」"
				}
				return "在浏览器中打开「" + e.Name + "」"
			}).
			OnClick(func() { a.openEntry(e) }).
			Style(
				s.Grow(1), s.Shrink(1), s.NoShrink(false), s.MinWidth(0), s.Height(s.Fill),
				s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Start), s.Gap(11),
				s.Padding(0, 8), s.Radius(9), s.Background(s.Transparent), s.TextColor(colInkDeep),
				s.Cursor(s.CursorPointer), ui.Animate(quick), s.Hover(s.X(2)),
				s.Pressed(s.Opacity(0.72), s.Scale(0.995)),
			).Children(func() {
			bg, fg := kindColors(e.Kind)
			ui.Box().Style(s.Width(36), s.Height(36), s.Radius(10), s.NoShrink(true), s.Background(bg), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Icon(kindIcons[e.Kind]).Style(s.Width(18), s.Height(18), s.TextColor(fg))
			})
			ui.Text(e.Name).Style(s.Grow(1), s.MinWidth(0), s.FontSize(13.5), s.FontWeight(s.Medium), s.TextColor(colText), s.SingleLine(true), s.TextAlign(s.Start))
		})

		mod := "—"
		if !e.ModTime.IsZero() {
			mod = e.ModTime.Local().Format("2006-01-02 15:04")
		}
		ui.Text(mod).Style(s.Width(136), s.FontSize(11.5), s.TextColor(colMuted), s.NoWrap(true))

		size := "—"
		if !e.IsDir {
			size = fileserver.FormatBytes(e.Size)
		}
		ui.Text(size).Style(s.Width(84), s.TextAlign(s.End), s.Font("monospace"), s.FontSize(11.5), s.TextColor(colMuted), s.NoWrap(true))

		if e.IsDir {
			ui.Box().Style(s.Width(34), s.Height(34), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Icon(iconChevron).Style(s.Width(14), s.Height(14), s.TextColor(colFaint))
			})
		} else {
			ui.ButtonBase().Label("下载 "+e.Name).Tooltip("下载「"+e.Name+"」").OnClick(func() { a.downloadEntry(e) }).Style(
				btnBareIcon, s.Width(34), s.Height(34), s.Radius(9),
			).Children(func() {
				ui.Icon(iconDownload).Style(s.Width(16), s.Height(16))
			})
		}
	})
}

func kindColors(kind string) (bg, fg s.Color) {
	switch kind {
	case "folder":
		return s.Hex("#FCE8D9"), s.Hex("#D76532")
	case "image":
		return s.Hex("#DDF2EC"), s.Hex("#1E9D86")
	case "video":
		return s.Hex("#FBE5DF"), s.Hex("#E45E45")
	case "audio":
		return s.Hex("#EEE5FA"), s.Hex("#8A5DCF")
	case "pdf":
		return s.Hex("#FBE3E3"), s.Hex("#D94B4B")
	case "doc":
		return s.Hex("#E2EDFC"), s.Hex("#3673D2")
	case "sheet":
		return s.Hex("#DDF2E7"), s.Hex("#249767")
	case "slide":
		return s.Hex("#FCEADB"), s.Hex("#D97732")
	case "archive":
		return s.Hex("#F5ECD5"), s.Hex("#A67C2B")
	case "code":
		return s.Hex("#DDF1F5"), s.Hex("#27889D")
	case "text":
		return s.Hex("#E8EEE9"), s.Hex("#5F7B6C")
	case "exe":
		return s.Hex("#E7EBF1"), s.Hex("#5D7089")
	default:
		return s.Hex("#ECEAE2"), s.Hex("#707D73")
	}
}

// ---------------------------------------------------------------------------
// Phone QR dialog

func (a *app) qrDialog() {
	ui.DialogBase(a.qrOpen, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(6, 20, 16, 0.68)))
		panel.Style(
			s.Width(390), s.Padding(24, 25, 21, 25), s.Radius(24), s.Gap(0),
			s.Background(colPaper), s.BorderWidth(1), s.BorderColor(colLine),
			s.Shadow(s.BoxShadow{Y: 22, Blur: 60, Color: s.RGBA(3, 15, 12, 0.34)}),
			ui.Animate(slow),
			s.Enter(s.Opacity(0), s.Y(10), s.Scale(0.97)),
			s.Exit(s.Opacity(0), s.Y(6), s.Scale(0.98)),
		).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					ui.Text("用手机，扫一下").Style(s.FontSize(22), s.FontWeight(s.Bold), s.TextColor(colInkDeep), s.LetterSpacing(-0.3))
					ui.Text("同一 Wi‑Fi 下，扫码即开").Style(s.FontSize(12), s.TextColor(colMuted))
				})
				ui.ButtonBase().Label("关闭扫码面板").Tooltip("关闭").OnClick(a.closeQRCode).Style(btnBareIcon).Children(func() {
					ui.Icon(iconClose).Style(s.Width(16), s.Height(16))
				})
			})

			ui.Box().Style(
				s.MarginTop(16), s.Padding(10), s.Radius(20), s.Background(colWhite),
				s.BorderWidth(1), s.BorderColor(colLine), s.Align(s.Center), s.Justify(s.Center),
				s.Shadow(cssShadow(6, 18, 0.08)),
			).Children(func() {
				ui.Dynamic(func() {
					if bmp := a.qrImage.Get(); bmp != nil {
						ui.Image(bmp).Style(s.Width(226), s.Height(226), s.Radius(8))
					}
				})
			})

			ui.Row().Style(
				s.Width(s.Fill), s.MarginTop(14), s.Height(44), s.Padding(0, 4, 0, 12), s.Gap(7), s.Align(s.Center),
				s.Radius(12), s.Background(colPaperWarm), s.BorderWidth(1), s.BorderColor(colLine),
			).Children(func() {
				ui.Icon(iconWifi).Style(s.Width(15), s.Height(15), s.TextColor(colAccent), s.NoShrink(true))
				ui.Text(a.qrURL).Style(s.Grow(1), s.MinWidth(0), s.Font("monospace"), s.FontSize(11.5), s.TextColor(colInkDeep), s.SingleLine(true))
				ui.ButtonBase().Label("复制二维码链接").Tooltip("复制二维码链接").OnClick(a.copyQRAddress).Style(
					s.Height(32), s.Padding(0, 10), s.Gap(5), s.Radius(8), s.NoShrink(true),
					s.Background(colInkDeep), s.TextColor(colSideText), s.FontSize(11), s.FontWeight(s.Semibold),
					s.Cursor(s.CursorPointer), ui.Animate(quick),
					s.Hover(s.Background(colInkSoft), s.Y(-1), s.Scale(1.03)), s.Pressed(s.Y(0), s.Scale(0.95)),
				).Children(func() {
					ui.Show(func() bool { return a.copied.Get() != "qr" }, func() {
						ui.Icon(iconCopy).Style(s.Width(12), s.Height(12), s.NoShrink(true))
					})
					ui.Show(func() bool { return a.copied.Get() == "qr" }, func() {
						ui.Icon(iconCheck).Style(s.Width(12), s.Height(12), s.NoShrink(true))
					})
					ui.Text(func() string {
						if a.copied.Get() == "qr" {
							return "已复制"
						}
						return "复制"
					}).Style(s.NoWrap(true))
				})
			})

			ui.Row().Style(s.Width(s.Fill), s.MarginTop(14), s.Gap(6), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				qrStep("1", "扫码打开")
				qrStep("2", "选个视频")
				qrStep("3", "直接播放")
			})

			ui.Row().Style(s.Width(s.Fill), s.MarginTop(12), s.Gap(6), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Icon(iconLock).Style(s.Width(11), s.Height(11), s.TextColor(colFaint))
				ui.Text("仅同一局域网可访问 · 停止服务即失效").Style(s.FontSize(10.5), s.TextColor(colMuted))
			})
		})
	})
}

// animatedCheckbox is the small, springy check control used by the close
// prompt. The label is also the accessible name because CheckboxBase supplies
// the check box behaviour and state.
func animatedCheckbox(checked *ui.Signal[bool], label string) ui.Element {
	return ui.CheckboxBase(checked).Label(label).Style(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(9), s.NoShrink(true), s.Cursor(s.CursorPointer),
	).Children(func() {
		ui.Box().Style(
			s.Width(20), s.Height(20), s.Radius(6), s.BorderWidth(1.5), s.NoShrink(true),
			s.Align(s.Center), s.Justify(s.Center), ui.Animate(quick),
			s.Dynamic(func() s.Attr {
				if checked.Get() {
					return s.Of(s.Background(colAccent), s.BorderColor(colAccent), s.Scale(1.04),
						s.Shadow(cssShadow(3, 7, 0.16)))
				}
				return s.Of(s.Background(colPaper), s.BorderColor(colLineStrong))
			}),
			s.Pressed(s.Scale(0.88)),
		).Children(func() {
			ui.Show(checked, func() {
				ui.Icon(iconCheck).Style(
					s.Width(12), s.Height(12), s.TextColor(colOnAccent), s.NoShrink(true), ui.Animate(quick),
					s.Enter(s.Scale(0.35), s.Opacity(0)),
				)
			})
		})
		ui.Text(label).Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(colText), s.NoWrap(true))
	})
}

func (a *app) closeDialog() {
	ui.DialogBase(a.closeDialogOpen, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(6, 20, 16, 0.66)))
		panel.Label("关闭窗口的方式").Style(
			s.Width(486), s.Padding(24, 25, 21, 25), s.Radius(24), s.Gap(0),
			s.Background(colPaper), s.BorderWidth(1), s.BorderColor(colLine),
			s.Shadow(s.BoxShadow{Y: 22, Blur: 60, Color: s.RGBA(3, 15, 12, 0.36)}),
			ui.Animate(slow), s.Enter(s.Opacity(0), s.Y(12), s.Scale(0.97)), s.Exit(s.Opacity(0), s.Y(8), s.Scale(0.98)),
		).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
				ui.Box().Style(
					s.Width(42), s.Height(42), s.Radius(13), s.Background(colInkDeep),
					s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
				).Children(func() {
					ui.Icon(iconMinimize).Style(s.Width(21), s.Height(21), s.TextColor(colLime))
				})
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					ui.Text("关闭时，渡口去哪儿？").Style(s.FontSize(21), s.FontWeight(s.Bold), s.TextColor(colInkDeep), s.LetterSpacing(-0.3))
					ui.Text("留在系统栏继续分享，或者收好所有连接后退出。").Style(s.FontSize(12), s.TextColor(colMuted), s.SingleLine(true))
				})
				ui.ButtonBase().Label("关闭提示框").Tooltip("关闭提示，返回窗口").OnClick(a.closeClosePrompt).Style(btnBareIcon).
					Children(func() { ui.Icon(iconClose).Style(s.Width(15), s.Height(15)) })
			})

			ui.Column().Style(s.Width(s.Fill), s.Gap(9), s.MarginTop(18)).Children(func() {
				ui.ButtonBase().Label("最小化到系统栏").Tooltip("隐藏窗口，分享服务继续在后台运行").
					OnClick(func() { a.confirmCloseChoice(closeToTray) }).
					Style(
						s.Width(s.Fill), s.Height(74), s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Start),
						s.Gap(12), s.Padding(0, 14), s.Radius(15), s.Background(colInkDeep), s.TextColor(colSideText),
						s.Cursor(s.CursorPointer), ui.Animate(quick),
						s.Hover(s.Background(colInkSoft), s.Y(-2), s.Scale(1.008), s.Shadow(cssShadow(8, 18, 0.16))),
						s.Pressed(s.Y(0), s.Scale(0.985)),
					).Children(func() {
					ui.Box().Style(
						s.Width(38), s.Height(38), s.Radius(11), s.Background(s.RGBA(217, 243, 106, 0.12)),
						s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
					).Children(func() {
						ui.Icon(iconMinimize).Style(s.Width(20), s.Height(20), s.TextColor(colLime))
					})
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
						ui.Text("最小化到系统栏").Style(s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(colSideText))
						ui.Text("隐藏窗口，分享服务继续在后台运行").Style(s.FontSize(10.6), s.TextColor(s.RGBA(244, 239, 226, 0.65)))
					})
					ui.Icon(iconArrowRight).Style(s.Width(16), s.Height(16), s.TextColor(colLime), s.NoShrink(true))
				})

				ui.ButtonBase().Label("关闭应用").Tooltip("停止全部共享并退出渡口").
					OnClick(func() { a.confirmCloseChoice(closeQuit) }).
					Style(
						s.Width(s.Fill), s.Height(70), s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Start),
						s.Gap(12), s.Padding(0, 14), s.Radius(15), s.Background(colPaperWarm), s.TextColor(colText),
						s.BorderWidth(1), s.BorderColor(colLine), s.Cursor(s.CursorPointer), ui.Animate(quick),
						s.Hover(s.Background(colDangerBg), s.BorderColor(colDangerLine), s.Y(-2), s.Scale(1.008), s.Shadow(cssShadow(7, 16, 0.11))),
						s.Pressed(s.Y(0), s.Scale(0.985)),
					).Children(func() {
					ui.Box().Style(
						s.Width(38), s.Height(38), s.Radius(11), s.Background(s.Hex("#F8E1D8")),
						s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
					).Children(func() {
						ui.Icon(iconPower).Style(s.Width(19), s.Height(19), s.TextColor(colDanger))
					})
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
						ui.Text("关闭应用").Style(s.FontSize(13.5), s.FontWeight(s.Bold), s.TextColor(colInkDeep))
						ui.Text("停止所有共享，并退出渡口").Style(s.FontSize(10.6), s.TextColor(colMuted))
					})
					ui.Icon(iconArrowRight).Style(s.Width(16), s.Height(16), s.TextColor(colDanger), s.NoShrink(true))
				})
			})

			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(colLine), s.MarginTop(16), s.MarginBottom(12))

			ui.Row().Style(s.Width(s.Fill), s.Align(s.End), s.Gap(12)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(5)).Children(func() {
					animatedCheckbox(a.closeRemember, "保存该配置")
					ui.Text("默认勾选；之后可在「设置 → 窗口与托盘」中修改。").Style(s.FontSize(10.2), s.TextColor(colMuted), s.SingleLine(true))
				})
				cancel := actionButton("取消", nil, btnSoft, "取消关闭", "不关闭窗口，继续留在渡口", a.closeClosePrompt)
				cancel.Style(s.Height(34), s.Padding(0, 16), s.FontSize(12), s.NoShrink(true))
			})
		})
	})
}

func (a *app) aboutDialog() {
	ui.DialogBase(a.aboutOpen, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(6, 20, 16, 0.66)))
		panel.Label("关于渡口").Style(
			s.Width(448), s.Padding(25, 26, 22, 26), s.Radius(24), s.Gap(0),
			s.Background(colPaper), s.BorderWidth(1), s.BorderColor(colLine),
			s.Shadow(s.BoxShadow{Y: 22, Blur: 60, Color: s.RGBA(3, 15, 12, 0.36)}),
			ui.Animate(slow), s.Enter(s.Opacity(0), s.Y(12), s.Scale(0.97)), s.Exit(s.Opacity(0), s.Y(8), s.Scale(0.98)),
		).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(14)).Children(func() {
				ui.Image(appLogoBitmap()).Fit(ui.Contain).Style(s.Width(62), s.Height(62), s.NoShrink(true))
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2), s.MarginTop(4)).Children(func() {
					ui.Text("ABOUT DUKOU").Style(s.FontSize(8.5), s.FontWeight(s.Bold), s.LetterSpacing(1.5), s.TextColor(colAccent))
					ui.Text("渡口").Style(s.FontSize(27), s.FontWeight(s.Bold), s.TextColor(colInkDeep), s.LetterSpacing(0.4))
					ui.Row().Style(s.Gap(7), s.Align(s.Center), s.MarginTop(2)).Children(func() {
						ui.Box().Style(
							s.Height(21), s.Padding(0, 7), s.Radius(6), s.Background(colInkDeep),
							s.Align(s.Center), s.Justify(s.Center),
						).Children(func() {
							ui.Text("v"+appVersion).Style(s.Font("monospace"), s.FontSize(9.5), s.FontWeight(s.Semibold), s.TextColor(colLime))
						})
						ui.Text("本地文件服务器").Style(s.FontSize(11), s.TextColor(colMuted))
					})
				})
				ui.ButtonBase().Label("关闭关于面板").Tooltip("关闭").OnClick(func() { a.aboutOpen.Set(false) }).Style(btnBareIcon).
					Children(func() { ui.Icon(iconClose).Style(s.Width(15), s.Height(15)) })
			})

			ui.Text("把这一隅，分享出去。").Style(
				s.FontSize(17), s.FontWeight(s.Bold), s.TextColor(colInkDeep), s.MarginTop(17),
			)
			ui.Text("通过 HTTP、NFS 与 DLNA / UPnP，把一个文件夹只读分享给浏览器、手机、电视与播放器。轻巧、原生，数据不离开这台电脑。").Style(
				s.FontSize(12), s.TextColor(colTextSoft), s.MarginTop(5),
			)

			ui.Row().Style(s.Width(s.Fill), s.Gap(7), s.MarginTop(13)).Children(func() {
				aboutChip("HTTP 浏览器")
				aboutChip("NFS 挂载")
				aboutChip("DLNA / UPnP")
			})

			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(colLine), s.MarginTop(17), s.MarginBottom(12))

			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
				ui.Column().Style(s.Grow(1), s.Gap(1)).Children(func() {
					ui.Text("MITNC-1.0 · © 2026 Dukou").Style(s.FontSize(10.5), s.FontWeight(s.Medium), s.TextColor(colTextSoft))
					ui.Text("MyGo 原生界面 · 只读共享，不修改任何文件").Style(s.FontSize(9.8), s.TextColor(colFaint))
				})
				close := actionButton("关闭", nil, btnInk, "关闭关于窗口", "关闭关于渡口", func() { a.aboutOpen.Set(false) })
				close.Style(s.Height(34), s.Padding(0, 16), s.FontSize(12), s.NoShrink(true))
			})
		})
	})
}

func aboutChip(text string) {
	ui.Box().Style(
		s.Height(25), s.Padding(0, 9), s.Radius(8), s.Background(colPaperWarm),
		s.BorderWidth(1), s.BorderColor(colLine), s.Align(s.Center), s.Justify(s.Center),
	).Children(func() {
		ui.Text(text).Style(s.FontSize(10.3), s.FontWeight(s.Medium), s.TextColor(colTextSoft), s.NoWrap(true))
	})
}

func qrStep(number, text string) {
	ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
		ui.Box().Style(s.Width(18), s.Height(18), s.Radius(9), s.Background(colPaperWarm), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Text(number).Style(s.Font("monospace"), s.FontSize(9.5), s.FontWeight(s.Bold), s.TextColor(colAccent))
		})
		ui.Text(text).Style(s.FontSize(11), s.TextColor(colTextSoft), s.NoWrap(true))
	})
}
