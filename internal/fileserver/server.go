// Package fileserver is the read-only HTTP file server behind Dukou.
//
// It deliberately uses only the standard library: os.Root confines every
// filesystem operation to the chosen folder, http.ServeContent supplies
// byte-range seeking for mobile video playback, and the response writer
// passes io.Copy through to net/http's optimised sender without buffering.
package fileserver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"dukou/internal/nfsserver"
	brand "dukou/resources"
)

const (
	DefaultPort   = 8080
	Loopback      = "127.0.0.1"
	AllIPv4       = "0.0.0.0"
	brandIconPath = "/.dukou/icon.png"
)

// Config is everything needed to run the file server.
type Config struct {
	Root       string `json:"root"`
	Port       int    `json:"port"`
	LAN        bool   `json:"lan"`
	ShowHidden bool   `json:"showHidden"`
	NFS        bool   `json:"nfs,omitempty"`
	DLNA       bool   `json:"dlna,omitempty"`

	// The following overrides exist for controlled tests and non-standard
	// deployments. They are deliberately not persisted or exposed in the UI.
	NFSListen           string `json:"-"`
	PortmapListen       string `json:"-"`
	DLNADiscoveryListen string `json:"-"`
	DLNABaseURL         string `json:"-"`
}

// Status describes the server that is running now. A stopped Manager returns
// the zero Status with Running false.
type Status struct {
	Running      bool     `json:"running"`
	Root         string   `json:"root,omitempty"`
	Port         int      `json:"port,omitempty"`
	LAN          bool     `json:"lan,omitempty"`
	ShowHidden   bool     `json:"showHidden,omitempty"`
	NFS          bool     `json:"nfs,omitempty"`
	DLNA         bool     `json:"dlna,omitempty"`
	NFSPort      int      `json:"nfsPort,omitempty"`
	LocalURL     string   `json:"localURL,omitempty"`
	LANURLs      []string `json:"lanURLs,omitempty"`
	NFSURL       string   `json:"nfsURL,omitempty"`
	NFSWarning   string   `json:"nfsWarning,omitempty"`
	DLNALocation string   `json:"dlnaLocation,omitempty"`
}

// LogEntry is one finished HTTP request. It is safe to send across goroutines.
type LogEntry struct {
	Time     time.Time `json:"time"`
	Method   string    `json:"method"`
	Path     string    `json:"path"`
	Status   int       `json:"status"`
	Bytes    int64     `json:"bytes"`
	Duration time.Duration
	Client   string `json:"client"`
}

// Summary counts the immediate children of a folder.
type Summary struct {
	Dirs      int   `json:"dirs"`
	Files     int   `json:"files"`
	TotalSize int64 `json:"totalSize"`
}

type running struct {
	cfg    Config
	root   *os.Root
	server *http.Server
	nfs    *nfsserver.Server
	dlna   *dlnaService
}

// Manager owns at most one running server and swaps configurations safely.
type Manager struct {
	op sync.Mutex

	mu     sync.RWMutex
	active *running
	onLog  func(LogEntry)
}

func NewManager() *Manager { return &Manager{} }

