package fileserver

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

//go:embed listing.html
var listingHTML string

//go:embed error.html
var errorHTML string

var (
	listingTmpl = template.Must(template.New("listing").Parse(listingHTML))
	errorTmpl   = template.Must(template.New("error").Parse(errorHTML))
)

type crumb struct {
	Name    string
	Href    string
	Current bool
	Last    bool
}

type listingEntry struct {
	Name         string
	NameLower    string
	Kind         string
	Href         string
	DownloadHref string
	Size         int64
	SizeText     string
	ModText      string
	ModUnix      int64
	IsDir        bool
}

type listingPage struct {
	Title       string
	RootHref    string
	ParentHref  string
	Breadcrumbs []crumb
	DirCount    int
	FileCount   int
	TotalSize   string
	HasEntries  bool
	Entries     []listingEntry
	Year        int
}

type errorPage struct {
	Status  int
	Title   string
	Message string
}

func targetName(rel string) string {
	if rel == "" {
		return "."
	}
	return rel
}

func encodedPath(decoded string) string {
	return (&url.URL{Path: decoded}).EscapedPath()
}

// DisplayName returns a friendly label for a shared folder.
func DisplayName(root string) string {
	clean := filepath.Clean(root)
	base := filepath.Base(clean)
	if base == "." || base == string(filepath.Separator) || base == "/" {
		if vol := filepath.VolumeName(clean); vol != "" {
			return vol
		}
		return "共享目录"
	}
	return base
}

func renderDir(rt *running, rel string, r *http.Request, w http.ResponseWriter) {
	q := r.URL.Query()
	forceBrowse := q.Get("browse") == "1"

	if !forceBrowse {
		for _, index := range []string{"index.html", "index.htm"} {
			indexRel := joinRel(rel, index)
			if fi, err := rt.root.Stat(indexRel); err == nil && fi.Mode().IsRegular() {
				// Like python -m http.server, a directory with an index file
				// serves it. ?browse=1 forces the listing; ?download=1 turns
				// the index itself into an attachment.
				serveFile(rt, indexRel, r, w)
				return
			}
		}
	}

	entries, err := listEntries(rt.root, targetName(rel), rt.cfg.ShowHidden)
	if err != nil {
		switch {
		case errors.Is(err, os.ErrPermission):
			writeError(w, r, http.StatusForbidden, "没有读取这里的权限", "请检查这个文件夹的权限设置，或在渡口里更换共享目录。")
		default:
			writeError(w, r, http.StatusInternalServerError, "这一页没能打开", "读取文件夹时遇到了问题。请稍后再试，或在渡口里更换共享目录。")
		}
		return
	}

	rootName := DisplayName(rt.cfg.Root)
	page := buildListingPage(rel, rootName, entries, forceBrowse)
	var buf bytes.Buffer
	if err := listingTmpl.Execute(&buf, page); err != nil {
		writeError(w, r, http.StatusInternalServerError, "这一页没能打开", "生成目录列表时遇到了问题。")
		return
	}

	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Length", strconv.Itoa(buf.Len()))
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; img-src 'self' data:; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(buf.Bytes())
	}
}

