package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"dukou/internal/fileserver"
)

func TestProtocolSettingsAndCLI(t *testing.T) {
	root := t.TempDir()
	st := storedSettings{Root: root, Port: 8080, NFS: true, DLNA: true}
	cfg := resolveInitial(cliOptions{}, st)
	if !cfg.NFS || !cfg.DLNA || !cfg.LAN {
		t.Errorf("persisted protocol switches should imply LAN: %+v", cfg)
	}

	opts, err := parseCLI([]string{"--dir", root, "--port", "4321", "--nfs", "--dlna"})
	if err != nil {
		t.Fatal(err)
	}
	if !opts.nfs || !opts.dlna || !opts.nfsSet || !opts.dlnaSet {
		t.Errorf("protocol flags not parsed: %+v", opts)
	}
	cfg = resolveInitial(opts, defaultSettings())
	if cfg.Port != 4321 || !cfg.LAN || !cfg.NFS || !cfg.DLNA {
		t.Errorf("CLI protocol config = %+v", cfg)
	}

	opts, err = parseCLI([]string{"--nfs=false", "--dlna"})
	if err != nil {
		t.Fatal(err)
	}
	cfg = resolveInitial(opts, st)
	if cfg.NFS || !cfg.DLNA || !cfg.LAN {
		t.Errorf("explicit --nfs=false override = %+v", cfg)
	}
	usage := usageText()
	for _, want := range []string{"--nfs", "--dlna", "NFSv3", "DLNA"} {
		if !strings.Contains(usage, want) {
			t.Errorf("usage text missing %q", want)
		}
	}

	cfgPath := filepath.Join(t.TempDir(), "settings.json")
	if err := saveSettings(cfgPath, fileserver.Config{Root: root, Port: 4321, LAN: true, ShowHidden: true, NFS: true, DLNA: true}); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadSettings(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.NFS || !loaded.DLNA || !loaded.LAN || !loaded.ShowHidden || loaded.Port != 4321 || loaded.Root != root {
		t.Errorf("settings round trip lost protocol state: %+v", loaded)
	}
}

func TestUsableDefaultCWDRejectsDriveRootRegardlessOfLetterCase(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows drive roots only")
	}
	for _, root := range []string{`C:\`, `c:\`, `C:/`} {
		if usableDefaultCWD(root) {
			t.Errorf("usableDefaultCWD(%q) = true; a drive root must not become the default share", root)
		}
	}
	if usableDefaultCWD(os.Getenv("SystemRoot") + `\System32`) {
		t.Error("a Windows system folder must not become the default share")
	}
}
