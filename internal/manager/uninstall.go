package manager

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"appimagemanager/internal/desktop"
	"appimagemanager/internal/registry"
)

// ErrRunning means the app to uninstall is currently running.
var ErrRunning = errors.New("application is running")

// Uninstaller removes apps and everything installed with them.
type Uninstaller struct {
	Registry *registry.Registry
	// InstallDir is the configured install root; never removed wholesale,
	// even when an adopted AppImage lives directly in it.
	InstallDir string
	// Running checks whether the app is running; tests inject a fake.
	// nil uses the real RunningPIDs.
	Running func(string) []int
}

// RunningPIDs returns the pids of processes whose command line contains the
// given AppImage path (scanning /proc, no external tools).
func RunningPIDs(appImagePath string) []int {
	needle := []byte(appImagePath)
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	var pids []int
	for _, e := range entries {
		if !e.IsDir() || !isDigits(e.Name()) {
			continue
		}
		data, err := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
		if err != nil {
			continue
		}
		// cmdline is NUL-separated; compare each argument.
		for _, arg := range bytes.Split(data, []byte{0}) {
			if len(arg) > 0 && bytes.Equal(arg, needle) {
				pid := atoi(e.Name())
				if pid > 0 {
					pids = append(pids, pid)
				}
				break
			}
		}
	}
	return pids
}

// Uninstall removes the app's launchers, theme icons, optionally its data
// directories, the AppImage itself, and the registry record.
func (u *Uninstaller) Uninstall(app *registry.App, deleteData bool) (removedDataDirs []string, err error) {
	running := u.Running
	if running == nil {
		running = RunningPIDs
	}
	if pids := running(app.AppImage); len(pids) > 0 {
		return nil, fmt.Errorf("%w (pid %d)", ErrRunning, pids[0])
	}

	// Launchers: remove both the recorded files and the id-based defaults,
	// in case a previous manual install left same-named entries.
	if len(app.DesktopFiles) == 0 {
		_ = desktop.RemoveEntries(app.ID, true)
	} else {
		for _, p := range app.DesktopFiles {
			if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
				return nil, err
			}
		}
	}
	_ = desktop.RemoveEntries(app.ID, true)

	// Theme icons: recorded paths plus anything left under the id.
	if len(app.IconsInstalled) == 0 {
		_, _ = desktop.RemoveIcons(app.ID)
	} else {
		for _, p := range app.IconsInstalled {
			if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
				return nil, err
			}
		}
	}
	_, _ = desktop.RemoveIcons(app.ID)

	// The icon copy next to the AppImage (gone with the directory when
	// that was removed; explicit otherwise).
	if app.IconFile != "" {
		if err := os.Remove(app.IconFile); err != nil && !os.IsNotExist(err) {
			return removedDataDirs, err
		}
	}

	// Optional user data cleanup.
	if deleteData {
		for _, dir := range app.DataDirs {
			if err := os.RemoveAll(dir); err != nil {
				return removedDataDirs, err
			}
			removedDataDirs = append(removedDataDirs, dir)
		}
	}

	// The app directory: only when the AppImage lives there and the
	// directory is a real per-app directory (not the install root).
	if app.AppImage != "" && filepath.Dir(app.AppImage) == app.Dir && app.Dir != u.InstallDir {
		if err := os.RemoveAll(app.Dir); err != nil {
			return removedDataDirs, err
		}
	} else if app.AppImage != "" {
		if err := os.Remove(app.AppImage); err != nil && !os.IsNotExist(err) {
			return removedDataDirs, err
		}
	}

	_, err = u.Registry.Remove(app.ID)
	if err == nil {
		desktop.RefreshCaches()
	}
	return removedDataDirs, err
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func atoi(s string) int {
	n := 0
	for _, r := range s {
		n = n*10 + int(r-'0')
	}
	return n
}
