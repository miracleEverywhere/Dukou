package main

import (
	"image/png"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dukou/internal/fileserver"
)

// TestVisualSnapshots renders the native UI through MyGo's headless tester
// and writes PNGs for design review. It is opt-in so ordinary test runs do not
// leave artifacts behind:
//
//	$env:DUKOU_SNAPSHOTS="1"; go test . -run TestVisualSnapshots -count=1
//
// The fixture and the simulated LAN address are deliberately public/synthetic:
// screenshots must never contain a real user name, folder path, or LAN address.
func TestVisualSnapshots(t *testing.T) {
	if os.Getenv("DUKOU_SNAPSHOTS") != "1" {
		t.Skip("set DUKOU_SNAPSHOTS=1 to render UI screenshots")
	}
	root := snapshotFixtureRoot(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(root, 0o755))
	// A small, believable library: mostly lightweight placeholders, with a few
	// larger sparse files so sizes and progress read naturally in the explorer.
	writeBig := func(name string, size int64) {
		t.Helper()
		path := filepath.Join(root, filepath.FromSlash(name))
		must(os.MkdirAll(filepath.Dir(path), 0o755))
		f, err := os.Create(path)
		must(err)
		must(f.Truncate(size))
		must(f.Close())
	}
	writeText := func(name, data string) {
		t.Helper()
		path := filepath.Join(root, filepath.FromSlash(name))
		must(os.MkdirAll(filepath.Dir(path), 0o755))
		must(os.WriteFile(path, []byte(data), 0o644))
	}
	writeBig("电影/深海 (2023).mp4", 48_500_000)
	writeBig("电影/预告片.webm", 2_450_000)
	writeBig("电影/海报.jpg", 348_000)
	writeBig("剧集/第一集.mp4", 24_800_000)
	writeBig("剧集/第二集.mp4", 23_900_000)
	writeBig("照片/海边黄昏.jpg", 1_840_000)
	writeBig("照片/港口清晨.png", 2_260_000)
	writeBig("照片/周末合影.heic", 1_120_000)
	writeBig("音乐/片尾曲.mp3", 4_280_000)
	writeBig("音乐/插曲.flac", 31_200_000)
	writeBig("音乐/现场版.m4a", 8_650_000)
	writeText("周末片单.md", "# 周末片单\n\n- 《深海》\n- 《海街日记》\n- 《碧海蓝天》\n")
	writeText("旅行愿望.txt", "去一次海边，在傍晚看渡轮靠岸。\n")
	writeText("使用说明.pdf", "%PDF-1.4\n% placeholder for the visual fixture\n")
	writeText(".env", "SECRET_TOKEN=do-not-show\n")

	dir := filepath.Join("docs", "images")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	shot := func(name string, tt *ui.Tester) {
		t.Helper()
		tt.Frame()
		img := tt.Image()
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, img); err != nil {
			t.Fatal(err)
		}
	}

	port := 8080
	if ln, err := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(port)); err != nil {
		port = 0
	} else {
		_ = ln.Close()
	}
	a := newApp(fileserver.Config{Root: root, Port: port}, "")
	u := &testUI{a: a}
	a.openExternal = func(target string) error {
		u.opened = append(u.opened, target)
		return nil
	}
	a.openFolder = func(string) error { return nil }
	a.chooseDirectory = func() (string, error) { return "", nil }
	tt := ui.NewTester(a.view, 1240, 840)
	u.tt = tt
	t.Cleanup(func() { tt.Close(); a.detach(); _ = a.srv.Stop() })

	// 1. Initial stopped state.
	tt.Advance(50 * time.Millisecond)
	shot("01-stopped.png", tt)

	// 2. Running with real request records.
	must(tt.Click("启动服务"))
	if !a.running.Peek() {
		t.Fatalf("visual server failed to start: %s", a.lastError.Peek())
	}
	port = a.activePort.Peek()
	base := a.localURL()
	client := &http.Client{Timeout: 10 * time.Second}
	get := func(target string, headers map[string]string) {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, target, nil)
		must(err)
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatalf("GET %s: %v", target, err)
		}
		_, _ = io.Copy(io.Discard, res.Body)
		_ = res.Body.Close()
	}
	get(base, nil)
	get(base+"%E7%94%B5%E5%BD%B1/%E6%B7%B1%E6%B5%B7%20(2023).mp4", map[string]string{"Range": "bytes=0-1048575"})
	get(base+"%E7%94%B5%E5%BD%B1/%E9%A2%84%E5%91%8A%E7%89%87.webm", nil)
	get(base+"%E5%91%A8%E6%9C%AB%E7%89%87%E5%8D%95.md", nil)
	get(base+"missing-song.mp3", nil)
	u.eventual(t, "five visual log records", func() bool { return len(a.logs.Peek()) >= 5 })
	tt.Advance(500 * time.Millisecond)
	shot("02-overview.png", tt)

	// 3. LAN address, QR button and phone dialog.
	a.lan.Set(true)
	// TEST-NET-1 (RFC 5737): a documentation address, never a real LAN host.
	a.lanURLs.Set([]string{"http://192.0.2.24:" + strconv.Itoa(port) + "/"})
	tt.Advance(300 * time.Millisecond)
	shot("03-overview-lan.png", tt)
	must(tt.Click("手机扫码"))
	tt.Advance(600 * time.Millisecond)
	shot("04-phone-qr.png", tt)
	must(tt.Click("关闭扫码面板"))
	tt.Advance(400 * time.Millisecond)
	a.lan.Set(false)
	a.lanURLs.Set(nil)
	tt.Frame()

	// 3b. Settings, the first-close prompt, and the About panel.
	must(tt.Click("设置"))
	tt.Advance(450 * time.Millisecond)
	shot("03b-settings.png", tt)
	a.openClosePrompt()
	tt.MoveTo(ui.Point{X: 22, Y: 22})
	tt.Advance(450 * time.Millisecond)
	shot("03c-close-prompt.png", tt)
	must(tt.Click("取消关闭"))
	tt.Advance(320 * time.Millisecond)
	a.openAboutDialog()
	tt.MoveTo(ui.Point{X: 22, Y: 22})
	tt.Advance(450 * time.Millisecond)
	shot("03d-about.png", tt)
	must(tt.Click("关闭关于窗口"))
	tt.Advance(320 * time.Millisecond)
	must(tt.Click("总览"))
	tt.Advance(300 * time.Millisecond)

	// 4. File explorer at the root and inside a folder.
	must(tt.Click("文件"))
	tt.Advance(350 * time.Millisecond)
	shot("05-files.png", tt)
	must(tt.Click("进入文件夹 电影"))
	tt.Advance(350 * time.Millisecond)
	shot("06-files-folder.png", tt)

	// 5. Full access log.
	must(tt.Click("访问记录"))
	tt.Advance(350 * time.Millisecond)
	shot("07-access-log.png", tt)

	// 6. A warning banner for a busy port.
	must(tt.Click("总览"))
	tt.Advance(200 * time.Millisecond)
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err == nil {
		busyPort := ln.Addr().(*net.TCPAddr).Port
		a.portText.Set(strconv.Itoa(busyPort))
		tt.Frame()
		_ = tt.Click("应用端口")
		ln.Close()
		tt.Advance(300 * time.Millisecond)
		shot("08-error-banner.png", tt)
	}
}

