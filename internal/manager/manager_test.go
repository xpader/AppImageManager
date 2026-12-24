package manager

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"appimagemanager/internal/appimage"
	"appimagemanager/internal/config"
	"appimagemanager/internal/registry"
)

// testEnv wires a fully isolated environment: XDG dirs, install dir,
// registry, and a fake extractor with a real icon file on disk.
type testEnv struct {
	t        *testing.T
	root     string
	cfg      *config.Config
	reg      *registry.Registry
	iconPath string
	entry    *appimage.Entry
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("HOME", tmp) // keep $HOME expansion inside the sandbox
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "xdg", "data"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "xdg", "config"))
	t.Setenv("XDG_DESKTOP_DIR", filepath.Join(tmp, "xdg", "Desktop"))

	reg, err := registry.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{
		InstallDir:      filepath.Join(tmp, "Apps"),
		DesktopShortcut: true,
	}
	e := &testEnv{t: t, root: tmp, cfg: cfg, reg: reg}

	// A fake extracted icon on disk.
	icon := filepath.Join(tmp, "extract", "icons", "app.svg")
	if err := os.MkdirAll(filepath.Dir(icon), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(icon, []byte("<svg xmlns=\"x\"/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.iconPath = icon
	e.entry = &appimage.Entry{
		Type: "Application", Name: "Demo App", NameZhCN: "演示应用",
		Comment: "A demo", Icon: "demoapp",
		Exec: "demo", Categories: []string{"Utility"},
	}
	return e
}

// fakeExtract pretends the source extracted into a squashfs-root with icons.
func (e *testEnv) fakeExtract(source string) (*appimage.Extracted, error) {
	return &appimage.Extracted{
		Root:  filepath.Join(e.root, "extract"),
		Entry: e.entry,
		Icons: []appimage.IconInfo{{Path: e.iconPath, IsVector: true}},
		Main:  &appimage.IconInfo{Path: e.iconPath, IsVector: true},
	}, nil
}

func (e *testEnv) writeSource(name string) string {
	p := filepath.Join(e.root, "downloads", name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("payload"), 0o644); err != nil {
		e.t.Fatal(err)
	}
	return p
}

func (e *testEnv) installer() *Installer {
	return &Installer{Config: e.cfg, Registry: e.reg, ExtractFn: e.fakeExtract}
}

func (e *testEnv) uninstaller() *Uninstaller {
	return &Uninstaller{Registry: e.reg, InstallDir: e.cfg.InstallDir, Running: func(string) []int { return nil }}
}

func TestInstallPipeline(t *testing.T) {
	e := newTestEnv(t)
	src := e.writeSource("Demo-1.2.3-x86_64.AppImage")
	inst := e.installer()

	// Prepare extracts metadata but touches nothing.
	pend, err := inst.Prepare(src)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(src); err != nil {
		t.Fatal("prepare must not move the source")
	}
	if pend.App.Name != "Demo App" || pend.App.Version != "1.2.3" {
		t.Fatalf("prepared app = %+v", pend.App)
	}
	if pend.App.Dir != filepath.Join(e.root, "Apps", "Demo App") {
		t.Errorf("target dir = %q", pend.App.Dir)
	}

	// Commit copies and installs; the original stays until the user
	// chooses to delete it.
	app, err := inst.Commit(pend, true)
	if err != nil {
		t.Fatal(err)
	}
	if !pend.SourceKept {
		t.Error("source outside the install dir should be kept")
	}
	if _, err := os.Stat(src); err != nil {
		t.Error("original file must stay after a copy-based install")
	}
	st, err := os.Stat(app.AppImage)
	if err != nil || st.Mode().Perm()&0o100 == 0 {
		t.Fatalf("installed app image: %v", err)
	}
	if filepath.Dir(app.AppImage) != filepath.Join(e.root, "Apps", "Demo App") {
		t.Errorf("dir = %q", app.Dir)
	}

	// Menu entry references the final path; desktop copy exists too.
	menu := filepath.Join(e.root, "xdg", "data", "applications", app.ID+".desktop")
	data, err := os.ReadFile(menu)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), app.AppImage) || !strings.Contains(string(data), "%U") {
		t.Errorf("Exec mismatch:\n%s", data)
	}
	if !strings.Contains(string(data), "Name[zh_CN]=演示应用") {
		t.Errorf("zh name missing:\n%s", data)
	}
	if app.IconFile == "" || !strings.Contains(string(data), "Icon="+app.IconFile+"\n") {
		t.Errorf("Icon should point at the absolute icon path %q:\n%s", app.IconFile, data)
	}
	desktopEntry := filepath.Join(e.root, "xdg", "Desktop", app.ID+".desktop")
	desktopData, err := os.ReadFile(desktopEntry)
	if err != nil {
		t.Errorf("desktop copy: %v", err)
	} else if !strings.Contains(string(desktopData), "Icon="+app.IconFile+"\n") {
		t.Errorf("desktop copy should use the absolute icon path:\n%s", desktopData)
	}

	// Theme icons + app dir icon copy.
	if _, err := os.Stat(filepath.Join(e.root, "xdg", "data", "icons", "hicolor", "scalable", "apps", app.ID+".svg")); err != nil {
		t.Errorf("theme icon: %v", err)
	}
	if _, err := os.Stat(app.IconFile); err != nil {
		t.Errorf("app dir icon: %v", err)
	}

	// Registry has exactly one record with recorded artifacts.
	if got := e.reg.ByID(app.ID); got == nil || len(got.DesktopFiles) != 2 || len(got.IconsInstalled) != 1 {
		t.Errorf("registry record: %+v", got)
	}
}

