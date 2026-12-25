package fileserver

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/ipv4"
)

const (
	ssdpGroupIPv4 = "239.255.255.250"
	ssdpPort      = 1900
	ssdpMaxAge    = 1800
)

type ssdpOptions struct {
	// listenAddr is a testing/advanced override. Production leaves it empty and
	// uses one standard multicast listener per usable IPv4 interface on 1900.
	listenAddr string
	port       int
	path       string
	uuid       string
	friendly   string
	baseURL    string
}

// ssdpEndpoint is one interface-scoped UDP socket. Keeping one socket per
// adapter is deliberate: it matches how Windows' own SSDP service binds the
// port, gives each adapter the correct LOCATION URL, and isolates adapters
// that do not support multicast.
type ssdpEndpoint struct {
	udp     *net.UDPConn
	packet  *ipv4.PacketConn
	ifIndex int
	ip      net.IP
}

type ssdpServer struct {
	endpoints []*ssdpEndpoint

	uuid     string
	friendly string
	port     int
	path     string
	baseURL  string
	bootID   uint32

	done      chan struct{}
	closeOnce sync.Once
	wg        sync.WaitGroup
}

// startSSDP binds one UDP 1900 multicast socket per usable IPv4 interface,
// announces a MediaServer, and answers M-SEARCH requests. The advertised URL
// uses the receiving interface's own address, which matters on machines with
// Wi-Fi, Ethernet, Hyper-V and VPN adapters.
func startSSDP(opts ssdpOptions) (*ssdpServer, error) {
	group := &net.UDPAddr{IP: net.ParseIP(ssdpGroupIPv4), Port: ssdpPort}
	s := &ssdpServer{
		uuid:     opts.uuid,
		friendly: opts.friendly,
		port:     opts.port,
		path:     opts.path,
		baseURL:  strings.TrimRight(opts.baseURL, "/"),
		bootID:   uint32(time.Now().Unix()) & 0x7fffffff,
		done:     make(chan struct{}),
	}
	if s.bootID == 0 {
		s.bootID = 1
	}
	listenAddr := strings.TrimSpace(opts.listenAddr)
	if listenAddr != "" {
		// The explicit path is used by protocol tests (127.0.0.1:0) and lets a
		// non-standard port be bound without trying to join a multicast group.
		laddr, err := net.ResolveUDPAddr("udp4", listenAddr)
		if err != nil {
			return nil, err
		}
		conn, err := net.ListenUDP("udp4", laddr)
		if err != nil {
			return nil, err
		}
		local := conn.LocalAddr().(*net.UDPAddr)
		ep := &ssdpEndpoint{udp: conn, ip: local.IP}
		if ep.ip == nil || ep.ip.IsUnspecified() {
			ep.ip = net.IPv4(127, 0, 0, 1)
		}
		s.endpoints = append(s.endpoints, ep)
	} else {
		ifaces, err := net.Interfaces()
		if err != nil {
			return nil, err
		}
		var lastErr error
		for i := range ifaces {
			iface := ifaces[i]
			if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagMulticast == 0 || iface.Flags&net.FlagLoopback != 0 {
				continue
			}
			ip := firstIPv4(iface)
			if ip == nil {
				continue
			}
			conn, err := net.ListenMulticastUDP("udp4", &iface, group)
			if err != nil {
				// One VPN/Teredo adapter without working multicast must not
				// disable discovery on Wi-Fi or Ethernet.
				lastErr = err
				continue
			}
			packet := ipv4.NewPacketConn(conn)
			_ = packet.SetMulticastTTL(4)
			s.endpoints = append(s.endpoints, &ssdpEndpoint{
				udp: conn, packet: packet, ifIndex: iface.Index, ip: ip,
			})
		}
		if len(s.endpoints) == 0 {
			if lastErr == nil {
				lastErr = errors.New("没有可用的组播 IPv4 网络接口")
			}
			return nil, fmt.Errorf("无法绑定 SSDP 组播端口: %w", lastErr)
		}
	}
	s.wg.Add(len(s.endpoints) + 1)
	for _, ep := range s.endpoints {
		go s.readLoop(ep)
	}
	go s.announceLoop((ssdpMaxAge / 2) * time.Second)
	s.announceAlive()
	return s, nil
}

func firstIPv4(iface net.Interface) net.IP {
	addrs, err := iface.Addrs()
	if err != nil {
		return nil
	}
	var fallback net.IP
	for _, a := range addrs {
		var ip net.IP
		switch v := a.(type) {
		case *net.IPNet:
			ip = v.IP
		case *net.IPAddr:
			ip = v.IP
		}
		ip4 := ip.To4()
		if ip4 == nil || ip4.IsLinkLocalUnicast() || ip4.IsUnspecified() {
			continue
		}
		if fallback == nil {
			fallback = ip4
		}
		if !ip4.IsLoopback() {
			return ip4
		}
	}
	return fallback
}

func (s *ssdpServer) listenAddress() string {
	if len(s.endpoints) == 0 {
		return ""
	}
	return s.endpoints[0].udp.LocalAddr().String()
}

func (s *ssdpServer) locationFor(ep *ssdpEndpoint) string {
	if s.baseURL != "" {
		return s.baseURL + s.path
	}
	ip := ep.ip
	if ip == nil {
		ip = net.IPv4(127, 0, 0, 1)
	}
	return "http://" + net.JoinHostPort(ip.String(), strconv.Itoa(s.port)) + s.path
}

func (s *ssdpServer) serverHeader() string {
	return "Windows/10 UPnP/1.0 Dukou/1.0"
}

