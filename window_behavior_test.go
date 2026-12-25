package main

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"dukou/internal/fileserver"
)

type behaviorHarness struct {
	a       *app
	tt      *ui.Tester
	cfgPath string
	hidden  int
	quits   int
}

func newBehaviorHarness(t *testing.T) *behaviorHarness {
	t.Helper()
	root := makeLibrary(t)
	h := &behaviorHarness{cfgPath: filepath.Join(t.TempDir(), "settings.json")}
	h.a = newApp(fileserver.Config{Root: root, Port: 0}, h.cfgPath)
	h.a.openExternal = func(string) error { return nil }
	h.a.openFolder = func(string) error { return nil }
	h.a.chooseDirectory = func() (string, error) { return "", nil }
	h.a.hideMain = func() { h.hidden++ }
	h.a.quitApp = func() { h.quits++ }
	h.tt = ui.NewTester(h.a.view, 1240, 840)
	t.Cleanup(func() {
		h.tt.Close()
		h.a.detach()
		_ = h.a.srv.Stop()
	})
	h.tt.Frame()
	return h
}

func TestFirstClosePromptSavesTrayChoice(t *testing.T) {
	h := newBehaviorHarness(t)
	closeEvent := &mygo.CloseEvent{}
	h.a.onWindowClose(closeEvent)
	if !closeEvent.DefaultPrevented() || !h.a.closeDialogOpen.Peek() {
		t.Fatalf("first close did not open the prompt: prevented=%v open=%v", closeEvent.DefaultPrevented(), h.a.closeDialogOpen.Peek())
	}
	if !h.a.closeRemember.Peek() {
		t.Fatal("“保存该配置” must be checked by default")
	}
	h.tt.Advance(350 * time.Millisecond)
	for _, want := range []string{"关闭时，渡口去哪儿？", "最小化到系统栏", "关闭应用", "保存该配置", "默认勾选"} {
		if !h.tt.HasText(want) {
			t.Errorf("close prompt missing %q\ntexts: %q", want, h.tt.Texts())
		}
	}
	if info, ok := h.tt.AccessByRole(ui.RoleCheckBox, "保存该配置"); !ok || !info.Checked {
		t.Errorf("save preference checkbox should be checked by default: ok=%v checked=%v", ok, info.Checked)
	}

	if err := h.tt.Click("最小化到系统栏"); err != nil {
		t.Fatalf("choose minimize: %v", err)
	}
	if h.hidden != 1 || h.quits != 0 || h.a.closeDialogOpen.Peek() {
		t.Errorf("minimize choice action wrong: hidden=%d quits=%d dialog=%v", h.hidden, h.quits, h.a.closeDialogOpen.Peek())
	}
	if got := h.a.closeAction.Peek(); got != closeToTray {
		t.Errorf("close action = %q, want %q", got, closeToTray)
	}
	st, err := loadSettings(h.cfgPath)
	if err != nil || st.CloseAction != closeToTray {
		t.Fatalf("saved close action = %q, err=%v", st.CloseAction, err)
	}

	// The remembered choice is applied directly next time; the prompt stays closed.
	h.tt.Advance(350 * time.Millisecond)
	again := &mygo.CloseEvent{}
	h.a.onWindowClose(again)
	if !again.DefaultPrevented() || h.a.closeDialogOpen.Peek() || h.hidden != 2 {
		t.Errorf("remembered tray choice not applied: prevented=%v dialog=%v hidden=%d", again.DefaultPrevented(), h.a.closeDialogOpen.Peek(), h.hidden)
	}

	// Settings exposes the same preference and persists changes made there.
	h.tt.Key(ui.Cmd, ui.KeyComma)
	h.tt.Advance(350 * time.Millisecond)
	if h.a.tab.Peek() != tabSettings {
		t.Fatalf("Ctrl/Cmd+, did not open settings: %q", h.a.tab.Peek())
	}
	if info, ok := h.tt.AccessByRole(ui.RoleButton, "最小化到系统栏"); !ok || !info.Checked {
		t.Errorf("settings should show the tray mode as selected: ok=%v checked=%v", ok, info.Checked)
	}
	if err := h.tt.Click("每次询问"); err != nil {
		t.Fatalf("choose ask in settings: %v", err)
	}
	if got := h.a.closeAction.Peek(); got != closeAsk {
		t.Errorf("settings close action = %q, want ask", got)
	}
	st, err = loadSettings(h.cfgPath)
	if err != nil || st.CloseAction != closeAsk {
		t.Errorf("settings close action not persisted: %q %v", st.CloseAction, err)
	}
	third := &mygo.CloseEvent{}
	h.a.onWindowClose(third)
	if !third.DefaultPrevented() || !h.a.closeDialogOpen.Peek() || !h.a.closeRemember.Peek() {
		t.Errorf("ask mode did not reopen a fresh prompt: prevented=%v open=%v remember=%v", third.DefaultPrevented(), h.a.closeDialogOpen.Peek(), h.a.closeRemember.Peek())
	}
}

