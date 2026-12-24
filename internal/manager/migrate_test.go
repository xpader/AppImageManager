package manager

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"appimagemanager/internal/desktop"
	"appimagemanager/internal/registry"
)

func TestEnsureLayoutMigratesRootInstalls(t *testing.T) {
	e := newTestEnv(t)

	// Fabricate an old-version record: AppImage adopted at the install
	// root, launchers pointing there.
	atRoot := filepath.Join(e.cfg.InstallDir, "DemoApp-1.0.AppImage")
	os.MkdirAll(e.cfg.InstallDir, 0o755)
	os.WriteFile(atRoot, []byte("payload"), 0o644)

	// A theme icon as the old version would have installed.
	themeIcon := filepath.Join(e.root, "xdg", "data", "icons", "hicolor", "256x256", "apps", "demo-app.png")
	os.MkdirAll(filepath.Dir(themeIcon), 0o755)
	os.WriteFile(themeIcon, []byte("fakepng"), 0o644)

	app := &registry.App{
		ID: "demo-app", Name: "Demo App",
		AppImage: atRoot, Dir: e.cfg.InstallDir,
		Version: "1.0", InstalledAt: time.Now(),
		IconsInstalled: []string{themeIcon},
	}
	entries, err := desktop.WriteEntries(desktop.EntryParams{
		ID: app.ID, Name: app.Name,
		ExecPath: atRoot, WorkDir: e.cfg.InstallDir,
		Categories: []string{"Utility"},
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	app.DesktopFiles = entries
	if err := e.reg.Upsert(app); err != nil {
		t.Fatal(err)
	}
	oldExec := app.AppImage

	// Migration moves it into the canonical subdir and rewrites launchers.
	moved, err := EnsureLayout(e.cfg.InstallDir, e.reg)
	if err != nil {
		t.Fatal(err)
	}
	if len(moved) != 1 || moved[0].App.ID != app.ID {
		t.Fatalf("moved = %+v", moved)
	}
	wantDir := filepath.Join(e.cfg.InstallDir, "Demo App")
	if app.Dir != wantDir || app.AppImage != filepath.Join(wantDir, "DemoApp-1.0.AppImage") {
		t.Errorf("app dir = %q path = %q", app.Dir, app.AppImage)
	}
	if _, err := os.Stat(app.AppImage); err != nil {
		t.Errorf("file not moved: %v", err)
	}
	if _, err := os.Stat(oldExec); !os.IsNotExist(err) {
		t.Error("old location should be empty of the file")
	}

	// Launcher Exec points at the new path.
	data, err := os.ReadFile(app.DesktopFiles[0])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), app.AppImage) {
		t.Errorf("launcher not rewritten:\n%s", data)
	}

	// Icon copy now lives in the app dir (made from the theme icon) and
	// the launcher points at it directly.
	if app.IconFile == "" || filepath.Dir(app.IconFile) != wantDir {
		t.Errorf("icon copy = %q", app.IconFile)
	}
	if !strings.Contains(string(data), "Icon="+app.IconFile+"\n") {
		t.Errorf("launcher icon is not the absolute path:\n%s", data)
	}

	// Idempotent: a second pass moves nothing.
	moved2, err := EnsureLayout(e.cfg.InstallDir, e.reg)
	if err != nil || len(moved2) != 0 {
		t.Errorf("second pass moved %+v", moved2)
	}
}

func TestEnsureLayoutRepairsDesktopShortcuts(t *testing.T) {
	e := newTestEnv(t)
	inst := e.installer()

	app, err := inst.Install(e.writeSource("DemoApp-1.0.AppImage"))
	if err != nil {
		t.Fatal(err)
	}

	// Simulate a localized system: the desktop is ~/桌面, configured in
	// user-dirs.dirs, while an older version wrote the shortcut to
	// ~/Desktop. Clear the env override so user-dirs.dirs decides.
	t.Setenv("XDG_DESKTOP_DIR", "")
	desktopDir := filepath.Join(e.root, "桌面")
	cfgDir := filepath.Join(e.root, "xdg", "config")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "user-dirs.dirs"),
		[]byte("XDG_DESKTOP_DIR=\"$HOME/桌面\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(desktopDir, 0o755); err != nil {
		t.Fatal(err)
	}
	stale := app.DesktopFiles[1] // the desktop copy at the old ~/Desktop
	if stale == desktopDir {
		t.Fatalf("setup: stale path should differ: %q", stale)
	}

	if _, err := EnsureLayout(e.cfg.InstallDir, e.reg); err != nil {
		t.Fatal(err)
	}

	right := filepath.Join(desktopDir, app.ID+".desktop")
	data, err := os.ReadFile(right)
	if err != nil {
		t.Fatalf("desktop shortcut not created at the localized dir: %v", err)
	}
	if !strings.Contains(string(data), app.AppImage) {
		t.Errorf("shortcut does not reference the app:\n%s", data)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Errorf("stale shortcut should be removed: %s", stale)
	}
	got := e.reg.ByID(app.ID)
	if got == nil || !containsPath(got.DesktopFiles, right) {
		t.Fatalf("record not updated: %+v", got)
	}
}

func TestEnsureLayoutUpgradesIconToAbsolutePath(t *testing.T) {
	e := newTestEnv(t)
	app, err := e.installer().Install(e.writeSource("DemoApp-1.0.AppImage"))
	if err != nil {
		t.Fatal(err)
	}
	if app.IconFile == "" {
		t.Fatal("expected a side-copy icon")
	}

	// Simulate launchers written by the old version: Icon=<id>.
	oldEntries, err := desktop.WriteEntries(desktop.EntryParams{
		ID: app.ID, Name: app.Name,
		ExecPath: app.AppImage, WorkDir: app.Dir,
		Categories: app.Categories,
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	app.DesktopFiles = oldEntries
	if err := e.reg.Upsert(app); err != nil {
		t.Fatal(err)
	}

	moved, err := EnsureLayout(e.cfg.InstallDir, e.reg)
	if err != nil || len(moved) != 0 {
		t.Fatalf("unexpected migration: moved=%+v err=%v", moved, err)
	}
	for _, p := range oldEntries {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), "Icon="+app.IconFile+"\n") {
			t.Errorf("%s was not upgraded to Icon=%s:\n%s", p, app.IconFile, data)
		}
	}
}
