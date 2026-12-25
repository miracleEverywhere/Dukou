package main

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/skip2/go-qrcode"

	"dukou/internal/fileserver"
)

const (
	tabOverview = "overview"
	tabFiles    = "files"
	tabLogs     = "logs"
	tabSettings = "settings"

	maxLogItems    = 140
	logQueueLength = 2048
	toastLifetime  = 3600 * time.Millisecond
)

type logItem struct {
	ID    int64
	Entry fileserver.LogEntry
}

type dirStats struct {
	Dirs      int
	Files     int
	TotalSize int64
	OK        bool
}

type crumbItem struct {
	Key     string
	Label   string
	Target  string
	Current bool
	// Gap marks the ellipsis that stands for folders omitted from a long trail.
	Gap bool
}

// app is the window's model. Every value the interface displays lives in one
// of its signals; handlers are its methods. It also owns the HTTP server and
// bridges request logs from the server goroutines to the main thread.
type app struct {
	win        *mygo.Window
	ctx        *ui.Context
	srv        *fileserver.Manager
	configPath string
	// Controlled overrides flow through to every Apply call (tests use them to
	// avoid well-known ports); normal launches leave all four empty.
	nfsListen           string
	portmapListen       string
	dlnaDiscoveryListen string
	dlnaBaseURL         string

	// Server settings and live state.
	running    *ui.Signal[bool]
	root       *ui.Signal[string]
	portText   *ui.Signal[string]
	activePort *ui.Signal[int]
	lan        *ui.Signal[bool]
	showHidden *ui.Signal[bool]
	lanURLs    *ui.Signal[[]string]
	nfs        *ui.Signal[bool]
	dlna       *ui.Signal[bool]
	nfsURL     *ui.Signal[string]
	nfsWarning *ui.Signal[string]
	lastError  *ui.Signal[string]

	// Navigation and feedback.
	tab    *ui.Signal[string]
	copied *ui.Signal[string]

	// Activity feed, kept newest first.
	logs       *ui.Signal[[]logItem]
	requests   *ui.Signal[int]
	bytesOut   *ui.Signal[int64]
	logCh      chan fileserver.LogEntry
	stopCh     chan struct{}
	stopOnce   sync.Once
	logSeq     int64
	dirSummary *ui.Signal[dirStats]

	// In-app file explorer.
	browsePath    *ui.Signal[string]
	browseEntries *ui.Signal[[]fileserver.Entry]
	browseErr     *ui.Signal[string]
	query         *ui.Signal[string]

	// Phone QR dialog.
	qrOpen  *ui.Signal[bool]
	qrURL   *ui.Signal[string]
	qrImage *ui.Signal[*ui.Bitmap]

	// Window behavior and the About panel. closeAction is one of closeAsk,
	// closeToTray or closeQuit. The first close shows the prompt; a saved
	// choice is applied directly on later closes.
	closeAction     *ui.Signal[string]
	closeRemember   *ui.Signal[bool]
	closeDialogOpen *ui.Signal[bool]
	aboutOpen       *ui.Signal[bool]

	// Desktop integrations. installTray creates these in the running app;
	// the callbacks stay injectable so tests never touch a real tray/window.
	tray     *mygo.Tray
	trayMenu *mygo.Window
	showMain func()
	hideMain func()
	quitApp  func()

	// Injectable desktop actions make the view testable without native chrome.
	chooseDirectory func() (string, error)
	openExternal    func(string) error
	openFolder      func(string) error
}

