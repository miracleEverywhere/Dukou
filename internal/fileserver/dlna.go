package fileserver

import (
	"bytes"
	"crypto/sha1"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"time"
)

// DLNA/UPnP AV is implemented as a small, focused Digital Media Server:
// SSDP discovery plus the ContentDirectory and ConnectionManager services.
// There is deliberately no transcoding, upload, search or eventing. Files are
// streamed by the same Range-capable HTTP endpoint browsers already use.
const (
	dlnaPrefix                = "/.dukou/dlna/"
	dlnaDevicePath            = dlnaPrefix + "device.xml"
	dlnaContentDirectorySCPD  = dlnaPrefix + "content-directory.xml"
	dlnaConnectionManagerSCPD = dlnaPrefix + "connection-manager.xml"
	dlnaContentDirectoryCtrl  = dlnaPrefix + "control"
	dlnaConnectionManagerCtrl = dlnaPrefix + "control/connection-manager"
	dlnaContentDirectoryType  = "urn:schemas-upnp-org:service:ContentDirectory:1"
	dlnaConnectionManagerType = "urn:schemas-upnp-org:service:ConnectionManager:1"
	dlnaDeviceType            = "urn:schemas-upnp-org:device:MediaServer:1"
	dlnaContentFeatures       = "DLNA.ORG_OP=01;DLNA.ORG_CI=0;DLNA.ORG_FLAGS=01700000000000000000000000000000"
	dlnaUpdateID              = 1
)

type dlnaService struct {
	uuid         string
	friendlyName string
	rootName     string
	baseURL      string
	root         *os.Root
	showHidden   bool
	httpPort     int
	discovery    *ssdpServer
}

func newDLNA(root *os.Root, rootName, baseURL string, httpPort int, showHidden bool) *dlnaService {
	host, _ := os.Hostname()
	return &dlnaService{
		uuid:         stableDLNAUUID(host),
		friendlyName: "渡口 · " + rootName,
		rootName:     rootName,
		baseURL:      strings.TrimRight(baseURL, "/"),
		root:         root,
		showHidden:   showHidden,
		httpPort:     httpPort,
	}
}

// stableDLNAUUID derives a UUIDv5-shaped identifier from the machine name.
// It survives port/folder changes, so televisions keep the same device entry.
func stableDLNAUUID(hostname string) string {
	// A private namespace seed for Dukou media servers (UUIDv5-style SHA-1).
	seed := [16]byte{0x44, 0x75, 0x6b, 0x6f, 0x75, 0x2d, 0x44, 0x4c, 0x4e, 0x41, 0x2d, 0x4d, 0x65, 0x64, 0x69, 0x61}
	h := sha1.New()
	_, _ = h.Write(seed[:])
	_, _ = h.Write([]byte(hostname))
	b := h.Sum(nil)[:16]
	b[6] = (b[6] & 0x0f) | 0x50 // version 5
	b[8] = (b[8] & 0x3f) | 0x80 // RFC 4122 variant
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func (d *dlnaService) udn() string      { return "uuid:" + d.uuid }
func (d *dlnaService) location() string { return d.baseURL + dlnaDevicePath }

// startDiscovery starts SSDP and ties its lifetime to this DLNA service. The
// manager calls it only after the HTTP listener has a real port.
func (d *dlnaService) startDiscovery(listenAddr, fixedBaseURL string) error {
	discovery, err := startSSDP(ssdpOptions{
		listenAddr: listenAddr,
		port:       d.httpPort,
		path:       dlnaDevicePath,
		uuid:       d.uuid,
		friendly:   d.friendlyName,
		baseURL:    fixedBaseURL,
	})
	if err != nil {
		return err
	}
	d.discovery = discovery
	return nil
}

func (d *dlnaService) close() {
	if d.discovery != nil {
		d.discovery.close()
	}
}

func (d *dlnaService) handleHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case dlnaDevicePath:
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			methodNotAllowed(w, "GET, HEAD")
			return
		}
		serveXML(w, r, d.deviceDescription())
	case dlnaContentDirectorySCPD:
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			methodNotAllowed(w, "GET, HEAD")
			return
		}
		serveXML(w, r, contentDirectorySCPD)
	case dlnaConnectionManagerSCPD:
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			methodNotAllowed(w, "GET, HEAD")
			return
		}
		serveXML(w, r, connectionManagerSCPD)
	case dlnaContentDirectoryCtrl:
		if r.Method != http.MethodPost {
			methodNotAllowed(w, "POST")
			return
		}
		d.handleContentDirectorySOAP(w, r)
	case dlnaConnectionManagerCtrl:
		if r.Method != http.MethodPost {
			methodNotAllowed(w, "POST")
			return
		}
		d.handleConnectionManagerSOAP(w, r)
	default:
		writeError(w, r, http.StatusNotFound, "没有找到这个 DLNA 资源", "这个地址不是渡口媒体服务的设备描述、服务描述或控制端点。")
	}
}

func methodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
}

func serveXML(w http.ResponseWriter, r *http.Request, body string) {
	w.Header().Set("Content-Type", `text/xml; charset="utf-8"`)
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = io.WriteString(w, body)
	}
}

func (d *dlnaService) deviceDescription() string {
	escape := xmlEscape
	friendly := escape(d.friendlyName)
	// The response is assembled as text because UPnP device descriptions mix
	// several namespace prefixes (UPnP, DLNA and the default device namespace)
	// that encoding/xml's struct tags make unnecessarily fragile.
	return `<?xml version="1.0" encoding="utf-8"?>` +
		`<root xmlns="urn:schemas-upnp-org:device-1-0" xmlns:dlna="urn:schemas-dlna-org:device-1-0">` +
		`<specVersion><major>1</major><minor>0</minor></specVersion>` +
		`<device>` +
		`<deviceType>` + dlnaDeviceType + `</deviceType>` +
		`<friendlyName>` + friendly + `</friendlyName>` +
		`<manufacturer>Dukou</manufacturer>` +
		`<modelDescription>渡口只读媒体库（DLNA / UPnP AV）</modelDescription>` +
		`<modelName>渡口 · Dukou</modelName>` +
		`<modelNumber>1.0</modelNumber>` +
		`<serialNumber>` + d.uuid + `</serialNumber>` +
		`<UDN>` + d.udn() + `</UDN>` +
		`<dlna:X_DLNADOC>DMS-1.50</dlna:X_DLNADOC>` +
		`<presentationURL>` + escape(d.baseURL+"/") + `</presentationURL>` +
		`<serviceList>` +
		dlnaServiceEntry("ContentDirectory", dlnaContentDirectoryType,
			dlnaContentDirectorySCPD, dlnaContentDirectoryCtrl, dlnaPrefix+"event/content") +
		dlnaServiceEntry("ConnectionManager", dlnaConnectionManagerType,
			dlnaConnectionManagerSCPD, dlnaConnectionManagerCtrl, dlnaPrefix+"event/connection-manager") +
		`</serviceList></device></root>`
}

func dlnaServiceEntry(id, serviceType, scpdURL, controlURL, eventURL string) string {
	return `<service>` +
		`<serviceType>` + serviceType + `</serviceType>` +
		`<serviceId>urn:upnp-org:serviceId:` + id + `</serviceId>` +
		`<SCPDURL>` + scpdURL + `</SCPDURL>` +
		`<controlURL>` + controlURL + `</controlURL>` +
		`<eventSubURL>` + eventURL + `</eventSubURL>` +
		`</service>`
}

// ---------------------------------------------------------------------------
// Service descriptions (SCPD)

