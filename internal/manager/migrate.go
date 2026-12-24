package manager

import (
	"os"
	"path/filepath"
	"strings"

	"appimagemanager/internal/appimage"
	"appimagemanager/internal/desktop"
	"appimagemanager/internal/registry"
	"appimagemanager/internal/xdg"
)

// Migrated describes one app EnsureLayout moved into the per-app layout.
type Migrated struct {
	App  *registry.App
	From string // previous AppImage path
	To   string // new AppImage path
}

// EnsureLayout brings registered apps in line with the per-app install
// layout: an AppImage sitting directly in the install root (imported by an
// older version) moves into ~/Apps/<Name>/, and launchers are repaired
// when their recorded locations are stale (e.g. desktop copies written to
// the wrong desktop directory by an older version). Files that are gone
// are left alone (orphans).
func EnsureLayout(installDir string, reg *registry.Registry) ([]Migrated, error) {
	var moved []Migrated
	for _, app := range reg.List() {
		if app.AppImage == "" || installDir == "" {
			continue
		}
		if _, err := os.Stat(app.AppImage); err != nil {
			continue // orphan; nothing to organize
		}

		// Repair stale launchers first, so a migration that follows
		// rewrites them once more with the final paths.
		repaired := repairLaunchers(app)

		canonical := filepath.Join(installDir, appimage.SanitizeDirName(app.Name))
		if app.Dir == canonical && filepath.Dir(app.AppImage) == canonical {
			if repaired {
				if err := reg.Upsert(app); err != nil {
					return moved, err
				}
			}
			continue // already in place
		}

		// Refuse to move into an unrelated non-empty directory.
		if st, err := os.Stat(canonical); err == nil && st.IsDir() && !isEmptyDir(canonical) {
			continue
		}
		if err := os.MkdirAll(canonical, 0o755); err != nil {
			return moved, err
		}
		dst := filepath.Join(canonical, filepath.Base(app.AppImage))
		if _, err := os.Stat(dst); err == nil {
			continue // name clash; leave the app alone
		}

		// Preserve the launcher details recorded at install time.
		prev := readEntry(app)

		from := app.AppImage
		if err := moveFile(from, dst, nil); err != nil {
			return moved, err
		}
		oldDir := app.Dir

		// Move the icon copy along when it lived next to the old file.
		if app.IconFile != "" && filepath.Dir(app.IconFile) == oldDir {
			newIcon := filepath.Join(canonical, filepath.Base(app.IconFile))
			if err := os.Rename(app.IconFile, newIcon); err == nil {
				app.IconFile = newIcon
			} else {
				app.IconFile = ""
			}
		} else if app.IconFile == "" && len(app.IconsInstalled) > 0 {
			// Root-adopted installs had no side copy; make one now from the
			// best installed theme icon.
			src := largestIcon(app.IconsInstalled)
			app.IconFile = filepath.Join(canonical, "icon"+filepath.Ext(src))
			if err := appimage.CopyIcon(src, app.IconFile); err != nil {
				app.IconFile = ""
			}
		}

		app.Dir = canonical
		app.AppImage = dst

		// Rewrite launchers with the new Exec/Path.
		entries, err := desktop.WriteEntries(desktop.EntryParams{
			ID:             app.ID,
			Name:           app.Name,
			NameZhCN:       app.NameZhCN,
			Comment:        app.Comment,
			CommentZhCN:    app.CommentZhCN,
			ExecPath:       app.AppImage,
			IconPath:       launcherIcon(app),
			WorkDir:        app.Dir,
			Categories:     app.Categories,
			StartupWMClass: prev.StartupWMClass,
		}, desktopShortcutFor(app))
		if err == nil {
			app.DesktopFiles = entries
		}

		if err := reg.Upsert(app); err != nil {
			return moved, err
		}
		// Tidy the emptied directory (never the install root).
		if oldDir != installDir {
			removeDirIfEmpty(oldDir)
		}
		moved = append(moved, Migrated{App: app, From: from, To: dst})
	}
	if len(moved) > 0 {
		desktop.RefreshCaches()
	}
	return moved, nil
}

