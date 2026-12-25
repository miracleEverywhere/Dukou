package main

import "github.com/egoist/mygo"

// onWindowClose applies the remembered window-close behavior. The close
// button is the only caller that reaches the prompt; an application quit
// (tray "退出", the close prompt, shutdown) arrives with Quitting set and is
// always allowed through.
func (a *app) onWindowClose(e *mygo.CloseEvent) {
	if e.Quitting {
		return
	}
	switch normalizeCloseAction(a.closeAction.Peek()) {
	case closeToTray:
		e.PreventDefault()
		a.minimizeMainWindow()
	case closeQuit:
		e.PreventDefault()
		a.quitApplication()
	default:
		e.PreventDefault()
		a.openClosePrompt()
	}
}

func (a *app) openClosePrompt() {
	a.aboutOpen.Set(false)
	a.closeRemember.Set(true) // "保存该配置" starts checked on every prompt.
	a.closeDialogOpen.Set(true)
}

func (a *app) closeClosePrompt() {
	a.closeDialogOpen.Set(false)
}

// confirmCloseChoice performs the action selected in the close prompt. The
// choice is stored only when "保存该配置" is checked; otherwise the next
// close button press asks again.
func (a *app) confirmCloseChoice(mode string) {
	mode = normalizeCloseAction(mode)
	remember := a.closeRemember.Peek()
	a.closeDialogOpen.Set(false)
	if mode == closeAsk {
		return
	}
	if remember {
		a.closeAction.Set(mode)
		a.saveCurrent()
	}
	if mode == closeToTray {
		a.minimizeMainWindow()
		return
	}
	a.quitApplication()
}

// setCloseAction is used by the Settings page. It changes the preference
// immediately, persists it, and explains the new behavior.
func (a *app) setCloseAction(mode string) {
	mode = normalizeCloseAction(mode)
	if a.closeAction.Peek() == mode {
		return
	}
	a.closeAction.Set(mode)
	a.saveCurrent()
	switch mode {
	case closeToTray:
		a.notify("关闭按钮已改为最小化", "点击关闭后，渡口会留在系统栏继续分享。", "")
	case closeQuit:
		a.notify("关闭按钮已改为退出", "点击关闭后，所有共享会停止，渡口随之退出。", "")
	default:
		a.notify("关闭按钮已改为每次询问", "下次关闭时，会再次让你选择关闭或最小化。", "")
	}
}

func (a *app) minimizeMainWindow() {
	if a.hideMain != nil {
		a.hideMain()
		return
	}
	if a.win != nil {
		a.win.Hide()
	}
}

func (a *app) showMainWindow() {
	a.closeTrayMenu()
	if a.showMain != nil {
		a.showMain()
		return
	}
	if a.win != nil {
		a.win.Restore()
		a.win.Show()
		a.win.Focus()
	}
}

func (a *app) openAboutDialog() {
	a.closeDialogOpen.Set(false)
	a.qrOpen.Set(false)
	a.aboutOpen.Set(true)
}

func (a *app) openAboutFromTray() {
	a.showMainWindow()
	a.openAboutDialog()
}

func (a *app) quitApplication() {
	a.closeTrayMenu()
	if a.quitApp != nil {
		a.quitApp()
		return
	}
	if a.win != nil {
		mygo.App.Quit()
	}
}