func TestInstallUpdateReplacesOldFile(t *testing.T) {
	e := newTestEnv(t)
	inst := e.installer()
	first, err := inst.Install(e.writeSource("DemoApp-1.0.0.AppImage"))
	if err != nil {
		t.Fatal(err)
	}
	oldPath := first.AppImage

	second, err := inst.Install(e.writeSource("DemoApp-2.0.0.AppImage"))
	if err != nil {
		t.Fatal(err)
	}
	if second.ID != first.ID || second.Dir != first.Dir {
		t.Errorf("update should keep id and dir: %q vs %q", second.ID, first.ID)
	}
	if _, err := os.Stat(oldPath); !os.IsNotExist(err) {
		t.Error("old managed appimage should be removed after update")
	}
	if _, err := os.Stat(second.AppImage); err != nil {
		t.Errorf("new appimage missing: %v", err)
	}
	if len(e.reg.List()) != 1 {
		t.Errorf("registry should hold one record, has %d", len(e.reg.List()))
	}
}

func TestInstallOrganizesInstallDirFiles(t *testing.T) {
	e := newTestEnv(t)
	inst := e.installer()

	// A file sitting at the install root moves into its per-app subdir.
	atRoot := filepath.Join(e.cfg.InstallDir, "Loose.AppImage")
	os.MkdirAll(e.cfg.InstallDir, 0o755)
	os.WriteFile(atRoot, []byte("payload"), 0o644)
	app, err := inst.Install(atRoot)
	if err != nil {
		t.Fatal(err)
	}
	wantDir := filepath.Join(e.cfg.InstallDir, "Demo App")
	if app.Dir != wantDir || filepath.Dir(app.AppImage) != wantDir {
		t.Errorf("dir = %q, want %q", app.Dir, wantDir)
	}
	if _, err := os.Stat(app.AppImage); err != nil {
		t.Errorf("moved file missing: %v", err)
	}

	// A file already in its canonical per-app dir is adopted in place.
	inPlace := filepath.Join(wantDir, "Same-2.0.AppImage")
	os.WriteFile(inPlace, []byte("payload"), 0o644)
	app2, err := inst.Install(inPlace)
	if err != nil {
		t.Fatal(err)
	}
	if app2.AppImage != inPlace {
		t.Errorf("canonical file should stay in place, got %q", app2.AppImage)
	}

	// A stray subdirectory is tidied up after its file moves out.
	stray := filepath.Join(e.cfg.InstallDir, "Stray")
	strayFile := filepath.Join(stray, "Stray.AppImage")
	os.MkdirAll(stray, 0o755)
	os.WriteFile(strayFile, []byte("payload"), 0o644)
	app3, err := inst.Install(strayFile)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(app3.AppImage) != wantDir {
		t.Errorf("stray file should move to %q, got %q", wantDir, app3.AppImage)
	}
	if _, err := os.Stat(stray); !os.IsNotExist(err) {
		t.Error("emptied stray dir should be removed")
	}
}