func TestCloseModeSelectionIndicatorIsCentered(t *testing.T) {
	h := newBehaviorHarness(t)
	h.tt.Key(ui.Cmd, ui.KeyComma)
	h.tt.Advance(400 * time.Millisecond)
	for _, tc := range []struct {
		mode  string
		title string
	}{
		{closeAsk, "每次询问"},
		{closeToTray, "最小化到系统栏"},
		{closeQuit, "关闭并退出"},
	} {
		h.a.closeAction.Set(tc.mode)
		h.tt.Advance(400 * time.Millisecond)
		rect, ok := h.tt.Find(tc.title)
		if !ok {
			t.Fatalf("cannot locate %q close-mode card", tc.title)
		}
		img := h.tt.Image()
		x0 := int(rect.X + rect.W - 32)
		x1 := int(rect.X+rect.W) - 1
		y0 := int(rect.Y)
		y1 := int(rect.Y+rect.H) - 1
		type box struct {
			minX, maxX, minY, maxY int
			pixels                 int
		}
		isLimeEdge := func(x, y int) bool {
			c := img.RGBAAt(x, y)
			// Include antialiased edge pixels when measuring the outer ring;
			// its thin stroke can break into several connected components.
			return c.R > 28 && c.G > 58 && c.B < 160 && c.G > c.B+15
		}
		isLimeCore := func(x, y int) bool {
			c := img.RGBAAt(x, y)
			return c.R > 180 && c.G > 220 && c.B < 160
		}
		outer := box{minX: x1, maxX: x0, minY: y1, maxY: y0}
		seen := map[[2]int]bool{}
		var parts []box
		for y := y0; y <= y1; y++ {
			for x := x0; x <= x1; x++ {
				if isLimeEdge(x, y) {
					outer.minX = min(outer.minX, x)
					outer.maxX = max(outer.maxX, x)
					outer.minY = min(outer.minY, y)
					outer.maxY = max(outer.maxY, y)
				}
				start := [2]int{x, y}
				if seen[start] || !isLimeCore(x, y) {
					continue
				}
				seen[start] = true
				queue := [][2]int{start}
				b := box{minX: x, maxX: x, minY: y, maxY: y, pixels: 1}
				for len(queue) > 0 {
					at := queue[0]
					queue = queue[1:]
					if at[0] < b.minX {
						b.minX = at[0]
					}
					if at[0] > b.maxX {
						b.maxX = at[0]
					}
					if at[1] < b.minY {
						b.minY = at[1]
					}
					if at[1] > b.maxY {
						b.maxY = at[1]
					}
					b.pixels++
					for _, next := range [][2]int{{at[0] - 1, at[1]}, {at[0] + 1, at[1]}, {at[0], at[1] - 1}, {at[0], at[1] + 1}} {
						if next[0] < x0 || next[0] > x1 || next[1] < y0 || next[1] > y1 || seen[next] || !isLimeCore(next[0], next[1]) {
							continue
						}
						seen[next] = true
						queue = append(queue, next)
					}
				}
				parts = append(parts, b)
			}
		}
		if len(parts) == 0 || outer.minX > outer.maxX {
			t.Fatalf("%s: lime selection indicator not found", tc.title)
		}
		// The solid centre dot is the largest bright component; the thin ring
		// is measured from the wider antialiased mask above.
		dot := parts[0]
		for _, part := range parts[1:] {
			if part.pixels > dot.pixels {
				dot = part
			}
		}
		if dot.minX-outer.minX != outer.maxX-dot.maxX || dot.minY-outer.minY != outer.maxY-dot.maxY {
			t.Errorf("%s: selected dot is off-centre: ring=%+v dot=%+v", tc.title, outer, dot)
		}
	}
}

