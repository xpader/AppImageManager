// Package xdg resolves XDG base directories with env overrides, used by
// config, registry and desktop integration code. Tests override $HOME and
// the XDG_* variables to keep the user's real files untouched.
package xdg

import (
	"os"
	"path/filepath"
	"strings"
)

// Home returns the user's home directory (honors $HOME on Unix).
func Home() string {
	h, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return h
}

func envOr(env, fallback string) string {
	if v := os.Getenv(env); v != "" {
		return v
	}
	return fallback
}

// ConfigHome is $XDG_CONFIG_HOME or ~/.config.
func ConfigHome() string {
	return envOr("XDG_CONFIG_HOME", filepath.Join(Home(), ".config"))
}

// DataHome is $XDG_DATA_HOME or ~/.local/share.
func DataHome() string {
	return envOr("XDG_DATA_HOME", filepath.Join(Home(), ".local", "share"))
}

// CacheHome is $XDG_CACHE_HOME or ~/.cache.
func CacheHome() string {
	return envOr("XDG_CACHE_HOME", filepath.Join(Home(), ".cache"))
}

// DesktopDir is $XDG_DESKTOP_DIR, the XDG_DESKTOP_DIR entry of
// ~/.config/user-dirs.dirs (where desktop environments record localized
// folder names, e.g. ~/桌面), or ~/Desktop.
func DesktopDir() string {
	if v := os.Getenv("XDG_DESKTOP_DIR"); v != "" {
		return v
	}
	if v := userDirsEntry("XDG_DESKTOP_DIR"); v != "" {
		return v
	}
	return filepath.Join(Home(), "Desktop")
}

// userDirsEntry reads one key from ~/.config/user-dirs.dirs, whose lines
// look like XDG_DESKTOP_DIR="$HOME/桌面".
func userDirsEntry(key string) string {
	data, err := os.ReadFile(filepath.Join(ConfigHome(), "user-dirs.dirs"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, key+"=") {
			continue
		}
		v := strings.Trim(strings.TrimSpace(line[len(key)+1:]), `"`)
		v = strings.ReplaceAll(v, "$HOME", Home())
		if v != "" && filepath.IsAbs(v) {
			return v
		}
	}
	return ""
}

// AppsMenuDir is the user's application menu entries directory.
func AppsMenuDir() string {
	return filepath.Join(DataHome(), "applications")
}

// IconsDir is the user's icon theme base directory.
func IconsDir() string {
	return filepath.Join(DataHome(), "icons")
}