// NormalizeConfig validates a configuration and returns its canonical form.
// Port 0 asks the operating system for a free port.
func NormalizeConfig(cfg Config) (Config, error) {
	cfg.Root = strings.TrimSpace(cfg.Root)
	if cfg.Root == "" {
		return cfg, errors.New("尚未选择共享文件夹")
	}
	abs, err := filepath.Abs(cfg.Root)
	if err != nil {
		return cfg, fmt.Errorf("无法解析文件夹路径: %w", err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return cfg, fmt.Errorf("无法打开文件夹 %q: %w", abs, err)
	}
	if !info.IsDir() {
		return cfg, fmt.Errorf("%q 不是文件夹", abs)
	}
	if cfg.Port < 0 || cfg.Port > 65535 {
		return cfg, fmt.Errorf("端口 %d 无效，应为 0–65535", cfg.Port)
	}
	if (cfg.NFS || cfg.DLNA) && !cfg.LAN {
		return cfg, errors.New("启用 NFS 或 DLNA 前需要先开启局域网访问")
	}
	cfg.Root = abs
	return cfg, nil
}

// SetOnLog installs a callback invoked after each request. The callback runs
// on the request's goroutine and must not block: the UI forwards entries to a
// bounded queue so a slow interface can never throttle a file transfer.
func (m *Manager) SetOnLog(fn func(LogEntry)) {
	m.mu.Lock()
	m.onLog = fn
	m.mu.Unlock()
}

func (m *Manager) current() *running {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.active
}

// Status reports the active server.
func (m *Manager) Status() Status {
	rt := m.current()
	if rt == nil {
		return Status{}
	}
	return statusOf(rt)
}

func statusOf(rt *running) Status {
	st := Status{
		Running:    true,
		Root:       rt.cfg.Root,
		Port:       rt.cfg.Port,
		LAN:        rt.cfg.LAN,
		ShowHidden: rt.cfg.ShowHidden,
		NFS:        rt.cfg.NFS,
		DLNA:       rt.cfg.DLNA,
		LocalURL:   fmt.Sprintf("http://%s:%d/", Loopback, rt.cfg.Port),
	}
	if rt.cfg.LAN {
		st.LANURLs = LANURLs(rt.cfg.Port)
	}
	if rt.cfg.NFS && rt.nfs != nil {
		st.NFSPort = rt.nfs.Port()
		host := firstLANHost(st.LANURLs)
		if host == "" {
			host = "127.0.0.1"
		}
		st.NFSURL = fmt.Sprintf("nfs://%s/", net.JoinHostPort(host, fmt.Sprint(rt.nfs.Port())))
		st.NFSWarning = strings.Join(rt.nfs.Warnings(), " ")
	}
	if rt.cfg.DLNA && rt.dlna != nil {
		st.DLNALocation = rt.dlna.location()
	}
	return st
}

func firstLANHost(urls []string) string {
	if len(urls) == 0 {
		return ""
	}
	u, err := url.Parse(urls[0])
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// Start is an alias for Apply: if a server is already running it is replaced.
func (m *Manager) Start(cfg Config) (Status, error) { return m.Apply(cfg) }

// Apply starts the server with cfg. When a server is already running:
//   - a new address is bound before the old one is closed, so a busy port
//     leaves the current server untouched;
//   - a change of folder or hidden-file policy reuses the same address, with
//     a momentary hand-over between the two listeners.
func (m *Manager) Apply(cfg Config) (Status, error) {
	norm, err := NormalizeConfig(cfg)
	if err != nil {
		return m.Status(), err
	}

	m.op.Lock()
	defer m.op.Unlock()

	root, err := os.OpenRoot(norm.Root)
	if err != nil {
		return m.Status(), fmt.Errorf("无法打开文件夹 %q: %w", norm.Root, err)
	}
	cur := m.current()
	if cur == nil {
		rt, err := m.launch(norm, root)
		if err != nil {
			_ = root.Close()
			return Status{}, err
		}
		m.setActive(rt)
		return statusOf(rt), nil
	}
	if cur.cfg.NFS || cur.cfg.DLNA || norm.NFS || norm.DLNA {
		// NFS (2049), portmap (111) and SSDP (1900) are process-wide
		// resources, and the protocol switches should change as one unit.
		// Stop the old bundle, launch the new one, and rebuild the old bundle
		// if anything fails. The no-protocol path below keeps its original
		// overlap behaviour for ordinary root/port changes.
		m.setActive(nil)
		m.shutdown(cur)
		rt, err := m.launch(norm, root)
		if err == nil {
			m.setActive(rt)
			return statusOf(rt), nil
		}
		_ = root.Close()
		if oldRoot, reopenErr := os.OpenRoot(cur.cfg.Root); reopenErr == nil {
			if restored, restoreErr := m.launch(cur.cfg, oldRoot); restoreErr == nil {
				m.setActive(restored)
				return statusOf(restored), err
			}
			_ = oldRoot.Close()
		}
		return Status{}, err
	}

	samePort := norm.Port != 0 && norm.Port == cur.cfg.Port
	if samePort {
		// The old listener occupies this exact port, and on Windows binding
		// 0.0.0.0 also conflicts with a loopback socket on the same port, so
		// it has to go first. If the new binding fails, restore the old one.
		m.setActive(nil)
		m.shutdown(cur)
		rt, err := m.launch(norm, root)
		if err != nil {
			_ = root.Close()
			if oldRoot, reopenErr := os.OpenRoot(cur.cfg.Root); reopenErr == nil {
				if restored, restoreErr := m.launch(cur.cfg, oldRoot); restoreErr == nil {
					m.setActive(restored)
					return statusOf(restored), err
				}
				_ = oldRoot.Close()
			}
			return Status{}, err
		}
		m.setActive(rt)
		return statusOf(rt), nil
	}

	// A different port/binding can be tested before disturbing the old one.
	rt, err := m.launch(norm, root)
	if err != nil {
		_ = root.Close()
		return statusOf(cur), err
	}
	m.setActive(rt)
	m.shutdown(cur)
	return statusOf(rt), nil
}

// Stop closes the listening socket and active connections. It is idempotent.
func (m *Manager) Stop() error {
	m.op.Lock()
	defer m.op.Unlock()
	m.mu.Lock()
	cur := m.active
	m.active = nil
	m.mu.Unlock()
	if cur == nil {
		return nil
	}
	m.shutdown(cur)
	return nil
}

func (m *Manager) setActive(rt *running) {
	m.mu.Lock()
	m.active = rt
	m.mu.Unlock()
}

func (m *Manager) launch(cfg Config, root *os.Root) (*running, error) {
	host := Loopback
	if cfg.LAN {
		host = AllIPv4
	}
	ln, err := net.Listen("tcp4", net.JoinHostPort(host, fmt.Sprint(cfg.Port)))
	if err != nil {
		return nil, err
	}
	if cfg.Port == 0 {
		addr, ok := ln.Addr().(*net.TCPAddr)
		if !ok {
			_ = ln.Close()
			return nil, errors.New("无法确定系统分配的端口")
		}
		cfg.Port = addr.Port
	}
	rt := &running{cfg: cfg, root: root}
	cleanup := func() {
		if rt.dlna != nil {
			rt.dlna.close()
		}
		if rt.nfs != nil {
			_ = rt.nfs.Close()
		}
		_ = ln.Close()
	}
	if cfg.DLNA {
		baseURL := strings.TrimRight(cfg.DLNABaseURL, "/")
		if baseURL == "" {
			urls := LANURLs(cfg.Port)
			if len(urls) == 0 {
				cleanup()
				return nil, errors.New("未检测到可用的局域网地址，无法开启 DLNA")
			}
			baseURL = strings.TrimRight(urls[0], "/")
		}
		rt.dlna = newDLNA(root, DisplayName(cfg.Root), baseURL, cfg.Port, cfg.ShowHidden)
		fixedDiscoveryBase := ""
		if cfg.DLNABaseURL != "" {
			fixedDiscoveryBase = strings.TrimRight(cfg.DLNABaseURL, "/")
		}
		if err := rt.dlna.startDiscovery(cfg.DLNADiscoveryListen, fixedDiscoveryBase); err != nil {
			rt.dlna = nil
			cleanup()
			return nil, fmt.Errorf("无法开启 DLNA 发现: %w", err)
		}
	}
	if cfg.NFS {
		advertiseHost := firstLANHost(LANURLs(cfg.Port))
		if advertiseHost == "" && cfg.DLNABaseURL != "" {
			if u, err := url.Parse(strings.TrimRight(cfg.DLNABaseURL, "/")); err == nil {
				advertiseHost = u.Hostname()
			}
		}
		nfsSrv, err := nfsserver.Start(nfsserver.Options{
			Root:          cfg.Root,
			ShowHidden:    cfg.ShowHidden,
			ListenAddr:    cfg.NFSListen,
			PortmapAddr:   cfg.PortmapListen,
			AdvertiseHost: advertiseHost,
		})
		if err != nil {
			cleanup()
			return nil, fmt.Errorf("无法开启 NFS 共享: %w", err)
		}
		rt.nfs = nfsSrv
	}
	rt.server = &http.Server{
		Handler:           http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { m.handle(rt, w, r) }),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    128 << 10,
		// No WriteTimeout: a phone may pause a video for minutes mid-stream.
		ErrorLog: log.New(io.Discard, "", 0),
	}
	go func() {
		if err := rt.server.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
			log.Printf("fileserver: serve: %v", err)
		}
	}()
	return rt, nil
}