type ssdpTarget struct {
	st  string
	usn string
}

func (s *ssdpServer) deviceTargets() []ssdpTarget {
	udn := "uuid:" + s.uuid
	return []ssdpTarget{
		{st: "upnp:rootdevice", usn: udn + "::upnp:rootdevice"},
		{st: udn, usn: udn},
		{st: dlnaDeviceType, usn: udn + "::" + dlnaDeviceType},
	}
}

func (s *ssdpServer) announceAlive() {
	for _, ep := range s.endpoints {
		location := s.locationFor(ep)
		for _, target := range s.deviceTargets() {
			payload := "NOTIFY * HTTP/1.1\r\n" +
				"HOST: " + ssdpGroupIPv4 + ":" + strconv.Itoa(ssdpPort) + "\r\n" +
				"CACHE-CONTROL: max-age=" + strconv.Itoa(ssdpMaxAge) + "\r\n" +
				"LOCATION: " + location + "\r\n" +
				"NT: " + target.st + "\r\n" +
				"NTS: ssdp:alive\r\n" +
				"SERVER: " + s.serverHeader() + "\r\n" +
				"USN: " + target.usn + "\r\n" +
				"BOOTID.UPNP.ORG: " + strconv.FormatUint(uint64(s.bootID), 10) + "\r\n" +
				"CONFIGID.UPNP.ORG: 1\r\n\r\n"
			s.sendMulticast(ep, payload)
		}
	}
}

func (s *ssdpServer) announceByeBye() {
	for _, ep := range s.endpoints {
		for _, target := range s.deviceTargets() {
			payload := "NOTIFY * HTTP/1.1\r\n" +
				"HOST: " + ssdpGroupIPv4 + ":" + strconv.Itoa(ssdpPort) + "\r\n" +
				"NT: " + target.st + "\r\n" +
				"NTS: ssdp:byebye\r\n" +
				"USN: " + target.usn + "\r\n" +
				"BOOTID.UPNP.ORG: " + strconv.FormatUint(uint64(s.bootID), 10) + "\r\n" +
				"CONFIGID.UPNP.ORG: 1\r\n\r\n"
			s.sendMulticast(ep, payload)
		}
	}
}

func (s *ssdpServer) sendMulticast(ep *ssdpEndpoint, payload string) {
	if ep.ifIndex == 0 {
		return // loopback/test listener did not join a multicast group
	}
	dst := &net.UDPAddr{IP: net.ParseIP(ssdpGroupIPv4), Port: ssdpPort}
	_, _ = ep.udp.WriteToUDP([]byte(payload), dst)
}

func (s *ssdpServer) announceLoop(interval time.Duration) {
	defer s.wg.Done()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			s.announceAlive()
		case <-s.done:
			return
		}
	}
}

func (s *ssdpServer) readLoop(ep *ssdpEndpoint) {
	defer s.wg.Done()
	buf := make([]byte, 4096)
	for {
		n, src, err := ep.udp.ReadFromUDP(buf)
		if err != nil {
			return
		}
		if src == nil {
			continue
		}
		msg := string(buf[:n])
		if !strings.HasPrefix(msg, "M-SEARCH ") {
			continue
		}
		headers := parseSSDPHeaders(msg)
		if !strings.EqualFold(strings.TrimSpace(headers["MAN"]), `"ssdp:discover"`) {
			continue
		}
		st := strings.TrimSpace(headers["ST"])
		targets := s.matchingTargets(st)
		if len(targets) == 0 {
			continue
		}
		if src.IP.Equal(net.ParseIP(ssdpGroupIPv4)) {
			continue
		}
		location := s.locationFor(ep)
		for _, target := range targets {
			payload := s.searchResponse(target, location)
			_, _ = ep.udp.WriteToUDP([]byte(payload), src)
		}
	}
}

func (s *ssdpServer) matchingTargets(st string) []ssdpTarget {
	if strings.EqualFold(st, "ssdp:all") {
		return s.deviceTargets()
	}
	for _, target := range s.deviceTargets() {
		if strings.EqualFold(st, target.st) {
			return []ssdpTarget{target}
		}
	}
	return nil
}

func (s *ssdpServer) searchResponse(target ssdpTarget, location string) string {
	return "HTTP/1.1 200 OK\r\n" +
		"CACHE-CONTROL: max-age=" + strconv.Itoa(ssdpMaxAge) + "\r\n" +
		"DATE: " + time.Now().UTC().Format(http.TimeFormat) + "\r\n" +
		"EXT:\r\n" +
		"LOCATION: " + location + "\r\n" +
		"SERVER: " + s.serverHeader() + "\r\n" +
		"ST: " + target.st + "\r\n" +
		"USN: " + target.usn + "\r\n" +
		"BOOTID.UPNP.ORG: " + strconv.FormatUint(uint64(s.bootID), 10) + "\r\n" +
		"CONFIGID.UPNP.ORG: 1\r\n\r\n"
}

func parseSSDPHeaders(msg string) map[string]string {
	out := make(map[string]string)
	lines := strings.Split(strings.ReplaceAll(msg, "\r\n", "\n"), "\n")
	for _, line := range lines[1:] {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		out[strings.ToUpper(strings.TrimSpace(key))] = strings.TrimSpace(value)
	}
	return out
}

func (s *ssdpServer) close() {
	s.closeOnce.Do(func() {
		s.announceByeBye()
		close(s.done)
		for _, ep := range s.endpoints {
			_ = ep.udp.Close()
		}
		s.wg.Wait()
	})
}
