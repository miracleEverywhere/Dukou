// Package nfsserver exposes a shared folder to NFSv3 and NFSv4 clients.
//
// It deliberately keeps the same security boundary as the HTTP server: every
// file operation goes through os.Root, dot-prefixed entries follow the
// configured visibility policy, symbolic links are not exported, and all
// mutating operations are refused.
package nfsserver

import (
	"os"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/go-git/go-billy/v5"
)

// readOnlyFS implements billy.Filesystem on top of os.Root. It advertises
// only read and seek capabilities, so go-nfs refuses writes before they reach
// any filesystem method.
type readOnlyFS struct {
	root       *os.Root
	showHidden bool
}

func newReadOnlyFS(root *os.Root, showHidden bool) *readOnlyFS {
	return &readOnlyFS{root: root, showHidden: showHidden}
}

var (
	_ billy.Filesystem = (*readOnlyFS)(nil)
	_ billy.Capable    = (*readOnlyFS)(nil)
	_ billy.File       = (*readOnlyFile)(nil)
)

// cleanPath converts a billy path to an os.Root-relative slash path. NFS
// clients can send arbitrary names, so parent traversal, drive/ADS colons,
// backslashes and NUL are rejected before the confined root is consulted.
func (f *readOnlyFS) cleanPath(name string) (string, error) {
	if strings.ContainsAny(name, "\\:\x00") {
		return "", os.ErrInvalid
	}
	// billy paths are rooted at "/", but tolerate relative names as well.
	name = strings.TrimPrefix(name, "/")
	if name == "" {
		return ".", nil
	}
	parts := strings.Split(name, "/")
	clean := make([]string, 0, len(parts))
	for _, part := range parts {
		switch part {
		case "", ".":
			continue
		case "..":
			return "", os.ErrInvalid
		}
		if !f.showHidden && strings.HasPrefix(part, ".") {
			// Report hidden entries exactly as missing so an NFS lookup cannot
			// distinguish them from files that do not exist.
			return "", os.ErrNotExist
		}
		clean = append(clean, part)
	}
	if len(clean) == 0 {
		return ".", nil
	}
	return strings.Join(clean, "/"), nil
}

func (f *readOnlyFS) readablePath(name string) (string, os.FileInfo, error) {
	rel, err := f.cleanPath(name)
	if err != nil {
		return "", nil, err
	}
	info, err := f.root.Lstat(rel)
	if err != nil {
		return "", nil, err
	}
	// Symlinks are not exported, even when they point back inside the share.
	// This keeps NFS metadata, directory entries and handles consistent.
	if info.Mode()&os.ModeSymlink != 0 {
		return "", nil, os.ErrNotExist
	}
	return rel, info, nil
}

// Capabilities intentionally omits every write-related flag.
func (f *readOnlyFS) Capabilities() billy.Capability {
	return billy.ReadCapability | billy.SeekCapability
}

func (f *readOnlyFS) Create(string) (billy.File, error) {
	return nil, billy.ErrReadOnly
}

func (f *readOnlyFS) Open(filename string) (billy.File, error) {
	return f.OpenFile(filename, os.O_RDONLY, 0)
}

func (f *readOnlyFS) OpenFile(filename string, flag int, _ os.FileMode) (billy.File, error) {
	const writeFlags = os.O_WRONLY | os.O_RDWR | os.O_CREATE | os.O_TRUNC | os.O_APPEND
	if flag&writeFlags != 0 {
		return nil, billy.ErrReadOnly
	}
	rel, _, err := f.readablePath(filename)
	if err != nil {
		return nil, err
	}
	file, err := f.root.Open(rel)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	if !info.Mode().IsRegular() {
		_ = file.Close()
		return nil, os.ErrInvalid
	}
	return &readOnlyFile{File: file, name: filename}, nil
}

func (f *readOnlyFS) Stat(filename string) (os.FileInfo, error) {
	_, info, err := f.readablePath(filename)
	if err != nil {
		return nil, err
	}
	return info, nil
}

func (f *readOnlyFS) Lstat(filename string) (os.FileInfo, error) {
	return f.Stat(filename)
}

func (f *readOnlyFS) ReadDir(dirname string) ([]os.FileInfo, error) {
	rel, _, err := f.readablePath(dirname)
	if err != nil {
		return nil, err
	}
	dir, err := f.root.Open(rel)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	entries, err := dir.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	out := make([]os.FileInfo, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if !f.showHidden && strings.HasPrefix(name, ".") {
			continue
		}
		child := name
		if rel != "." {
			child = rel + "/" + name
		}
		info, err := f.root.Lstat(child)
		if err != nil {
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 || (!info.IsDir() && !info.Mode().IsRegular()) {
			continue
		}
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
	return out, nil
}

func (f *readOnlyFS) Readlink(string) (string, error) { return "", os.ErrNotExist }

func (f *readOnlyFS) TempFile(string, string) (billy.File, error) {
	return nil, billy.ErrReadOnly
}
func (f *readOnlyFS) Rename(string, string) error                { return billy.ErrReadOnly }
func (f *readOnlyFS) Remove(string) error                        { return billy.ErrReadOnly }
func (f *readOnlyFS) MkdirAll(string, os.FileMode) error         { return billy.ErrReadOnly }
func (f *readOnlyFS) Symlink(string, string) error               { return billy.ErrReadOnly }
func (f *readOnlyFS) Chmod(string, os.FileMode) error            { return billy.ErrReadOnly }
func (f *readOnlyFS) Lchown(string, int, int) error              { return billy.ErrReadOnly }
func (f *readOnlyFS) Chown(string, int, int) error               { return billy.ErrReadOnly }
func (f *readOnlyFS) Chtimes(string, time.Time, time.Time) error { return billy.ErrReadOnly }

// Chroot exists for interface compatibility. NFS exports one fixed root; a
// request for any other virtual root is refused rather than opening a second
// unconfined view.
func (f *readOnlyFS) Chroot(p string) (billy.Filesystem, error) {
	clean, err := f.cleanPath(p)
	if err == nil && clean == "." {
		return f, nil
	}
	return nil, billy.ErrNotSupported
}

func (f *readOnlyFS) Root() string { return "/" }

// Join uses slash paths consistently on every platform. The NFS protocol uses
// names such as "Movies/Arrival.mp4", never Windows backslash paths.
func (f *readOnlyFS) Join(elem ...string) string {
	joined := path.Join(elem...)
	if joined == "" || joined == "." {
		return "/"
	}
	if !strings.HasPrefix(joined, "/") {
		joined = "/" + joined
	}
	return joined
}

// readOnlyFile delegates reads and seeks to *os.File, while explicitly
// refusing writes and truncation even if a caller bypasses the capability
// checks in go-nfs.
type readOnlyFile struct {
	*os.File
	name string
}

func (f *readOnlyFile) Name() string { return f.name }
func (f *readOnlyFile) Write([]byte) (int, error) {
	return 0, billy.ErrReadOnly
}
func (f *readOnlyFile) Truncate(int64) error { return billy.ErrReadOnly }
func (f *readOnlyFile) Lock() error          { return nil }
func (f *readOnlyFile) Unlock() error        { return nil }
