// Package config loads and saves the user's AppImageManager settings.
package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"appimagemanager/internal/xdg"
)

// Config holds the user's preferences.
type Config struct {
	// InstallDir is where AppImages are stored, one subdirectory per app.
	InstallDir string `json:"install_dir"`
	// DesktopShortcut also creates a ~/Desktop launcher on install.
	DesktopShortcut bool `json:"desktop_shortcut"`
}

// Path returns the config file location.
func Path() string {
	return filepath.Join(xdg.ConfigHome(), "appimagemanager", "config.json")
}

// Default returns the default configuration.
func Default() *Config {
	return &Config{
		InstallDir:      filepath.Join(xdg.Home(), "Apps"),
		DesktopShortcut: true,
	}
}

// Load reads the config file, returning defaults when it does not exist.
func Load() (*Config, error) {
	c := Default()
	data, err := os.ReadFile(Path())
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, c); err != nil {
		return nil, err
	}
	if c.InstallDir == "" {
		c.InstallDir = Default().InstallDir
	}
	return c, nil
}

// Save writes the config atomically.
func (c *Config) Save() error {
	p := Path()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}