// repairLaunchers rewrites the app's launchers when the recorded files do
// not match the expected menu + desktop locations, and deletes launchers
// left at stale paths. Reports whether anything changed.
func repairLaunchers(app *registry.App) bool {
	shortcut := desktopShortcutFor(app)
	want := []string{filepath.Join(xdg.AppsMenuDir(), app.ID+".desktop")}
	if shortcut {
		want = append(want, filepath.Join(xdg.DesktopDir(), app.ID+".desktop"))
	}
	prev := readEntry(app)
	if samePaths(app.DesktopFiles, want) && prev.Icon == expectedIcon(app) {
		return false // healthy, nothing to do
	}
	entries, err := desktop.WriteEntries(desktop.EntryParams{
		ID:             app.ID,
		Name:           app.Name,
		NameZhCN:       app.NameZhCN,
		Comment:        app.Comment,
		CommentZhCN:    app.CommentZhCN,
		ExecPath:       app.AppImage,
		IconPath:       launcherIcon(app),
		WorkDir:        app.Dir,
		Categories:     app.Categories,
		StartupWMClass: prev.StartupWMClass,
	}, shortcut)
	if err != nil {
		return false
	}
	for _, old := range app.DesktopFiles {
		if !containsPath(entries, old) {
			_ = os.Remove(old)
		}
	}
	app.DesktopFiles = entries
	return true
}

func containsPath(paths []string, p string) bool {
	for _, x := range paths {
		if x == p {
			return true
		}
	}
	return false
}

func samePaths(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	set := make(map[string]bool, len(a))
	for _, p := range a {
		set[p] = true
	}
	for _, p := range b {
		if !set[p] {
			return false
		}
	}
	return true
}

// readEntry reads the app's menu entry, for details the registry does not
// store (StartupWMClass).
func readEntry(app *registry.App) *appimage.Entry {
	for _, p := range app.DesktopFiles {
		if e, err := appimage.ParseEntryFile(p); err == nil {
			return e
		}
	}
	return &appimage.Entry{}
}

// launcherIcon returns the absolute icon path for .desktop Icon= values:
// the side copy next to the AppImage when present, otherwise the best
// installed hicolor icon (root-adopted installs), or "" if no icon was
// extracted.
func launcherIcon(app *registry.App) string {
	if app.IconFile != "" {
		return app.IconFile
	}
	if len(app.IconsInstalled) == 0 {
		return ""
	}
	return largestIcon(app.IconsInstalled)
}

// expectedIcon is the Icon= value Render produces for the app.
func expectedIcon(app *registry.App) string {
	if p := launcherIcon(app); p != "" {
		return p
	}
	return app.ID
}

// largestIcon picks the best icon path: SVG if available, otherwise the
// biggest pixel size in its dir name (hicolor/<size>x<size>/apps/...).
func largestIcon(paths []string) string {
	if len(paths) == 0 {
		return ""
	}
	best := paths[0]
	if strings.EqualFold(filepath.Ext(best), ".svg") {
		return best
	}
	bestSize := dirSize(best)
	for _, p := range paths[1:] {
		if strings.EqualFold(filepath.Ext(p), ".svg") {
			return p
		}
		if size := dirSize(p); size > bestSize {
			best, bestSize = p, size
		}
	}
	return best
}

func dirSize(path string) int {
	n := 0
	for _, r := range filepath.Base(filepath.Dir(path)) {
		if r < '0' || r > '9' {
			return n
		}
		n = n*10 + int(r-'0')
	}
	return n
}

// desktopShortcutFor reports whether the app had a desktop copy, so a
// migration or repair keeps the user's original choice. Any recorded
// launcher outside the menu directory counts — whatever directory the
// desktop copy was written to at the time.
func desktopShortcutFor(app *registry.App) bool {
	menu := xdg.AppsMenuDir()
	for _, p := range app.DesktopFiles {
		if filepath.Dir(p) != menu {
			return true
		}
	}
	return false
}
