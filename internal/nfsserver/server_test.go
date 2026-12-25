package nfsserver

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-billy/v5"
	nfsclient "github.com/willscott/go-nfs-client/nfs"
	"github.com/willscott/go-nfs-client/nfs/rpc"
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

func makeExport(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "hello.txt"), []byte("hello over nfs"))
	writeTestFile(t, filepath.Join(root, "Movies", "Arrival.mp4"), []byte("video bytes"))
	writeTestFile(t, filepath.Join(root, "Movies", "notes.txt"), []byte("notes"))
	writeTestFile(t, filepath.Join(root, ".env"), []byte("SECRET=hidden"))
	writeTestFile(t, filepath.Join(root, "Movies", ".secret"), []byte("SECRET=also hidden"))
	if runtime.GOOS != "windows" {
		if err := os.Symlink(filepath.Join(root, "hello.txt"), filepath.Join(root, "alias.txt")); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestReadOnlyFilesystemBoundary(t *testing.T) {
	root := makeExport(t)
	osRoot, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer osRoot.Close()
	fs := newReadOnlyFS(osRoot, false)

	if got, want := fs.Capabilities(), billy.ReadCapability|billy.SeekCapability; got != want {
		t.Fatalf("capabilities = %v, want %v", got, want)
	}
	if billy.CapabilityCheck(fs, billy.WriteCapability) {
		t.Fatal("read-only filesystem advertises write capability")
	}
	entries, err := fs.ReadDir("/")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if strings.Join(names, ",") != "Movies,hello.txt" {
		t.Fatalf("root entries = %v, want only regular entries and no hidden files", names)
	}
	if _, err := fs.Stat("/.env"); !os.IsNotExist(err) {
		t.Errorf("hidden Stat error = %v, want not-exist", err)
	}
	if _, err := fs.Stat("/Movies/.secret"); !os.IsNotExist(err) {
		t.Errorf("hidden nested Stat error = %v, want not-exist", err)
	}
	for _, bad := range []string{"../hello.txt", "Movies/../../hello.txt", `Movies\..\hello.txt`, `Movies\notes.txt`, "C:/Windows/win.ini", "hello.txt:stream"} {
		if _, err := fs.Stat(bad); err == nil {
			t.Errorf("unsafe path %q was accepted", bad)
		}
	}
	if got := fs.Join("Movies", "Arrival.mp4"); got != "/Movies/Arrival.mp4" {
		t.Errorf("Join = %q", got)
	}
	if got, err := fs.Chroot("/"); err != nil || got != fs {
		t.Errorf("Chroot(/) = %v, %v", got, err)
	}
	if _, err := fs.Chroot("/Movies"); err == nil {
		t.Error("Chroot into a subdirectory should not open a new view")
	}
	if _, err := fs.Create("/new.txt"); err != billy.ErrReadOnly {
		t.Errorf("Create error = %v", err)
	}
	if _, err := fs.OpenFile("/hello.txt", os.O_RDWR, 0); err != billy.ErrReadOnly {
		t.Errorf("write-mode OpenFile error = %v", err)
	}

	file, err := fs.Open("/hello.txt")
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(file)
	if err != nil || string(data) != "hello over nfs" {
		t.Errorf("read = %q, %v", data, err)
	}
	if _, err := file.Write([]byte("changed")); err != billy.ErrReadOnly {
		t.Errorf("file Write error = %v", err)
	}
	if err := file.Truncate(0); err != billy.ErrReadOnly {
		t.Errorf("file Truncate error = %v", err)
	}
	_ = file.Close()
	after, _ := os.ReadFile(filepath.Join(root, "hello.txt"))
	if string(after) != "hello over nfs" {
		t.Fatalf("write path modified shared file: %q", after)
	}

	visible := newReadOnlyFS(osRoot, true)
	if _, err := visible.Stat("/.env"); err != nil {
		t.Errorf("showHidden Stat(.env) = %v", err)
	}
}

func dialMount(t *testing.T, s *Server) *nfsclient.Target {
	t.Helper()
	client, err := nfsclient.DialServiceAtPort("127.0.0.1", s.Port())
	if err != nil {
		t.Fatalf("dial NFS: %v", err)
	}
	t.Cleanup(func() { client.Close() })
	mount := &nfsclient.Mount{Client: client}
	vol, err := mount.Mount("/", rpc.AuthNull)
	if err != nil {
		t.Fatalf("NFSv3 mount: %v", err)
	}
	return vol
}

func TestNFSv3ReadOnlyExport(t *testing.T) {
	root := makeExport(t)
	s, err := Start(Options{Root: root, ListenAddr: "127.0.0.1:0", PortmapAddr: "off"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	vol := dialMount(t, s)

	entries, err := vol.ReadDirPlus("/")
	if err != nil {
		t.Fatalf("ReadDirPlus: %v", err)
	}
	names := make(map[string]bool)
	for _, entry := range entries {
		names[entry.FileName] = true
	}
	if !names["hello.txt"] || !names["Movies"] || names[".env"] || names["alias.txt"] {
		t.Errorf("NFSv3 root entries = %v (hidden and symlinks must stay private)", names)
	}

	file, err := vol.Open("Movies/Arrival.mp4")
	if err != nil {
		t.Fatalf("open over NFSv3: %v", err)
	}
	data, err := io.ReadAll(file)
	if err != nil || string(data) != "video bytes" {
		t.Errorf("NFSv3 read = %q, %v", data, err)
	}
	if _, err := file.Write([]byte("should not persist")); err == nil {
		t.Error("NFSv3 write unexpectedly succeeded")
	}
	// This client sends COMMIT from Close even after a rejected write. The
	// upstream server correctly maps COMMIT to SERVERFAULT on a read-only
	// backend, so Close's error is expected and not a failure of the export.
	_ = file.Close()
	after, _ := os.ReadFile(filepath.Join(root, "Movies", "Arrival.mp4"))
	if string(after) != "video bytes" {
		t.Fatalf("NFSv3 write modified the file: %q", after)
	}
	if _, _, err := vol.Lookup(".env"); err == nil {
		t.Error("hidden file was visible over NFSv3")
	}
	if _, err := vol.Create("new-file.txt", 0o644); err == nil {
		t.Error("NFSv3 create unexpectedly succeeded")
	}
	if _, err := os.Stat(filepath.Join(root, "new-file.txt")); !os.IsNotExist(err) {
		t.Error("NFSv3 create left a file on disk")
	}
}

func TestStartAndCloseReleaseNFSListener(t *testing.T) {
	root := makeExport(t)
	s, err := Start(Options{Root: root, ShowHidden: false, ListenAddr: "127.0.0.1:0", PortmapAddr: "off"})
	if err != nil {
		t.Fatal(err)
	}
	port := s.Port()
	if port == 0 || s.Addr() == "" {
		t.Fatalf("bad status: port=%d addr=%q", port, s.Addr())
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	conn, err := net.DialTimeout("tcp4", fmt.Sprintf("127.0.0.1:%d", port), 200*time.Millisecond)
	if err == nil {
		_ = conn.Close()
		t.Fatal("NFS port still accepts connections after Close")
	}
}

// rpcCall builds an RPC v2 AUTH_NONE call without any payload beyond args.
func rpcCall(xid uint32, prog, vers, proc uint32, args []byte) []byte {
	out := make([]byte, 0, 64+len(args))
	out = appendUint32(out, xid, rpcMessageCall, 2, prog, vers, proc, 0, 0, 0, 0)
	return append(out, args...)
}

func tcpPortmapCall(t *testing.T, addr string, msg []byte) []byte {
	t.Helper()
	conn, err := net.DialTimeout("tcp4", addr, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	var marker [4]byte
	binary.BigEndian.PutUint32(marker[:], uint32(len(msg))|0x80000000)
	if _, err := conn.Write(marker[:]); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Write(msg); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(conn, marker[:]); err != nil {
		t.Fatal(err)
	}
	n := int(binary.BigEndian.Uint32(marker[:]) & 0x7fffffff)
	reply := make([]byte, n)
	if _, err := io.ReadFull(conn, reply); err != nil {
		t.Fatal(err)
	}
	return reply
}

func udpPortmapCall(t *testing.T, addr string, msg []byte) []byte {
	t.Helper()
	conn, err := net.DialTimeout("udp4", addr, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(time.Second))
	if _, err := conn.Write(msg); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4096)
	n, err := conn.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	return buf[:n]
}

func rpcAcceptedBody(t *testing.T, reply []byte, xid uint32) []byte {
	t.Helper()
	if len(reply) < 24 {
		t.Fatalf("short RPC reply %x", reply)
	}
	if got := binary.BigEndian.Uint32(reply[0:4]); got != xid {
		t.Fatalf("reply xid = %d, want %d", got, xid)
	}
	if got := binary.BigEndian.Uint32(reply[8:12]); got != rpcAcceptSuccess {
		t.Fatalf("reply accept status = %d", got)
	}
	if got := binary.BigEndian.Uint32(reply[20:24]); got != rpcAcceptSuccess {
		t.Fatalf("call accept status = %d", got)
	}
	return reply[24:]
}

func TestPortmapperDiscoveryOverTCPAndUDP(t *testing.T) {
	pm, err := StartPortmapper("127.0.0.1:0", 2049, "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pm.Close() })
	addr := fmt.Sprintf("127.0.0.1:%d", pm.Port())

	mapping := appendUint32(nil, rpcProgramNFS, 3, rpcIPProtoTCP, 0)
	reply := udpPortmapCall(t, addr, rpcCall(7, rpcProgramPortmap, 2, pmapProcGetPort, mapping))
	body := rpcAcceptedBody(t, reply, 7)
	if port := binary.BigEndian.Uint32(body[:4]); port != 2049 {
		t.Errorf("portmap GETPORT(NFSv3/TCP) over UDP = %d, want 2049", port)
	}

	mappingUDP := appendUint32(nil, rpcProgramNFS, 3, rpcIPProtoUDP, 0)
	reply = tcpPortmapCall(t, addr, rpcCall(9, rpcProgramPortmap, 2, pmapProcGetPort, mappingUDP))
	body = rpcAcceptedBody(t, reply, 9)
	if port := binary.BigEndian.Uint32(body[:4]); port != 0 {
		t.Errorf("portmap GETPORT(NFSv3/UDP) = %d, want 0 (not served)", port)
	}
	reply = tcpPortmapCall(t, addr, rpcCall(10, rpcProgramPortmap, 2, pmapProcGetPort, appendUint32(nil, rpcProgramMount, 3, rpcIPProtoTCP, 0)))
	if port := binary.BigEndian.Uint32(rpcAcceptedBody(t, reply, 10)[:4]); port != 2049 {
		t.Errorf("portmap GETPORT(MOUNTv3/TCP) = %d, want 2049", port)
	}
	reply = tcpPortmapCall(t, addr, rpcCall(11, rpcProgramPortmap, 2, pmapProcDump, nil))
	if body := rpcAcceptedBody(t, reply, 11); !bytes.Contains(body, appendUint32(nil, rpcProgramNFS, 4, rpcIPProtoTCP, 2049)) {
		t.Errorf("portmap DUMP does not advertise NFSv4 on 2049: %x", body)
	}

	rpcb := appendUint32(nil, rpcProgramNFS, 3)
	rpcb = appendString(rpcb, "tcp")
	rpcb = appendString(rpcb, "")
	rpcb = appendString(rpcb, "")
	reply = udpPortmapCall(t, addr, rpcCall(12, rpcProgramPortmap, 4, rpcbindProcGetVersAddr, rpcb))
	body = rpcAcceptedBody(t, reply, 12)
	n := binary.BigEndian.Uint32(body[:4])
	if got := string(body[4 : 4+n]); got != "127.0.0.1.8.1" {
		t.Errorf("rpcbind GETVERSADDR = %q, want 127.0.0.1.8.1 (IPv4 universal address for 2049)", got)
	}
}