func newApp(initial fileserver.Config, configPath string) *app {
	if strings.TrimSpace(initial.Root) == "" {
		initial.Root = "."
	}
	if abs, err := filepath.Abs(initial.Root); err == nil {
		initial.Root = filepath.Clean(abs)
	}
	if initial.Port < 0 || initial.Port > 65535 {
		initial.Port = fileserver.DefaultPort
	}
	srv := fileserver.NewManager()
	a := &app{
		srv:                 srv,
		configPath:          configPath,
		nfsListen:           initial.NFSListen,
		portmapListen:       initial.PortmapListen,
		dlnaDiscoveryListen: initial.DLNADiscoveryListen,
		dlnaBaseURL:         initial.DLNABaseURL,

		running:    ui.NewSignal(false),
		root:       ui.NewSignal(initial.Root),
		portText:   ui.NewSignal(strconv.Itoa(initial.Port)),
		activePort: ui.NewSignal(initial.Port),
		lan:        ui.NewSignal(initial.LAN),
		showHidden: ui.NewSignal(initial.ShowHidden),
		lanURLs:    ui.NewSignalFunc([]string(nil), slices.Equal),
		nfs:        ui.NewSignal(initial.NFS),
		dlna:       ui.NewSignal(initial.DLNA),
		nfsURL:     ui.NewSignal(""),
		nfsWarning: ui.NewSignal(""),
		lastError:  ui.NewSignal(""),

		tab:    ui.NewSignal(tabOverview),
		copied: ui.NewSignal(""),

		logs: ui.NewSignalFunc([]logItem(nil), func(a, b []logItem) bool {
			return slices.EqualFunc(a, b, func(x, y logItem) bool { return x.ID == y.ID })
		}),
		requests:   ui.NewSignal(0),
		bytesOut:   ui.NewSignal(int64(0)),
		logCh:      make(chan fileserver.LogEntry, logQueueLength),
		stopCh:     make(chan struct{}),
		dirSummary: ui.NewSignal(dirStats{}),

		browsePath:    ui.NewSignal(""),
		browseEntries: ui.NewSignalFunc([]fileserver.Entry(nil), slices.Equal),
		browseErr:     ui.NewSignal(""),
		query:         ui.NewSignal(""),

		qrOpen:  ui.NewSignal(false),
		qrURL:   ui.NewSignal(""),
		qrImage: ui.NewSignal[*ui.Bitmap](nil),

		closeAction:     ui.NewSignal(closeAsk),
		closeRemember:   ui.NewSignal(true),
		closeDialogOpen: ui.NewSignal(false),
		aboutOpen:       ui.NewSignal(false),

		openExternal: func(string) error { return nil },
		openFolder:   func(string) error { return nil },
	}
	srv.SetOnLog(func(entry fileserver.LogEntry) {
		// Never wait for the interface here: this runs on the HTTP request's
		// goroutine, and a slow UI must not slow down a video stream.
		select {
		case a.logCh <- entry:
		default:
		}
	})
	a.refreshDirSummary()
	a.refreshFiles()
	return a
}

// pumpLogs moves request records to the main thread. It stops when the view
// goes away, so a closed window leaves no goroutine behind.
func (a *app) pumpLogs(c *ui.Context) {
	for {
		select {
		case entry := <-a.logCh:
			c.Post(func() { a.addLog(entry) })
		case <-a.stopCh:
			return
		}
	}
}

func (a *app) detach() {
	a.stopOnce.Do(func() {
		a.srv.SetOnLog(nil)
		close(a.stopCh)
	})
}

func (a *app) addLog(entry fileserver.LogEntry) {
	a.logSeq++
	item := logItem{ID: a.logSeq, Entry: entry}
	next := make([]logItem, 0, min(len(a.logs.Peek())+1, maxLogItems))
	next = append(next, item)
	for _, old := range a.logs.Peek() {
		if len(next) >= maxLogItems {
			break
		}
		next = append(next, old)
	}
	a.logs.Set(next)
	a.requests.Update(func(n int) int { return n + 1 })
	a.bytesOut.Update(func(n int64) int64 { return n + entry.Bytes })
}

func (a *app) clearLogs() {
	a.logs.Set(nil)
	a.requests.Set(0)
	a.bytesOut.Set(0)
}

