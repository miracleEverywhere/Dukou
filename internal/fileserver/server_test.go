package fileserver

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func writeTestFile(t *testing.T, name string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func startTestServer(t *testing.T, root string) (*Manager, Status) {
	t.Helper()
	m := NewManager()
	t.Cleanup(func() { _ = m.Stop() })
	st, err := m.Start(Config{Root: root, Port: 0})
	if err != nil {
		t.Fatalf("start server: %v", err)
	}
	if !st.Running || st.Port == 0 || st.LocalURL == "" {
		t.Fatalf("unexpected status: %+v", st)
	}
	return m, st
}

func httpClient() *http.Client {
	return &http.Client{Timeout: 8 * time.Second}
}

func get(t *testing.T, url string) (*http.Response, []byte) {
	t.Helper()
	res, err := httpClient().Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatalf("read %s: %v", url, err)
	}
	return res, body
}

func benchmarkFile(t testing.TB, size int) []byte {
	t.Helper()
	data := make([]byte, size)
	for i := range data {
		data[i] = byte(i*31 + i/251)
	}
	return data
}

func TestDirectoryListingAndHiddenFiles(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "hello.txt"), []byte("hello, sailor"))
	writeTestFile(t, filepath.Join(root, "中文 名.txt"), []byte("你好，渡口"))
	writeTestFile(t, filepath.Join(root, ".env"), []byte("TOP-SECRET=1"))
	writeTestFile(t, filepath.Join(root, "docs", "readme.md"), []byte("# Guide\n"))
	writeTestFile(t, filepath.Join(root, "A & B.txt"), []byte("ampersand"))

	m, st := startTestServer(t, root)
	res, body := get(t, st.LocalURL)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", res.StatusCode)
	}
	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Errorf("Content-Type = %q", ct)
	}
	if csp := res.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") {
		t.Errorf("missing CSP: %q", csp)
	}
	html := string(body)
	for _, want := range []string{"hello.txt", "中文 名.txt", "docs", "A &amp; B.txt", "<strong>3</strong> 个文件", "只读共享"} {
		if !strings.Contains(html, want) {
			t.Errorf("listing does not contain %q", want)
		}
	}
	for _, unwanted := range []string{".env", "TOP-SECRET", "A & B.txt"} {
		if strings.Contains(html, unwanted) {
			t.Errorf("listing leaked %q", unwanted)
		}
	}
	if got := strings.Count(html, `class="file-row kind-`); got != 4 {
		t.Errorf("rendered %d rows, want 4 (docs + 3 visible files)", got)
	}

	// A hidden path is not reachable while hidden files are off.
	res, body = get(t, st.LocalURL+".env")
	if res.StatusCode != http.StatusNotFound || strings.Contains(string(body), "TOP-SECRET") {
		t.Errorf("hidden file status=%d body=%q", res.StatusCode, body)
	}

	// Turning hidden files on changes the same server without changing port.
	st2, err := m.Apply(Config{Root: root, Port: st.Port, ShowHidden: true})
	if err != nil {
		t.Fatalf("enable hidden files: %v", err)
	}
	if st2.Port != st.Port {
		t.Errorf("port changed from %d to %d", st.Port, st2.Port)
	}
	res, body = get(t, st.LocalURL+".env")
	if res.StatusCode != http.StatusOK || string(body) != "TOP-SECRET=1" {
		t.Errorf("hidden file with option on: status=%d body=%q", res.StatusCode, body)
	}
	_, listing := get(t, st.LocalURL)
	if !strings.Contains(string(listing), ".env") {
		t.Error("listing should show .env when hidden files are enabled")
	}
}

func TestHTMLTemplateEscapesFileNames(t *testing.T) {
	entries := []Entry{
		{Name: `<img src=x onerror=alert(1)>.txt`, Kind: "text", Size: 12, ModTime: time.Unix(1_700_000_000, 0)},
		{Name: `quote"&'<name>.txt`, Kind: "file", Size: 1, ModTime: time.Unix(1_700_000_000, 0)},
	}
	page := buildListingPage("", "root", entries, false)
	var buf bytes.Buffer
	if err := listingTmpl.Execute(&buf, page); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if strings.Contains(out, "<img src=x") || strings.Contains(out, `<name>`) {
		t.Fatalf("unsafe file name rendered as markup:\n%s", out)
	}
	for _, want := range []string{"&lt;img src=x onerror=alert(1)&gt;.txt", "quote&#34;&amp;&#39;&lt;name&gt;.txt", "%3Cimg%20src=x%20onerror=alert%281%29%3E.txt"} {
		if !strings.Contains(out, want) {
			t.Errorf("escaped output does not contain %q", want)
		}
	}
	if strings.Contains(out, "javascript:") {
		t.Error("unexpected scheme in generated listing")
	}
}

