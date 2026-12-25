package fileserver

import (
	"encoding/base64"
	"encoding/xml"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func makeMediaLibrary(t *testing.T) (string, *dlnaService) {
	t.Helper()
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "Movies", "海边的一天.mp4"), []byte("fake video bytes"))
	writeTestFile(t, filepath.Join(root, "Movies", "notes.txt"), []byte("not media"))
	writeTestFile(t, filepath.Join(root, "Music", "潮汐.mp3"), []byte("fake mp3 bytes"))
	writeTestFile(t, filepath.Join(root, "Pictures", "潮汐.png"), []byte("fake png bytes"))
	writeTestFile(t, filepath.Join(root, "cover.jpg"), []byte("fake jpg bytes"))
	writeTestFile(t, filepath.Join(root, ".env"), []byte("SECRET"))
	writeTestFile(t, filepath.Join(root, "Movies", ".hidden.mp4"), []byte("SECRET VIDEO"))
	if err := os.MkdirAll(filepath.Join(root, "Empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	osRoot, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = osRoot.Close() })
	return root, newDLNA(osRoot, "海风放映室", "http://127.0.0.1:8080", 8080, false)
}

func dlnaGET(t *testing.T, d *dlnaService, path string) (*httptest.ResponseRecorder, string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	rec := httptest.NewRecorder()
	d.handleHTTP(rec, req)
	body, _ := io.ReadAll(rec.Result().Body)
	return rec, string(body)
}

func xmlWellFormed(t *testing.T, body string) {
	t.Helper()
	dec := xml.NewDecoder(strings.NewReader(body))
	for {
		_, err := dec.Token()
		if err == io.EOF {
			return
		}
		if err != nil {
			t.Fatalf("XML is not well formed: %v\n%s", err, body)
		}
	}
}

func TestDLNADescriptionsAndNamespaces(t *testing.T) {
	_, d := makeMediaLibrary(t)
	rec, body := dlnaGET(t, d, dlnaDevicePath)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "text/xml") {
		t.Fatalf("device description status=%d content-type=%q", rec.Code, rec.Header().Get("Content-Type"))
	}
	xmlWellFormed(t, body)
	for _, want := range []string{
		dlnaDeviceType, "<friendlyName>渡口 · 海风放映室</friendlyName>", "<UDN>" + d.udn() + "</UDN>",
		"<dlna:X_DLNADOC>DMS-1.50</dlna:X_DLNADOC>", dlnaContentDirectoryType, dlnaConnectionManagerType,
		dlnaContentDirectoryCtrl, dlnaConnectionManagerCtrl, dlnaContentDirectorySCPD,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("device description missing %q\n%s", want, body)
		}
	}
	for _, path := range []string{dlnaContentDirectorySCPD, dlnaConnectionManagerSCPD} {
		rec, body = dlnaGET(t, d, path)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d", path, rec.Code)
		}
		xmlWellFormed(t, body)
		if !strings.Contains(body, "<name>Browse</name>") && strings.Contains(path, "content-directory") {
			t.Errorf("ContentDirectory SCPD lacks Browse")
		}
		if !strings.Contains(body, "<name>GetProtocolInfo</name>") && strings.Contains(path, "connection-manager") {
			t.Errorf("ConnectionManager SCPD lacks GetProtocolInfo")
		}
	}
}

type soapTestField struct {
	Name  string
	Value string
}

func callSOAP(t *testing.T, d *dlnaService, controlPath, serviceType, action string, args ...[2]string) (*httptest.ResponseRecorder, []soapTestField, string) {
	t.Helper()
	var body strings.Builder
	body.WriteString(`<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body>`)
	body.WriteString(`<u:` + action + ` xmlns:u="` + serviceType + `">`)
	for _, arg := range args {
		body.WriteString(`<` + arg[0] + `>` + xmlEscape(arg[1]) + `</` + arg[0] + `>`)
	}
	body.WriteString(`</u:` + action + `></s:Body></s:Envelope>`)
	req := httptest.NewRequest(http.MethodPost, controlPath, strings.NewReader(body.String()))
	req.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
	req.Header.Set("SOAPAction", `"`+serviceType+"#"+action+`"`)
	rec := httptest.NewRecorder()
	d.handleHTTP(rec, req)
	raw := rec.Body.String()
	var fields []soapTestField
	dec := xml.NewDecoder(strings.NewReader(raw))
	// The SOAP response is: envelope/body/actionResponse/<field>text</field>.
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("decode SOAP response: %v\n%s", err, raw)
		}
		if start, ok := tok.(xml.StartElement); ok && start.Name.Local != "Envelope" && start.Name.Local != "Body" && !strings.HasSuffix(start.Name.Local, "Response") {
			var value string
			if err := dec.DecodeElement(&value, &start); err != nil {
				t.Fatalf("decode SOAP field %q: %v", start.Name.Local, err)
			}
			fields = append(fields, soapTestField{Name: start.Name.Local, Value: value})
		}
	}
	return rec, fields, raw
}

