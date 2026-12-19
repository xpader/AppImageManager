package manager

import (
	"os"
	"path/filepath"
	"strings"

	"appimagemanager/internal/registry"
)

// ScanItem is an AppImage file found in the install directory that the
// registry does not know yet.
type ScanItem struct {
	Path string
	Size int64
}

// ScanNew walks the install directory (top level plus one subdirectory
// level, matching the install layout) and returns AppImage files that are
// not registered yet.
func ScanNew(installDir string, reg *registry.Registry) []ScanItem {
	var out []ScanItem
	if installDir == "" {
		return out
	}
	visit := func(path string) {
		if !strings.HasSuffix(strings.ToLower(path), ".appimage") {
			return
		}
		if reg.ByPath(path) != nil {
			return
		}
		st, err := os.Stat(path)
		if err != nil || st.IsDir() {
			return
		}
		out = append(out, ScanItem{Path: path, Size: st.Size()})
	}

	entries, err := os.ReadDir(installDir)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if e.IsDir() {
			sub := filepath.Join(installDir, e.Name())
			subEntries, err := os.ReadDir(sub)
			if err != nil {
				continue
			}
			for _, se := range subEntries {
				if !se.IsDir() {
					visit(filepath.Join(sub, se.Name()))
				}
			}
			continue
		}
		visit(filepath.Join(installDir, e.Name()))
	}
	return out
}

// Orphans returns registered apps whose AppImage file has disappeared.
func Orphans(reg *registry.Registry) []*registry.App {
	var out []*registry.App
	for _, app := range reg.List() {
		if app.AppImage == "" {
			out = append(out, app)
			continue
		}
		if _, err := os.Stat(app.AppImage); err != nil {
			out = append(out, app)
		}
	}
	return out
}
