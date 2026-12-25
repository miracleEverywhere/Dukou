package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"dukou/internal/fileserver"
)

const (
	appVersion = "1.2.0"
	appName    = "渡口"
)

// What the window's close button should do. "ask" is the first-run default;
// the other two are remembered after the user chooses them in the close
// dialog or in Settings.
const (
	closeAsk    = "ask"
	closeToTray = "tray"
	closeQuit   = "quit"
)

func normalizeCloseAction(value string) string {
	switch value {
	case closeAsk, closeToTray, closeQuit:
		return value
	default:
		return closeAsk
	}
}

// storedSettings is the small preferences file kept between launches.
type storedSettings struct {
	Root        string `json:"root,omitempty"`
	Port        int    `json:"port"`
	LAN         bool   `json:"lan,omitempty"`
	ShowHidden  bool   `json:"showHidden,omitempty"`
	NFS         bool   `json:"nfs,omitempty"`
	DLNA        bool   `json:"dlna,omitempty"`
	CloseAction string `json:"closeAction,omitempty"`
}

func defaultSettings() storedSettings {
	return storedSettings{Port: fileserver.DefaultPort, CloseAction: closeAsk}
}

// settingsFilePath keeps preferences in the user's config folder. Setting
// DUKOU_CONFIG_DIR makes the app portable and keeps automated runs separate
// from the user's own settings.
func settingsFilePath() string {
	if dir := strings.TrimSpace(os.Getenv("DUKOU_CONFIG_DIR")); dir != "" {
		if abs, err := filepath.Abs(dir); err == nil {
			return filepath.Join(abs, "settings.json")
		}
		return filepath.Join(dir, "settings.json")
	}
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		if home, herr := os.UserHomeDir(); herr == nil {
			dir = filepath.Join(home, ".config")
		}
	}
	return filepath.Join(dir, "Dukou", "settings.json")
}

func loadSettings(path string) (storedSettings, error) {
	st := defaultSettings()
	if path == "" {
		return st, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return st, nil
		}
		return st, err
	}
	if err := json.Unmarshal(data, &st); err != nil {
		return defaultSettings(), fmt.Errorf("读取设置失败: %w", err)
	}
	if st.Port < 0 || st.Port > 65535 {
		st.Port = fileserver.DefaultPort
	}
	st.CloseAction = normalizeCloseAction(st.CloseAction)
	return st, nil
}

// saveSettings writes the network/file settings with the default close
// behavior. savePreferences is the app path when a close choice must be kept.
func saveSettings(path string, cfg fileserver.Config) error {
	return savePreferences(path, cfg, closeAsk)
}