func (m *Manager) shutdown(rt *running) {
	if rt.dlna != nil {
		rt.dlna.close()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	_ = rt.server.Shutdown(ctx)
	cancel()
	_ = rt.server.Close()
	if rt.nfs != nil {
		_ = rt.nfs.Close()
	}
	_ = rt.root.Close()
}

// responseWriter records the status and byte count while staying out of the
// data path. ReadFrom is forwarded to net/http so its optimised copying still
// runs; io.CopyN in ServeContent reaches it for every file response.
type responseWriter struct {
	http.ResponseWriter
	status int
	bytes  int64
}

func (w *responseWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *responseWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(p)
	w.bytes += int64(n)
	return n, err
}

func (w *responseWriter) ReadFrom(r io.Reader) (int64, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	if rf, ok := w.ResponseWriter.(io.ReaderFrom); ok {
		n, err := rf.ReadFrom(r)
		w.bytes += n
		return n, err
	}
	n, err := io.Copy(w.ResponseWriter, r)
	w.bytes += n
	return n, err
}

func (w *responseWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (m *Manager) handle(rt *running, w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	rw := &responseWriter{ResponseWriter: w}
	cfg := rt.cfg
	defer func() {
		status := rw.status
		if status == 0 {
			status = http.StatusOK
		}
		m.emit(LogEntry{
			Time:     time.Now(),
			Method:   r.Method,
			Path:     safeLogPath(r.URL.Path),
			Status:   status,
			Bytes:    rw.bytes,
			Duration: time.Since(start),
			Client:   clientIP(r.RemoteAddr),
		})
	}()

	if r.URL.Path == brandIconPath {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			rw.Header().Set("Allow", "GET, HEAD")
			writeError(rw, r, http.StatusMethodNotAllowed, "这里只读，不接受写入", "渡口只提供浏览、播放与下载，不会修改或上传文件。")
			return
		}
		h := rw.Header()
		h.Set("Content-Type", "image/png")
		h.Set("Content-Length", strconv.Itoa(len(brand.IconPNG)))
		h.Set("Cache-Control", "public, max-age=604800")
		h.Set("X-Content-Type-Options", "nosniff")
		rw.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = rw.Write(brand.IconPNG)
		}
		return
	}

	if r.URL.Path == dlnaPrefix+"event/content" || r.URL.Path == dlnaPrefix+"event/connection-manager" {
		// The services intentionally declare no evented variables. A control
		// point asking for a subscription is told that eventing is unavailable
		// instead of getting an HTML directory page.
		if rt.dlna == nil {
			http.NotFound(rw, r)
			return
		}
		rw.WriteHeader(http.StatusPreconditionFailed)
		return
	}
	if strings.HasPrefix(r.URL.Path, dlnaPrefix) {
		if rt.dlna == nil {
			writeError(rw, r, http.StatusNotFound, "没有找到这个 DLNA 资源", "DLNA / UPnP 媒体共享当前没有开启。")
			return
		}
		rt.dlna.handleHTTP(rw, r)
		return
	}

	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		rw.Header().Set("Allow", "GET, HEAD")
		writeError(rw, r, http.StatusMethodNotAllowed, "这里只读，不接受写入", "渡口只提供浏览、播放与下载，不会修改或上传文件。")
		return
	}

	rel, canonical, trailing, err := parseRequestPath(r.URL.Path)
	if err != nil {
		writeError(rw, r, http.StatusBadRequest, "这个地址看不懂", "路径中出现了不允许的内容，请返回目录重新进入。")
		return
	}
	if r.URL.Path != canonical {
		redirectTo(rw, r, canonical)
		return
	}
	target := rel
	if target == "" {
		target = "."
	}
	if !cfg.ShowHidden && hasHiddenSegment(rel) {
		// Check before touching the filesystem so the response cannot reveal
		// whether a dot-prefixed path exists or is merely unreadable.
		writeError(rw, r, http.StatusNotFound, "没有找到这个文件", "它可能已被移动、重命名或删除，也可能不在共享目录之内。")
		return
	}

	fi, err := rt.root.Stat(target)
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			writeError(rw, r, http.StatusForbidden, "没有读取这里的权限", "请检查这个文件夹的权限设置，或在渡口里更换共享目录。")
		} else {
			writeError(rw, r, http.StatusNotFound, "没有找到这个文件", "它可能已被移动、重命名或删除，也可能不在共享目录之内。")
		}
		return
	}

	if fi.IsDir() {
		if !trailing {
			redirectTo(rw, r, canonical+"/")
			return
		}
		renderDir(rt, rel, r, rw)
		return
	}
	if trailing {
		writeError(rw, r, http.StatusNotFound, "没有找到这个文件", "它可能已被移动、重命名或删除，也可能不在共享目录之内。")
		return
	}
	serveFile(rt, target, r, rw)
}

