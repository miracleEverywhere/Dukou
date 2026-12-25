package nfsserver

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
)

// NFSv4 needs only port 2049, but NFSv3 clients (including the Windows NFS
// client and several Kodi/libnfs builds) ask a portmapper/rpcbind service on
// port 111 where mountd and nfsd live. This small server answers just those
// discovery questions; it never registers or proxies RPC calls.
const (
	rpcProgramPortmap = 100000
	rpcProgramNFS     = 100003
	rpcProgramMount   = 100005

	rpcProcedureNull = 0
	rpcMessageCall   = 0
	rpcMessageReply  = 1

	rpcAcceptSuccess      = 0
	rpcAcceptProgUnavail  = 1
	rpcAcceptProgMismatch = 2
	rpcAcceptProcUnavail  = 3
	rpcAcceptGarbageArgs  = 4

	rpcIPProtoTCP = 6
	rpcIPProtoUDP = 17

	pmapProcGetPort = 3
	pmapProcDump    = 4

	rpcbindProcGetAddr     = 3
	rpcbindProcDump        = 4
	rpcbindProcGetVersAddr = 9
)

// Portmapper is a tiny rpcbind-compatible discovery responder. It serves
// portmap v2 and the rpcbind v3/v4 read-only discovery calls over TCP and UDP.
type Portmapper struct {
	tcp net.Listener
	udp *net.UDPConn

	nfsPort       int
	port          int
	advertiseHost string
	closed        chan struct{}
	closeOnce     sync.Once
	wg            sync.WaitGroup
	mu            sync.Mutex
	conns         map[net.Conn]struct{}
}

// StartPortmapper binds both transports on listenAddr. When listenAddr uses
// port 0, TCP chooses the port and UDP is bound to the same one.
func StartPortmapper(listenAddr string, nfsPort int, advertiseHost string) (*Portmapper, error) {
	if nfsPort <= 0 || nfsPort > 65535 {
		return nil, fmt.Errorf("NFS 端口 %d 无效", nfsPort)
	}
	addr, err := net.ResolveTCPAddr("tcp4", listenAddr)
	if err != nil {
		return nil, err
	}
	if addr.IP == nil || addr.IP.IsUnspecified() {
		addr.IP = net.IPv4zero
	}
	// On Windows, Hyper-V/WSL can reserve UDP ranges that its TCP allocator
	// still hands out. When the caller asked for an ephemeral port, retry the
	// TCP+UDP pair until both transports get the same usable port.
	var tcp *net.TCPListener
	var udp *net.UDPConn
	requestedPort := addr.Port
	var lastUDPErr error
	for attempt := 0; attempt < 128; attempt++ {
		tryAddr := *addr
		tryAddr.Port = requestedPort
		ttcp, err := net.ListenTCP("tcp4", &tryAddr)
		if err != nil {
			return nil, err
		}
		chosen := ttcp.Addr().(*net.TCPAddr).Port
		uudp, err := net.ListenUDP("udp4", &net.UDPAddr{IP: addr.IP, Port: chosen})
		if err == nil {
			tcp, udp = ttcp, uudp
			break
		}
		_ = ttcp.Close()
		lastUDPErr = err
		if requestedPort != 0 {
			return nil, err
		}
	}
	if tcp == nil || udp == nil {
		return nil, lastUDPErr
	}
	port := tcp.Addr().(*net.TCPAddr).Port
	if advertiseHost == "" {
		advertiseHost = "127.0.0.1"
	}
	advertiseHost = strings.Trim(advertiseHost, "[]")
	if strings.Contains(advertiseHost, ":") {
		// The rest of Dukou binds IPv4 only; a v6 address cannot be put in a
		// dotted universal address below.
		advertiseHost = "127.0.0.1"
	}
	p := &Portmapper{
		tcp:           tcp,
		udp:           udp,
		nfsPort:       nfsPort,
		port:          port,
		advertiseHost: advertiseHost,
		closed:        make(chan struct{}),
		conns:         make(map[net.Conn]struct{}),
	}
	p.wg.Add(2)
	go p.serveTCP()
	go p.serveUDP()
	return p, nil
}

// Port reports the port shared by the TCP and UDP responders.
func (p *Portmapper) Port() int { return p.port }