func (a *app) resetRunStats() {
	a.clearLogs()
drain:
	for {
		select {
		case <-a.logCh:
			continue
		default:
			break drain
		}
	}
}

func (a *app) refreshDirSummary() {
	entries, err := fileserver.ListDir(a.root.Peek(), "", a.showHidden.Peek())
	if err != nil {
		a.dirSummary.Set(dirStats{})
		return
	}
	sum := fileserver.Summarize(entries)
	a.dirSummary.Set(dirStats{Dirs: sum.Dirs, Files: sum.Files, TotalSize: sum.TotalSize, OK: true})
}

func (a *app) refreshFiles() {
	entries, err := fileserver.ListDir(a.root.Peek(), a.browsePath.Peek(), a.showHidden.Peek())
	if err != nil {
		a.browseEntries.Set(nil)
		if errors.Is(err, os.ErrPermission) {
			a.browseErr.Set("没有权限读取这个文件夹。请检查权限，或返回共享目录。")
		} else {
			a.browseErr.Set("这个文件夹可能已被移动或删除。返回共享目录后再试试。")
		}
		return
	}
	a.browseEntries.Set(entries)
	a.browseErr.Set("")
}

func (a *app) refreshRootViews() {
	a.refreshDirSummary()
	a.refreshFiles()
}

func (a *app) saveCurrent() {
	cfg := fileserver.Config{
		Root:                a.root.Peek(),
		Port:                a.activePort.Peek(),
		LAN:                 a.lan.Peek(),
		ShowHidden:          a.showHidden.Peek(),
		NFS:                 a.nfs.Peek(),
		DLNA:                a.dlna.Peek(),
		NFSListen:           a.nfsListen,
		PortmapListen:       a.portmapListen,
		DLNADiscoveryListen: a.dlnaDiscoveryListen,
		DLNABaseURL:         a.dlnaBaseURL,
	}
	_ = savePreferences(a.configPath, cfg, a.closeAction.Peek())
}

func (a *app) notify(title, desc, typ string) {
	if a.ctx == nil {
		return
	}
	a.ctx.AddToast(ui.Toast{Title: title, Description: desc, Type: typ, Timeout: toastLifetime})
}

func (a *app) setError(msg string) { a.lastError.Set(msg) }
func (a *app) clearError()         { a.lastError.Set("") }

func (a *app) startConfig() (fileserver.Config, error) {
	port, err := parsePortInput(a.portText.Peek())
	if err != nil {
		return fileserver.Config{}, err
	}
	cfg := fileserver.Config{
		Root:                a.root.Peek(),
		Port:                port,
		LAN:                 a.lan.Peek(),
		ShowHidden:          a.showHidden.Peek(),
		NFS:                 a.nfs.Peek(),
		DLNA:                a.dlna.Peek(),
		NFSListen:           a.nfsListen,
		PortmapListen:       a.portmapListen,
		DLNADiscoveryListen: a.dlnaDiscoveryListen,
		DLNABaseURL:         a.dlnaBaseURL,
	}
	if _, err := fileserver.NormalizeConfig(cfg); err != nil {
		return cfg, errors.New(fileserver.FriendlyError(err))
	}
	return cfg, nil
}

// appliedConfig is the configuration currently in force (or last applied
// while stopped). It deliberately does not read the editable port box, so an
// invalid half-typed port cannot break unrelated actions such as changing
// folder or toggling hidden files.
func (a *app) appliedConfig() fileserver.Config {
	return fileserver.Config{
		Root:                a.root.Peek(),
		Port:                a.activePort.Peek(),
		LAN:                 a.lan.Peek(),
		ShowHidden:          a.showHidden.Peek(),
		NFS:                 a.nfs.Peek(),
		DLNA:                a.dlna.Peek(),
		NFSListen:           a.nfsListen,
		PortmapListen:       a.portmapListen,
		DLNADiscoveryListen: a.dlnaDiscoveryListen,
		DLNABaseURL:         a.dlnaBaseURL,
	}
}