func TestIndexHTMLAndForcedBrowse(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "index.html"), []byte("<h1>Home sweet home</h1>"))
	writeTestFile(t, filepath.Join(root, "docs", "index.html"), []byte("<h1>Docs index</h1>"))
	writeTestFile(t, filepath.Join(root, "docs", "notes.txt"), []byte("notes"))
	if err := os.MkdirAll(filepath.Join(root, "plain"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(root, "plain", "a.txt"), []byte("a"))

	_, st := startTestServer(t, root)
	res, body := get(t, st.LocalURL)
	if res.StatusCode != http.StatusOK || !strings.Contains(string(body), "Home sweet home") {
		t.Fatalf("root index not served: status=%d body=%q", res.StatusCode, body)
	}
	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Errorf("index Content-Type = %q", ct)
	}

	// A directory URL without a trailing slash redirects once.
	noFollow := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := noFollow.Get(st.LocalURL + "plain")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusMovedPermanently || res.Header.Get("Location") != "/plain/" {
		t.Errorf("redirect = %d %q", res.StatusCode, res.Header.Get("Location"))
	}

	res, body = get(t, st.LocalURL+"plain/")
	if res.StatusCode != http.StatusOK || !strings.Contains(string(body), "a.txt") || !strings.Contains(string(body), "这里") {
		t.Errorf("plain directory listing failed: %d %q", res.StatusCode, body)
	}

	_, body = get(t, st.LocalURL+"docs/")
	if !strings.Contains(string(body), "Docs index") {
		t.Errorf("docs index not served: %q", body)
	}
	// ?browse=1 forces a real directory listing even when an index exists.
	res, body = get(t, st.LocalURL+"docs/?browse=1")
	if res.StatusCode != http.StatusOK || strings.Contains(string(body), "Docs index") {
		t.Errorf("browse should list instead of serving index: status=%d", res.StatusCode)
	}
	for _, want := range []string{"index.html", "notes.txt", "?browse=1"} {
		if !strings.Contains(string(body), want) {
			t.Errorf("forced listing missing %q", want)
		}
	}
	// The README documents index behavior; directory downloads with an index
	// are attachments, not an inline index.
	res, _ = get(t, st.LocalURL+"docs/?download=1")
	if cd := res.Header.Get("Content-Disposition"); !strings.HasPrefix(cd, "attachment") {
		t.Errorf("download index Content-Disposition = %q", cd)
	}
}