// Close releases both sockets and all client connections. It is idempotent.
func (p *Portmapper) Close() error {
	var first error
	p.closeOnce.Do(func() {
		close(p.closed)
		if err := p.tcp.Close(); err != nil && first == nil {
			first = err
		}
		if err := p.udp.Close(); err != nil && first == nil {
			first = err
		}
		p.mu.Lock()
		for conn := range p.conns {
			if err := conn.Close(); err != nil && first == nil {
				first = err
			}
		}
		p.mu.Unlock()
		p.wg.Wait()
	})
	return first
}

func (p *Portmapper) serveTCP() {
	defer p.wg.Done()
	for {
		conn, err := p.tcp.Accept()
		if err != nil {
			return
		}
		p.mu.Lock()
		select {
		case <-p.closed:
			p.mu.Unlock()
			_ = conn.Close()
			return
		default:
			p.conns[conn] = struct{}{}
		}
		p.mu.Unlock()
		p.wg.Add(1)
		go func() {
			defer p.wg.Done()
			defer func() {
				p.mu.Lock()
				delete(p.conns, conn)
				p.mu.Unlock()
				_ = conn.Close()
			}()
			for {
				msg, err := readRPCRecord(conn)
				if err != nil {
					return
				}
				reply := p.handleCall(msg)
				if reply == nil {
					continue
				}
				var marker [4]byte
				binary.BigEndian.PutUint32(marker[:], uint32(len(reply))|0x80000000)
				if err := writeAll(conn, marker[:]); err != nil {
					return
				}
				if err := writeAll(conn, reply); err != nil {
					return
				}
			}
		}()
	}
}

func (p *Portmapper) serveUDP() {
	defer p.wg.Done()
	buf := make([]byte, 65535)
	for {
		n, src, err := p.udp.ReadFromUDP(buf)
		if err != nil {
			return
		}
		reply := p.handleCall(buf[:n])
		if reply != nil {
			_, _ = p.udp.WriteToUDP(reply, src)
		}
	}
}

const maxRPCRequest = 256 << 10

// readRPCRecord handles the RFC 5531 TCP record marking: one or more
// four-byte headers followed by that many payload bytes. The final fragment
// has the high bit set.
func readRPCRecord(r io.Reader) ([]byte, error) {
	var msg []byte
	var header [4]byte
	for {
		if _, err := io.ReadFull(r, header[:]); err != nil {
			return nil, err
		}
		word := binary.BigEndian.Uint32(header[:])
		last := word&0x80000000 != 0
		n := int(word & 0x7fffffff)
		if n > maxRPCRequest-len(msg) {
			return nil, errors.New("RPC record too large")
		}
		start := len(msg)
		msg = append(msg, make([]byte, n)...)
		if _, err := io.ReadFull(r, msg[start:]); err != nil {
			return nil, err
		}
		if last {
			return msg, nil
		}
	}
}

func writeAll(w io.Writer, b []byte) error {
	for len(b) > 0 {
		n, err := w.Write(b)
		if err != nil {
			return err
		}
		b = b[n:]
	}
	return nil
}

type xdrReader struct {
	b   []byte
	off int
}

func (r *xdrReader) uint32() (uint32, bool) {
	if len(r.b)-r.off < 4 {
		return 0, false
	}
	v := binary.BigEndian.Uint32(r.b[r.off : r.off+4])
	r.off += 4
	return v, true
}

func (r *xdrReader) opaque() ([]byte, bool) {
	n, ok := r.uint32()
	if !ok || uint64(n) > uint64(len(r.b)-r.off) {
		return nil, false
	}
	end := r.off + int(n)
	padded := r.off + ((int(n) + 3) &^ 3)
	if padded > len(r.b) {
		return nil, false
	}
	out := r.b[r.off:end]
	r.off = padded
	return out, true
}

func (r *xdrReader) string() (string, bool) {
	b, ok := r.opaque()
	return string(b), ok
}

func appendUint32(b []byte, values ...uint32) []byte {
	for _, v := range values {
		b = binary.BigEndian.AppendUint32(b, v)
	}
	return b
}

func appendOpaque(b []byte, value []byte) []byte {
	b = binary.BigEndian.AppendUint32(b, uint32(len(value)))
	b = append(b, value...)
	for len(b)%4 != 0 {
		b = append(b, 0)
	}
	return b
}