// TestTrayMenuSnapshot renders the custom notification-area menu in isolation.
// The real window is anchored to the tray by MyGo; this captures its content
// at its fixed 310x292 DIP size for visual review.
//
//	$env:DUKOU_SNAPSHOTS="1"; go test . -run 'Test(VisualSnapshots|TrayMenuSnapshot)' -count=1
func TestTrayMenuSnapshot(t *testing.T) {
	if os.Getenv("DUKOU_SNAPSHOTS") != "1" {
		t.Skip("set DUKOU_SNAPSHOTS=1 to render UI screenshots")
	}
	root := t.TempDir()
	writeTextForSnapshot(t, filepath.Join(root, "readme.txt"), "hello")
	a := newApp(fileserver.Config{Root: root, Port: 0}, "")
	a.running.Set(true)
	tt := ui.NewTester(a.trayMenuView, 310, 292)
	defer func() {
		tt.Close()
		a.detach()
		_ = a.srv.Stop()
	}()
	tt.Advance(80 * time.Millisecond)
	for _, want := range []string{"打开", "关于", "退出", "服务运行中 · 正在分享", "本地只读 · 数据不离开这台电脑"} {
		if !tt.HasText(want) {
			t.Errorf("tray menu missing %q\ntexts: %q", want, tt.Texts())
		}
	}
	dir := filepath.Join("docs", "images")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, "03e-tray-menu.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

// snapshotFixtureRoot puts the visual fixture under the system's shared
// public/temp area rather than t.TempDir(). On Windows t.TempDir includes the
// signed-in user's profile name, which would leak into every rendered path.
func snapshotFixtureRoot(t *testing.T) string {
	t.Helper()
	base := os.Getenv("PUBLIC")
	if base == "" {
		base = os.TempDir()
	}
	parent := filepath.Join(base, "DukouDemo")
	if err := os.Mkdir(parent, 0o755); err != nil {
		// Never reuse a directory we did not create; fall back to a unique name.
		parent, err = os.MkdirTemp(base, "DukouDemo-")
		if err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _ = os.RemoveAll(parent) })
	root := filepath.Join(parent, "海风放映室")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	return root
}

func writeTextForSnapshot(t *testing.T, name, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}
