package nfsserver

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/go-git/go-billy/v5"
	nfs "github.com/willscott/go-nfs"
	nfshelper "github.com/willscott/go-nfs/helpers"
)

const (
	// DefaultPort is IANA's well-known NFS port and requires no portmapper
	// for NFSv4 clients.
	DefaultPort = 2049
)

// Options configures one read-only export. The ListenAddr and PortmapAddr
// fields are mainly useful for tests; normal callers leave them empty.
type Options struct {
	Root          string
	ShowHidden    bool
	ListenAddr    string
	PortmapAddr   string
	AdvertiseHost string
}

// Server is one running NFSv3/NFSv4 export, its confined filesystem and the
// optional rpcbind discovery responder.
type Server struct {
	srv *nfs.Server
	pm  *Portmapper

	root    *os.Root
	ln      net.Listener
	port    int
	addr    string
	warning []string

	done      chan struct{}
	closeOnce sync.Once
}

// fsHandler adapts the read-only billy filesystem to go-nfs's Handler. The
// caching helper wraps this value to supply opaque-to-path file handles.
type fsHandler struct {
	fs *readOnlyFS
}

func (h *fsHandler) Mount(_ context.Context, _ net.Conn, req nfs.MountRequest) (nfs.MountStatus, billy.Filesystem, []nfs.AuthFlavor) {
	// Export one rooted share. Mountd clients commonly send "/", and an empty
	// path is treated the same way; any named sub-export is deliberately
	// refused rather than silently exposing the whole share.
	p := string(req.Dirpath)
	if p != "" && p != "/" {
		return nfs.MountStatusErrNoEnt, nil, nil
	}
	return nfs.MountStatusOk, h.fs, []nfs.AuthFlavor{nfs.AuthFlavorNull, nfs.AuthFlavorUnix}
}

// Change returns nil: NFS is read-only regardless of the client's credentials.
func (h *fsHandler) Change(billy.Filesystem) billy.Change { return nil }

func (h *fsHandler) FSStat(_ context.Context, _ billy.Filesystem, s *nfs.FSStat) error {
	// Read-only clients care about TotalSize/Files for display. The library's
	// generous defaults are preferable to reporting Windows volume capacity as
	// writable space, which would make copying clients try to fill the share.
	if s != nil {
		s.FreeSize = 0
		s.AvailableSize = 0
		s.FreeFiles = 0
		s.AvailableFiles = 0
	}
	return nil
}

func (h *fsHandler) ToHandle(billy.Filesystem, []string) []byte { return nil }
func (h *fsHandler) FromHandle([]byte) (billy.Filesystem, []string, error) {
	return nil, nil, nfs.ErrServerClosed
}
func (h *fsHandler) InvalidateHandle(billy.Filesystem, []byte) error { return nil }
func (h *fsHandler) HandleLimit() int                                { return -1 }

// Start opens the folder, listens on NFS port 2049 by default, and begins
// serving NFSv3 and NFSv4. A failure to bind the optional portmapper on 111
// is reported as a warning, not a startup error: direct NFSv4 mounts remain
// fully usable.
func Start(opts Options) (*Server, error) {
	if strings.TrimSpace(opts.Root) == "" {
		return nil, errors.New("尚未选择共享文件夹")
	}
	root, err := os.OpenRoot(opts.Root)
	if err != nil {
		return nil, err
	}
	listenAddr := strings.TrimSpace(opts.ListenAddr)
	if listenAddr == "" {
		listenAddr = fmt.Sprintf("0.0.0.0:%d", DefaultPort)
	}
	ln, err := net.Listen("tcp4", listenAddr)
	if err != nil {
		_ = root.Close()
		return nil, err
	}
	port := ln.Addr().(*net.TCPAddr).Port

	fs := newReadOnlyFS(root, opts.ShowHidden)
	baseHandler := &fsHandler{fs: fs}
	handler := nfshelper.NewCachingHandler(baseHandler, 2048)
	srv := &nfs.Server{
		Handler:            handler,
		EnabledNFSVersions: []uint32{3, 4},
		ConcurrentHandlers: 8,
		Context:            context.Background(),
	}
	s := &Server{srv: srv, root: root, ln: ln, port: port, addr: ln.Addr().String(), done: make(chan struct{})}
	go func() {
		defer close(s.done)
		_ = srv.Serve(ln)
	}()

	pmAddr := strings.TrimSpace(opts.PortmapAddr)
	if pmAddr == "" {
		pmAddr = "0.0.0.0:111"
	}
	if !strings.EqualFold(pmAddr, "off") && !strings.EqualFold(pmAddr, "disabled") {
		host := strings.TrimSpace(opts.AdvertiseHost)
		if host == "" {
			if h, _, splitErr := net.SplitHostPort(listenAddr); splitErr == nil && h != "" && h != "0.0.0.0" && h != "::" {
				host = h
			} else {
				host = "127.0.0.1"
			}
		}
		pm, pmErr := StartPortmapper(pmAddr, port, host)
		if pmErr != nil {
			s.warning = append(s.warning, "111 端口映射未启动，NFSv3 自动发现不可用；可直接使用 NFSv4。 "+pmErr.Error())
		} else {
			s.pm = pm
		}
	}
	return s, nil
}

// Port returns the actual NFS TCP port (useful when Options.ListenAddr used 0).
func (s *Server) Port() int { return s.port }

// Addr returns the bound NFS listener address.
func (s *Server) Addr() string { return s.addr }

// Warnings returns non-fatal startup caveats such as a busy port 111.
func (s *Server) Warnings() []string {
	if len(s.warning) == 0 {
		return nil
	}
	return append([]string(nil), s.warning...)
}

// Close stops discovery and NFS, waits briefly for in-flight operations, and
// closes the confined root. It is idempotent.
func (s *Server) Close() error {
	s.closeOnce.Do(func() {
		if s.pm != nil {
			_ = s.pm.Close()
		}
		ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
		err := s.srv.Shutdown(ctx)
		cancel()
		if err != nil {
			_ = s.srv.Close()
		}
		<-s.done
		_ = s.root.Close()
	})
	return nil
}