func TestRangeRequestsAndVideoHeaders(t *testing.T) {
	root := t.TempDir()
	data := benchmarkFile(t, 1<<20+123)
	movie := filepath.Join(root, "假日 电影.mp4")
	writeTestFile(t, movie, data)
	mod := time.Date(2026, 2, 3, 4, 5, 6, 123456789, time.UTC)
	if err := os.Chtimes(movie, mod, mod); err != nil {
		t.Fatal(err)
	}
	_, st := startTestServer(t, root)
	url := st.LocalURL + "假日%20电影.mp4"

	// Full GET.
	res, body := get(t, url)
	if res.StatusCode != http.StatusOK || !bytes.Equal(body, data) {
		t.Fatalf("full GET: status=%d bytes=%d", res.StatusCode, len(body))
	}
	if got := res.Header.Get("Content-Type"); got != "video/mp4" {
		t.Errorf("Content-Type = %q", got)
	}
	if got := res.Header.Get("Accept-Ranges"); got != "bytes" {
		t.Errorf("Accept-Ranges = %q", got)
	}
	if cd := res.Header.Get("Content-Disposition"); !strings.HasPrefix(cd, "inline") {
		t.Errorf("normal video must be inline, got %q", cd)
	}
	etag := res.Header.Get("ETag")
	if etag == "" || strings.HasPrefix(etag, "W/") {
		t.Errorf("need a strong ETag for If-Range, got %q", etag)
	}
	if res.Header.Get("Last-Modified") == "" {
		t.Error("Last-Modified missing")
	}
	if got := res.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q", got)
	}

	// HEAD.
	req, _ := http.NewRequest(http.MethodHead, url, nil)
	res, err := httpClient().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK || len(body) != 0 || res.Header.Get("Content-Length") != fmt.Sprint(len(data)) {
		t.Errorf("HEAD: status=%d body=%d length=%q", res.StatusCode, len(body), res.Header.Get("Content-Length"))
	}

	// Byte range: the form mobile Safari sends first.
	rangeReq := func(spec string, ifRange string) *http.Response {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, url, nil)
		req.Header.Set("Range", spec)
		if ifRange != "" {
			req.Header.Set("If-Range", ifRange)
		}
		res, err := httpClient().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	res = rangeReq("bytes=100-199", "")
	body, _ = io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusPartialContent {
		t.Fatalf("range status = %d", res.StatusCode)
	}
	if !bytes.Equal(body, data[100:200]) {
		t.Errorf("range body differs: got %d bytes", len(body))
	}
	if got, want := res.Header.Get("Content-Range"), fmt.Sprintf("bytes 100-199/%d", len(data)); got != want {
		t.Errorf("Content-Range = %q, want %q", got, want)
	}
	if got, want := res.Header.Get("Content-Length"), "100"; got != want {
		t.Errorf("Content-Length = %q, want %q", got, want)
	}
	if ct := res.Header.Get("Content-Type"); ct != "video/mp4" {
		t.Errorf("range Content-Type = %q", ct)
	}

	// Open-ended range: playback to EOF.
	res = rangeReq("bytes=104800-", "")
	body, _ = io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusPartialContent || !bytes.Equal(body, data[104800:]) {
		t.Errorf("open-ended range: status=%d len=%d", res.StatusCode, len(body))
	}

	// Suffix range: players probe the MP4 moov atom at the end of a file.
	res = rangeReq("bytes=-50", "")
	body, _ = io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusPartialContent || !bytes.Equal(body, data[len(data)-50:]) {
		t.Errorf("suffix range: status=%d len=%d", res.StatusCode, len(body))
	}

	// If-Range with the current ETag resumes the partial transfer.
	res = rangeReq("bytes=200-299", etag)
	body, _ = io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusPartialContent || !bytes.Equal(body, data[200:300]) {
		t.Errorf("If-Range resume: status=%d len=%d", res.StatusCode, len(body))
	}
	// A stale validator gets the complete, new representation.
	res = rangeReq("bytes=200-299", `"stale"`)
	body, _ = io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK || !bytes.Equal(body, data) {
		t.Errorf("stale If-Range should yield 200 full file: status=%d len=%d", res.StatusCode, len(body))
	}

	// Conditional GET via ETag.
	req, _ = http.NewRequest(http.MethodGet, url, nil)
	req.Header.Set("If-None-Match", etag)
	res, err = httpClient().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNotModified {
		t.Errorf("If-None-Match status = %d, want 304", res.StatusCode)
	}

	// Unsatisfiable range.
	res = rangeReq("bytes=999999999-", "")
	res.Body.Close()
	if res.StatusCode != http.StatusRequestedRangeNotSatisfiable {
		t.Errorf("unsatisfiable range status = %d, want 416", res.StatusCode)
	}
	if got := res.Header.Get("Content-Range"); got != fmt.Sprintf("bytes */%d", len(data)) {
		t.Errorf("416 Content-Range = %q", got)
	}

	// Download forces attachment while keeping range support.
	req, _ = http.NewRequest(http.MethodGet, url+"?download=1", nil)
	req.Header.Set("Range", "bytes=0-9")
	res, err = httpClient().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusPartialContent || !bytes.Equal(body, data[:10]) {
		t.Errorf("download range: status=%d len=%d", res.StatusCode, len(body))
	}
	if cd := res.Header.Get("Content-Disposition"); !strings.HasPrefix(cd, "attachment") || !strings.Contains(cd, "filename") {
		t.Errorf("download Content-Disposition = %q", cd)
	}
}

