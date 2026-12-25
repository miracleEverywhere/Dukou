package main

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dukou/internal/fileserver"
)

const testDLNADevicePath = "/.dukou/dlna/device.xml"

func writeFixture(t *testing.T, name string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func makeLibrary(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeFixture(t, filepath.Join(root, "Movies", "Arrival.mp4"), []byte(strings.Repeat("video-bytes-", 80)))
	writeFixture(t, filepath.Join(root, "Movies", "Trailer.webm"), []byte("webm trailer"))
	writeFixture(t, filepath.Join(root, "Docs", "welcome.md"), []byte("# 欢迎来到渡口\n"))
	writeFixture(t, filepath.Join(root, "Docs", "notes.txt"), []byte("remember the tide"))
	writeFixture(t, filepath.Join(root, "Music", "night.mp3"), []byte("fake mp3 content"))
	writeFixture(t, filepath.Join(root, "cover.jpg"), []byte("fake jpg"))
	writeFixture(t, filepath.Join(root, ".env"), []byte("SECRET_TOKEN=hidden"))
	if err := os.MkdirAll(filepath.Join(root, "Empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	return root
}

type testUI struct {
	a      *app
	tt     *ui.Tester
	opened []string
}

func newTestUI(t *testing.T, root string) *testUI {
	t.Helper()
	a := newApp(fileserver.Config{Root: root, Port: 0}, "")
	u := &testUI{a: a}
	a.openExternal = func(target string) error {
		u.opened = append(u.opened, target)
		return nil
	}
	a.openFolder = func(dir string) error {
		return nil
	}
	a.chooseDirectory = func() (string, error) { return "", nil }
	tt := ui.NewTester(a.view, 1240, 840)
	t.Cleanup(func() {
		tt.Close()
		a.detach()
		_ = a.srv.Stop()
	})
	u.tt = tt
	return u
}

// uiEventual pumps frames until cond holds or a real-time deadline expires.
// The wait is for goroutines started by handlers (the folder picker and the
// request-log pump), not for UI animations, which use the tester's clock.
func (u *testUI) eventual(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		u.tt.Frame()
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s\ntexts: %q\nlast error: %q", what, u.tt.Texts(), u.a.lastError.Peek())
		}
		runtime.Gosched()
		time.Sleep(2 * time.Millisecond)
	}
}

func (u *testUI) assertClean(t *testing.T) {
	t.Helper()
	if got := u.tt.Untracked(); len(got) > 0 {
		t.Errorf("signals read once outside a binding: %v", got)
	}
	if got := u.tt.StaticEffects(); len(got) > 0 {
		t.Errorf("effects that read no signal: %v", got)
	}
	if got := u.tt.OwnedWrites(); len(got) > 0 {
		t.Errorf("signals written from a binding or component body: %v", got)
	}
	if got := u.tt.DisposedMemos(); len(got) > 0 {
		t.Errorf("memos used after their component was disposed: %v", got)
	}
}

func httpGetStatus(t *testing.T, url string) (int, string) {
	t.Helper()
	client := &http.Client{Timeout: 2 * time.Second}
	res, err := client.Get(url)
	if err != nil {
		return 0, err.Error()
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(body)
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func TestOverviewInitialStateAndAccessibility(t *testing.T) {
	root := makeLibrary(t)
	u := newTestUI(t, root)

	for _, want := range []string{
		"渡口", "LOCAL FILE HARBOR", "总览", "文件", "访问记录", "设置",
		"把这一隅，分享出去。", "服务未启动", "启动服务",
		"浏览器访问地址", "http://127.0.0.1:0/",
		"共享目录", "http://", filepath.Base(root),
		"4 个文件夹 · 1 个文件 · 8 B",
		"实时访问", "这里还很安静",
	} {
		if !u.tt.HasText(want) {
			t.Errorf("initial overview does not show %q\ntexts: %q", want, u.tt.Texts())
		}
	}
	// The disabled URL is dimmed, but the virtual clipboard is still empty.
	if got := u.tt.Clipboard(); got != "" {
		t.Errorf("clipboard should start empty, got %q", got)
	}
	if err := u.tt.Click("打开浏览器"); err == nil && u.a.running.Peek() {
		t.Errorf("open browser should be disabled before start, opened=%v", u.opened)
	}
	clickSettings(t, u.tt)
	for _, want := range []string{
		"连接设置", "监听端口", "应用", "允许局域网访问", "显示隐藏文件",
		"共享协议", "NFS", "DLNA / UPnP", "窗口与托盘",
		"每次询问", "最小化到系统栏", "关闭并退出", "关于渡口",
	} {
		if !u.tt.HasText(want) {
			t.Errorf("settings page does not show %q\ntexts: %q", want, u.tt.Texts())
		}
	}
	u.assertClean(t)
}

func TestStartServeLogsCopyAndStop(t *testing.T) {
	root := makeLibrary(t)
	u := newTestUI(t, root)

	if err := u.tt.Click("启动服务"); err != nil {
		t.Fatalf("start click: %v", err)
	}
	if !u.a.running.Peek() {
		t.Fatalf("server did not start; error=%q", u.a.lastError.Peek())
	}
	port := u.a.activePort.Peek()
	if port == 0 {
		t.Fatal("ephemeral port was not resolved")
	}
	url := fmt.Sprintf("http://127.0.0.1:%d/", port)
	if !u.tt.HasText(url) || !u.tt.HasText("停止服务") || !u.tt.HasText("仅本机可访问") {
		t.Errorf("running overview missing live state\ntexts: %q", u.tt.Texts())
	}
	if u.tt.HasText("服务未启动") {
		t.Error("stopped chip is still shown")
	}
	if got := u.a.portText.Peek(); got != strconv.Itoa(port) {
		t.Errorf("port box = %q, want actual port %d", got, port)
	}

	// The server really serves files on the displayed port.
	status, body := httpGetStatus(t, fmt.Sprintf("%sMovies/Arrival.mp4", url))
	if status != http.StatusOK || !strings.HasPrefix(body, "video-bytes-") {
		t.Fatalf("served status=%d body prefix=%q", status, body[:min(len(body), 30)])
	}

	// Open the browser through the injected shell and verify the target.
	if err := u.tt.Click("打开浏览器"); err != nil {
		t.Fatalf("open browser: %v", err)
	}
	if got := u.opened; len(got) != 1 || got[0] != url {
		t.Errorf("opened URLs = %v, want [%s]", got, url)
	}

	// Copy changes the button label and the clipboard, then resets on timer.
	if err := u.tt.Click("复制访问地址"); err != nil {
		t.Fatalf("copy address: %v", err)
	}
	if got := u.tt.Clipboard(); got != url {
		t.Errorf("clipboard = %q, want %q", got, url)
	}
	if !u.tt.HasText("已复制") {
		t.Errorf("button did not acknowledge copy: %q", u.tt.Texts())
	}
	u.tt.Advance(2 * time.Second)
	if u.tt.Clipboard() != url {
		t.Error("clipboard should remain after the acknowledgement resets")
	}
	if u.tt.HasText("复制地址") == false {
		t.Errorf("copy button label did not reset")
	}

	// ServeContent logs the request; the pump posts it to the main thread.
	u.eventual(t, "activity log row", func() bool {
		return len(u.a.logs.Peek()) == 1 && u.tt.HasText("/Movies/Arrival.mp4")
	})
	if !u.tt.HasText("1 次响应") || !u.tt.HasText("200") {
		t.Errorf("activity summary did not update\ntexts: %q", u.tt.Texts())
	}
	if got := u.a.bytesOut.Peek(); got != int64(len(strings.Repeat("video-bytes-", 80))) {
		t.Errorf("bytes served counter = %d", got)
	}

	// Stop releases the port immediately.
	if err := u.tt.Click("停止服务"); err != nil {
		t.Fatalf("stop click: %v", err)
	}
	if u.a.running.Peek() {
		t.Error("server still running after stop click")
	}
	if !u.tt.HasText("服务未启动") || !u.tt.HasText("启动服务") {
		t.Errorf("stopped state not reflected\ntexts: %q", u.tt.Texts())
	}
	if status, _ := httpGetStatus(t, url); status != 0 {
		t.Errorf("port still answered after stop with status %d", status)
	}
	// History is kept while stopped, and the live badge is paused.
	if !u.tt.HasText("已暂停") || !u.tt.HasText("/Movies/Arrival.mp4") {
		t.Errorf("log history not visible while paused\ntexts: %q", u.tt.Texts())
	}
	u.assertClean(t)
}

func TestPortValidationBusyPortAndErrorBanner(t *testing.T) {
	root := makeLibrary(t)
	u := newTestUI(t, root)
	if err := u.tt.Click("启动服务"); err != nil {
		t.Fatal(err)
	}
	clickSettings(t, u.tt)
	oldPort := u.a.activePort.Peek()
	oldURL := u.a.localURL()

	// Occupy another port, then ask the running server to move there.
	blocker, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Close()
	busy := blocker.Addr().(*net.TCPAddr).Port
	u.a.portText.Set(strconv.Itoa(busy))
	u.tt.Frame()
	if err := u.tt.Click("应用端口"); err != nil {
		t.Fatalf("apply port click: %v", err)
	}
	if u.a.lastError.Peek() == "" || !strings.Contains(u.a.lastError.Peek(), "占用") {
		t.Errorf("busy-port error not explained: %q", u.a.lastError.Peek())
	}
	if !strings.Contains(u.a.lastError.Peek(), "当前服务仍运行在") {
		t.Errorf("error should say the old server remains: %q", u.a.lastError.Peek())
	}
	if !u.a.running.Peek() || u.a.activePort.Peek() != oldPort {
		t.Errorf("failed port change disturbed running state: running=%v port=%d", u.a.running.Peek(), u.a.activePort.Peek())
	}
	if status, _ := httpGetStatus(t, oldURL+"cover.jpg"); status != http.StatusOK {
		t.Errorf("old server stopped serving after failed port change: %d", status)
	}
	if !u.tt.HasText("出了点小状况") || !u.tt.HasText("当前服务仍运行在") {
		t.Errorf("error banner not shown\ntexts: %q", u.tt.Texts())
	}
	// The editable port keeps what the user typed so it can be corrected.
	if got := u.a.portText.Peek(); got != strconv.Itoa(busy) {
		t.Errorf("port box changed on failure: %q", got)
	}

	if err := u.tt.Click("关闭提示"); err != nil {
		t.Fatalf("dismiss error: %v", err)
	}
	if u.a.lastError.Peek() != "" || u.tt.HasText("出了点小状况") {
		t.Errorf("error banner did not dismiss: %q", u.a.lastError.Peek())
	}

	// Non-numeric and out-of-range input is rejected with a helpful message.
	for _, input := range []string{"abc", "70000", "-1", ""} {
		u.a.portText.Set(input)
		u.tt.Frame()
		if err := u.tt.Click("应用端口"); err != nil {
			t.Fatalf("apply %q: %v", input, err)
		}
		if !strings.Contains(u.a.lastError.Peek(), "端口") {
			t.Errorf("invalid input %q produced unhelpful error %q", input, u.a.lastError.Peek())
		}
		if u.a.activePort.Peek() != oldPort || !u.a.running.Peek() {
			t.Errorf("invalid input %q changed active state", input)
		}
	}

	// A free new port succeeds and the old port is released.
	newPort := freePort(t)
	u.a.portText.Set(strconv.Itoa(newPort))
	u.tt.Frame()
	if err := u.tt.Click("应用端口"); err != nil {
		t.Fatalf("apply free port: %v", err)
	}
	if u.a.lastError.Peek() != "" {
		t.Fatalf("unexpected error applying free port: %q", u.a.lastError.Peek())
	}
	if u.a.activePort.Peek() != newPort {
		t.Fatalf("active port = %d, want %d", u.a.activePort.Peek(), newPort)
	}
	if got := u.a.portText.Peek(); got != strconv.Itoa(newPort) {
		t.Errorf("port box = %q, want %d", got, newPort)
	}
	newURL := fmt.Sprintf("http://127.0.0.1:%d/", newPort)
	if !u.tt.HasText(newURL) {
		t.Errorf("displayed URL did not change to %s\ntexts: %q", newURL, u.tt.Texts())
	}
	if status, _ := httpGetStatus(t, newURL+"cover.jpg"); status != http.StatusOK {
		t.Errorf("new port does not serve: %d", status)
	}
	if status, _ := httpGetStatus(t, oldURL); status != 0 {
		t.Errorf("old port still answers after move: %d", status)
	}
	u.assertClean(t)
}

func TestKeyboardShortcuts(t *testing.T) {
	root := makeLibrary(t)
	u := newTestUI(t, root)
	// Cmd/Ctrl+1..3 switch workspace pages.
	u.tt.Key(ui.Cmd, ui.Key2)
	if u.a.tab.Peek() != tabFiles || !u.tt.HasText("文件，各有归处。") {
		t.Fatalf("Ctrl/Cmd+2 did not open files: tab=%q texts=%q", u.a.tab.Peek(), u.tt.Texts())
	}
	u.tt.Key(ui.Cmd, ui.Key3)
	if u.a.tab.Peek() != tabLogs || !u.tt.HasText("每一次靠岸，都有迹可循。") {
		t.Fatalf("Ctrl/Cmd+3 did not open logs: tab=%q", u.a.tab.Peek())
	}
	u.tt.Key(ui.Cmd, ui.Key1)
	if u.a.tab.Peek() != tabOverview {
		t.Fatalf("Ctrl/Cmd+1 did not return to overview: %q", u.a.tab.Peek())
	}
	u.tt.Key(ui.Cmd, ui.KeyComma)
	if u.a.tab.Peek() != tabSettings || !u.tt.HasText("窗口与托盘") {
		t.Fatalf("Ctrl/Cmd+, did not open settings: tab=%q texts=%q", u.a.tab.Peek(), u.tt.Texts())
	}
	// Cmd/Ctrl+Enter starts and stops the server.
	u.tt.Key(ui.Cmd, ui.KeyEnter)
	if !u.a.running.Peek() {
		t.Fatalf("Ctrl/Cmd+Enter did not start: %q", u.a.lastError.Peek())
	}
	u.tt.Key(ui.Cmd, ui.KeyEnter)
	if u.a.running.Peek() {
		t.Fatal("Ctrl/Cmd+Enter did not stop")
	}
	u.assertClean(t)
}

func TestLANSwitchRollsBackWhenPortAlreadyInUse(t *testing.T) {
	if runtime.GOOS != "windows" && testing.Short() {
		t.Skip("network-binding test skipped in short mode")
	}
	root := makeLibrary(t)
	u := newTestUI(t, root)
	if err := u.tt.Click("启动服务"); err != nil {
		t.Fatal(err)
	}
	clickSettings(t, u.tt)
	port := u.a.activePort.Peek()
	// Exclusively hold the 0.0.0.0 address so binding it fails. This simulates
	// a firewall/policy or another program that allows loopback but not LAN.
	blocker, err := net.Listen("tcp4", fmt.Sprintf("0.0.0.0:%d", port))
	if err != nil {
		t.Skipf("cannot bind wildcard probe on this machine: %v", err)
	}
	defer blocker.Close()
	if err := u.tt.Click("允许局域网访问"); err != nil {
		t.Fatalf("toggle LAN: %v", err)
	}
	if u.a.lastError.Peek() == "" {
		t.Fatal("expected LAN bind failure to be reported")
	}
	if u.a.lan.Peek() {
		t.Errorf("LAN switch should roll back to off (error: %s)", u.a.lastError.Peek())
	}
	if !u.a.running.Peek() || u.a.activePort.Peek() != port {
		t.Errorf("old loopback server not restored: running=%v port=%d", u.a.running.Peek(), u.a.activePort.Peek())
	}
	if status, _ := httpGetStatus(t, u.a.localURL()+"cover.jpg"); status != http.StatusOK {
		t.Errorf("restored server does not answer on loopback: %d", status)
	}
	if !u.tt.HasText("出了点小状况") {
		t.Errorf("rollback error not shown in banner\ntexts: %q", u.tt.Texts())
	}
	// Releasing the wildcard blocker lets the toggle succeed.
	_ = blocker.Close()
	_ = u.tt.Click("允许局域网访问")
	if u.a.lastError.Peek() != "" || !u.a.lan.Peek() {
		t.Fatalf("LAN enable should succeed after blocker closed: err=%q lan=%v", u.a.lastError.Peek(), u.a.lan.Peek())
	}
	if status, _ := httpGetStatus(t, u.a.localURL()+"cover.jpg"); status != http.StatusOK {
		t.Errorf("LAN-bound server should also answer on loopback: %d", status)
	}
	// Turning it off returns to loopback only.
	if err := u.tt.Click("允许局域网访问"); err != nil {
		t.Fatal(err)
	}
	if u.a.lan.Peek() || u.a.lastError.Peek() != "" {
		t.Errorf("LAN disable failed: lan=%v err=%q", u.a.lan.Peek(), u.a.lastError.Peek())
	}
	u.assertClean(t)
}

func TestHiddenFilesToggle(t *testing.T) {
	root := makeLibrary(t)
	u := newTestUI(t, root)
	if err := u.tt.Click("启动服务"); err != nil {
		t.Fatal(err)
	}
	clickSettings(t, u.tt)
	base := u.a.localURL()
	if status, _ := httpGetStatus(t, base+".env"); status != http.StatusNotFound {
		t.Fatalf("hidden file status before toggle = %d, want 404", status)
	}
	if err := u.tt.Click("显示隐藏文件"); err != nil {
		t.Fatalf("enable hidden files: %v", err)
	}
	if !u.a.showHidden.Peek() {
		t.Fatalf("hidden switch did not turn on: err=%q", u.a.lastError.Peek())
	}
	if info, ok := u.tt.AccessByRole(ui.RoleSwitch, "显示隐藏文件"); !ok || !info.Checked {
		t.Error("switch accessibility state is not checked")
	}
	if status, body := httpGetStatus(t, base+".env"); status != http.StatusOK || !strings.Contains(body, "SECRET_TOKEN") {
		t.Errorf("hidden file after toggle: status=%d body=%q", status, body)
	}
	u.tt.Key(ui.Cmd, ui.Key1)
	if !u.tt.HasText("4 个文件夹 · 2 个文件 · 27 B") {
		t.Errorf("directory summary should count .env now\ntexts: %q", u.tt.Texts())
	}
	// Explorer (even while on another tab) sees hidden files after switching.
	u.tt.Key(ui.Cmd, ui.Key2)
	if !u.tt.HasText(".env") {
		t.Errorf("explorer should list .env when enabled\ntexts: %q", u.tt.Texts())
	}
	u.tt.Key(ui.Cmd, ui.KeyComma)
	if u.a.tab.Peek() != tabSettings {
		t.Fatalf("Ctrl/Cmd+, did not return to settings: %q", u.a.tab.Peek())
	}

	if err := u.tt.Click("显示隐藏文件"); err != nil {
		t.Fatalf("disable hidden files: %v", err)
	}
	if u.a.showHidden.Peek() {
		t.Fatalf("hidden switch did not turn off: err=%q", u.a.lastError.Peek())
	}
	if status, _ := httpGetStatus(t, base+".env"); status != http.StatusNotFound {
		t.Errorf("hidden file still served after disabling: %d", status)
	}
	u.tt.Key(ui.Cmd, ui.Key1)
	if !u.tt.HasText("4 个文件夹 · 1 个文件 · 8 B") {
		t.Errorf("directory summary should exclude .env again\ntexts: %q", u.tt.Texts())
	}
	u.assertClean(t)
}

func TestFolderPickerChangesRootWhileRunning(t *testing.T) {
	root := makeLibrary(t)
	second := t.TempDir()
	writeFixture(t, filepath.Join(second, "fresh-song.mp4"), []byte("new root video"))
	writeFixture(t, filepath.Join(second, "readme.txt"), []byte("another folder"))
	u := newTestUI(t, root)
	if err := u.tt.Click("启动服务"); err != nil {
		t.Fatal(err)
	}
	base := u.a.localURL()
	port := u.a.activePort.Peek()

	u.a.chooseDirectory = func() (string, error) { return second, nil }
	if err := u.tt.Click("更换目录"); err != nil {
		t.Fatalf("pick folder: %v", err)
	}
	u.eventual(t, "new shared root", func() bool { return u.a.root.Peek() == second })
	if !u.a.running.Peek() || u.a.activePort.Peek() != port {
		t.Errorf("root switch should keep the running server on port %d: running=%v port=%d", port, u.a.running.Peek(), u.a.activePort.Peek())
	}
	if !u.tt.HasText(filepath.Base(second)) || !u.tt.HasText("0 个文件夹 · 2 个文件 · 28 B") {
		t.Errorf("summary did not update for new folder\ntexts: %q", u.tt.Texts())
	}
	if status, body := httpGetStatus(t, base+"fresh-song.mp4"); status != http.StatusOK || string(body) != "new root video" {
		t.Errorf("new root not served: status=%d body=%q", status, body)
	}
	if status, _ := httpGetStatus(t, base+"cover.jpg"); status != http.StatusNotFound {
		t.Errorf("old root still served after switch: %d", status)
	}
	u.eventual(t, "first root request log", func() bool { return len(u.a.logs.Peek()) >= 1 })

	// Explorer opens the new root, not the old one.
	u.tt.Key(ui.Cmd, ui.Key2)
	if !u.tt.HasText("fresh-song.mp4") || u.tt.HasText("cover.jpg") {
		t.Errorf("explorer shows wrong folder\ntexts: %q", u.tt.Texts())
	}

	// A picker error is reported without disturbing the running server.
	u.a.chooseDirectory = func() (string, error) { return "", fmt.Errorf("picker unavailable") }
	u.tt.Key(ui.Cmd, ui.Key1)
	if err := u.tt.Click("更换目录"); err != nil {
		t.Fatal(err)
	}
	u.eventual(t, "picker error banner", func() bool { return strings.Contains(u.a.lastError.Peek(), "picker unavailable") })
	if !u.a.running.Peek() || u.a.root.Peek() != second {
		t.Errorf("picker error disturbed state: running=%v root=%q", u.a.running.Peek(), u.a.root.Peek())
	}
	// Cancel (empty string) is silent and keeps the current root.
	u.a.lastError.Set("")
	u.tt.Frame()
	u.a.chooseDirectory = func() (string, error) { return "", nil }
	_ = u.tt.Click("更换目录")
	time.Sleep(30 * time.Millisecond)
	u.tt.Frame()
	if u.a.root.Peek() != second || u.a.lastError.Peek() != "" {
		t.Errorf("cancel changed state: root=%q err=%q", u.a.root.Peek(), u.a.lastError.Peek())
	}
	u.assertClean(t)
}

func TestExplorerBrowseSearchDownloadAndErrorState(t *testing.T) {
	root := makeLibrary(t)
	u := newTestUI(t, root)
	if err := u.tt.Click("启动服务"); err != nil {
		t.Fatal(err)
	}
	if err := u.tt.Click("文件"); err != nil {
		t.Fatalf("open files tab: %v", err)
	}
	for _, want := range []string{"文件，各有归处。", "Movies", "Docs", "Music", "Empty", "cover.jpg", "共 5 项", "4 个文件夹", "只读 · 不会修改文件"} {
		if !u.tt.HasText(want) {
			t.Errorf("explorer missing %q\ntexts: %q", want, u.tt.Texts())
		}
	}
	if u.tt.HasText(".env") {
		t.Error("hidden file leaked into explorer")
	}

	// Open a folder from its row, then filter within it.
	if err := u.tt.Click("进入文件夹 Docs"); err != nil {
		t.Fatalf("enter Docs: %v", err)
	}
	if u.a.browsePath.Peek() != "Docs" || !u.tt.HasText("welcome.md") || !u.tt.HasText("notes.txt") {
		t.Fatalf("folder navigation failed: path=%q texts=%q", u.a.browsePath.Peek(), u.tt.Texts())
	}
	if err := u.tt.Focus("筛选当前目录"); err != nil {
		t.Fatalf("focus search: %v", err)
	}
	u.tt.Type("note")
	if u.a.query.Peek() != "note" {
		t.Fatalf("query = %q", u.a.query.Peek())
	}
	if !u.tt.HasText("notes.txt") || u.tt.HasText("welcome.md") {
		t.Errorf("filter did not narrow rows\ntexts: %q", u.tt.Texts())
	}
	if !u.tt.HasText("显示 1 / 2 项") {
		t.Errorf("filtered footer count missing\ntexts: %q", u.tt.Texts())
	}

	// A query with no matches shows the dedicated empty state and clears.
	u.tt.Key(ui.Cmd, ui.KeyA)
	u.tt.Type("zzz-nothing")
	if !u.tt.HasText("没有找到匹配的文件") || u.tt.HasText("notes.txt") {
		t.Errorf("no-match state missing\ntexts: %q", u.tt.Texts())
	}
	if err := u.tt.Click("清空筛选"); err != nil {
		t.Fatalf("clear filter: %v", err)
	}
	if u.a.query.Peek() != "" || !u.tt.HasText("notes.txt") || !u.tt.HasText("welcome.md") {
		t.Errorf("filter not cleared\ntexts: %q", u.tt.Texts())
	}

	// Back to root via the root breadcrumb, open Movies, open and download files.
	if err := u.tt.Click("返回 " + filepath.Base(root)); err != nil {
		t.Fatalf("crumb to root: %v", err)
	}
	if u.a.browsePath.Peek() != "" {
		t.Fatalf("root crumb left browsePath=%q", u.a.browsePath.Peek())
	}
	if err := u.tt.Click("进入文件夹 Movies"); err != nil {
		t.Fatalf("enter Movies: %v", err)
	}
	if err := u.tt.Click("打开文件 Arrival.mp4"); err != nil {
		t.Fatalf("open file: %v", err)
	}
	if got := u.opened; len(got) != 1 || !strings.HasSuffix(got[0], "/Movies/Arrival.mp4") || strings.Contains(got[0], "download=1") {
		t.Errorf("opened file URL = %v", got)
	}
	if err := u.tt.Click("下载 Arrival.mp4"); err != nil {
		t.Fatalf("download file: %v", err)
	}
	if got := u.opened; len(got) != 2 || !strings.HasSuffix(got[1], "/Movies/Arrival.mp4?download=1") {
		t.Errorf("download URL = %v", got)
	}
	// The generated download URL really carries attachment headers.
	client := &http.Client{Timeout: 3 * time.Second}
	res, err := client.Get(got2(u))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK || !strings.HasPrefix(res.Header.Get("Content-Disposition"), "attachment") {
		t.Errorf("download response: status=%d disposition=%q", res.StatusCode, res.Header.Get("Content-Disposition"))
	}

	// Empty folder state.
	if err := u.tt.Click("返回 " + filepath.Base(root)); err != nil {
		t.Fatal(err)
	}
	if err := u.tt.Click("进入文件夹 Empty"); err != nil {
		t.Fatal(err)
	}
	if !u.tt.HasText("这个文件夹是空的") || !u.tt.HasText("空文件夹") {
		t.Errorf("empty folder state missing\ntexts: %q", u.tt.Texts())
	}
	// A folder deleted underneath the explorer shows a recoverable error state.
	if err := os.Remove(filepath.Join(root, "Empty")); err != nil {
		t.Fatal(err)
	}
	if err := u.tt.Click("刷新"); err != nil {
		t.Fatalf("refresh after delete: %v", err)
	}
	if !u.tt.HasText("打不开这个文件夹") || !u.tt.HasText("返回共享目录") {
		t.Errorf("error state missing\ntexts: %q", u.tt.Texts())
	}
	if err := u.tt.Click("返回共享目录"); err != nil {
		t.Fatalf("recover to root: %v", err)
	}
	if u.a.browsePath.Peek() != "" || !u.tt.HasText("cover.jpg") {
		t.Errorf("did not recover to root: path=%q", u.a.browsePath.Peek())
	}
	u.assertClean(t)
}

func got2(u *testUI) string {
	if len(u.opened) == 0 {
		return ""
	}
	return u.opened[len(u.opened)-1]
}

func clickSettings(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if err := tt.Click("设置"); err != nil {
		t.Fatalf("open settings: %v", err)
	}
	tt.Frame()
}

func TestFolderPickerStateAndDeepBreadcrumbs(t *testing.T) {
	root := t.TempDir()
	deep := filepath.Join(root, "one", "two", "three", "four")
	writeFixture(t, filepath.Join(deep, "deep.txt"), []byte("deep"))
	u := newTestUI(t, root)
	u.tt.Key(ui.Cmd, ui.Key2)
	for _, name := range []string{"one", "two", "three", "four"} {
		if err := u.tt.Click("进入文件夹 " + name); err != nil {
			t.Fatalf("enter %s: %v", name, err)
		}
	}
	// root › … › three › four; the oldest folders collapse to an ellipsis.
	if !u.tt.HasText("…") || !u.tt.HasText("deep.txt") {
		t.Errorf("deep breadcrumb or contents missing\ntexts: %q", u.tt.Texts())
	}
	// Click the visible "three" crumb; from there the trail becomes
	// root › … › two › three. Going up again reveals earlier folders.
	if err := u.tt.Click("返回 three"); err != nil {
		t.Fatalf("crumb back to three: %v", err)
	}
	if u.a.browsePath.Peek() != "one/two/three" {
		t.Errorf("browsePath after crumb = %q", u.a.browsePath.Peek())
	}
	if err := u.tt.Click("返回 two"); err != nil {
		t.Fatalf("crumb back to two: %v", err)
	}
	if u.a.browsePath.Peek() != "one/two" {
		t.Errorf("browsePath after second crumb = %q", u.a.browsePath.Peek())
	}
	if err := u.tt.Click("返回 one"); err != nil {
		t.Fatalf("crumb back to one: %v", err)
	}
	if u.a.browsePath.Peek() != "one" {
		t.Errorf("browsePath after third crumb = %q", u.a.browsePath.Peek())
	}
	if err := u.tt.Click("返回 " + filepath.Base(root)); err != nil {
		t.Fatalf("crumb back to root: %v", err)
	}
	if u.a.browsePath.Peek() != "" {
		t.Errorf("did not return to root, path=%q", u.a.browsePath.Peek())
	}
	u.assertClean(t)
}

func TestQRCodeDialogAndLANHero(t *testing.T) {
	root := makeLibrary(t)
	u := newTestUI(t, root)
	if err := u.tt.Click("启动服务"); err != nil {
		t.Fatal(err)
	}
	// Simulate the network address reported after enabling LAN. The real
	// binding is covered by the manager and LAN switch tests.
	lanURL := "http://192.0.2.42:43210/"
	u.a.lan.Set(true)
	u.a.lanURLs.Set([]string{lanURL})
	u.tt.Frame()
	if !u.tt.HasText("局域网可访问") || !u.tt.HasText("同一 Wi‑Fi") || !u.tt.HasText(lanURL) || !u.tt.HasText("手机扫码") {
		t.Errorf("LAN hero not shown\ntexts: %q", u.tt.Texts())
	}
	if err := u.tt.Click("复制局域网地址"); err != nil {
		t.Fatalf("copy LAN address: %v", err)
	}
	if got := u.tt.Clipboard(); got != lanURL {
		t.Errorf("LAN clipboard = %q, want %q", got, lanURL)
	}
	if err := u.tt.Click("手机扫码"); err != nil {
		t.Fatalf("open QR: %v", err)
	}
	if !u.a.qrOpen.Peek() || u.a.qrImage.Peek() == nil {
		t.Fatalf("QR dialog state wrong: open=%v image=%v err=%q", u.a.qrOpen.Peek(), u.a.qrImage.Peek(), u.a.lastError.Peek())
	}
	for _, want := range []string{"用手机，扫一下", "同一 Wi‑Fi 下，扫码即开", lanURL, "扫码打开", "选个视频", "直接播放", "仅同一局域网可访问"} {
		if !u.tt.HasText(want) {
			t.Errorf("QR dialog missing %q\ntexts: %q", want, u.tt.Texts())
		}
	}
	// While the modal is open, background shortcuts do not toggle the server.
	u.tt.Key(ui.Cmd, ui.KeyEnter)
	if !u.a.running.Peek() {
		t.Fatal("shortcut fired behind the modal dialog")
	}
	if err := u.tt.Click("复制二维码链接"); err != nil {
		t.Fatalf("copy QR link: %v", err)
	}
	if got := u.tt.Clipboard(); got != lanURL {
		t.Errorf("QR clipboard = %q, want %q", got, lanURL)
	}
	if err := u.tt.Click("关闭扫码面板"); err != nil {
		t.Fatalf("close QR: %v", err)
	}
	u.tt.Frame()
	if u.a.qrOpen.Peek() {
		t.Error("QR dialog did not close")
	}
	if u.tt.HasText("用手机，扫一下") {
		t.Error("QR dialog text still visible after close")
	}
	// Without LAN, asking for a QR explains what to do instead of opening.
	u.a.lan.Set(false)
	u.a.lanURLs.Set(nil)
	u.tt.Frame()
	if u.tt.HasText("手机扫码") {
		t.Error("QR button should hide when LAN is off")
	}
	u.assertClean(t)
}

func TestOverviewShowsEmptyAndUnreadableSummary(t *testing.T) {
	empty := t.TempDir()
	u := newTestUI(t, empty)
	if !u.tt.HasText("0 个文件夹") || !u.tt.HasText("0 个文件") {
		t.Errorf("empty root summary missing\ntexts: %q", u.tt.Texts())
	}
	// Removing the root before launch surfaces in the banner, not a crash.
	_ = os.Remove(empty)
	u2 := newTestUI(t, empty)
	if u2.a.dirSummary.Peek().OK {
		t.Error("missing root should not have a successful summary")
	}
	if err := u2.tt.Click("启动服务"); err != nil {
		t.Fatal(err)
	}
	if u2.a.running.Peek() || u2.a.lastError.Peek() == "" {
		t.Errorf("starting with missing root should fail cleanly: running=%v err=%q", u2.a.running.Peek(), u2.a.lastError.Peek())
	}
	if !u2.tt.HasText("出了点小状况") || !u2.tt.HasText("暂时无法读取这个文件夹") {
		t.Errorf("missing-root error UI incomplete\ntexts: %q", u2.tt.Texts())
	}
}

func TestSmallWindowStillFitsPrimaryControls(t *testing.T) {
	root := makeLibrary(t)
	a := newApp(fileserver.Config{Root: root, Port: 0}, "")
	a.openExternal = func(string) error { return nil }
	a.openFolder = func(string) error { return nil }
	tt := ui.NewTester(a.view, 1040, 740)
	t.Cleanup(func() { tt.Close(); a.detach(); _ = a.srv.Stop() })
	for _, label := range []string{"启动服务", "更换目录", "清空访问记录"} {
		r, ok := tt.Find(label)
		if !ok {
			t.Errorf("control %q not found at minimum window size", label)
			continue
		}
		if r.X < 0 || r.Y < 0 || r.X+r.W > 1040.5 || r.Y+r.H > 740.5 {
			t.Errorf("control %q is outside the minimum window: %+v", label, r)
		}
	}
	clickSettings(t, tt)
	for _, label := range []string{
		"应用端口", "允许局域网访问", "显示隐藏文件", "启用 NFS 共享",
		"启用 DLNA / UPnP 媒体共享", "最小化到系统栏", "关闭并退出", "关于渡口",
	} {
		r, ok := tt.Find(label)
		if !ok {
			t.Errorf("settings control %q not found at minimum window size", label)
			continue
		}
		if r.X < 236 || r.Y < 0 || r.X+r.W > 1040.5 || r.Y+r.H > 740.5 {
			t.Errorf("settings control %q is outside the minimum window: %+v", label, r)
		}
	}
	tt.Key(ui.Cmd, ui.Key2)
	if r, ok := tt.Find("筛选当前目录"); !ok || r.X < 236 || r.X+r.W > 1040.5 {
		t.Errorf("search field at minimum size: %+v ok=%v", r, ok)
	}
	if r, ok := tt.Find("刷新文件列表"); !ok || r.X < 236 || r.X+r.W > 1040.5 {
		t.Errorf("refresh button at minimum size: %+v ok=%v", r, ok)
	}
	// The densest overview state (running + LAN address row + error banner)
	// must still keep its primary controls and the page inside the window.
	tt.Key(ui.Cmd, ui.Key1)
	a.running.Set(true)
	a.activePort.Set(8080)
	a.lan.Set(true)
	a.lanURLs.Set([]string{"http://192.0.2.24:8080/"})
	a.lastError.Set("这个端口已被其他程序占用，请换一个端口再试。当前服务仍运行在 8080 端口。")
	tt.Frame()
	for _, label := range []string{"手机扫码", "更换目录", "清空访问记录", "关闭提示"} {
		r, ok := tt.Find(label)
		if !ok {
			t.Errorf("control %q missing in dense state", label)
			continue
		}
		if r.X < 0 || r.Y < 0 || r.X+r.W > 1040.5 || r.Y+r.H > 740.5 {
			t.Errorf("control %q escapes the minimum window in dense state: %+v", label, r)
		}
	}
	if got := tt.Untracked(); len(got) > 0 {
		t.Errorf("untracked reads at minimum size: %v", got)
	}
}

func TestPortParsingAndSettingsRoundTrip(t *testing.T) {
	// Kept beside the UI tests as a reminder that port 0 means "ephemeral".
	for _, tc := range []struct {
		in   string
		want int
		err  bool
	}{
		{"8080", 8080, false}, {" 0 ", 0, false}, {"65535", 65535, false},
		{"65536", 0, true}, {"-1", 0, true}, {"abc", 0, true}, {"", 0, true},
	} {
		got, err := parsePortInput(tc.in)
		if (err != nil) != tc.err || (!tc.err && got != tc.want) {
			t.Errorf("parsePortInput(%q) = %d, %v", tc.in, got, err)
		}
	}

	root := makeLibrary(t)
	cfgPath := filepath.Join(t.TempDir(), "nested", "settings.json")
	if err := saveSettings(cfgPath, fileserver.Config{Root: root, Port: 9123, LAN: true, ShowHidden: true}); err != nil {
		t.Fatal(err)
	}
	st, err := loadSettings(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if st.Root != root || st.Port != 9123 || !st.LAN || !st.ShowHidden {
		t.Errorf("settings round trip = %+v", st)
	}
	if st, err := loadSettings(filepath.Join(t.TempDir(), "missing.json")); err != nil || st.Port != fileserver.DefaultPort {
		t.Errorf("missing settings = %+v, %v", st, err)
	}
	if got := resolveInitial(cliOptions{}, st).Root; got != root {
		t.Errorf("resolveInitial kept root = %q, want %q", got, root)
	}
	override := resolveInitial(cliOptions{dir: filepath.Join(root, "Docs"), dirSet: true, port: 8123, portSet: true, lan: true, lanSet: true, showHidden: false, showHiddenSet: true}, st)
	if override.Port != 8123 || !override.LAN || override.ShowHidden || !strings.HasSuffix(override.Root, "Docs") {
		t.Errorf("CLI override = %+v", override)
	}
}

func TestProtocolSwitchesImplyLANAndPersist(t *testing.T) {
	root := makeLibrary(t)
	cfgPath := filepath.Join(t.TempDir(), "settings.json")
	a := newApp(fileserver.Config{Root: root, Port: fileserver.DefaultPort}, cfgPath)
	tt := ui.NewTester(a.view, 1240, 840)
	u := &testUI{a: a, tt: tt}
	t.Cleanup(func() { tt.Close(); a.detach(); _ = a.srv.Stop() })
	clickSettings(t, tt)

	for _, want := range []string{"共享协议", "NFS", "DLNA / UPnP", "只读 · 仅局域网", "给播放器、NAS 与电脑提供只读挂载", "让电视与播放器自动发现照片、音乐和视频"} {
		if !tt.HasText(want) {
			t.Errorf("protocol card missing %q\ntexts: %q", want, tt.Texts())
		}
	}
	if info, ok := tt.AccessByRole(ui.RoleSwitch, "启用 NFS 共享"); !ok || info.Checked {
		t.Error("NFS switch should start unchecked and accessible")
	}
	if info, ok := tt.AccessByRole(ui.RoleSwitch, "启用 DLNA / UPnP 媒体共享"); !ok || info.Checked {
		t.Error("DLNA switch should start unchecked and accessible")
	}

	if err := tt.Click("启用 NFS 共享"); err != nil {
		t.Fatal(err)
	}
	if !a.nfs.Peek() || !a.lan.Peek() {
		t.Fatalf("NFS switch should also enable LAN: nfs=%v lan=%v", a.nfs.Peek(), a.lan.Peek())
	}
	if !tt.HasText("已启用 · 启动服务后开放") {
		t.Errorf("stopped NFS hint missing: %q", tt.Texts())
	}
	if st, err := loadSettings(cfgPath); err != nil || !st.NFS || !st.LAN || st.DLNA {
		t.Errorf("persisted settings after NFS on = %+v, %v", st, err)
	}
	// Turning NFS back off while stopped does not undo LAN access or any other
	// protocol the user may have selected independently.
	if err := tt.Click("启用 NFS 共享"); err != nil {
		t.Fatal(err)
	}
	if a.nfs.Peek() || !a.lan.Peek() {
		t.Errorf("NFS off changed unrelated LAN state: nfs=%v lan=%v", a.nfs.Peek(), a.lan.Peek())
	}
	if err := tt.Click("启用 DLNA / UPnP 媒体共享"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.dlna.Peek() || !a.lan.Peek() || !tt.HasText("已启用 · 启动服务后广播") {
		t.Errorf("DLNA switch did not enable: dlna=%v lan=%v texts=%q", a.dlna.Peek(), a.lan.Peek(), tt.Texts())
	}
	if st, err := loadSettings(cfgPath); err != nil || !st.DLNA || !st.LAN || st.NFS {
		t.Errorf("persisted settings after DLNA on = %+v, %v", st, err)
	}
	u.assertClean(t)
}

func TestProtocolSwitchesLiveUpdateAndCopy(t *testing.T) {
	root := makeLibrary(t)
	port := freePort(t)
	cfgPath := filepath.Join(t.TempDir(), "settings.json")
	cfg := fileserver.Config{
		Root: root, Port: port, LAN: true, NFS: true, DLNA: true,
		NFSListen: "127.0.0.1:0", PortmapListen: "off",
		DLNADiscoveryListen: "127.0.0.1:0",
		DLNABaseURL:         fmt.Sprintf("http://127.0.0.1:%d", port),
	}
	a := newApp(cfg, cfgPath)
	tt := ui.NewTester(a.view, 1240, 840)
	u := &testUI{a: a, tt: tt}
	t.Cleanup(func() { tt.Close(); a.detach(); _ = a.srv.Stop() })
	clickSettings(t, tt)
	if !a.nfs.Peek() || !a.dlna.Peek() || !tt.HasText("已启用 · 启动服务后开放") || !tt.HasText("已启用 · 启动服务后广播") {
		t.Errorf("initial desired protocol state not reflected: %q", tt.Texts())
	}
	if err := tt.Click("启动服务"); err != nil {
		t.Fatal(err)
	}
	if !a.running.Peek() || !a.nfs.Peek() || !a.dlna.Peek() || a.nfsURL.Peek() == "" || a.srv.Status().DLNALocation == "" {
		t.Fatalf("all protocols did not start: running=%v nfs=%v dlna=%v url=%q location=%q err=%q",
			a.running.Peek(), a.nfs.Peek(), a.dlna.Peek(), a.nfsURL.Peek(), a.srv.Status().DLNALocation, a.lastError.Peek())
	}
	if !tt.HasText(a.nfsURL.Peek()) || !tt.HasText("已广播 · 同一局域网内的播放器可发现") {
		t.Errorf("live protocol descriptions missing\ntexts: %q", tt.Texts())
	}
	if err := tt.Click("复制 NFS 挂载地址"); err != nil {
		t.Fatal(err)
	}
	if got := tt.Clipboard(); got != a.nfsURL.Peek() {
		t.Errorf("NFS clipboard = %q, want %q", got, a.nfsURL.Peek())
	}

	// DLNA can be toggled independently without interrupting NFS or HTTP.
	if err := tt.Click("启用 DLNA / UPnP 媒体共享"); err != nil {
		t.Fatal(err)
	}
	if a.dlna.Peek() || !a.nfs.Peek() || !a.running.Peek() || a.srv.Status().DLNALocation != "" {
		t.Errorf("DLNA off state wrong: dlna=%v nfs=%v running=%v location=%q err=%q",
			a.dlna.Peek(), a.nfs.Peek(), a.running.Peek(), a.srv.Status().DLNALocation, a.lastError.Peek())
	}
	if status, _ := httpGetStatus(t, a.localURL()+"cover.jpg"); status != http.StatusOK {
		t.Errorf("ordinary HTTP broken while NFS stays on: %d", status)
	}
	if status, _ := httpGetStatus(t, fmt.Sprintf("http://127.0.0.1:%d%s", port, testDLNADevicePath)); status != http.StatusNotFound {
		t.Errorf("disabled DLNA device description still answers: %d", status)
	}
	if err := tt.Click("启用 DLNA / UPnP 媒体共享"); err != nil {
		t.Fatal(err)
	}
	if !a.dlna.Peek() || a.srv.Status().DLNALocation == "" || a.lastError.Peek() != "" {
		t.Errorf("DLNA did not come back: dlna=%v location=%q err=%q", a.dlna.Peek(), a.srv.Status().DLNALocation, a.lastError.Peek())
	}
	if status, body := httpGetStatus(t, a.srv.Status().DLNALocation); status != http.StatusOK || !strings.Contains(body, "MediaServer") {
		t.Errorf("live DLNA description failed: status=%d body=%q", status, body)
	}

	// Turning LAN off closes both protocol services too, and the UI rolls its
	// three switches back to the state of the rebuilt loopback-only server.
	nfsPort := a.srv.Status().NFSPort
	if err := tt.Click("允许局域网访问"); err != nil {
		t.Fatal(err)
	}
	if a.lan.Peek() || a.nfs.Peek() || a.dlna.Peek() || !a.running.Peek() || a.nfsURL.Peek() != "" || a.srv.Status().DLNALocation != "" {
		t.Errorf("LAN off did not close protocol switches: lan=%v nfs=%v dlna=%v running=%v err=%q",
			a.lan.Peek(), a.nfs.Peek(), a.dlna.Peek(), a.running.Peek(), a.lastError.Peek())
	}
	if status, _ := httpGetStatus(t, a.localURL()+"cover.jpg"); status != http.StatusOK {
		t.Errorf("loopback HTTP broken after closing protocols: %d", status)
	}
	if status, _ := httpGetStatus(t, fmt.Sprintf("http://127.0.0.1:%d%s", port, testDLNADevicePath)); status != http.StatusNotFound {
		t.Errorf("DLNA still active after LAN off: %d", status)
	}
	if conn, err := net.DialTimeout("tcp4", fmt.Sprintf("127.0.0.1:%d", nfsPort), 200*time.Millisecond); err == nil {
		_ = conn.Close()
		t.Error("NFS listener still open after LAN off")
	}
	if st, err := loadSettings(cfgPath); err != nil || st.LAN || st.NFS || st.DLNA {
		t.Errorf("settings should persist closed protocols: %+v, %v", st, err)
	}
	u.assertClean(t)
}

func TestProtocolSwitchFailureRestoresLiveUIState(t *testing.T) {
	root := makeLibrary(t)
	port := freePort(t)
	blocker, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Close()
	cfg := fileserver.Config{
		Root: root, Port: port, LAN: false,
		NFSListen: blocker.Addr().String(), PortmapListen: "off",
		DLNADiscoveryListen: "127.0.0.1:0",
		DLNABaseURL:         fmt.Sprintf("http://127.0.0.1:%d", port),
	}
	a := newApp(cfg, "")
	tt := ui.NewTester(a.view, 1240, 840)
	u := &testUI{a: a, tt: tt}
	t.Cleanup(func() { tt.Close(); a.detach(); _ = a.srv.Stop() })
	clickSettings(t, tt)
	if err := tt.Click("启动服务"); err != nil {
		t.Fatal(err)
	}
	if !a.running.Peek() || a.lan.Peek() {
		t.Fatalf("initial loopback state wrong: running=%v lan=%v err=%q", a.running.Peek(), a.lan.Peek(), a.lastError.Peek())
	}
	if err := tt.Click("启用 NFS 共享"); err != nil {
		t.Fatal(err)
	}
	if a.nfs.Peek() || a.lan.Peek() || !a.running.Peek() || a.nfsURL.Peek() != "" {
		t.Errorf("failed protocol switch was not rolled back: nfs=%v lan=%v running=%v url=%q err=%q",
			a.nfs.Peek(), a.lan.Peek(), a.running.Peek(), a.nfsURL.Peek(), a.lastError.Peek())
	}
	if a.lastError.Peek() == "" || !tt.HasText("NFS 共享没有生效") || !strings.Contains(a.lastError.Peek(), "占用") {
		t.Errorf("NFS failure not explained in banner/toast: err=%q", a.lastError.Peek())
	}
	if status, _ := httpGetStatus(t, a.localURL()+"cover.jpg"); status != http.StatusOK {
		t.Errorf("rolled-back loopback server failed: %d", status)
	}
	if status, _ := httpGetStatus(t, fmt.Sprintf("http://127.0.0.1:%d%s", port, testDLNADevicePath)); status != http.StatusNotFound {
		t.Errorf("DLNA from failed combined apply remained reachable: %d", status)
	}
	u.assertClean(t)
}

func TestHeadlessServerRun(t *testing.T) {
	// runHeadless waits for a signal, so exercise its core behavior through the
	// manager and CLI parser here; main's smoke verification uses the binary.
	root := makeLibrary(t)
	opts, err := parseCLI([]string{"--headless", "--dir", root, "--port", "0", "--lan=false"})
	if err != nil {
		t.Fatal(err)
	}
	if !opts.headless || !opts.dirSet || !opts.portSet || !opts.lanSet || opts.lan {
		t.Errorf("parsed options = %+v", opts)
	}
	cfg := resolveInitial(opts, defaultSettings())
	if cfg.Port != 0 || cfg.Root != root || cfg.LAN {
		t.Errorf("headless config = %+v", cfg)
	}
	_, err = parseCLI([]string{"--port", "70000"})
	if err == nil {
		t.Error("out-of-range CLI port accepted")
	}
	if _, err := parseCLI([]string{"extra-positional"}); err == nil {
		t.Error("positional argument accepted")
	}
	if out := usageText(); !strings.Contains(out, "--headless") || !strings.Contains(out, "Range") && !strings.Contains(out, "范围") {
		t.Errorf("usage is missing important flags:\n%s", out)
	}
}