func fieldValue(fields []soapTestField, name string) string {
	for _, field := range fields {
		if field.Name == name {
			return field.Value
		}
	}
	return ""
}

func TestSOAPRequestIgnoresElementsOutsideBody(t *testing.T) {
	body := `<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body>` +
		`<u:Browse xmlns:u="` + dlnaContentDirectoryType + `"><ObjectID>0</ObjectID><BrowseFlag>BrowseDirectChildren</BrowseFlag></u:Browse>` +
		`</s:Body><x><ObjectID>spoofed</ObjectID><BrowseFlag>BrowseMetadata</BrowseFlag></x></s:Envelope>`
	req := httptest.NewRequest(http.MethodPost, dlnaContentDirectoryCtrl, strings.NewReader(body))
	req.Header.Set("SOAPAction", `"`+dlnaContentDirectoryType+`#Browse"`)
	got, err := readSOAPRequest(req)
	if err != nil {
		t.Fatal(err)
	}
	if got.action != "Browse" || got.args["ObjectID"] != "0" || got.args["BrowseFlag"] != "BrowseDirectChildren" {
		t.Fatalf("SOAP request after Body changed the action: %+v", got)
	}
}

type didlTestDoc struct {
	XMLName    xml.Name `xml:"DIDL-Lite"`
	Containers []struct {
		ID       string `xml:"id,attr"`
		ParentID string `xml:"parentID,attr"`
		Title    string `xml:"title"`
		Class    string `xml:"class"`
	} `xml:"container"`
	Items []struct {
		ID       string `xml:"id,attr"`
		ParentID string `xml:"parentID,attr"`
		Title    string `xml:"title"`
		Class    string `xml:"class"`
		Res      []struct {
			ProtocolInfo string `xml:"protocolInfo,attr"`
			Size         int64  `xml:"size,attr"`
			URL          string `xml:",chardata"`
		} `xml:"res"`
	} `xml:"item"`
}

func parseDIDL(t *testing.T, result string) didlTestDoc {
	t.Helper()
	xmlWellFormed(t, result)
	var doc didlTestDoc
	if err := xml.Unmarshal([]byte(result), &doc); err != nil {
		t.Fatalf("unmarshal DIDL: %v\n%s", err, result)
	}
	return doc
}

func folderID(rel string) string {
	return "d:" + base64.RawURLEncoding.EncodeToString([]byte(rel))
}