// syncLiveState copies a live server status into the UI signals. updatePort
// is false when an attempted port edit just failed: the user's typed value
// stays in the box so it can be corrected, while the live port stays unchanged.
func (a *app) syncLiveState(st fileserver.Status, updatePort bool) {
	if !st.Running {
		return
	}
	a.running.Set(true)
	if st.Root != "" {
		a.root.Set(st.Root)
	}
	a.activePort.Set(st.Port)
	if updatePort {
		a.portText.Set(strconv.Itoa(st.Port))
	}
	a.lan.Set(st.LAN)
	a.showHidden.Set(st.ShowHidden)
	a.lanURLs.Set(st.LANURLs)
	a.nfs.Set(st.NFS)
	a.dlna.Set(st.DLNA)
	a.nfsURL.Set(st.NFSURL)
	a.nfsWarning.Set(st.NFSWarning)
}

// clearLiveConnection mirrors an ended service. Preferences and the chosen
// port stay intact, but nothing may keep advertising a stale address.
func (a *app) clearLiveConnection() {
	a.running.Set(false)
	a.lanURLs.Set(nil)
	a.nfsURL.Set("")
	a.nfsWarning.Set("")
}

// startServer starts the HTTP file server from the stopped state.
func (a *app) startServer() error {
	cfg, err := a.startConfig()
	if err != nil {
		a.running.Set(false)
		msg := err.Error()
		a.setError(msg)
		a.notify("无法启动服务", msg, "error")
		return err
	}
	st, err := a.srv.Apply(cfg)
	if err != nil {
		if live := a.srv.Status(); live.Running {
			a.syncLiveState(live, false)
		} else {
			a.clearLiveConnection()
		}
		msg := fileserver.FriendlyError(err)
		a.setError(msg)
		a.notify("无法启动服务", msg, "error")
		return err
	}
	a.syncLiveState(st, true)
	a.clearError()
	a.resetRunStats()
	a.refreshDirSummary()
	a.saveCurrent()
	return nil
}

func (a *app) stopServer() {
	_ = a.srv.Stop()
	a.clearLiveConnection()
	a.qrOpen.Set(false)
	a.copied.Set("")
	a.clearError()
	a.saveCurrent()
	a.notify("服务已停止", "连接已关闭，文件回到仅本机可见的状态。", "")
}

func (a *app) toggleServer() {
	if a.running.Peek() {
		a.stopServer()
		return
	}
	_ = a.startServer()
}

// applyPort validates the port box and applies it. While running, a busy new
// port leaves the old server untouched and explains what happened.
func (a *app) applyPort() {
	port, err := parsePortInput(a.portText.Peek())
	if err != nil {
		a.setError(err.Error())
		a.notify("端口没有更改", err.Error(), "error")
		return
	}
	if !a.running.Peek() {
		a.activePort.Set(port)
		a.portText.Set(strconv.Itoa(port))
		a.clearError()
		a.saveCurrent()
		if port == 0 {
			a.notify("端口已设置", "下次启动时会自动选择一个空闲端口。", "")
		} else {
			a.notify("端口已设置", fmt.Sprintf("下次启动将监听 %d 端口。", port), "")
		}
		return
	}

	cfg := a.appliedConfig()
	cfg.Port = port
	st, err := a.srv.Apply(cfg)
	if err != nil {
		msg := fileserver.FriendlyError(err)
		if live := a.srv.Status(); live.Running {
			a.syncLiveState(live, false)
			msg += fmt.Sprintf(" 当前服务仍运行在 %d 端口。", live.Port)
		} else {
			a.clearLiveConnection()
		}
		a.setError(msg)
		a.notify("端口没有更改", msg, "error")
		return
	}
	a.syncLiveState(st, true)
	a.clearError()
	a.saveCurrent()
	a.notify("端口已更新", fmt.Sprintf("现在通过 http://127.0.0.1:%d/ 访问。", st.Port), "")
}

