package xdg

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDesktopDirFromUserDirs(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmp)
	t.Setenv("XDG_DESKTOP_DIR", "") // let the config file decide

	cfg := filepath.Join(tmp, "user-dirs.dirs")
	os.WriteFile(cfg, []byte(`
# This file is written by xdg-user-dirs-update
XDG_DESKTOP_DIR="$HOME/桌面"
XDG_DOWNLOAD_DIR="$HOME/下载"
`), 0o644)

	if got := DesktopDir(); got != filepath.Join(Home(), "桌面") {
		t.Errorf("DesktopDir = %q, want localized desktop", got)
	}
}

func TestDesktopDirFallback(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmp)
	t.Setenv("XDG_DESKTOP_DIR", "")

	if got := DesktopDir(); got != filepath.Join(Home(), "Desktop") {
		t.Errorf("DesktopDir = %q, want ~/Desktop fallback", got)
	}
}

func TestDesktopDirEnvWins(t *testing.T) {
	t.Setenv("XDG_DESKTOP_DIR", "/somewhere/else")
	if got := DesktopDir(); got != "/somewhere/else" {
		t.Errorf("DesktopDir = %q", got)
	}
}