var contentDirectorySCPD = `<?xml version="1.0" encoding="utf-8"?>` +
	`<scpd xmlns="urn:schemas-upnp-org:service-1-0">` +
	`<specVersion><major>1</major><minor>0</minor></specVersion>` +
	`<actionList>` +
	`<action><name>Browse</name><argumentList>` +
	`<argument><name>ObjectID</name><direction>in</direction><relatedStateVariable>A_ARG_TYPE_ObjectID</relatedStateVariable></argument>` +
	`<argument><name>BrowseFlag</name><direction>in</direction><relatedStateVariable>A_ARG_TYPE_BrowseFlag</relatedStateVariable></argument>` +
	`<argument><name>Filter</name><direction>in</direction><relatedStateVariable>A_ARG_TYPE_Filter</relatedStateVariable></argument>` +
	`<argument><name>StartingIndex</name><direction>in</direction><relatedStateVariable>A_ARG_TYPE_Index</relatedStateVariable></argument>` +
	`<argument><name>RequestedCount</name><direction>in</direction><relatedStateVariable>A_ARG_TYPE_Count</relatedStateVariable></argument>` +
	`<argument><name>SortCriteria</name><direction>in</direction><relatedStateVariable>A_ARG_TYPE_SortCriteria</relatedStateVariable></argument>` +
	`<argument><name>Result</name><direction>out</direction><relatedStateVariable>A_ARG_TYPE_Result</relatedStateVariable></argument>` +
	`<argument><name>NumberReturned</name><direction>out</direction><relatedStateVariable>A_ARG_TYPE_Count</relatedStateVariable></argument>` +
	`<argument><name>TotalMatches</name><direction>out</direction><relatedStateVariable>A_ARG_TYPE_Count</relatedStateVariable></argument>` +
	`<argument><name>UpdateID</name><direction>out</direction><relatedStateVariable>A_ARG_TYPE_UpdateID</relatedStateVariable></argument>` +
	`</argumentList></action>` +
	`<action><name>GetSearchCapabilities</name><argumentList><argument><name>SearchCaps</name><direction>out</direction><relatedStateVariable>SearchCapabilities</relatedStateVariable></argument></argumentList></action>` +
	`<action><name>GetSortCapabilities</name><argumentList><argument><name>SortCaps</name><direction>out</direction><relatedStateVariable>SortCapabilities</relatedStateVariable></argument></argumentList></action>` +
	`<action><name>GetSystemUpdateID</name><argumentList><argument><name>Id</name><direction>out</direction><relatedStateVariable>SystemUpdateID</relatedStateVariable></argument></argumentList></action>` +
	`</actionList>` +
	`<serviceStateTable>` +
	dlnaStateVar("A_ARG_TYPE_ObjectID", "string") +
	dlnaStateVarAllowed("A_ARG_TYPE_BrowseFlag", "string", []string{"BrowseMetadata", "BrowseDirectChildren"}) +
	dlnaStateVar("A_ARG_TYPE_Filter", "string") +
	dlnaStateVar("A_ARG_TYPE_SortCriteria", "string") +
	dlnaStateVar("A_ARG_TYPE_Index", "ui4") +
	dlnaStateVar("A_ARG_TYPE_Count", "ui4") +
	dlnaStateVar("A_ARG_TYPE_UpdateID", "ui4") +
	dlnaStateVar("A_ARG_TYPE_Result", "string") +
	dlnaStateVar("SearchCapabilities", "string") +
	dlnaStateVar("SortCapabilities", "string") +
	dlnaStateVar("SystemUpdateID", "ui4") +
	`</serviceStateTable></scpd>`

var connectionManagerSCPD = `<?xml version="1.0" encoding="utf-8"?>` +
	`<scpd xmlns="urn:schemas-upnp-org:service-1-0">` +
	`<specVersion><major>1</major><minor>0</minor></specVersion>` +
	`<actionList>` +
	`<action><name>GetProtocolInfo</name><argumentList>` +
	`<argument><name>Source</name><direction>out</direction><relatedStateVariable>SourceProtocolInfo</relatedStateVariable></argument>` +
	`<argument><name>Sink</name><direction>out</direction><relatedStateVariable>SinkProtocolInfo</relatedStateVariable></argument>` +
	`</argumentList></action>` +
	`<action><name>GetCurrentConnectionIDs</name><argumentList><argument><name>ConnectionIDs</name><direction>out</direction><relatedStateVariable>CurrentConnectionIDs</relatedStateVariable></argument></argumentList></action>` +
	`<action><name>GetCurrentConnectionInfo</name><argumentList>` +
	`<argument><name>ConnectionID</name><direction>in</direction><relatedStateVariable>A_ARG_TYPE_ConnectionID</relatedStateVariable></argument>` +
	`<argument><name>RcsID</name><direction>out</direction><relatedStateVariable>A_ARG_TYPE_RcsID</relatedStateVariable></argument>` +
	`<argument><name>AVTransportID</name><direction>out</direction><relatedStateVariable>A_ARG_TYPE_AVTransportID</relatedStateVariable></argument>` +
	`<argument><name>ProtocolInfo</name><direction>out</direction><relatedStateVariable>A_ARG_TYPE_ProtocolInfo</relatedStateVariable></argument>` +
	`<argument><name>PeerConnectionManager</name><direction>out</direction><relatedStateVariable>A_ARG_TYPE_ConnectionManager</relatedStateVariable></argument>` +
	`<argument><name>PeerConnectionID</name><direction>out</direction><relatedStateVariable>A_ARG_TYPE_ConnectionID</relatedStateVariable></argument>` +
	`<argument><name>Direction</name><direction>out</direction><relatedStateVariable>A_ARG_TYPE_Direction</relatedStateVariable></argument>` +
	`<argument><name>Status</name><direction>out</direction><relatedStateVariable>A_ARG_TYPE_ConnectionStatus</relatedStateVariable></argument>` +
	`</argumentList></action>` +
	`</actionList>` +
	`<serviceStateTable>` +
	dlnaStateVar("SourceProtocolInfo", "string") +
	dlnaStateVar("SinkProtocolInfo", "string") +
	dlnaStateVar("CurrentConnectionIDs", "string") +
	dlnaStateVar("A_ARG_TYPE_ConnectionStatus", "string") +
	dlnaStateVar("A_ARG_TYPE_ConnectionManager", "string") +
	dlnaStateVar("A_ARG_TYPE_Direction", "string") +
	dlnaStateVar("A_ARG_TYPE_ProtocolInfo", "string") +
	dlnaStateVar("A_ARG_TYPE_ConnectionID", "i4") +
	dlnaStateVar("A_ARG_TYPE_AVTransportID", "i4") +
	dlnaStateVar("A_ARG_TYPE_RcsID", "i4") +
	`</serviceStateTable></scpd>`