// applyLAN reacts to the LAN switch. While running it rebinds the listener;
// if that fails, the old binding is restored and the switch rolls back.
func (a *app) applyLAN() {
	on := a.lan.Peek()
	prevNFS, prevDLNA := a.nfs.Peek(), a.dlna.Peek()
	if !on && (prevNFS || prevDLNA) {
		// NFS and DLNA are LAN-only. Closing the LAN exposure also closes
		// both satellite protocols; their switches roll back on failure.
		a.nfs.Set(false)
		a.dlna.Set(false)
	}
	if !a.running.Peek() {
		a.clearError()
		a.saveCurrent()
		if on {
			a.notify("局域网访问已允许", "下次启动后，同一网络的设备即可访问。", "")
		} else if prevNFS || prevDLNA {
			a.notify("已设为仅本机访问", "NFS 与 DLNA 共享也一并关闭，只有这台电脑可以访问文件。", "")
		} else {
			a.notify("已设为仅本机访问", "只有这台电脑可以打开文件。", "")
		}
		return
	}
	st, err := a.srv.Apply(a.appliedConfig())
	if err != nil {
		msg := fileserver.FriendlyError(err)
		if live := a.srv.Status(); live.Running {
			a.syncLiveState(live, false)
		} else {
			a.lan.Set(!on)
			a.nfs.Set(prevNFS)
			a.dlna.Set(prevDLNA)
			a.clearLiveConnection()
		}
		a.setError(msg)
		a.notify("设置未生效", msg, "error")
		return
	}
	a.syncLiveState(st, false)
	a.clearError()
	a.saveCurrent()
	if !on {
		if prevNFS || prevDLNA {
			a.notify("已切回仅本机访问", "NFS 与 DLNA 共享也一并关闭，现在只有这台电脑可以打开文件。", "")
		} else {
			a.notify("已切回仅本机访问", "现在只有这台电脑可以打开文件。", "")
		}
		return
	}
	if len(st.LANURLs) > 0 {
		a.notify("局域网访问已开启", "手机连接同一 Wi-Fi 后访问 "+st.LANURLs[0], "")
	} else {
		a.notify("局域网访问已开启", "没有检测到可用的局域网地址，请检查网络连接。", "")
	}
}

// applyShowHidden reacts to the hidden-files switch. The HTTP server applies
// the filter too, so hidden paths are not reachable when the switch is off.
func (a *app) applyShowHidden() {
	on := a.showHidden.Peek()
	if a.running.Peek() {
		st, err := a.srv.Apply(a.appliedConfig())
		if err != nil {
			msg := fileserver.FriendlyError(err)
			if live := a.srv.Status(); live.Running {
				a.syncLiveState(live, false)
			} else {
				a.showHidden.Set(!on)
				a.clearLiveConnection()
			}
			a.setError(msg)
			a.notify("设置未生效", msg, "error")
			return
		}
		a.syncLiveState(st, false)
	}
	a.clearError()
	a.refreshRootViews()
	a.saveCurrent()
	if on {
		a.notify("已显示隐藏文件", "以 . 开头的文件和文件夹现在也会被列出。", "")
	} else {
		a.notify("已隐藏点文件", "以 . 开头的文件和文件夹不再出现在列表里。", "")
	}
}