func appendString(b []byte, value string) []byte { return appendOpaque(b, []byte(value)) }

// acceptedReply formats the common accepted-RPC reply prefix. acceptStat may
// be a non-zero error; its status data, when required, is already in body.
func acceptedReply(xid uint32, acceptStat uint32, body []byte) []byte {
	out := make([]byte, 0, 24+len(body))
	out = appendUint32(out, xid, rpcMessageReply, rpcAcceptSuccess, 0, 0, acceptStat)
	return append(out, body...)
}

type rpcMapping struct {
	prog, vers, prot, port uint32
}

func (p *Portmapper) tcpMappings() []rpcMapping {
	return []rpcMapping{
		{prog: rpcProgramPortmap, vers: 2, prot: rpcIPProtoTCP, port: uint32(p.port)},
		{prog: rpcProgramPortmap, vers: 2, prot: rpcIPProtoUDP, port: uint32(p.port)},
		{prog: rpcProgramPortmap, vers: 3, prot: rpcIPProtoTCP, port: uint32(p.port)},
		{prog: rpcProgramPortmap, vers: 4, prot: rpcIPProtoTCP, port: uint32(p.port)},
		{prog: rpcProgramPortmap, vers: 3, prot: rpcIPProtoUDP, port: uint32(p.port)},
		{prog: rpcProgramPortmap, vers: 4, prot: rpcIPProtoUDP, port: uint32(p.port)},
		{prog: rpcProgramNFS, vers: 3, prot: rpcIPProtoTCP, port: uint32(p.nfsPort)},
		{prog: rpcProgramNFS, vers: 4, prot: rpcIPProtoTCP, port: uint32(p.nfsPort)},
		{prog: rpcProgramMount, vers: 3, prot: rpcIPProtoTCP, port: uint32(p.nfsPort)},
	}
}

// lookupPort returns 0 when no mapping exists. Dukou exposes NFS only over
// TCP; reporting a UDP port would make clients try a transport that is closed.
func (p *Portmapper) lookupPort(prog, vers, prot uint32) uint32 {
	for _, m := range p.tcpMappings() {
		if m.prog == prog && m.vers == vers && m.prot == prot {
			return m.port
		}
	}
	return 0
}

func (p *Portmapper) universalAddress(netid string, prog, vers uint32) string {
	prot := uint32(rpcIPProtoTCP)
	if strings.EqualFold(strings.TrimSpace(netid), "udp") {
		prot = rpcIPProtoUDP
	} else if !strings.EqualFold(strings.TrimSpace(netid), "tcp") {
		return ""
	}
	port := p.lookupPort(prog, vers, prot)
	if port == 0 {
		return ""
	}
	// Universal addresses over IPv4 encode the port as its two decimal bytes
	// after the four address octets: 192.0.2.2.0.111, not ...:111 or
	// 192.0.2.2.111. libtirpc rejects the latter as an invalid address.
	return fmt.Sprintf("%s.%d.%d", p.advertiseHost, port>>8, port&0xff)
}