func (m *Manager) emit(e LogEntry) {
	m.mu.RLock()
	fn := m.onLog
	m.mu.RUnlock()
	if fn != nil {
		fn(e)
	}
}

// parseRequestPath turns a decoded URL path into a root-relative slash path.
// It rejects parent traversal and Windows separators before os.Root ever sees
// the name. Empty and "." segments are collapsed; the canonical decoded path
// is returned so callers can redirect untidy URLs.
func parseRequestPath(raw string) (rel, canonical string, trailing bool, err error) {
	if raw == "" {
		raw = "/"
	}
	if raw[0] != '/' || strings.ContainsAny(raw, "\\\x00") {
		return "", "", false, errors.New("invalid path")
	}
	trailing = strings.HasSuffix(raw, "/")
	body := strings.TrimPrefix(raw, "/")
	segs := make([]string, 0, 6)
	if body != "" {
		if trailing {
			body = strings.TrimSuffix(body, "/")
		}
		for _, seg := range strings.Split(body, "/") {
			switch seg {
			case "", ".":
				continue
			case "..":
				return "", "", false, errors.New("parent traversal")
			}
			segs = append(segs, seg)
		}
	}
	if len(segs) == 0 {
		return "", "/", true, nil
	}
	rel = strings.Join(segs, "/")
	canonical = "/" + rel
	if trailing {
		canonical += "/"
	}
	return rel, canonical, trailing, nil
}