func dlnaStateVar(name, dataType string) string {
	return `<stateVariable sendEvents="no"><name>` + name + `</name><dataType>` + dataType + `</dataType></stateVariable>`
}

func dlnaStateVarAllowed(name, dataType string, allowed []string) string {
	var b strings.Builder
	b.WriteString(`<stateVariable sendEvents="no"><name>` + name + `</name><dataType>` + dataType + `</dataType><allowedValueList>`)
	for _, value := range allowed {
		b.WriteString(`<allowedValue>` + value + `</allowedValue>`)
	}
	b.WriteString(`</allowedValueList></stateVariable>`)
	return b.String()
}

// ---------------------------------------------------------------------------
// SOAP dispatch

type soapRequest struct {
	action string
	args   map[string]string
}

func readSOAPRequest(r *http.Request) (soapRequest, error) {
	var out soapRequest
	body, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, 1<<20))
	if err != nil {
		return out, err
	}
	if action := strings.Trim(strings.TrimSpace(r.Header.Get("SOAPACTION")), `"`); action != "" {
		if i := strings.LastIndexByte(action, '#'); i >= 0 {
			out.action = action[i+1:]
		}
	}
	out.args = make(map[string]string)
	dec := xml.NewDecoder(bytes.NewReader(body))
	depth := 0
	inBody := false
	bodyDepth := 0
	inAction := false
	actionDepth := 0
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return out, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			if !inBody && t.Name.Local == "Body" {
				inBody = true
				bodyDepth = depth
				continue
			}
			if inBody && !inAction {
				inAction = true
				actionDepth = depth
				if out.action == "" {
					out.action = t.Name.Local
				}
				continue
			}
			if inAction && depth == actionDepth+1 {
				var value string
				if err := dec.DecodeElement(&value, &t); err != nil {
					return out, err
				}
				out.args[t.Name.Local] = value
				depth--
			}
		case xml.EndElement:
			if inAction && depth == actionDepth {
				inAction = false
			}
			if inBody && depth == bodyDepth {
				inBody = false
			}
			depth--
		}
	}
	if out.action == "" {
		return out, errors.New("SOAP action missing")
	}
	return out, nil
}

func (d *dlnaService) handleContentDirectorySOAP(w http.ResponseWriter, r *http.Request) {
	req, err := readSOAPRequest(r)
	if err != nil {
		writeSOAPFault(w, 402, "Invalid Args")
		return
	}
	var fields []soapField
	switch req.action {
	case "Browse":
		d.soapBrowse(w, req, &fields)
		if len(fields) == 0 {
			return // soapBrowse already wrote a UPnP fault
		}
		writeSOAPResponse(w, dlnaContentDirectoryType, req.action+"Response", fields)
		return
	case "GetSearchCapabilities":
		fields = append(fields, soapField{Name: "SearchCaps", Value: ""})
	case "GetSortCapabilities":
		fields = append(fields, soapField{Name: "SortCaps", Value: ""})
	case "GetSystemUpdateID":
		fields = append(fields, soapField{Name: "Id", Value: strconv.Itoa(dlnaUpdateID)})
	default:
		writeSOAPFault(w, 401, "Invalid Action")
		return
	}
	writeSOAPResponse(w, dlnaContentDirectoryType, req.action+"Response", fields)
}

