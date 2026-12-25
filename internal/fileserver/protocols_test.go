package fileserver

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func freeLocalPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func protocolTestConfig(root string, port int) Config {
	return Config{
		Root:                root,
		Port:                port,
		LAN:                 true,
		NFS:                 true,
		DLNA:                true,
		NFSListen:           "127.0.0.1:0",
		PortmapListen:       "off",
		DLNADiscoveryListen: "127.0.0.1:0",
		DLNABaseURL:         fmt.Sprintf("http://127.0.0.1:%d", port),
	}
}

func TestManagerStartsAndStopsNFSAndDLNAWithHTTP(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "movie.mp4"), []byte("0123456789abcdef"))
	port := freeLocalPort(t)
	m := NewManager()
	t.Cleanup(func() { _ = m.Stop() })
	st, err := m.Start(protocolTestConfig(root, port))
	if err != nil {
		t.Fatalf("start all protocols: %v", err)
	}
	if !st.Running || !st.LAN || !st.NFS || !st.DLNA || st.NFSPort == 0 || st.NFSURL == "" {
		t.Fatalf("incomplete protocol status: %+v", st)
	}
	if st.DLNALocation != "http://127.0.0.1:"+fmt.Sprint(port)+dlnaDevicePath {
		t.Errorf("DLNALocation = %q", st.DLNALocation)
	}

	res, err := httpClient().Get(st.DLNALocation)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK || !strings.Contains(string(body), dlnaDeviceType) || !strings.Contains(string(body), dlnaContentDirectoryCtrl) {
		t.Errorf("live DLNA device description status=%d body=%s", res.StatusCode, body)
	}

	soap := `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body>` +
		`<u:Browse xmlns:u="` + dlnaContentDirectoryType + `"><ObjectID>0</ObjectID><BrowseFlag>BrowseDirectChildren</BrowseFlag><Filter>*</Filter><StartingIndex>0</StartingIndex><RequestedCount>0</RequestedCount><SortCriteria></SortCriteria></u:Browse>` +
		`</s:Body></s:Envelope>`
	req, _ := http.NewRequest(http.MethodPost, st.LocalURL+strings.TrimPrefix(dlnaContentDirectoryCtrl, "/"), strings.NewReader(soap))
	req.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
	req.Header.Set("SOAPAction", `"`+dlnaContentDirectoryType+`#Browse"`)
	res, err = httpClient().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK || !strings.Contains(string(body), "movie.mp4") || !strings.Contains(string(body), "video/mp4") {
		t.Errorf("live ContentDirectory Browse status=%d body=%s", res.StatusCode, body)
	}

	// The same HTTP file URL must keep Range behaviour and answer DLNA's
	// capability probe with the advertised content features.
	mediaReq, _ := http.NewRequest(http.MethodGet, st.LocalURL+"movie.mp4", nil)
	mediaReq.Header.Set("Range", "bytes=4-7")
	mediaReq.Header.Set("getcontentFeatures.dlna.org", "1")
	mediaReq.Header.Set("transferMode.dlna.org", "Streaming")
	res, err = httpClient().Do(mediaReq)
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusPartialContent || string(body) != "4567" ||
		res.Header.Get("contentFeatures.dlna.org") != dlnaContentFeatures ||
		res.Header.Get("transferMode.dlna.org") != "Streaming" {
		t.Errorf("DLNA media probe status=%d range=%q headers=%v body=%q", res.StatusCode, res.Header.Get("Content-Range"), res.Header, body)
	}

	conn, err := net.DialTimeout("tcp4", fmt.Sprintf("127.0.0.1:%d", st.NFSPort), time.Second)
	if err != nil {
		t.Fatalf("NFS listener not reachable on %d: %v", st.NFSPort, err)
	}
	_ = conn.Close()

	// Turning both switches off tears down 2049, SSDP and the DLNA HTTP
	// endpoints without changing the ordinary browser service.
	st2, err := m.Apply(Config{Root: root, Port: port, LAN: true})
	if err != nil {
		t.Fatalf("disable protocols: %v", err)
	}
	if st2.NFS || st2.DLNA || st2.NFSURL != "" || st2.DLNALocation != "" || st2.NFSPort != 0 {
		t.Errorf("disabled status still advertises protocols: %+v", st2)
	}
	if res, err := httpClient().Get(st2.LocalURL + "movie.mp4"); err != nil || res.StatusCode != http.StatusOK {
		t.Errorf("ordinary file service broken after protocol teardown: %v %v", err, res)
		if res != nil {
			_ = res.Body.Close()
		}
	}
	devResp, _ := httpClient().Get(st.LocalURL + strings.TrimPrefix(dlnaDevicePath, "/"))
	if devResp == nil || devResp.StatusCode != http.StatusNotFound {
		t.Errorf("DLNA endpoint still served after disable: %v", devResp)
	}
	if devResp != nil {
		_ = devResp.Body.Close()
	}
	if conn, err := net.DialTimeout("tcp4", fmt.Sprintf("127.0.0.1:%d", st.NFSPort), 200*time.Millisecond); err == nil {
		_ = conn.Close()
		t.Error("NFS port still accepts connections after protocols were disabled")
	}
}

func TestProtocolStartFailureRollsBackHTTPAndSwitches(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "first.txt"), []byte("first"))
	port := freeLocalPort(t)
	m := NewManager()
	t.Cleanup(func() { _ = m.Stop() })
	st1, err := m.Start(Config{Root: root, Port: port, LAN: true})
	if err != nil {
		t.Fatal(err)
	}
	if st1.NFS || st1.DLNA {
		t.Fatalf("protocols unexpectedly on: %+v", st1)
	}

	// Hold the NFS address so the new bundle fails after DLNA has already
	// started. Both switches must roll back, and the old HTTP bundle must return.
	blocker, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Close()
	cfg := protocolTestConfig(root, port)
	cfg.NFSListen = blocker.Addr().String()
	failed, err := m.Apply(cfg)
	if err == nil {
		t.Fatal("expected NFS bind failure")
	}
	if !failed.Running || failed.NFS || failed.DLNA || failed.Port != port || failed.Root != st1.Root {
		t.Errorf("failed Apply returned bad rollback status: %+v (err=%v)", failed, err)
	}
	live := m.Status()
	if !live.Running || live.NFS || live.DLNA {
		t.Errorf("rollback did not restore original bundle: %+v", live)
	}
	if res, body := get(t, live.LocalURL+"first.txt"); string(body) != "first" || res.StatusCode != http.StatusOK {
		t.Errorf("restored server cannot serve old root: status=%d body=%q", res.StatusCode, body)
	}
	res, err := httpClient().Get(live.LocalURL + strings.TrimPrefix(dlnaDevicePath, "/"))
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Errorf("DLNA from failed Apply remained active: status=%d", res.StatusCode)
	}
}

func TestProtocolsRequireLAN(t *testing.T) {
	root := t.TempDir()
	for _, cfg := range []Config{
		{Root: root, Port: 8080, NFS: true},
		{Root: root, Port: 8080, DLNA: true},
	} {
		if _, err := NormalizeConfig(cfg); err == nil {
			t.Errorf("NormalizeConfig(%+v) accepted a protocol without LAN", cfg)
		}
	}
}