func hasHiddenSegment(rel string) bool {
	if rel == "" {
		return false
	}
	for _, seg := range strings.Split(rel, "/") {
		if strings.HasPrefix(seg, ".") && seg != "." && seg != ".." {
			return true
		}
	}
	return false
}

func redirectTo(w http.ResponseWriter, r *http.Request, decodedTarget string) {
	target := (&url.URL{Path: decodedTarget}).EscapedPath()
	if target == "" {
		target = "/"
	}
	if r.URL.RawQuery != "" {
		target += "?" + r.URL.RawQuery
	}
	http.Redirect(w, r, target, http.StatusMovedPermanently)
}

func clientIP(remote string) string {
	host, _, err := net.SplitHostPort(remote)
	if err == nil {
		return host
	}
	return remote
}

func safeLogPath(p string) string {
	p = strings.ToValidUTF8(p, "�")
	var b strings.Builder
	for _, r := range p {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
			b.WriteRune('�')
			continue
		}
		b.WriteRune(r)
	}
	out := b.String()
	if len(out) > 360 {
		cut := 360
		for cut > 0 && !utf8.RuneStart(out[cut]) {
			cut--
		}
		out = out[:cut] + "…"
	}
	return out
}

// LANURLs returns reachable IPv4 URLs for the LAN binding, best candidate
// first. Virtual adapters are kept only as a fallback when no physical-looking
// private address exists, since phones cannot reach a VM-only network.
func LANURLs(port int) []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	type candidate struct {
		url   string
		score int
	}
	var preferred, fallback []candidate
	virtualWords := []string{"vmware", "virtualbox", "vbox", "vethernet", "hyper-v", "wsl", "docker", "loopback", "teredo", "isatap", "npcap", "bluetooth", "蓝牙"}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		lowerName := strings.ToLower(iface.Name)
		isVirtual := false
		for _, w := range virtualWords {
			if strings.Contains(lowerName, w) {
				isVirtual = true
				break
			}
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			ip4 := ip.To4()
			if ip4 == nil || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() || ip4.IsUnspecified() {
				continue
			}
			score := 0
			switch {
			case ip4[0] == 192 && ip4[1] == 168:
				score += 50
			case ip4[0] == 10:
				score += 40
			case ip4[0] == 172 && ip4[1] >= 16 && ip4[1] <= 31:
				score += 30
			default:
				score += 5
			}
			if strings.Contains(lowerName, "wi-fi") || strings.Contains(lowerName, "wifi") || strings.Contains(lowerName, "wireless") || strings.Contains(lowerName, "wlan") || strings.Contains(lowerName, "无线") {
				score += 12
			}
			if strings.Contains(lowerName, "以太") || strings.Contains(lowerName, "ethernet") || strings.Contains(lowerName, "eth") {
				score += 10
			}
			c := candidate{url: fmt.Sprintf("http://%s:%d/", ip4.String(), port), score: score}
			if isVirtual {
				c.score -= 100
				fallback = append(fallback, c)
			} else {
				preferred = append(preferred, c)
			}
		}
	}
	if len(preferred) == 0 {
		preferred = fallback
	}
	sort.SliceStable(preferred, func(i, j int) bool {
		if preferred[i].score != preferred[j].score {
			return preferred[i].score > preferred[j].score
		}
		return preferred[i].url < preferred[j].url
	})
	out := make([]string, 0, len(preferred))
	seen := make(map[string]bool)
	for _, c := range preferred {
		if !seen[c.url] {
			seen[c.url] = true
			out = append(out, c.url)
		}
	}
	return out
}

