package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sync"
	"syscall"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"dukou/internal/fileserver"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	opts, err := parseCLI(args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(stdout, usageText())
			return 0
		}
		fmt.Fprintln(stderr, "参数有误："+err.Error())
		fmt.Fprintln(stderr)
		fmt.Fprint(stderr, usageText())
		return 2
	}
	if opts.help {
		fmt.Fprint(stdout, usageText())
		return 0
	}
	if opts.version {
		fmt.Fprintf(stdout, "%s %s\n", appName, appVersion)
		return 0
	}

	storePath := settingsFilePath()
	stored, loadErr := loadSettings(storePath)
	if loadErr != nil {
		fmt.Fprintln(stderr, "提示："+loadErr.Error()+"，本次使用默认设置。")
		stored = defaultSettings()
	}
	cfg := resolveInitial(opts, stored)

	if opts.headless {
		return runHeadless(cfg, stdout, stderr)
	}
	return runDesktop(cfg, storePath, stored.CloseAction, stderr)
}

// runHeadless is the python -m http.server style mode: a foreground read-only
// HTTP server with a compact request log, stopped by Ctrl+C.
func runHeadless(cfg fileserver.Config, stdout, stderr io.Writer) int {
	m := fileserver.NewManager()
	var outMu sync.Mutex
	m.SetOnLog(func(e fileserver.LogEntry) {
		outMu.Lock()
		defer outMu.Unlock()
		fmt.Fprintf(stdout, "%s  %-15s  %-4s  %3d  %9s  %s\n",
			e.Time.Local().Format("15:04:05"), e.Client, e.Method, e.Status, humanBytes(e.Bytes), e.Path)
	})
	st, err := m.Start(cfg)
	if err != nil {
		fmt.Fprintln(stderr, "启动失败："+fileserver.FriendlyError(err))
		return 1
	}
	defer m.Stop()

	outMu.Lock()
	fmt.Fprintf(stdout, "%s · 只读文件服务已启动\n", appName)
	fmt.Fprintf(stdout, "  共享目录  %s\n", st.Root)
	fmt.Fprintf(stdout, "  本机访问  %s\n", st.LocalURL)
	if st.LAN {
		if len(st.LANURLs) == 0 {
			fmt.Fprintln(stdout, "  局域网    已允许，但没有检测到可用的局域网地址")
		} else {
			for i, u := range st.LANURLs {
				label := "  局域网    "
				if i > 0 {
					label = "            "
				}
				fmt.Fprintf(stdout, "%s%s\n", label, u)
			}
		}
	}
	if st.ShowHidden {
		fmt.Fprintln(stdout, "  隐藏文件  显示")
	}
	if st.NFS {
		fmt.Fprintf(stdout, "  NFS 共享  %s  (NFSv3 / NFSv4.0，只读)\n", st.NFSURL)
		if st.NFSWarning != "" {
			fmt.Fprintf(stdout, "  NFS 提示  %s\n", st.NFSWarning)
		}
	}
	if st.DLNA {
		fmt.Fprintf(stdout, "  DLNA/UPnP %s\n", st.DLNALocation)
	}
	fmt.Fprintln(stdout, "按 Ctrl+C 停止服务。")
	outMu.Unlock()

	// A portable streaming implementation can run without a desktop session.
	// Derive a context that closes on SIGINT or SIGTERM.
	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	<-sigCh
	signal.Stop(sigCh)
	_ = m.Stop()
	fmt.Fprintln(stdout, "服务已停止。")
	return 0
}

func humanBytes(n int64) string { return fileserver.FormatBytes(n) }

// runDesktop opens the native MyGo window. The server starts before the first
// frame so the app is immediately usable; if anything fails, the error banner
// and a disabled URL make it clear that nothing is being served.
func runDesktop(cfg fileserver.Config, storePath, closeAction string, stderr io.Writer) int {
	a := newApp(cfg, storePath)
	a.closeAction.Set(normalizeCloseAction(closeAction))
	a.chooseDirectory = a.dialogPickDirectory
	a.openExternal = func(target string) error { return mygo.Shell.OpenExternal(target) }
	a.openFolder = func(dir string) error { return mygo.Shell.OpenPath(dir) }
	a.quitApp = mygo.App.Quit

	// One desktop instance owns the ports and settings at a time. Launching
	// the app again brings the existing window forward.
	if !mygo.App.RequestSingleInstanceLock() {
		return 0
	}
	mygo.App.OnSecondInstance(func(_ []string, _ string) {
		a.showMainWindow()
	})
	mygo.App.OnBeforeQuit(func(_ *mygo.QuitEvent) {
		a.detach()
		_ = a.srv.Stop()
	})
	mygo.App.OnWillQuit(func(_ *mygo.QuitEvent) {
		a.closeTrayMenu()
		if a.tray != nil {
			a.tray.Destroy()
		}
	})
	mygo.App.WhenReady(func() {
		_ = a.startServer()
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:           appName + " · 本地文件服务器",
			Width:           1240,
			Height:          840,
			MinWidth:        1040,
			MinHeight:       740,
			StateKey:        "main",
			BackgroundColor: "#F3EEE3",
			Content:         ui.View(a.view),
		})
		a.win = win
		a.showMain = func() {
			if a.win == nil {
				return
			}
			a.win.Restore()
			a.win.Show()
			a.win.Focus()
		}
		a.hideMain = func() {
			if a.win != nil {
				a.win.Hide()
			}
		}
		win.OnClose(a.onWindowClose)
		a.installTray(stderr)
		// Coming back from Explorer or a browser is a natural moment to pick
		// up files that were just added, renamed or deleted.
		win.OnFocus(func() {
			if a.ctx != nil {
				a.refreshDirSummary()
				a.refreshFiles()
			}
		})
	})
	if err := mygo.App.Run(); err != nil {
		fmt.Fprintln(stderr, "应用退出："+err.Error())
		a.detach()
		_ = a.srv.Stop()
		return 1
	}
	a.detach()
	_ = a.srv.Stop()
	return 0
}