// handleCall parses one RPC call and returns an accepted reply, or nil when
// the packet is not a valid RPC call and is safe to ignore.
func (p *Portmapper) handleCall(msg []byte) []byte {
	r := &xdrReader{b: msg}
	xid, ok := r.uint32()
	if !ok {
		return nil
	}
	msgType, ok1 := r.uint32()
	rpcVers, ok2 := r.uint32()
	if !ok1 || !ok2 || msgType != rpcMessageCall || rpcVers != 2 {
		return nil
	}
	prog, ok1 := r.uint32()
	vers, ok2 := r.uint32()
	proc, ok3 := r.uint32()
	if !ok1 || !ok2 || !ok3 {
		return acceptedReply(xid, rpcAcceptGarbageArgs, nil)
	}
	// Skip call credentials and verifier (flavor + length-prefixed body).
	for i := 0; i < 2; i++ {
		if _, ok := r.uint32(); !ok {
			return acceptedReply(xid, rpcAcceptGarbageArgs, nil)
		}
		if _, ok := r.opaque(); !ok {
			return acceptedReply(xid, rpcAcceptGarbageArgs, nil)
		}
	}
	if prog != rpcProgramPortmap {
		return acceptedReply(xid, rpcAcceptProgUnavail, nil)
	}
	if vers < 2 || vers > 4 {
		return acceptedReply(xid, rpcAcceptProgMismatch, appendUint32(nil, 2, 4))
	}

	if vers == 2 {
		switch proc {
		case rpcProcedureNull:
			return acceptedReply(xid, rpcAcceptSuccess, nil)
		case pmapProcGetPort:
			m, ok := p.readMapping(r)
			if !ok {
				return acceptedReply(xid, rpcAcceptGarbageArgs, nil)
			}
			return acceptedReply(xid, rpcAcceptSuccess, appendUint32(nil, p.lookupPort(m.prog, m.vers, m.prot)))
		case pmapProcDump:
			body := make([]byte, 0, 4+len(p.tcpMappings())*20)
			for _, m := range p.tcpMappings() {
				body = append(body, 0, 0, 0, 1)
				body = appendUint32(body, m.prog, m.vers, m.prot, m.port)
			}
			body = append(body, 0, 0, 0, 0)
			return acceptedReply(xid, rpcAcceptSuccess, body)
		default:
			return acceptedReply(xid, rpcAcceptProcUnavail, nil)
		}
	}

	// rpcbind v3/v4: only the read-only discovery calls are implemented.
	switch proc {
	case rpcProcedureNull:
		return acceptedReply(xid, rpcAcceptSuccess, nil)
	case rpcbindProcGetAddr, rpcbindProcGetVersAddr:
		var rpcb struct {
			prog, vers uint32
			netid      string
		}
		var ok bool
		if rpcb.prog, ok = r.uint32(); !ok {
			return acceptedReply(xid, rpcAcceptGarbageArgs, nil)
		}
		if rpcb.vers, ok = r.uint32(); !ok {
			return acceptedReply(xid, rpcAcceptGarbageArgs, nil)
		}
		if rpcb.netid, ok = r.string(); !ok {
			return acceptedReply(xid, rpcAcceptGarbageArgs, nil)
		}
		// r_addr and r_owner are not needed for a lookup, but must be present.
		if _, ok = r.string(); !ok {
			return acceptedReply(xid, rpcAcceptGarbageArgs, nil)
		}
		if _, ok = r.string(); !ok {
			return acceptedReply(xid, rpcAcceptGarbageArgs, nil)
		}
		versToFind := rpcb.vers
		if proc == rpcbindProcGetAddr {
			// GETADDR ignores the version in the argument and returns the
			// first matching registration. Prefer the newest one we serve.
			if rpcb.prog == rpcProgramNFS && (rpcb.vers == 0 || rpcb.vers == 3 || rpcb.vers == 4) {
				versToFind = 4
			}
			if rpcb.prog == rpcProgramPortmap && (rpcb.vers == 0 || rpcb.vers == 3 || rpcb.vers == 4) {
				versToFind = 4
				if strings.EqualFold(rpcb.netid, "udp") {
					versToFind = rpcb.vers
					if versToFind == 0 {
						versToFind = 4
					}
				}
			}
		}
		addr := p.universalAddress(rpcb.netid, rpcb.prog, versToFind)
		return acceptedReply(xid, rpcAcceptSuccess, appendString(nil, addr))
	case rpcbindProcDump:
		body := make([]byte, 0, 256)
		for _, m := range p.tcpMappings() {
			body = append(body, 0, 0, 0, 1)
			body = appendUint32(body, m.prog, m.vers)
			netid := "tcp"
			if m.prot == rpcIPProtoUDP {
				netid = "udp"
			}
			body = appendString(body, netid)
			body = appendString(body, fmt.Sprintf("%s.%d.%d", p.advertiseHost, m.port>>8, m.port&0xff))
			body = appendString(body, "")
		}
		body = append(body, 0, 0, 0, 0)
		return acceptedReply(xid, rpcAcceptSuccess, body)
	default:
		return acceptedReply(xid, rpcAcceptProcUnavail, nil)
	}
}

func (p *Portmapper) readMapping(r *xdrReader) (rpcMapping, bool) {
	var m rpcMapping
	var ok1, ok2, ok3, ok4 bool
	m.prog, ok1 = r.uint32()
	m.vers, ok2 = r.uint32()
	m.prot, ok3 = r.uint32()
	m.port, ok4 = r.uint32()
	return m, ok1 && ok2 && ok3 && ok4
}