func (d *dlnaService) handleConnectionManagerSOAP(w http.ResponseWriter, r *http.Request) {
	req, err := readSOAPRequest(r)
	if err != nil {
		writeSOAPFault(w, 402, "Invalid Args")
		return
	}
	var fields []soapField
	switch req.action {
	case "GetProtocolInfo":
		fields = append(fields,
			soapField{Name: "Source", Value: dlnaSourceProtocolInfo()},
			soapField{Name: "Sink", Value: ""})
	case "GetCurrentConnectionIDs":
		fields = append(fields, soapField{Name: "ConnectionIDs", Value: "0"})
	case "GetCurrentConnectionInfo":
		id, convErr := strconv.Atoi(strings.TrimSpace(req.args["ConnectionID"]))
		if convErr != nil || id != 0 {
			writeSOAPFault(w, 706, "Invalid connection reference")
			return
		}
		fields = append(fields,
			soapField{Name: "RcsID", Value: "-1"},
			soapField{Name: "AVTransportID", Value: "-1"},
			soapField{Name: "ProtocolInfo", Value: ""},
			soapField{Name: "PeerConnectionManager", Value: ""},
			soapField{Name: "PeerConnectionID", Value: "-1"},
			soapField{Name: "Direction", Value: "Output"},
			soapField{Name: "Status", Value: "OK"})
	default:
		writeSOAPFault(w, 401, "Invalid Action")
		return
	}
	writeSOAPResponse(w, dlnaConnectionManagerType, req.action+"Response", fields)
}

type soapField struct {
	Name  string
	Value string
}