func buildListingPage(rel, rootName string, entries []Entry, forceBrowse bool) listingPage {
	suffix := ""
	if forceBrowse {
		suffix = "?browse=1"
	}
	dirHref := func(relDir string) string {
		decoded := "/"
		if relDir != "" {
			decoded += relDir + "/"
		}
		return encodedPath(decoded) + suffix
	}

	var parts []string
	if rel != "" {
		parts = strings.Split(rel, "/")
	}
	page := listingPage{
		RootHref:  dirHref(""),
		Title:     rootName,
		TotalSize: FormatBytes(0),
		Year:      time.Now().Year(),
	}
	if len(parts) > 0 {
		page.Title = parts[len(parts)-1]
		parentRel := path.Dir(rel)
		if parentRel == "." {
			parentRel = ""
		}
		page.ParentHref = dirHref(parentRel)
	}

	page.Breadcrumbs = append(page.Breadcrumbs, crumb{Name: rootName, Href: page.RootHref, Current: len(parts) == 0, Last: len(parts) == 0})
	acc := ""
	for i, part := range parts {
		if acc == "" {
			acc = part
		} else {
			acc += "/" + part
		}
		page.Breadcrumbs[len(page.Breadcrumbs)-1].Last = false
		page.Breadcrumbs[len(page.Breadcrumbs)-1].Current = false
		current := i == len(parts)-1
		page.Breadcrumbs = append(page.Breadcrumbs, crumb{Name: part, Href: dirHref(acc), Current: current, Last: current})
	}

	for _, e := range entries {
		decoded := "/" + joinRel(rel, e.Name)
		if e.IsDir {
			decoded += "/"
		}
		href := encodedPath(decoded)
		if e.IsDir && forceBrowse {
			href += suffix
		}
		sizeText := "—"
		if !e.IsDir {
			sizeText = FormatBytes(e.Size)
		}
		modText := "—"
		var modUnix int64
		if !e.ModTime.IsZero() {
			modText = e.ModTime.Local().Format("2006-01-02 15:04")
			modUnix = e.ModTime.UnixMilli()
		}
		entry := listingEntry{
			Name:      e.Name,
			NameLower: strings.ToLower(e.Name),
			Kind:      e.Kind,
			Href:      href,
			Size:      e.Size,
			SizeText:  sizeText,
			ModText:   modText,
			ModUnix:   modUnix,
			IsDir:     e.IsDir,
		}
		if !e.IsDir {
			entry.DownloadHref = href + "?download=1"
		}
		page.Entries = append(page.Entries, entry)
	}
	summary := Summarize(entries)
	page.DirCount = summary.Dirs
	page.FileCount = summary.Files
	page.TotalSize = FormatBytes(summary.TotalSize)
	page.HasEntries = len(page.Entries) > 0
	return page
}

func serveFile(rt *running, rel string, r *http.Request, w http.ResponseWriter) {
	f, err := rt.root.Open(rel)
	if err != nil {
		pathError(w, r, err)
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		writeError(w, r, http.StatusNotFound, "没有找到这个文件", "它可能已被移动、重命名或删除，也可能不在共享目录之内。")
		return
	}

	h := w.Header()
	h.Set("Content-Type", mimeFor(fi.Name()))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Accept-Ranges", "bytes")
	h.Set("Cache-Control", "no-cache")
	h.Set("ETag", fmt.Sprintf("\"%x-%x\"", fi.Size(), fi.ModTime().UnixNano()))
	// DLNA renderers ask for these two headers before opening a media URL.
	// Browsers simply ignore them; Range/HEAD behaviour is unchanged.
	if strings.EqualFold(strings.TrimSpace(r.Header.Get("getcontentFeatures.dlna.org")), "1") {
		h.Set("contentFeatures.dlna.org", dlnaContentFeatures)
	}
	if mode := strings.TrimSpace(r.Header.Get("transferMode.dlna.org")); mode != "" {
		switch strings.ToLower(mode) {
		case "streaming":
			h.Set("transferMode.dlna.org", "Streaming")
		case "interactive":
			h.Set("transferMode.dlna.org", "Interactive")
		}
	}

	disposition := "inline"
	if r.URL.Query().Get("download") == "1" {
		disposition = "attachment"
	}
	if cd := mime.FormatMediaType(disposition, map[string]string{"filename": fi.Name()}); cd != "" {
		h.Set("Content-Disposition", cd)
	}

	// ServeContent streams directly from the *os.File. It handles HEAD,
	// Range/If-Range, If-None-Match, If-Modified-Since and 416 responses, so
	// mobile browsers can start, seek and pause video without copied buffers.
	http.ServeContent(w, r, fi.Name(), fi.ModTime(), f)
}

func pathError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, os.ErrPermission) {
		writeError(w, r, http.StatusForbidden, "没有读取这个文件的权限", "请检查文件权限，或返回目录选择其他文件。")
		return
	}
	writeError(w, r, http.StatusNotFound, "没有找到这个文件", "它可能已被移动、重命名或删除，也可能不在共享目录之内。")
}