// applyProtocol reacts to one of the two network-share switches. Either switch
// implies LAN access: enabling it also flips the LAN switch on, and a failed
// apply restores all three signals to the running server's actual state.
func (a *app) applyProtocol(which string) {
	var enabled, prevNFS, prevDLNA bool
	if which == "NFS" {
		enabled = a.nfs.Peek()
		prevNFS, prevDLNA = !enabled, a.dlna.Peek()
	} else {
		enabled = a.dlna.Peek()
		prevNFS, prevDLNA = a.nfs.Peek(), !enabled
	}
	prevLAN := a.lan.Peek()
	if enabled && !a.lan.Peek() {
		a.lan.Set(true)
	}
	label := "NFS 共享"
	if which == "DLNA" {
		label = "DLNA / UPnP"
	}
	if !a.running.Peek() {
		a.clearError()
		a.saveCurrent()
		if enabled {
			a.notify(label+"已启用", "下次启动服务后，"+label+"就会对局域网开放。", "")
		} else {
			a.notify(label+"已关闭", "下次启动服务后将不再提供"+label+"。", "")
		}
		return
	}
	st, err := a.srv.Apply(a.appliedConfig())
	if err != nil {
		msg := fileserver.FriendlyError(err)
		if live := a.srv.Status(); live.Running {
			a.syncLiveState(live, false)
		} else {
			a.nfs.Set(prevNFS)
			a.dlna.Set(prevDLNA)
			a.lan.Set(prevLAN)
			a.clearLiveConnection()
		}
		a.setError(msg)
		a.notify(label+"没有生效", msg, "error")
		return
	}
	a.syncLiveState(st, false)
	a.clearError()
	a.saveCurrent()
	if !enabled {
		a.notify(label+"已关闭", "局域网中的设备不再能通过"+label+"访问共享目录。", "")
		return
	}
	switch which {
	case "NFS":
		if a.nfsWarning.Peek() != "" {
			a.notify("NFS 共享已开启", "NFSv4 可直接连接 "+a.nfsURL.Peek()+"；端口 111 的自动发现不可用。", "")
		} else {
			a.notify("NFS 共享已开启", "挂载地址 "+a.nfsURL.Peek(), "")
		}
	case "DLNA":
		a.notify("DLNA / UPnP 已开启", "同一局域网里的电视与播放器可以发现「"+fileserver.DisplayName(a.root.Peek())+"」媒体库。", "")
	}
}

func (a *app) applyNFS()  { a.applyProtocol("NFS") }
func (a *app) applyDLNA() { a.applyProtocol("DLNA") }

func (a *app) localURL() string {
	// Get subscribes when this is evaluated by a binding, and simply reads the
	// value when a handler calls it.
	return fmt.Sprintf("http://127.0.0.1:%d/", a.activePort.Get())
}

func (a *app) openBrowser() {
	if !a.running.Peek() {
		a.notify("服务还没启动", "先点右上角的「启动服务」，再打开浏览器。", "error")
		return
	}
	target := a.localURL()
	if err := a.openExternal(target); err != nil {
		msg := "无法打开默认浏览器：" + err.Error()
		a.setError(msg)
		a.notify("没有打开浏览器", msg, "error")
	}
}

func (a *app) openRootFolder() {
	root := a.root.Peek()
	if err := a.openFolder(root); err != nil {
		msg := "无法打开文件管理器：" + err.Error()
		a.setError(msg)
		a.notify("没有打开文件夹", msg, "error")
	}
}

// pickRoot opens the system folder chooser off the main thread; the native
// dialog blocks until the user answers.
func (a *app) pickRoot() {
	c := a.ctx
	if c == nil || a.chooseDirectory == nil {
		return
	}
	go func() {
		selected, err := a.chooseDirectory()
		c.Post(func() {
			if err != nil {
				msg := "无法打开文件夹选择器：" + err.Error()
				a.setError(msg)
				a.notify("没有打开文件夹选择器", msg, "error")
				return
			}
			if selected == "" {
				return // canceled
			}
			a.changeRoot(selected)
		})
	}()
}

// dialogPickDirectory is the real folder picker used by the desktop app.
func (a *app) dialogPickDirectory() (string, error) {
	start := a.root.Peek()
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:            a.win,
		Title:             "选择要共享的文件夹",
		DefaultPath:       start,
		ButtonLabel:       "共享这个文件夹",
		Directory:         true,
		CreateDirectories: true,
	})
	if err != nil {
		return "", err
	}
	if len(paths) == 0 {
		return "", nil
	}
	return paths[0], nil
}