// ListDir reads the immediate children of rel under root. It is used by the
// desktop app's file explorer, including while the HTTP server is stopped.
func ListDir(root, rel string, includeHidden bool) ([]Entry, error) {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	clean, err := cleanExplorerRel(rel)
	if err != nil {
		return nil, err
	}
	if !includeHidden && hasHiddenSegment(clean) {
		return nil, os.ErrNotExist
	}
	return listEntries(dir, clean, includeHidden)
}

func cleanExplorerRel(rel string) (string, error) {
	rel = strings.ReplaceAll(rel, "\\", "/")
	rel = strings.TrimPrefix(rel, "/")
	if rel == "" || rel == "." {
		return ".", nil
	}
	parts := strings.Split(rel, "/")
	for _, p := range parts {
		if p == "" || p == "." || p == ".." {
			return "", os.ErrInvalid
		}
	}
	return strings.Join(parts, "/"), nil
}

func joinRel(dir, name string) string {
	if dir == "" || dir == "." {
		return name
	}
	return dir + "/" + name
}

func listEntries(root *os.Root, rel string, includeHidden bool) ([]Entry, error) {
	target := rel
	if target == "" {
		target = "."
	}
	f, err := root.Open(target)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	dirEntries, err := f.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(dirEntries))
	for _, de := range dirEntries {
		name := de.Name()
		if !includeHidden && strings.HasPrefix(name, ".") {
			continue
		}
		full := joinRel(rel, name)
		info, err := root.Stat(full)
		if err != nil {
			// Broken symlinks and links pointing outside the root cannot be
			// served, so they do not appear in a listing.
			continue
		}
		isDir := info.IsDir()
		if !isDir && !info.Mode().IsRegular() {
			continue
		}
		out = append(out, Entry{
			Name:    name,
			IsDir:   isDir,
			Size:    info.Size(),
			ModTime: info.ModTime(),
			Kind:    Category(name, isDir),
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].IsDir != out[j].IsDir {
			return out[i].IsDir
		}
		a, b := strings.ToLower(out[i].Name), strings.ToLower(out[j].Name)
		if a == b {
			return out[i].Name < out[j].Name
		}
		return a < b
	})
	return out, nil
}

// Summarize counts entries as displayed in a folder listing.
func Summarize(entries []Entry) Summary {
	var s Summary
	for _, e := range entries {
		if e.IsDir {
			s.Dirs++
		} else {
			s.Files++
			s.TotalSize += e.Size
		}
	}
	return s
}

// FilterEntries returns entries matching a case-insensitive substring query.
func FilterEntries(entries []Entry, query string) []Entry {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return slices.Clone(entries)
	}
	out := make([]Entry, 0, len(entries))
	for _, e := range entries {
		if strings.Contains(strings.ToLower(e.Name), q) {
			out = append(out, e)
		}
	}
	return out
}