func TestInstallRefusesForeignDir(t *testing.T) {
	e := newTestEnv(t)
	clash := filepath.Join(e.cfg.InstallDir, "Demo App")
	os.MkdirAll(clash, 0o755)
	os.WriteFile(filepath.Join(clash, "keep.txt"), []byte("mine"), 0o644)

	if _, err := e.installer().Install(e.writeSource("DemoApp-1.0.AppImage")); err == nil {
		t.Fatal("install into foreign non-empty dir should fail")
	} else if !strings.Contains(err.Error(), "already exists") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestUninstallRemovesEverything(t *testing.T) {
	e := newTestEnv(t)
	app, err := e.installer().Install(e.writeSource("DemoApp-1.0.AppImage"))
	if err != nil {
		t.Fatal(err)
	}
	app.DataDirs = []string{filepath.Join(e.root, "xdg", "config", "DemoApp")}
	os.MkdirAll(app.DataDirs[0], 0o755)

	u := &Uninstaller{Registry: e.reg, InstallDir: e.cfg.InstallDir, Running: func(string) []int { return nil }}
	removed, err := u.Uninstall(app, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 {
		t.Errorf("removed data dirs = %v", removed)
	}
	for _, p := range []string{app.AppImage, app.Dir, app.DesktopFiles[0], app.DesktopFiles[1], app.IconFile, app.IconsInstalled[0], app.DataDirs[0]} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("should be gone: %s", p)
		}
	}
	if len(e.reg.List()) != 0 {
		t.Error("registry should be empty")
	}
}

func TestUninstallRefusesRunning(t *testing.T) {
	e := newTestEnv(t)
	app, err := e.installer().Install(e.writeSource("DemoApp-1.0.AppImage"))
	if err != nil {
		t.Fatal(err)
	}
	u := &Uninstaller{Registry: e.reg, Running: func(string) []int { return []int{4321} }}
	if _, err := u.Uninstall(app, false); err == nil || !strings.Contains(err.Error(), "running") {
		t.Errorf("want ErrRunning, got %v", err)
	}
	if _, err := os.Stat(app.AppImage); err != nil {
		t.Error("nothing should be deleted when running")
	}
}

func TestScanNewAndOrphans(t *testing.T) {
	e := newTestEnv(t)
	a, err := e.installer().Install(e.writeSource("App1-1.0.AppImage"))
	if err != nil {
		t.Fatal(err)
	}
	// an unregistered one inside a subdir of the install dir
	unregistered := filepath.Join(e.cfg.InstallDir, "App2", "App2-2.0.AppImage")
	os.MkdirAll(filepath.Dir(unregistered), 0o755)
	os.WriteFile(unregistered, []byte("x"), 0o644)

	items := ScanNew(e.cfg.InstallDir, e.reg)
	if len(items) != 1 || items[0].Path != unregistered {
		t.Fatalf("scan = %+v", items)
	}

	// Orphan: registered app whose file vanished.
	os.Remove(a.AppImage)
	orphans := Orphans(e.reg)
	if len(orphans) != 1 || orphans[0].ID != a.ID {
		t.Fatalf("orphans = %+v", orphans)
	}
}