func TestMIMETypes(t *testing.T) {
	cases := map[string]string{
		"a.mp4": "video/mp4", "a.m4v": "video/mp4", "a.webm": "video/webm", "a.mov": "video/quicktime",
		"a.mkv": "video/x-matroska", "a.mp3": "audio/mpeg", "a.flac": "audio/flac", "a.jpg": "image/jpeg",
		"a.pdf": "application/pdf", "a.html": "text/html; charset=utf-8", "a.unknownext": "application/octet-stream",
		"A.MP4": "video/mp4",
	}
	for name, want := range cases {
		if got := mimeFor(name); got != want {
			t.Errorf("mimeFor(%q) = %q, want %q", name, got, want)
		}
	}
	if got := Category("holiday.MP4", false); got != "video" {
		t.Errorf("Category video = %q", got)
	}
	if got := Category("anything", true); got != "folder" {
		t.Errorf("Category folder = %q", got)
	}
}

func TestPathTraversalAndMethodSafety(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "sub", "file.txt"), []byte("inside"))
	writeTestFile(t, filepath.Join(root, ".hidden"), []byte("hidden"))
	outsideDir := t.TempDir()
	outsideFile := filepath.Join(outsideDir, "secret.txt")
	writeTestFile(t, outsideFile, []byte("OUTSIDE-SECRET"))

	m, st := startTestServer(t, root)
	rt := m.current()
	if rt == nil {
		t.Fatal("server not running")
	}

	malicious := []string{
		"/../secret.txt",
		"/../../secret.txt",
		"/sub/../../secret.txt",
		"/..%2fsecret.txt",
		"/sub/%2e%2e/%2e%2e/secret.txt",
		"/..\\secret.txt",
		"/sub\\..\\..\\secret.txt",
		"/sub/file.txt\x00.jpg",
	}
	for _, p := range malicious {
		req := httptest.NewRequest(http.MethodGet, "http://example.invalid/", nil)
		req.URL.Path = p
		rec := httptest.NewRecorder()
		m.handle(rt, rec, req)
		if rec.Code == http.StatusOK || strings.Contains(rec.Body.String(), "OUTSIDE-SECRET") || strings.Contains(rec.Body.String(), "inside") {
			t.Errorf("traversal %q returned status %d", p, rec.Code)
		}
	}

	// Over the real wire, percent-encoded dot segments decode before routing.
	res, err := httpClient().Get(st.LocalURL + "%2e%2e/secret.txt")
	if err == nil {
		res.Body.Close()
		if res.StatusCode == http.StatusOK {
			t.Error("encoded traversal unexpectedly succeeded")
		}
	}

	// Untidy but harmless paths canonicalize with a redirect, not a leak.
	for raw, want := range map[string]string{
		"/sub/../sub/file.txt": "",
		"//sub":                "/sub",
	} {
		req := httptest.NewRequest(http.MethodGet, "http://example.invalid/", nil)
		req.URL.Path = raw
		rec := httptest.NewRecorder()
		m.handle(rt, rec, req)
		if want == "" && rec.Code != http.StatusBadRequest {
			t.Errorf("%q status = %d, want 400", raw, rec.Code)
		}
		if want != "" && (rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != want) {
			t.Errorf("%q redirect = %d %q, want %q", raw, rec.Code, rec.Header().Get("Location"), want)
		}
	}

	// Writes are refused with Allow: GET, HEAD and leave files untouched.
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch, http.MethodOptions} {
		req, _ := http.NewRequest(method, st.LocalURL+"sub/file.txt", strings.NewReader("overwrite"))
		res, err := httpClient().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusMethodNotAllowed || res.Header.Get("Allow") != "GET, HEAD" {
			t.Errorf("%s status=%d Allow=%q", method, res.StatusCode, res.Header.Get("Allow"))
		}
	}
	if got, _ := os.ReadFile(filepath.Join(root, "sub", "file.txt")); string(got) != "inside" {
		t.Errorf("POST changed the served file: %q", got)
	}
	// A file URL with a trailing slash is not a directory listing.
	req := httptest.NewRequest(http.MethodGet, "http://example.invalid/", nil)
	req.URL.Path = "/sub/file.txt/"
	rec := httptest.NewRecorder()
	m.handle(rt, rec, req)
	if rec.Code != http.StatusNotFound {
		t.Errorf("file with trailing slash status = %d, want 404", rec.Code)
	}

	// A missing path gets the branded 404 page, still without path details.
	res, body := get(t, st.LocalURL+"missing")
	if res.StatusCode != http.StatusNotFound || !strings.Contains(string(body), "没有找到") {
		t.Errorf("missing: status=%d", res.StatusCode)
	}
}