func TestContentDirectoryBrowseHierarchyAndPagination(t *testing.T) {
	_, d := makeMediaLibrary(t)
	rec, fields, raw := callSOAP(t, d, dlnaContentDirectoryCtrl, dlnaContentDirectoryType, "Browse",
		[2]string{"ObjectID", "0"}, [2]string{"BrowseFlag", "BrowseDirectChildren"},
		[2]string{"Filter", "*"}, [2]string{"StartingIndex", "0"}, [2]string{"RequestedCount", "0"},
		[2]string{"SortCriteria", ""})
	if rec.Code != http.StatusOK {
		t.Fatalf("Browse root status=%d body=%s", rec.Code, raw)
	}
	if fieldValue(fields, "Result") == "" {
		t.Fatalf("Browse root returned no Result; fields=%+v raw=%s", fields, raw)
	}
	doc := parseDIDL(t, fieldValue(fields, "Result"))
	var containers, items []string
	for _, c := range doc.Containers {
		containers = append(containers, c.Title)
		if c.Class != "object.container.storageFolder" || c.ParentID != "0" {
			t.Errorf("container metadata = %+v", c)
		}
	}
	for _, item := range doc.Items {
		items = append(items, item.Title)
	}
	if strings.Join(containers, ",") != "Empty,Movies,Music,Pictures" {
		t.Errorf("root containers = %v", containers)
	}
	if strings.Join(items, ",") != "cover.jpg" {
		t.Errorf("root media items = %v, want only cover.jpg", items)
	}
	if fieldValue(fields, "TotalMatches") != "5" || fieldValue(fields, "NumberReturned") != "5" {
		t.Errorf("root counts = %q/%q", fieldValue(fields, "NumberReturned"), fieldValue(fields, "TotalMatches"))
	}
	if len(doc.Items) != 1 {
		t.Fatalf("root media item count = %d", len(doc.Items))
	}
	item := doc.Items[0]
	if item.Class != "object.item.imageItem.photo" || len(item.Res) != 1 {
		t.Errorf("cover metadata = %+v", item)
	} else {
		if item.Res[0].URL != "http://127.0.0.1:8080/cover.jpg" || !strings.Contains(item.Res[0].ProtocolInfo, "image/jpeg:DLNA.ORG_OP=01") {
			t.Errorf("cover res = %+v", item.Res[0])
		}
	}

	// Browse a folder, including its nested child count. Non-media files and
	// hidden media are not part of ContentDirectory's virtual hierarchy.
	rec, fields, raw = callSOAP(t, d, dlnaContentDirectoryCtrl, dlnaContentDirectoryType, "Browse",
		[2]string{"ObjectID", folderID("Movies")}, [2]string{"BrowseFlag", "BrowseDirectChildren"})
	if rec.Code != http.StatusOK {
		t.Fatalf("Browse Movies status=%d body=%s", rec.Code, raw)
	}
	doc = parseDIDL(t, fieldValue(fields, "Result"))
	if len(doc.Containers) != 0 || len(doc.Items) != 1 || doc.Items[0].Title != "海边的一天.mp4" || doc.Items[0].ParentID != folderID("Movies") {
		t.Errorf("Movies DIDL = %s", fieldValue(fields, "Result"))
	}
	if !strings.Contains(doc.Items[0].Res[0].URL, "%E6%B5%B7%E8%BE%B9") || !strings.Contains(doc.Items[0].Res[0].ProtocolInfo, "video/mp4:DLNA.ORG_OP=01") {
		t.Errorf("video resource = %+v", doc.Items[0].Res[0])
	}
	if fieldValue(fields, "TotalMatches") != "1" || fieldValue(fields, "NumberReturned") != "1" {
		t.Errorf("Movies counts = %q/%q", fieldValue(fields, "NumberReturned"), fieldValue(fields, "TotalMatches"))
	}

	// BrowseMetadata of a container returns exactly that object.
	_, fields, _ = callSOAP(t, d, dlnaContentDirectoryCtrl, dlnaContentDirectoryType, "Browse",
		[2]string{"ObjectID", "0"}, [2]string{"BrowseFlag", "BrowseMetadata"})
	doc = parseDIDL(t, fieldValue(fields, "Result"))
	if len(doc.Containers) != 1 || doc.Containers[0].Title != "海风放映室" || doc.Containers[0].ParentID != "-1" {
		t.Errorf("root metadata DIDL = %s", fieldValue(fields, "Result"))
	}

	// Paging slices the child list but reports the complete total.
	_, fields, _ = callSOAP(t, d, dlnaContentDirectoryCtrl, dlnaContentDirectoryType, "Browse",
		[2]string{"ObjectID", "0"}, [2]string{"BrowseFlag", "BrowseDirectChildren"},
		[2]string{"StartingIndex", "1"}, [2]string{"RequestedCount", "2"})
	if fieldValue(fields, "NumberReturned") != "2" || fieldValue(fields, "TotalMatches") != "5" {
		t.Errorf("paged counts = %q/%q", fieldValue(fields, "NumberReturned"), fieldValue(fields, "TotalMatches"))
	}

	// Hidden and unknown objects are indistinguishable (UPnP 701).
	for _, id := range []string{"d:" + base64.RawURLEncoding.EncodeToString([]byte("Movies/.hidden.mp4")), "not-an-id", folderID("no-such-folder")} {
		rec, _, raw = callSOAP(t, d, dlnaContentDirectoryCtrl, dlnaContentDirectoryType, "Browse",
			[2]string{"ObjectID", id}, [2]string{"BrowseFlag", "BrowseMetadata"})
		if rec.Code != http.StatusInternalServerError || !strings.Contains(raw, "<errorCode>701</errorCode>") {
			t.Errorf("Browse(%q) status=%d body=%s, want 701", id, rec.Code, raw)
		}
	}
	rec, _, raw = callSOAP(t, d, dlnaContentDirectoryCtrl, dlnaContentDirectoryType, "Browse",
		[2]string{"ObjectID", "0"}, [2]string{"BrowseFlag", "BrowseDirectChildren"}, [2]string{"StartingIndex", "-1"})
	if rec.Code != http.StatusInternalServerError || !strings.Contains(raw, "<errorCode>402</errorCode>") {
		t.Errorf("invalid paging did not return 402: status=%d body=%s", rec.Code, raw)
	}
}

