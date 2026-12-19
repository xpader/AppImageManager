package desktop

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"appimagemanager/internal/appimage"
	"appimagemanager/internal/xdg"
)

// themeDirs are the hicolor size directories the minimal index.theme lists.
var themeDirs = []string{
	"16x16/apps", "24x24/apps", "32x32/apps", "48x48/apps",
	"64x64/apps", "128x128/apps", "256x256/apps", "512x512/apps",
	"scalable/apps",
}

// InstallIcons copies the given icons into the user's hicolor theme under
// <id>.png / <id>.svg so Icon=<id> resolves. Returns the written paths.
//
// The user's hicolor directory must NOT get its own index.theme: GTK looks
// up the theme by name across all base directories and merges them, so a
// user-local copy would shadow the system-wide one (and every directory it
// declares beyond ours) — that breaks all status and action icons.
func InstallIcons(id string, icons []appimage.IconInfo, main *appimage.IconInfo) ([]string, error) {
	theme := filepath.Join(xdg.IconsDir(), "hicolor")
	if err := ensureThemeDirs(theme); err != nil {
		return nil, err
	}

	var written []string
	seen := map[string]bool{} // one icon per size directory
	add := func(sizeDir, src string) error {
		if seen[sizeDir] {
			return nil
		}
		dst := filepath.Join(theme, sizeDir, "apps", id+filepath.Ext(src))
		if err := appimage.CopyIcon(src, dst); err != nil {
			return err
		}
		seen[sizeDir] = true
		written = append(written, dst)
		return nil
	}

	// The main icon first, so it wins the size slot it fits into. Sizes
	// above 256 also land in the 256 slot, which every hicolor theme
	// declares, so the icon resolves even when the larger directory is
	// not declared by the system theme.
	place := func(ic appimage.IconInfo) error {
		if ic.IsVector {
			return add("scalable", ic.Path)
		}
		if ic.Size <= 0 {
			return nil
		}
		if ic.Size > 256 {
			if err := add(sizeDirName(256), ic.Path); err != nil {
				return err
			}
		}
		return add(sizeDirName(ic.Size), ic.Path)
	}
	if main != nil {
		if err := place(*main); err != nil {
			return written, err
		}
	}
	for _, ic := range icons {
		if err := place(ic); err != nil {
			return written, err
		}
	}
	return written, nil
}

// RemoveIcons deletes the hicolor icons installed for id. Missing files are
// not an error.
func RemoveIcons(id string) ([]string, error) {
	theme := filepath.Join(xdg.IconsDir(), "hicolor")
	var removed []string
	matches, _ := filepath.Glob(filepath.Join(theme, "*", "apps", id+".*"))
	for _, m := range matches {
		if err := os.Remove(m); err != nil && !os.IsNotExist(err) {
			return removed, err
		}
		removed = append(removed, m)
	}
	return removed, nil
}

// ensureThemeDirs creates the hicolor size directories the installer
// copies icons into. It deliberately does not write an index.theme: the
// user directory merges with the system-wide hicolor theme.
func ensureThemeDirs(theme string) error {
	for _, d := range themeDirs {
		if err := os.MkdirAll(filepath.Join(theme, d), 0o755); err != nil {
			return err
		}
	}
	return nil
}

// sizeDirName maps a pixel size to the closest hicolor size directory.
func sizeDirName(size int) string {
	if size <= 0 {
		return "64x64"
	}
	std := []int{16, 24, 32, 48, 64, 128, 256, 512}
	best := std[len(std)-1]
	for _, s := range std {
		if size <= s {
			best = s
			break
		}
	}
	return fmt.Sprintf("%dx%d", best, best)
}

// RefreshCaches rebuilds the desktop file database and icon cache. The
// icon cache only exists for themes that declare an index.theme; without
// one GTK scans the directory directly, and running the tool would fail
// harmlessly. Failures are non-fatal either way.
func RefreshCaches() {
	if p, err := exec.LookPath("update-desktop-database"); err == nil {
		_ = exec.Command(p, xdg.AppsMenuDir()).Run()
	}
	theme := filepath.Join(xdg.IconsDir(), "hicolor")
	if _, err := os.Stat(filepath.Join(theme, "index.theme")); err != nil {
		return // user-local theme has no own index.theme; nothing to cache
	}
	if p, err := exec.LookPath("gtk-update-icon-cache"); err == nil {
		_ = exec.Command(p, "-f", "-t", theme).Run()
	}
}