func savePreferences(path string, cfg fileserver.Config, closeAction string) error {
	if path == "" {
		return nil
	}
	st := storedSettings{
		Root:        cfg.Root,
		Port:        cfg.Port,
		LAN:         cfg.LAN,
		ShowHidden:  cfg.ShowHidden,
		NFS:         cfg.NFS,
		DLNA:        cfg.DLNA,
		CloseAction: normalizeCloseAction(closeAction),
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// defaultRoot picks a sensible first folder without exposing the home
// directory: the current project when run from a terminal or IDE, otherwise
// Documents. The user can always choose another folder in the app.
func defaultRoot() string {
	cwd, cwdErr := os.Getwd()
	if cwdErr == nil && usableDefaultCWD(cwd) {
		return filepath.Clean(cwd)
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		docs := filepath.Join(home, "Documents")
		if info, err := os.Stat(docs); err == nil && info.IsDir() {
			return docs
		}
		return home
	}
	if cwdErr == nil {
		return filepath.Clean(cwd)
	}
	return "."
}

func usableDefaultCWD(cwd string) bool {
	clean := filepath.Clean(cwd)
	if exe, err := os.Executable(); err == nil {
		if sameDir(filepath.Dir(exe), clean) {
			return false
		}
	}
	lower := strings.ToLower(clean)
	if strings.HasPrefix(lower, `c:\windows`) || strings.HasPrefix(lower, `c:\program files`) {
		return false
	}
	// Compare through sameDir so Windows drive letters are case-insensitive.
	// For a filesystem root, filepath.Dir returns the root itself.
	if sameDir(filepath.Dir(clean), clean) {
		return false
	}
	if strings.Contains(lower, `\program files\`) || strings.Contains(lower, `\program files (x86)\`) {
		return false
	}
	return true
}

func sameDir(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

type cliOptions struct {
	dir        string
	port       int
	lan        bool
	nfs        bool
	dlna       bool
	showHidden bool
	headless   bool
	version    bool
	help       bool

	dirSet        bool
	portSet       bool
	lanSet        bool
	nfsSet        bool
	dlnaSet       bool
	showHiddenSet bool
}

// parseCLI reads flags without printing anything itself, which keeps it easy
// to test and lets main decide where usage goes.
func parseCLI(args []string) (cliOptions, error) {
	var opts cliOptions
	fs := flag.NewFlagSet("dukou", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&opts.dir, "dir", "", "")
	fs.StringVar(&opts.dir, "d", "", "")
	fs.IntVar(&opts.port, "port", 0, "")
	fs.IntVar(&opts.port, "p", 0, "")
	fs.BoolVar(&opts.lan, "lan", false, "")
	fs.BoolVar(&opts.nfs, "nfs", false, "")
	fs.BoolVar(&opts.dlna, "dlna", false, "")
	fs.BoolVar(&opts.showHidden, "hidden", false, "")
	fs.BoolVar(&opts.headless, "headless", false, "")
	fs.BoolVar(&opts.version, "version", false, "")
	fs.BoolVar(&opts.version, "v", false, "")
	fs.BoolVar(&opts.help, "help", false, "")
	if err := fs.Parse(args); err != nil {
		return opts, err
	}
	if fs.NArg() > 0 {
		return opts, fmt.Errorf("不认识的参数 %q；用 --dir 指定文件夹", fs.Arg(0))
	}
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "dir", "d":
			opts.dirSet = true
		case "port", "p":
			opts.portSet = true
		case "lan":
			opts.lanSet = true
		case "nfs":
			opts.nfsSet = true
		case "dlna":
			opts.dlnaSet = true
		case "hidden":
			opts.showHiddenSet = true
		}
	})
	if opts.portSet && (opts.port < 0 || opts.port > 65535) {
		return opts, fmt.Errorf("端口 %d 无效，应为 0–65535", opts.port)
	}
	return opts, nil
}

func usageText() string {
	return strings.Join([]string{
		"渡口 · 本地文件服务器  " + appVersion,
		"",
		"用法:",
		"  dukou [选项]                 打开桌面应用",
		"  dukou --headless [选项]      不开窗口，直接在终端中运行只读共享服务",
		"",
		"选项:",
		"  -d, --dir <文件夹>    要共享的文件夹（默认读取上次设置，首次为当前文件夹）",
		"  -p, --port <端口>     监听端口，1–65535；0 表示自动选择空闲端口（默认 8080）",
		"      --lan             绑定 0.0.0.0，让同一 Wi-Fi / 局域网内的手机也能访问",
		"      --nfs             开启只读 NFSv3 / NFSv4.0 共享（TCP 2049，自动开启局域网访问）",
		"      --dlna            开启 DLNA / UPnP 媒体共享（SSDP 1900 + ContentDirectory）",
		"      --hidden          在列表和访问中显示以 . 开头的隐藏文件（默认关闭）",
		"      --headless        不打开桌面窗口，直接在终端中运行只读共享服务",
		"  -v, --version         显示版本",
		"  -h, --help            显示这份帮助",
		"",
		"示例:",
		"  dukou --dir D:\\Movies --port 8080 --lan",
		"  dukou --dir D:\\Movies --port 8080 --nfs --dlna",
		"  dukou --headless --dir D:\\Movies --port 8080 --lan",
		"",
		"手机播放:",
		"  开启 --lan 后，在同一 Wi-Fi 下用手机访问窗口里显示的地址，或直接扫码。",
		"  文件以字节范围（HTTP Range）流式发送，支持拖动进度条；请输入 MP4 等",
		"  手机浏览器原生支持的格式。",
		"",
		"NFS / DLNA:",
		"  NFS  由 Windows 资源管理器/播放器或 Linux/macOS 挂载到 nfs://电脑地址:2049/",
		"  DLNA 电视与播放器会在同一局域网内自动发现“渡口 · 文件夹名”媒体库。",
		"",
		"设置保存在 Dukou 的用户配置目录；可用环境变量 DUKOU_CONFIG_DIR 改到别处。",
	}, "\n") + "\n"
}

// resolveInitial merges persisted preferences with command-line overrides.
func resolveInitial(opts cliOptions, st storedSettings) fileserver.Config {
	cfg := fileserver.Config{
		Root:       st.Root,
		Port:       st.Port,
		LAN:        st.LAN,
		ShowHidden: st.ShowHidden,
		NFS:        st.NFS,
		DLNA:       st.DLNA,
	}
	if cfg.Port < 0 || cfg.Port > 65535 {
		cfg.Port = fileserver.DefaultPort
	}
	if cfg.Root == "" || !isDir(cfg.Root) {
		cfg.Root = defaultRoot()
	}
	if opts.dirSet && strings.TrimSpace(opts.dir) != "" {
		if abs, err := filepath.Abs(opts.dir); err == nil {
			cfg.Root = filepath.Clean(abs)
		} else {
			cfg.Root = opts.dir
		}
	}
	if opts.portSet {
		cfg.Port = opts.port
	}
	if opts.lanSet {
		cfg.LAN = opts.lan
	}
	if opts.nfsSet {
		cfg.NFS = opts.nfs
	}
	if opts.dlnaSet {
		cfg.DLNA = opts.dlna
	}
	if opts.showHiddenSet {
		cfg.ShowHidden = opts.showHidden
	}
	// NFS and DLNA are LAN services. Asking for either switch explicitly also
	// enables LAN, even if an older settings file or --lan=false said otherwise.
	if cfg.NFS || cfg.DLNA {
		cfg.LAN = true
	}
	return cfg
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// parsePortInput validates the editable port box. Port 0 means "let the OS
// choose a free port", which is handy when 8080 is already busy.
func parsePortInput(text string) (int, error) {
	s := strings.TrimSpace(text)
	if s == "" {
		return 0, errors.New("请输入端口，或填 0 让系统自动选择")
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 || n > 65535 {
		return 0, errors.New("端口应为 0–65535 之间的整数")
	}
	return n, nil
}