// changeRoot validates and switches the served folder. If running, it also
// restarts the HTTP server on the new root without changing the port.
func (a *app) changeRoot(selected string) {
	norm, err := fileserver.NormalizeConfig(fileserver.Config{Root: selected, Port: 0})
	if err != nil {
		msg := fileserver.FriendlyError(err)
		a.setError(msg)
		a.notify("没有切换文件夹", msg, "error")
		return
	}
	if sameDir(a.root.Peek(), norm.Root) {
		a.browseTo("")
		a.clearError()
		return
	}
	if a.running.Peek() {
		cfg := a.appliedConfig()
		cfg.Root = norm.Root
		st, err := a.srv.Apply(cfg)
		if err != nil {
			if live := a.srv.Status(); live.Running {
				a.syncLiveState(live, false)
			} else {
				a.clearLiveConnection()
			}
			msg := fileserver.FriendlyError(err)
			a.setError(msg)
			a.notify("没有切换文件夹", msg, "error")
			return
		}
		a.syncLiveState(st, true)
	} else {
		a.root.Set(norm.Root)
	}
	a.browsePath.Set("")
	a.query.Set("")
	a.clearError()
	a.refreshRootViews()
	a.saveCurrent()
	a.notify("已切换共享目录", "现在分享的是「"+fileserver.DisplayName(norm.Root)+"」。", "")
}

func (a *app) selectTab(id string) {
	if a.tab.Peek() == id {
		return
	}
	a.tab.Set(id)
	if id == tabFiles {
		a.refreshFiles()
	}
}

func (a *app) browseTo(rel string) {
	rel = strings.Trim(rel, "/")
	a.browsePath.Set(rel)
	a.query.Set("")
	a.refreshFiles()
}

func (a *app) enterFolder(name string) {
	next := name
	if cur := a.browsePath.Peek(); cur != "" {
		next = path.Join(cur, name)
	}
	a.browsePath.Set(next)
	a.query.Set("")
	a.refreshFiles()
}

func (a *app) fileURL(rel string) string {
	base := fmt.Sprintf("http://127.0.0.1:%d", a.activePort.Peek())
	escaped := (&url.URL{Path: "/" + strings.TrimPrefix(rel, "/")}).EscapedPath()
	return base + escaped
}

// openEntry enters a folder in the explorer, or opens a file in the default
// browser where its type is handled natively (video playback, images, PDFs).
func (a *app) openEntry(e fileserver.Entry) {
	if e.IsDir {
		a.enterFolder(e.Name)
		return
	}
	if !a.running.Peek() {
		a.notify("服务还没启动", "启动服务后，文件才能在浏览器中打开。", "error")
		return
	}
	rel := e.Name
	if cur := a.browsePath.Peek(); cur != "" {
		rel = cur + "/" + e.Name
	}
	if err := a.openExternal(a.fileURL(rel)); err != nil {
		msg := "无法打开默认浏览器：" + err.Error()
		a.setError(msg)
		a.notify("没有打开文件", msg, "error")
	}
}

// downloadURL is used by the explorer's download action.
func (a *app) downloadURL(e fileserver.Entry) string {
	rel := e.Name
	if cur := a.browsePath.Peek(); cur != "" {
		rel = cur + "/" + e.Name
	}
	return a.fileURL(rel) + "?download=1"
}

func (a *app) downloadEntry(e fileserver.Entry) {
	if !a.running.Peek() {
		a.notify("服务还没启动", "启动服务后才能下载文件。", "error")
		return
	}
	if err := a.openExternal(a.downloadURL(e)); err != nil {
		msg := "无法打开下载：" + err.Error()
		a.setError(msg)
		a.notify("没有开始下载", msg, "error")
	}
}