func writeError(w http.ResponseWriter, r *http.Request, status int, title, message string) {
	var buf bytes.Buffer
	if err := errorTmpl.Execute(&buf, errorPage{Status: status, Title: title, Message: message}); err != nil {
		http.Error(w, http.StatusText(status), status)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Length", strconv.Itoa(buf.Len()))
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	w.WriteHeader(status)
	if r.Method != http.MethodHead {
		_, _ = w.Write(buf.Bytes())
	}
}

// Entry is one visible item in a directory. The same type feeds the browser
// listing and the desktop app's file explorer.
type Entry struct {
	Name    string    `json:"name"`
	IsDir   bool      `json:"isDir"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"modTime"`
	Kind    string    `json:"kind"`
}

// Category names the icon family for a file.
func Category(name string, isDir bool) string {
	if isDir {
		return "folder"
	}
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".bmp", ".tif", ".tiff", ".ico", ".heic", ".heif", ".avif", ".svg":
		return "image"
	case ".mp4", ".m4v", ".mov", ".webm", ".mkv", ".avi", ".wmv", ".flv", ".mpg", ".mpeg", ".mpeg4", ".3gp", ".3g2", ".ts", ".m2ts", ".mts", ".ogv":
		return "video"
	case ".mp3", ".wav", ".flac", ".aac", ".m4a", ".ogg", ".oga", ".opus", ".wma", ".aiff", ".aif", ".mid", ".midi":
		return "audio"
	case ".pdf":
		return "pdf"
	case ".doc", ".docx", ".rtf", ".odt", ".pages", ".epub", ".mobi":
		return "doc"
	case ".xls", ".xlsx", ".xlsm", ".csv", ".tsv", ".ods", ".numbers":
		return "sheet"
	case ".ppt", ".pptx", ".odp", ".key":
		return "slide"
	case ".zip", ".rar", ".7z", ".tar", ".gz", ".tgz", ".bz2", ".xz", ".zst", ".lz", ".cab", ".iso":
		return "archive"
	case ".go", ".js", ".mjs", ".cjs", ".jsx", ".tsx", ".py", ".pyw", ".java", ".kt", ".kts", ".c", ".h", ".cc", ".cpp", ".hpp", ".cs", ".rs", ".rb", ".php", ".swift", ".m", ".mm", ".html", ".htm", ".css", ".scss", ".less", ".json", ".jsonc", ".yaml", ".yml", ".xml", ".toml", ".ini", ".cfg", ".conf", ".env", ".sh", ".bash", ".zsh", ".ps1", ".bat", ".cmd", ".sql", ".vue", ".svelte", ".gradle", ".lua", ".r", ".dart", ".scala", ".ex", ".exs", ".erl", ".hs", ".zig", ".nim", ".v":
		return "code"
	case ".txt", ".md", ".markdown", ".log", ".rst", ".nfo", ".srt", ".vtt", ".ass", ".ssa", ".tex", ".readme":
		return "text"
	case ".exe", ".msi", ".msix", ".appx", ".dmg", ".pkg", ".deb", ".rpm", ".apk", ".ipa", ".appimage", ".jar", ".com", ".dll", ".so", ".dylib":
		return "exe"
	default:
		return "file"
	}
}