func TestDLNAOtherActionsAndFaults(t *testing.T) {
	_, d := makeMediaLibrary(t)
	for action, want := range map[string]string{
		"GetSearchCapabilities": "",
		"GetSortCapabilities":   "",
		"GetSystemUpdateID":     "1",
	} {
		rec, fields, raw := callSOAP(t, d, dlnaContentDirectoryCtrl, dlnaContentDirectoryType, action)
		if rec.Code != http.StatusOK {
			t.Errorf("%s status=%d body=%s", action, rec.Code, raw)
		}
		if action == "GetSearchCapabilities" && fieldValue(fields, "SearchCaps") != "" {
			t.Errorf("SearchCaps = %q", fieldValue(fields, "SearchCaps"))
		}
		if action == "GetSortCapabilities" && fieldValue(fields, "SortCaps") != "" {
			t.Errorf("SortCaps = %q", fieldValue(fields, "SortCaps"))
		}
		if action == "GetSystemUpdateID" && fieldValue(fields, "Id") != want {
			t.Errorf("SystemUpdateID = %q", fieldValue(fields, "Id"))
		}
	}
	rec, fields, raw := callSOAP(t, d, dlnaConnectionManagerCtrl, dlnaConnectionManagerType, "GetProtocolInfo")
	if rec.Code != http.StatusOK || !strings.Contains(fieldValue(fields, "Source"), "video/mp4") || fieldValue(fields, "Sink") != "" {
		t.Errorf("GetProtocolInfo status=%d fields=%+v body=%s", rec.Code, fields, raw)
	}
	rec, fields, _ = callSOAP(t, d, dlnaConnectionManagerCtrl, dlnaConnectionManagerType, "GetCurrentConnectionIDs")
	if rec.Code != http.StatusOK || fieldValue(fields, "ConnectionIDs") != "0" {
		t.Errorf("GetCurrentConnectionIDs fields=%+v", fields)
	}
	rec, fields, _ = callSOAP(t, d, dlnaConnectionManagerCtrl, dlnaConnectionManagerType, "GetCurrentConnectionInfo", [2]string{"ConnectionID", "0"})
	if rec.Code != http.StatusOK || fieldValue(fields, "Direction") != "Output" {
		t.Errorf("GetCurrentConnectionInfo fields=%+v", fields)
	}
	rec, _, raw = callSOAP(t, d, dlnaContentDirectoryCtrl, dlnaContentDirectoryType, "NoSuchAction")
	if rec.Code != http.StatusInternalServerError || !strings.Contains(raw, "<errorCode>401</errorCode>") {
		t.Errorf("unknown action status=%d body=%s", rec.Code, raw)
	}
	// GET, directory traversal and malformed XML do not crash or leak files.
	rec, _ = dlnaGET(t, d, dlnaPrefix+"../../Movies/海边的一天.mp4")
	if rec.Code != http.StatusNotFound {
		t.Errorf("DLNA unknown path status=%d, want 404", rec.Code)
	}
	rec, _ = dlnaGET(t, d, dlnaContentDirectoryCtrl)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET control status=%d, want 405", rec.Code)
	}
}

func parseHTTPLike(t *testing.T, msg string) (string, map[string]string) {
	t.Helper()
	lines := strings.Split(strings.ReplaceAll(msg, "\r\n", "\n"), "\n")
	headers := make(map[string]string)
	for _, line := range lines[1:] {
		key, value, ok := strings.Cut(line, ":")
		if ok {
			headers[strings.ToUpper(key)] = strings.TrimSpace(value)
		}
	}
	return lines[0], headers
}

