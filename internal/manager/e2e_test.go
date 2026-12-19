package manager

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestE2ERealAppImage runs the whole pipeline against a real AppImage.
// Opt-in, so CI stays hermetic:
//
//	AIM_E2E_APPIMAGE=~/Apps/LocalSend-1.19.0-linux-x86-64.AppImage \
//	  go test ./internal/manager/ -run E2E -v
func TestE2ERealAppImage(t *testing.T) {
	src := os.Getenv("AIM_E2E_APPIMAGE")
	if src == "" {
		t.Skip("set AIM_E2E_APPIMAGE to run the real pipeline")
	}
	if _, err := os.Stat(src); err != nil {
		t.Skipf("source AppImage missing: %v", err)
	}

	e := newTestEnv(t)

	// Copy, never move: the user's real file must stay untouched.
	copied := e.writeSource(filepath.Base(src))
	in, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, err := os.Create(copied)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		t.Fatal(err)
	}
	out.Close()

	// Install with the REAL extractor (ExtractFn left nil).
	inst := &Installer{Config: e.cfg, Registry: e.reg}
	app, err := inst.Install(copied)
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	t.Logf("installed: id=%s name=%q version=%q dir=%s icons=%d",
		app.ID, app.Name, app.Version, app.Dir, len(app.IconsInstalled))

	if app.Name == "" || app.ID == "" {
		t.Fatal("no name derived")
	}
	if _, err := os.Stat(app.AppImage); err != nil {
		t.Fatalf("appimage not installed: %v", err)
	}
	if _, err := os.Stat(copied); err != nil {
		t.Error("original file should stay after a copy-based install")
	}
	if len(app.IconsInstalled) == 0 {
		t.Error("real AppImage should yield at least one icon")
	}
	menu := filepath.Join(e.root, "xdg", "data", "applications", app.ID+".desktop")
	data, err := os.ReadFile(menu)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), app.AppImage) {
		t.Errorf("desktop entry does not reference installed path:\n%s", data)
	}

	// Uninstall and verify nothing remains.
	u := &Uninstaller{Registry: e.reg, InstallDir: e.cfg.InstallDir}
	if _, err := u.Uninstall(app, false); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	for _, p := range []string{app.AppImage, app.Dir, menu, app.IconFile} {
		if p == "" {
			continue
		}
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("leftover after uninstall: %s", p)
		}
	}
	if len(e.reg.List()) != 0 {
		t.Error("registry should be empty")
	}
}