func TestSymlinksCannotEscapeRoot(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "inside.txt"), []byte("inside"))
	outsideDir := t.TempDir()
	outsideFile := filepath.Join(outsideDir, "outside.txt")
	writeTestFile(t, outsideFile, []byte("OUTSIDE-SECRET"))

	if err := os.Symlink(outsideFile, filepath.Join(root, "leak.txt")); err != nil {
		t.Skipf("cannot create symlinks on this machine: %v", err)
	}
	if err := os.Symlink(outsideDir, filepath.Join(root, "leakdir")); err != nil {
		t.Skipf("cannot create directory symlinks: %v", err)
	}
	// os.Root only follows relative symlinks whose targets stay in the root.
	if err := os.Symlink("inside.txt", filepath.Join(root, "alias.txt")); err != nil {
		t.Logf("cannot create internal symlink: %v", err)
	}

	_, st := startTestServer(t, root)
	res, body := get(t, st.LocalURL+"leak.txt")
	if res.StatusCode == http.StatusOK || strings.Contains(string(body), "OUTSIDE-SECRET") {
		t.Errorf("symlink leaked outside file: status=%d", res.StatusCode)
	}
	res, body = get(t, st.LocalURL+"leakdir/outside.txt")
	if res.StatusCode == http.StatusOK || strings.Contains(string(body), "OUTSIDE-SECRET") {
		t.Errorf("directory symlink leaked outside file: status=%d", res.StatusCode)
	}
	_, listing := get(t, st.LocalURL)
	if strings.Contains(string(listing), "leak.txt") || strings.Contains(string(listing), "leakdir") {
		t.Error("listing should hide links that escape the root")
	}
	// An absolute symlink planted inside the root is also rejected.
	if err := os.Symlink("leak.txt", filepath.Join(root, "leak2.txt")); err == nil {
		res, body = get(t, st.LocalURL+"leak2.txt")
		if res.StatusCode == http.StatusOK || strings.Contains(string(body), "OUTSIDE-SECRET") {
			t.Error("chained symlink leaked outside file")
		}
	}
	// A link that stays inside the root is still useful.
	if _, err := os.Lstat(filepath.Join(root, "alias.txt")); err == nil {
		res, body = get(t, st.LocalURL+"alias.txt")
		if res.StatusCode != http.StatusOK || string(body) != "inside" {
			t.Errorf("internal symlink: status=%d body=%q", res.StatusCode, body)
		}
	}
}