func TestSSDPRespondsToUnicastMSearch(t *testing.T) {
	server, err := startSSDP(ssdpOptions{
		listenAddr: "127.0.0.1:0",
		port:       54321,
		path:       dlnaDevicePath,
		uuid:       "11111111-2222-5333-8444-555555555555",
		baseURL:    "http://127.0.0.1:54321",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(server.close)
	addr := server.listenAddress()
	conn, err := net.Dial("udp4", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	search := "M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: \"ssdp:discover\"\r\nMX: 1\r\nST: " + dlnaDeviceType + "\r\n\r\n"
	if _, err := conn.Write([]byte(search)); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 8192)
	n, err := conn.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	first, headers := parseHTTPLike(t, string(buf[:n]))
	if first != "HTTP/1.1 200 OK" {
		t.Errorf("SSDP status line = %q", first)
	}
	if headers["ST"] != dlnaDeviceType || headers["LOCATION"] != "http://127.0.0.1:54321"+dlnaDevicePath {
		t.Errorf("SSDP headers = %v", headers)
	}
	if headers["USN"] != "uuid:11111111-2222-5333-8444-555555555555::"+dlnaDeviceType {
		t.Errorf("USN = %q", headers["USN"])
	}
	if headers["CACHE-CONTROL"] != "max-age=1800" || headers["EXT"] != "" {
		t.Errorf("SSDP cache/ext headers = %v", headers)
	}
}

func TestSSDPAllRepliesAndIgnoresOtherSearches(t *testing.T) {
	server, err := startSSDP(ssdpOptions{listenAddr: "127.0.0.1:0", port: 8080, path: dlnaDevicePath, uuid: "abc", baseURL: "http://127.0.0.1:8080"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(server.close)
	conn, err := net.Dial("udp4", server.listenAddress())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(300 * time.Millisecond))
	writeSearch := func(st string) {
		_, _ = conn.Write([]byte("M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: \"ssdp:discover\"\r\nMX: 1\r\nST: " + st + "\r\n\r\n"))
	}
	writeSearch("urn:schemas-upnp-org:device:Printer:1")
	if n, err := conn.Read(make([]byte, 1024)); err == nil {
		t.Fatalf("unrelated ST received a reply (%d bytes)", n)
	}
	_ = conn.SetDeadline(time.Now().Add(time.Second))
	writeSearch("ssdp:all")
	var sts []string
	for i := 0; i < 3; i++ {
		buf := make([]byte, 4096)
		n, err := conn.Read(buf)
		if err != nil {
			t.Fatalf("read ssdp:all reply %d: %v", i, err)
		}
		_, headers := parseHTTPLike(t, string(buf[:n]))
		sts = append(sts, headers["ST"])
	}
	got := strings.Join(sts, ",")
	for _, want := range []string{"upnp:rootdevice", "uuid:abc", dlnaDeviceType} {
		if !strings.Contains(got, want) {
			t.Errorf("ssdp:all replies = %s, missing %s", got, want)
		}
	}
	// A search without the required MAN header is not a valid discovery.
	_ = conn.SetDeadline(time.Now().Add(250 * time.Millisecond))
	_, _ = conn.Write([]byte("M-SEARCH * HTTP/1.1\r\nST: " + dlnaDeviceType + "\r\n\r\n"))
	if _, err := conn.Read(make([]byte, 1024)); err == nil {
		t.Error("M-SEARCH without MAN received a reply")
	}
}

func TestSSDPWithoutBaseURLUsesListenerIP(t *testing.T) {
	server, err := startSSDP(ssdpOptions{
		listenAddr: "127.0.0.1:0",
		port:       54321,
		path:       dlnaDevicePath,
		uuid:       "11111111-2222-5333-8444-555555555555",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(server.close)
	if got, want := server.locationFor(server.endpoints[0]), "http://127.0.0.1:54321"+dlnaDevicePath; got != want {
		t.Fatalf("locationFor = %q, want %q", got, want)
	}
}

func TestDLNAUUIDIsStableAndUUIDv5(t *testing.T) {
	a := stableDLNAUUID("host-a")
	b := stableDLNAUUID("host-a")
	c := stableDLNAUUID("host-b")
	if a != b || a == c {
		t.Errorf("UUID stability failed: %q %q %q", a, b, c)
	}
	if len(a) != 36 || a[14] != '5' || !strings.ContainsRune("89ab", rune(a[19])) {
		t.Errorf("UUID does not have v5/variant bits: %q", a)
	}
}