func writeSOAPResponse(w http.ResponseWriter, serviceType, action string, fields []soapField) {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="utf-8"?>`)
	b.WriteString(`<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body>`)
	b.WriteString(`<u:` + action + ` xmlns:u="` + serviceType + `">`)
	for _, field := range fields {
		b.WriteString(`<` + field.Name + `>` + xmlEscape(field.Value) + `</` + field.Name + `>`)
	}
	b.WriteString(`</u:` + action + `></s:Body></s:Envelope>`)
	body := b.String()
	w.Header().Set("Content-Type", `text/xml; charset="utf-8"`)
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, body)
}

func writeSOAPFault(w http.ResponseWriter, code int, description string) {
	body := `<?xml version="1.0" encoding="utf-8"?>` +
		`<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body><s:Fault>` +
		`<faultcode>s:Client</faultcode><faultstring>UPnPError</faultstring>` +
		`<detail><UPnPError xmlns="urn:schemas-upnp-org:control-1-0">` +
		`<errorCode>` + strconv.Itoa(code) + `</errorCode>` +
		`<errorDescription>` + xmlEscape(description) + `</errorDescription>` +
		`</UPnPError></detail></s:Fault></s:Body></s:Envelope>`
	w.Header().Set("Content-Type", `text/xml; charset="utf-8"`)
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(http.StatusInternalServerError)
	_, _ = io.WriteString(w, body)
}

func xmlEscape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// ---------------------------------------------------------------------------
// ContentDirectory Browse

type didlLite struct {
	XMLName    xml.Name        `xml:"DIDL-Lite"`
	Xmlns      string          `xml:"xmlns,attr"`
	XmlnsDC    string          `xml:"xmlns:dc,attr"`
	XmlnsUPnP  string          `xml:"xmlns:upnp,attr"`
	XmlnsDLNA  string          `xml:"xmlns:dlna,attr"`
	Containers []didlContainer `xml:"container"`
	Items      []didlItem      `xml:"item"`
}

type didlContainer struct {
	ID         string `xml:"id,attr"`
	ParentID   string `xml:"parentID,attr"`
	Restricted int    `xml:"restricted,attr"`
	Title      string `xml:"dc:title"`
	Class      string `xml:"upnp:class"`
}

type didlItem struct {
	ID         string         `xml:"id,attr"`
	ParentID   string         `xml:"parentID,attr"`
	Restricted int            `xml:"restricted,attr"`
	Title      string         `xml:"dc:title"`
	Class      string         `xml:"upnp:class"`
	Date       string         `xml:"dc:date,omitempty"`
	Resources  []didlResource `xml:"res"`
}

type didlResource struct {
	ProtocolInfo string `xml:"protocolInfo,attr"`
	Size         int64  `xml:"size,attr,omitempty"`
	URL          string `xml:",chardata"`
}

const didlHeader = `<?xml version="1.0" encoding="utf-8"?>`

func (d *dlnaService) didl(objects []didlObject) string {
	doc := didlLite{
		Xmlns:     "urn:schemas-upnp-org:metadata-1-0/DIDL-Lite/",
		XmlnsDC:   "http://purl.org/dc/elements/1.1/",
		XmlnsUPnP: "urn:schemas-upnp-org:metadata-1-0/upnp/",
		XmlnsDLNA: "urn:schemas-dlna-org:metadata-1-0/",
	}
	for _, object := range objects {
		if object.container != nil {
			doc.Containers = append(doc.Containers, *object.container)
		}
		if object.item != nil {
			doc.Items = append(doc.Items, *object.item)
		}
	}
	data, err := xml.Marshal(doc)
	if err != nil {
		return didlHeader + `<DIDL-Lite xmlns="urn:schemas-upnp-org:metadata-1-0/DIDL-Lite/" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:upnp="urn:schemas-upnp-org:metadata-1-0/upnp/"></DIDL-Lite>`
	}
	return didlHeader + string(data)
}

type didlObject struct {
	container *didlContainer
	item      *didlItem
}

func (d *dlnaService) objectID(rel string, dir bool) string {
	if rel == "" {
		return "0"
	}
	kind := "f:"
	if dir {
		kind = "d:"
	}
	return kind + base64.RawURLEncoding.EncodeToString([]byte(rel))
}

func (d *dlnaService) parseObjectID(id string) (rel string, dir bool, err error) {
	if id == "0" {
		return "", true, nil
	}
	if len(id) < 3 || id[1] != ':' || (id[0] != 'd' && id[0] != 'f') {
		return "", false, errors.New("unknown object id")
	}
	decoded, err := base64.RawURLEncoding.DecodeString(id[2:])
	if err != nil || len(decoded) == 0 {
		return "", false, errors.New("bad object id")
	}
	clean, err := cleanExplorerRel(string(decoded))
	if err != nil || clean == "." {
		return "", false, errors.New("bad object id")
	}
	return clean, id[0] == 'd', nil
}

func (d *dlnaService) visibleRel(rel string) error {
	if !d.showHidden && hasHiddenSegment(rel) {
		return os.ErrNotExist
	}
	return nil
}

func (d *dlnaService) statRel(rel string) (os.FileInfo, error) {
	if err := d.visibleRel(rel); err != nil {
		return nil, err
	}
	target := rel
	if target == "" {
		target = "."
	}
	return d.root.Stat(target)
}

func (d *dlnaService) metadataObject(rel string, dir bool) (didlContainer, didlItem, error) {
	info, err := d.statRel(rel)
	if err != nil {
		return didlContainer{}, didlItem{}, err
	}
	if info.IsDir() != dir {
		return didlContainer{}, didlItem{}, os.ErrNotExist
	}
	parentRel := ""
	if rel != "" {
		parentRel = path.Dir(rel)
		if parentRel == "." {
			parentRel = ""
		}
	}
	id := d.objectID(rel, dir)
	parentID := d.objectID(parentRel, true)
	if rel == "" {
		parentID = "-1"
	}
	if dir {
		title := d.rootName
		if rel != "" {
			title = path.Base(rel)
		}
		return didlContainer{
			ID: id, ParentID: parentID, Restricted: 1,
			Title: title, Class: "object.container.storageFolder",
		}, didlItem{}, nil
	}
	item, ok := d.itemFor(rel, parentID, Category(path.Base(rel), false), info.Size(), info.ModTime())
	if !ok {
		return didlContainer{}, didlItem{}, os.ErrNotExist
	}
	return didlContainer{}, item, nil
}

func (d *dlnaService) itemFor(rel, parentID, kind string, size int64, modTime time.Time) (didlItem, bool) {
	var class string
	switch kind {
	case "video":
		class = "object.item.videoItem"
	case "audio":
		class = "object.item.audioItem.musicTrack"
	case "image":
		class = "object.item.imageItem.photo"
	default:
		// ContentDirectory here is a media library, not a generic file browser.
		return didlItem{}, false
	}
	return didlItem{
		ID: d.objectID(rel, false), ParentID: parentID, Restricted: 1,
		Title: path.Base(rel), Class: class,
		Date: modTime.UTC().Format(time.RFC3339),
		Resources: []didlResource{{
			ProtocolInfo: "http-get:*:" + mimeFor(rel) + ":" + dlnaContentFeatures,
			Size:         size,
			URL:          d.baseURL + (&url.URL{Path: "/" + rel}).EscapedPath(),
		}},
	}, true
}

func (d *dlnaService) children(rel string) ([]didlObject, error) {
	if err := d.visibleRel(rel); err != nil {
		return nil, err
	}
	entries, err := listEntries(d.root, targetName(rel), d.showHidden)
	if err != nil {
		return nil, err
	}
	out := make([]didlObject, 0, len(entries))
	parentID := d.objectID(rel, true)
	for _, entry := range entries {
		childRel := joinRel(rel, entry.Name)
		if entry.IsDir {
			out = append(out, didlObject{container: &didlContainer{
				ID: d.objectID(childRel, true), ParentID: parentID, Restricted: 1,
				Title: entry.Name, Class: "object.container.storageFolder",
			}})
			continue
		}
		if entry.Kind != "video" && entry.Kind != "audio" && entry.Kind != "image" {
			continue
		}
		if item, ok := d.itemFor(childRel, parentID, entry.Kind, entry.Size, entry.ModTime); ok {
			out = append(out, didlObject{item: &item})
		}
	}
	return out, nil
}

func (d *dlnaService) soapBrowse(w http.ResponseWriter, req soapRequest, fields *[]soapField) {
	id := "0"
	if value, ok := req.args["ObjectID"]; ok {
		id = value
	}
	rel, dir, err := d.parseObjectID(id)
	if err != nil {
		writeSOAPFault(w, 701, "No such object")
		return
	}
	flag := req.args["BrowseFlag"]
	if flag != "BrowseMetadata" && flag != "BrowseDirectChildren" {
		writeSOAPFault(w, 402, "Invalid Args")
		return
	}
	start := 0
	if raw := strings.TrimSpace(req.args["StartingIndex"]); raw != "" {
		start, err = strconv.Atoi(raw)
		if err != nil || start < 0 {
			writeSOAPFault(w, 402, "Invalid Args")
			return
		}
	}
	requested := 0
	if raw := strings.TrimSpace(req.args["RequestedCount"]); raw != "" {
		requested, err = strconv.Atoi(raw)
		if err != nil || requested < 0 {
			writeSOAPFault(w, 402, "Invalid Args")
			return
		}
	}

	var objects []didlObject
	if flag == "BrowseMetadata" {
		container, item, metaErr := d.metadataObject(rel, dir)
		if metaErr != nil {
			writeSOAPFault(w, 701, "No such object")
			return
		}
		if dir {
			objects = []didlObject{{container: &container}}
		} else {
			objects = []didlObject{{item: &item}}
		}
	} else {
		if !dir {
			writeSOAPFault(w, 701, "No such container")
			return
		}
		info, statErr := d.statRel(rel)
		if statErr != nil || !info.IsDir() {
			writeSOAPFault(w, 701, "No such container")
			return
		}
		objects, err = d.children(rel)
		if err != nil {
			writeSOAPFault(w, 701, "No such container")
			return
		}
	}

	total := len(objects)
	if flag == "BrowseDirectChildren" {
		if start > total {
			start = total
		}
		end := total
		if requested > 0 && start+requested < end {
			end = start + requested
		}
		objects = objects[start:end]
	}
	*fields = append(*fields,
		soapField{Name: "Result", Value: d.didl(objects)},
		soapField{Name: "NumberReturned", Value: strconv.Itoa(len(objects))},
		soapField{Name: "TotalMatches", Value: strconv.Itoa(total)},
		soapField{Name: "UpdateID", Value: strconv.Itoa(dlnaUpdateID)},
	)
}

func dlnaSourceProtocolInfo() string {
	return "http-get:*:video/mp4:*," +
		"http-get:*:video/x-matroska:*," +
		"http-get:*:video/webm:*," +
		"http-get:*:video/mpeg:*," +
		"http-get:*:audio/mpeg:*," +
		"http-get:*:audio/mp4:*," +
		"http-get:*:audio/flac:*," +
		"http-get:*:audio/wav:*," +
		"http-get:*:image/jpeg:*," +
		"http-get:*:image/png:*"
}