func (a *app) copyValue(key, value, title string) {
	if a.ctx == nil || value == "" {
		return
	}
	a.ctx.WriteClipboard(value)
	a.copied.Set(key)
	a.notify(title, value, "")
	k := key
	a.ctx.After(1600*time.Millisecond, func() {
		if a.copied.Peek() == k {
			a.copied.Set("")
		}
	})
}

func (a *app) copyLocalAddress() {
	if !a.running.Peek() {
		return
	}
	a.copyValue("local", a.localURL(), "访问地址已复制")
}

func (a *app) copyLANAddress() {
	urls := a.lanURLs.Peek()
	if len(urls) == 0 {
		a.notify("没有可复制的地址", "未检测到可用的局域网地址，请检查网络连接。", "error")
		return
	}
	a.copyValue("lan", urls[0], "局域网地址已复制")
}

func (a *app) copyNFSAddress() {
	if !a.running.Peek() || !a.nfs.Peek() {
		a.notify("NFS 还没有开启", "打开「NFS」开关并启动服务后，就能复制挂载地址。", "error")
		return
	}
	if target := a.nfsURL.Peek(); target != "" {
		a.copyValue("nfs", target, "NFS 挂载地址已复制")
	}
}

func (a *app) copyQRAddress() {
	if target := a.qrURL.Peek(); target != "" {
		a.copyValue("qr", target, "扫码链接已复制")
	}
}

// showQRCode builds a crisp QR code locally and opens the scan dialog. This is
// the quickest path from the desktop to a phone's browser over the same Wi-Fi.
func (a *app) showQRCode() {
	if !a.running.Peek() {
		a.notify("服务还没启动", "启动并开启局域网访问后，才能用手机扫码。", "error")
		return
	}
	if !a.lan.Peek() {
		a.notify("先开启局域网访问", "打开「允许局域网访问」后，手机才能连接到这台电脑。", "error")
		return
	}
	urls := a.lanURLs.Peek()
	if len(urls) == 0 {
		a.notify("没有可用的局域网地址", "请确认电脑已连接 Wi-Fi 或网线，然后重新开启局域网访问。", "error")
		return
	}
	target := urls[0]
	png, err := qrcode.Encode(target, qrcode.Medium, 640)
	if err != nil {
		a.notify("没有生成二维码", err.Error(), "error")
		return
	}
	bmp, err := ui.DecodeBitmap(png)
	if err != nil {
		a.notify("没有生成二维码", err.Error(), "error")
		return
	}
	a.qrURL.Set(target)
	a.qrImage.Set(bmp.Pixelated())
	a.qrOpen.Set(true)
}

func (a *app) closeQRCode() { a.qrOpen.Set(false) }

// crumbItems returns the breadcrumb trail for the explorer. Deep trails keep
// the root, an ellipsis and the last two folders so the trail always fits.
func (a *app) crumbItems() []crumbItem {
	root := a.root.Peek()
	rel := a.browsePath.Get()
	items := []crumbItem{{
		Key:   fmt.Sprintf("root|%t|%s", rel == "", root),
		Label: fileserver.DisplayName(root), Target: "", Current: rel == "",
	}}
	if rel == "" {
		return items
	}
	parts := strings.Split(rel, "/")
	start := 0
	if len(parts) > 2 {
		start = len(parts) - 2
		items = append(items, crumbItem{Key: fmt.Sprintf("gap|%d", start), Gap: true, Target: ""})
	}
	for i := start; i < len(parts); i++ {
		target := strings.Join(parts[:i+1], "/")
		items = append(items, crumbItem{
			Key:     fmt.Sprintf("crumb|%d|%s|%t", i, target, i == len(parts)-1),
			Label:   parts[i],
			Target:  target,
			Current: i == len(parts)-1,
		})
	}
	return items
}