func TestApplySwapsServersAndKeepsOldOnError(t *testing.T) {
	root1 := t.TempDir()
	root2 := t.TempDir()
	writeTestFile(t, filepath.Join(root1, "first.txt"), []byte("from root one"))
	writeTestFile(t, filepath.Join(root2, "second.txt"), []byte("from root two"))

	m := NewManager()
	t.Cleanup(func() { _ = m.Stop() })
	st1, err := m.Start(Config{Root: root1, Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	_, body := get(t, st1.LocalURL+"first.txt")
	if string(body) != "from root one" {
		t.Fatalf("first server body = %q", body)
	}
	if abs, _ := filepath.Abs(root1); st1.Root != abs {
		t.Errorf("Root = %q, want absolute %q", st1.Root, abs)
	}

	// Occupy a different port and try to move the server onto it. The failed
	// attempt must leave the original server serving on its original port.
	blocker, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Close()
	busyPort := blocker.Addr().(*net.TCPAddr).Port
	stErr, err := m.Apply(Config{Root: root2, Port: busyPort})
	if err == nil {
		t.Fatal("expected busy-port error")
	}
	if stErr.Running != true || stErr.Port != st1.Port || stErr.Root != st1.Root {
		t.Errorf("failed Apply returned %+v, want original running status", stErr)
	}
	_, body = get(t, st1.LocalURL+"first.txt")
	if string(body) != "from root one" {
		t.Errorf("old server interrupted after failed Apply: %q", body)
	}

	// Invalid folder or port keeps the running server as well.
	if _, err := m.Apply(Config{Root: filepath.Join(root2, "does-not-exist"), Port: busyPort + 1}); err == nil {
		t.Error("expected invalid-folder error")
	}
	if _, err := m.Apply(Config{Root: root2, Port: 70000}); err == nil {
		t.Error("expected invalid-port error")
	}
	if m.Status().Port != st1.Port {
		t.Error("status should still describe the old server")
	}

	// Change the shared folder while keeping port 0 (new ephemeral port).
	st2, err := m.Apply(Config{Root: root2, Port: 0})
	if err != nil {
		t.Fatalf("apply new root: %v", err)
	}
	if st2.Port == st1.Port {
		t.Log("kernel reused the same ephemeral port")
	}
	_, body = get(t, st2.LocalURL+"second.txt")
	if string(body) != "from root two" {
		t.Errorf("new server body = %q", body)
	}
	// The old address must have been released.
	client := &http.Client{Timeout: 300 * time.Millisecond}
	if res, err := client.Get(st1.LocalURL + "first.txt"); err == nil {
		res.Body.Close()
		if st2.Port != st1.Port {
			t.Errorf("old port %d still answers after swap", st1.Port)
		}
	}

	// Change root on the same ephemeral port (normal UI path when port is known).
	st3, err := m.Apply(Config{Root: root1, Port: st2.Port})
	if err != nil {
		t.Fatalf("same-port root change: %v", err)
	}
	_, body = get(t, st3.LocalURL+"first.txt")
	if string(body) != "from root one" {
		t.Errorf("same-port swap body = %q", body)
	}
	if res, err := httpClient().Get(st3.LocalURL + "second.txt"); err == nil {
		res.Body.Close()
		if res.StatusCode != http.StatusNotFound {
			t.Errorf("old root file status after same-port swap = %d, want 404", res.StatusCode)
		}
	}

	if err := m.Stop(); err != nil {
		t.Fatal(err)
	}
	if m.Status().Running {
		t.Error("server still reports running after Stop")
	}
	if res, err := client.Get(st3.LocalURL); err == nil {
		res.Body.Close()
		t.Error("server still answers after Stop")
	}
	// Stop is idempotent.
	if err := m.Stop(); err != nil {
		t.Errorf("second Stop: %v", err)
	}
}

func TestNormalizeConfig(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "file.txt")
	writeTestFile(t, file, []byte("x"))
	for name, cfg := range map[string]Config{
		"empty root": {Root: "", Port: 8080},
		"missing":    {Root: filepath.Join(root, "nope"), Port: 8080},
		"file":       {Root: file, Port: 8080},
		"negative":   {Root: root, Port: -1},
		"too large":  {Root: root, Port: 65536},
	} {
		if _, err := NormalizeConfig(cfg); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
	norm, err := NormalizeConfig(Config{Root: root, Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(norm.Root) || norm.Port != 0 {
		t.Errorf("normalized = %+v", norm)
	}
}

func TestExplorerHelpersAndFilter(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "alpha.txt"), []byte("12345"))
	writeTestFile(t, filepath.Join(root, ".secret"), []byte("hidden"))
	writeTestFile(t, filepath.Join(root, "Archive", "one.mp4"), benchmarkFile(t, 10))
	writeTestFile(t, filepath.Join(root, "Beta", "two.md"), []byte("hello"))

	entries, err := ListDir(root, "", false)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name
	}
	want := []string{"Archive", "Beta", "alpha.txt"}
	if !slices.Equal(names, want) {
		t.Errorf("ListDir names = %v, want %v (folders first, case-insensitive)", names, want)
	}
	if entries[0].Kind != "folder" || entries[2].Kind != "text" || entries[2].Size != 5 {
		t.Errorf("entry metadata = %+v", entries)
	}
	all, err := ListDir(root, "", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 4 {
		t.Errorf("hidden ListDir returned %d entries, want 4", len(all))
	}
	if _, err := ListDir(root, ".secret", true); err == nil {
		t.Error("ListDir should refuse to list a regular file")
	}
	if _, err := ListDir(root, "../", false); err == nil {
		t.Error("ListDir should refuse parent paths")
	}
	summary := Summarize(entries)
	if summary.Dirs != 2 || summary.Files != 1 || summary.TotalSize != 5 {
		t.Errorf("summary = %+v", summary)
	}
	filtered := FilterEntries(entries, "ALP")
	if len(filtered) != 1 || filtered[0].Name != "alpha.txt" {
		t.Errorf("filtered = %+v", filtered)
	}
	if got := FilterEntries(entries, "  "); len(got) != len(entries) {
		t.Errorf("blank filter returned %d entries", len(got))
	}
	if got := FilterEntries(entries, "不存在"); len(got) != 0 {
		t.Errorf("non-matching filter returned %d entries", len(got))
	}
}

func TestRequestLogAndStats(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "a.txt"), []byte("0123456789"))
	m := NewManager()
	t.Cleanup(func() { _ = m.Stop() })
	logs := make(chan LogEntry, 20)
	m.SetOnLog(func(e LogEntry) {
		select {
		case logs <- e:
		default:
		}
	})
	st, err := m.Start(Config{Root: root, Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	res, _ := get(t, st.LocalURL+"a.txt")
	res.Body.Close()
	res, _ = get(t, st.LocalURL+"missing")
	res.Body.Close()
	req, _ := http.NewRequest(http.MethodHead, st.LocalURL+"a.txt", nil)
	res, err = httpClient().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()

	want := []struct {
		status int
		path   string
		bytes  int64
	}{
		{200, "/a.txt", 10},
		{404, "/missing", -1}, // page length varies; only assert non-zero
		{200, "/a.txt", 0},
	}
	for i, w := range want {
		select {
		case e := <-logs:
			if e.Status != w.status || e.Path != w.path || e.Method != http.MethodGet && e.Method != http.MethodHead {
				t.Errorf("log[%d] = %+v, want status=%d path=%q", i, e, w.status, w.path)
			}
			if w.bytes >= 0 {
				if e.Bytes != w.bytes {
					t.Errorf("log[%d] bytes = %d, want %d", i, e.Bytes, w.bytes)
				}
			} else if e.Bytes <= 0 {
				t.Errorf("log[%d] error page bytes = %d, want > 0", i, e.Bytes)
			}
			if e.Client == "" || e.Time.IsZero() || e.Duration < 0 {
				t.Errorf("log[%d] metadata incomplete: %+v", i, e)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for log entry %d", i)
		}
	}
}

func TestLANURLCandidates(t *testing.T) {
	urls := LANURLs(8080)
	for _, u := range urls {
		if !strings.HasPrefix(u, "http://") || !strings.HasSuffix(u, ":8080/") || strings.Contains(u, "127.0.0.1") {
			t.Errorf("unexpected LAN URL candidate %q", u)
		}
	}
	// The list, when non-empty, is deduplicated.
	seen := map[string]bool{}
	for _, u := range urls {
		if seen[u] {
			t.Errorf("duplicate candidate %q", u)
		}
		seen[u] = true
	}
}

func TestFriendlyError(t *testing.T) {
	cases := map[string]string{
		"listen tcp4 127.0.0.1:8080: bind: Only one usage of each socket address (protocol/network address/port) is normally permitted.": "占用",
		"listen tcp4 127.0.0.1:80: bind: permission denied":         "权限",
		"open C:\\nope: The system cannot find the file specified.": "找不到",
	}
	for msg, want := range cases {
		if got := FriendlyError(errors.New(msg)); !strings.Contains(got, want) {
			t.Errorf("FriendlyError(%q) = %q, want %q", msg, got, want)
		}
	}
	if FriendlyError(nil) != "" {
		t.Error("FriendlyError(nil) should be empty")
	}
}

// BenchmarkServeLargeFile measures an unchunked GET over loopback. It is here
// to make regressions in the streaming path visible:
//
//	go test ./internal/fileserver -run '^$' -bench BenchmarkServeLargeFile -benchtime 3x
func BenchmarkServeLargeFile(b *testing.B) {
	root := b.TempDir()
	data := benchmarkFile(b, 64<<20)
	name := filepath.Join(root, "large.mp4")
	if err := os.WriteFile(name, data, 0o644); err != nil {
		b.Fatal(err)
	}
	m := NewManager()
	defer m.Stop()
	st, err := m.Start(Config{Root: root, Port: 0})
	if err != nil {
		b.Fatal(err)
	}
	url := st.LocalURL + "large.mp4"
	client := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: 4}}
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := client.Get(url)
		if err != nil {
			b.Fatal(err)
		}
		n, err := io.Copy(io.Discard, res.Body)
		res.Body.Close()
		if err != nil || n != int64(len(data)) {
			b.Fatalf("read %d bytes, err=%v", n, err)
		}
	}
}