// mimeTypes makes media types deterministic on every OS, rather than relying
// on the Windows registry being populated for each video extension.
var mimeTypes = map[string]string{
	".html": "text/html; charset=utf-8", ".htm": "text/html; charset=utf-8",
	".css": "text/css; charset=utf-8", ".js": "text/javascript; charset=utf-8", ".mjs": "text/javascript; charset=utf-8",
	".json": "application/json; charset=utf-8", ".map": "application/json; charset=utf-8",
	".txt": "text/plain; charset=utf-8", ".log": "text/plain; charset=utf-8", ".md": "text/markdown; charset=utf-8",
	".markdown": "text/markdown; charset=utf-8", ".csv": "text/csv; charset=utf-8", ".tsv": "text/tab-separated-values; charset=utf-8",
	".xml": "application/xml; charset=utf-8", ".yaml": "application/yaml; charset=utf-8", ".yml": "application/yaml; charset=utf-8",
	".svg": "image/svg+xml", ".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".jfif": "image/jpeg",
	".gif": "image/gif", ".webp": "image/webp", ".avif": "image/avif", ".bmp": "image/bmp", ".ico": "image/x-icon",
	".tif": "image/tiff", ".tiff": "image/tiff", ".heic": "image/heic", ".heif": "image/heif",
	".mp4": "video/mp4", ".m4v": "video/mp4", ".mov": "video/quicktime", ".webm": "video/webm",
	".mkv": "video/x-matroska", ".avi": "video/x-msvideo", ".wmv": "video/x-ms-wmv", ".flv": "video/x-flv",
	".mpg": "video/mpeg", ".mpeg": "video/mpeg", ".mpeg4": "video/mp4", ".3gp": "video/3gpp", ".3g2": "video/3gpp2",
	".ts": "video/mp2t", ".m2ts": "video/mp2t", ".mts": "video/mp2t", ".ogv": "video/ogg",
	".mp3": "audio/mpeg", ".wav": "audio/wav", ".flac": "audio/flac", ".aac": "audio/aac",
	".m4a": "audio/mp4", ".ogg": "audio/ogg", ".oga": "audio/ogg", ".opus": "audio/ogg", ".wma": "audio/x-ms-wma",
	".aif": "audio/aiff", ".aiff": "audio/aiff", ".mid": "audio/midi", ".midi": "audio/midi",
	".pdf": "application/pdf", ".rtf": "application/rtf", ".epub": "application/epub+zip",
	".doc": "application/msword", ".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".xls": "application/vnd.ms-excel", ".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".xlsm": "application/vnd.ms-excel.sheet.macroEnabled.12",
	".ppt":  "application/vnd.ms-powerpoint", ".pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	".odt": "application/vnd.oasis.opendocument.text", ".ods": "application/vnd.oasis.opendocument.spreadsheet", ".odp": "application/vnd.oasis.opendocument.presentation",
	".zip": "application/zip", ".rar": "application/vnd.rar", ".7z": "application/x-7z-compressed",
	".tar": "application/x-tar", ".gz": "application/gzip", ".tgz": "application/gzip", ".bz2": "application/x-bzip2",
	".xz": "application/x-xz", ".zst": "application/zstd", ".iso": "application/x-iso9660-image",
	".woff": "font/woff", ".woff2": "font/woff2", ".ttf": "font/ttf", ".otf": "font/otf",
	".wasm": "application/wasm", ".m3u8": "application/vnd.apple.mpegurl", ".m3u": "audio/x-mpegurl",
	".vtt": "text/vtt; charset=utf-8", ".srt": "application/x-subrip; charset=utf-8",
	".apk": "application/vnd.android.package-archive", ".exe": "application/vnd.microsoft.portable-executable",
	".msi": "application/x-msi", ".dmg": "application/x-apple-diskimage", ".deb": "application/vnd.debian.binary-package",
	".rpm": "application/x-rpm",
}

func mimeFor(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	if mt, ok := mimeTypes[ext]; ok {
		return mt
	}
	if mt := mime.TypeByExtension(ext); mt != "" {
		return mt
	}
	return "application/octet-stream"
}

// FormatBytes renders a size in binary units for people.
func FormatBytes(n int64) string {
	if n < 0 {
		n = 0
	}
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	units := []string{"KB", "MB", "GB", "TB", "PB"}
	value := float64(n)
	u := ""
	for _, unit := range units {
		value /= 1024
		u = unit
		if value < 1024 {
			break
		}
	}
	if value >= 100 {
		return fmt.Sprintf("%.0f %s", value, u)
	}
	if value >= 10 {
		return fmt.Sprintf("%.1f %s", value, u)
	}
	return fmt.Sprintf("%.2f %s", value, u)
}

// FriendlyError turns low-level networking and filesystem failures into a
// sentence that is useful to someone using the app, while keeping the
// original error for logs and tests.
func FriendlyError(err error) string {
	if err == nil {
		return ""
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "address already in use"), strings.Contains(msg, "only one usage of each socket address"), strings.Contains(msg, "eaddrinuse"):
		return "这个端口已被其他程序占用，请换一个端口再试。"
	case strings.Contains(msg, "permission denied"), strings.Contains(msg, "access is denied"), strings.Contains(msg, "forbidden"), strings.Contains(msg, "eacces"):
		return "没有权限使用这个端口或文件夹，请换一个 1024 以上的端口，或选择其他目录。"
	case strings.Contains(msg, "cannot assign requested address"), strings.Contains(msg, "requested address is not valid"):
		return "这个网络地址在本机不可用，请关闭局域网访问后重试。"
	case errors.Is(err, fs.ErrNotExist), strings.Contains(msg, "cannot find the file"), strings.Contains(msg, "no such file"):
		return "找不到这个文件夹，它可能已被移动或删除。"
	case strings.Contains(msg, "not a directory"):
		return "所选路径不是文件夹。"
	case strings.Contains(msg, "too many open files"):
		return "系统打开的文件过多，请稍后再试。"
	default:
		return "操作没有完成：" + err.Error()
	}
}
