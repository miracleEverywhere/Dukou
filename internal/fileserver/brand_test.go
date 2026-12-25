package fileserver

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"

	brand "dukou/resources"
)

func TestGeneratedBrandIconServedToBrowserPages(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root+"/hello.txt", []byte("hello"))
	m, st := startTestServer(t, root)
	defer m.Stop()
	if len(brand.IconPNG) < 1000 || string(brand.IconPNG[1:4]) != "PNG" {
		t.Fatalf("embedded brand icon is not a PNG image: %d bytes", len(brand.IconPNG))
	}

	res, page := get(t, st.LocalURL)
	html := string(page)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("directory status = %d", res.StatusCode)
	}
	if !strings.Contains(html, `src="/.dukou/icon.png"`) || strings.Contains(html, `href="#i-mark"`) || strings.Contains(html, "data:image/svg+xml") {
		t.Errorf("directory page still contains the old logo or lacks the generated icon")
	}
	if csp := res.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "img-src 'self'") {
		t.Errorf("directory CSP does not allow the generated icon: %q", csp)
	}

	res, icon := get(t, st.LocalURL+strings.TrimPrefix(brandIconPath, "/"))
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "image/png" {
		t.Errorf("icon response status=%d content-type=%q", res.StatusCode, res.Header.Get("Content-Type"))
	}
	if !bytes.Equal(icon, brand.IconPNG) {
		t.Errorf("served icon differs from the embedded make_icon resource")
	}
	if res.Header.Get("Cache-Control") == "" || res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("icon caching/sniff headers = %v", res.Header)
	}

	head, err := http.NewRequest(http.MethodHead, st.LocalURL+strings.TrimPrefix(brandIconPath, "/"), nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err = httpClient().Do(head)
	if err != nil {
		t.Fatal(err)
	}
	headBody, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK || len(headBody) != 0 || res.Header.Get("Content-Length") == "" {
		t.Errorf("icon HEAD status=%d len=%d content-length=%q", res.StatusCode, len(headBody), res.Header.Get("Content-Length"))
	}
	req, _ := http.NewRequest(http.MethodPost, st.LocalURL+strings.TrimPrefix(brandIconPath, "/"), nil)
	res, err = httpClient().Do(req)
	if err == nil {
		_ = res.Body.Close()
		if res.StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("icon POST status=%d, want 405", res.StatusCode)
		}
	}

	res, page = get(t, st.LocalURL+"missing")
	errorHTML := string(page)
	if res.StatusCode != http.StatusNotFound || !strings.Contains(errorHTML, `src="/.dukou/icon.png"`) {
		t.Errorf("error page does not carry the generated icon (status=%d)", res.StatusCode)
	}
	if csp := res.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "img-src 'self'") {
		t.Errorf("error CSP would block the generated icon: %q", csp)
	}
}