func TestUnsavedCloseChoiceRepeatsAndSavedQuitExits(t *testing.T) {
	h := newBehaviorHarness(t)
	h.a.onWindowClose(&mygo.CloseEvent{})
	h.tt.Advance(350 * time.Millisecond)
	if err := h.tt.Click("保存该配置"); err != nil {
		t.Fatalf("uncheck save preference: %v", err)
	}
	if h.a.closeRemember.Peek() {
		t.Fatal("clicking the save checkbox did not uncheck it")
	}
	if err := h.tt.Click("关闭应用"); err != nil {
		t.Fatalf("choose quit: %v", err)
	}
	if h.quits != 1 || h.a.closeAction.Peek() != closeAsk {
		t.Errorf("unsaved quit choice should quit once and keep asking: quits=%d mode=%q", h.quits, h.a.closeAction.Peek())
	}
	h.tt.Advance(350 * time.Millisecond)
	second := &mygo.CloseEvent{}
	h.a.onWindowClose(second)
	if !h.a.closeDialogOpen.Peek() || !h.a.closeRemember.Peek() || h.quits != 1 {
		t.Errorf("unsaved preference did not prompt again: open=%v remember=%v quits=%d", h.a.closeDialogOpen.Peek(), h.a.closeRemember.Peek(), h.quits)
	}

	// The fresh prompt resets “保存该配置” to checked. Saving the quit choice
	// changes later closes into application quits.
	h.tt.Advance(350 * time.Millisecond)
	if !h.a.closeRemember.Peek() {
		t.Fatal("a fresh prompt should check “保存该配置” again")
	}
	if err := h.tt.Click("关闭应用"); err != nil {
		t.Fatalf("save quit choice: %v", err)
	}
	if h.quits != 2 || h.a.closeAction.Peek() != closeQuit {
		t.Errorf("saved quit choice = quits:%d mode:%q", h.quits, h.a.closeAction.Peek())
	}
	if st, err := loadSettings(h.cfgPath); err != nil || st.CloseAction != closeQuit {
		t.Errorf("quit choice not persisted: %q %v", st.CloseAction, err)
	}
	h.tt.Advance(350 * time.Millisecond)
	remembered := &mygo.CloseEvent{}
	h.a.onWindowClose(remembered)
	if !remembered.DefaultPrevented() || h.quits != 3 || h.a.closeDialogOpen.Peek() {
		t.Errorf("remembered quit was not applied directly: prevented=%v quits=%d dialog=%v", remembered.DefaultPrevented(), h.quits, h.a.closeDialogOpen.Peek())
	}

	// A real application quit (tray 退出, App.Quit, shutdown) always passes through.
	quitting := &mygo.CloseEvent{Quitting: true}
	h.a.onWindowClose(quitting)
	if quitting.DefaultPrevented() {
		t.Error("application quit was blocked by the close behavior")
	}
}

func TestAboutDialogOpensFromSettingsAndCloses(t *testing.T) {
	h := newBehaviorHarness(t)
	h.tt.Key(ui.Cmd, ui.KeyComma)
	h.tt.Advance(350 * time.Millisecond)
	if err := h.tt.Click("关于渡口"); err != nil {
		t.Fatalf("open about: %v", err)
	}
	if !h.a.aboutOpen.Peek() {
		t.Fatal("about dialog signal did not open")
	}
	h.tt.Advance(350 * time.Millisecond)
	for _, want := range []string{"ABOUT DUKOU", "渡口", "把这一隅，分享出去。", "HTTP 浏览器", "NFS 挂载", "DLNA / UPnP", "v" + appVersion, "MITNC-1.0"} {
		if !h.tt.HasText(want) {
			t.Errorf("about dialog missing %q\ntexts: %q", want, h.tt.Texts())
		}
	}
	if err := h.tt.Click("关闭关于窗口"); err != nil {
		t.Fatalf("close about from footer: %v", err)
	}
	h.tt.Advance(350 * time.Millisecond)
	if h.a.aboutOpen.Peek() || h.tt.HasText("ABOUT DUKOU") {
		t.Errorf("about dialog did not close: open=%v", h.a.aboutOpen.Peek())
	}
}

func TestTrayMenuHasOpenAboutQuitActions(t *testing.T) {
	root := makeLibrary(t)
	a := newApp(fileserver.Config{Root: root, Port: 0}, "")
	a.running.Set(true)
	var shown, quits int
	a.showMain = func() { shown++ }
	a.quitApp = func() { quits++ }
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
	if err := tt.Click("打开"); err != nil {
		t.Fatalf("tray menu 打开: %v", err)
	}
	if shown != 1 {
		t.Errorf("打开 did not show the main window: %d", shown)
	}
	if err := tt.Click("关于"); err != nil {
		t.Fatalf("tray menu 关于: %v", err)
	}
	if shown != 2 || !a.aboutOpen.Peek() {
		t.Errorf("关于 should open the main window and about panel: shown=%d about=%v", shown, a.aboutOpen.Peek())
	}
	if err := tt.Click("退出"); err != nil {
		t.Fatalf("tray menu 退出: %v", err)
	}
	if quits != 1 {
		t.Errorf("退出 did not quit the app: %d", quits)
	}
}
