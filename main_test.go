package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"appimagemanager/internal/appimage"
	"appimagemanager/internal/config"

	"github.com/egoist/mygo/ui"
)

// testGUI wires an isolated model: temp XDG dirs, a fake extractor with a
// real icon file, and no first-run dialog.
func testGUI(t *testing.T) *appModel {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("HOME", tmp) // keep $HOME expansion inside the sandbox
	t.Setenv("LANG", "C") // deterministic display names
	t.Setenv("LC_ALL", "C")
	t.Setenv("LC_MESSAGES", "C")
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "xdg", "data"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "xdg", "config"))
	t.Setenv("XDG_DESKTOP_DIR", filepath.Join(tmp, "xdg", "Desktop"))

	m, err := newAppModel()
	if err != nil {
		t.Fatal(err)
	}
	m.cfg.InstallDir = filepath.Join(tmp, "Apps")
	m.firstRun.Set(false)

	icon := filepath.Join(tmp, "icon.svg")
	if err := os.WriteFile(icon, []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`), 0o644); err != nil {
		t.Fatal(err)
	}
	entry := &appimage.Entry{
		Type: "Application", Name: "Demo App", NameZhCN: "演示应用",
		Exec: "demo", Categories: []string{"Utility"},
	}
	m.inst.ExtractFn = func(string) (*appimage.Extracted, error) {
		return &appimage.Extracted{
			Root:  tmp,
			Entry: entry,
			Icons: []appimage.IconInfo{{Path: icon}},
			Main:  &appimage.IconInfo{Path: icon},
		}, nil
	}
	t.Cleanup(func() { m.busy.Set("") })
	return m
}

func (m *appModel) writeDrop(t *testing.T, name string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte("payload"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// settle pumps the tester until background installs finish and the view
// has re-rendered.
func settle(tt *ui.Tester, m *appModel) {
	// First let the worker goroutine start and post its busy status.
	for i := 0; i < 100 && m.busy.Peek() == ""; i++ {
		runtime.Gosched()
		tt.Frame()
	}
	// Then pump until the final post clears it.
	for i := 0; i < 5000 && m.busy.Peek() != ""; i++ {
		runtime.Gosched()
		tt.Frame()
	}
	tt.Frame()
}

func TestViewEmpty(t *testing.T) {
	m := testGUI(t)
	tt := ui.NewTester(m.view, 680, 520)
	if !tt.HasText("还没有已安装的应用") {
		t.Errorf("texts: %v", tt.Texts())
	}
	if !tt.HasText("安装 AppImage") {
		t.Errorf("drop zone text missing, texts: %v", tt.Texts())
	}
	if !tt.HasText("AppImageManager") || !tt.HasText("v"+appVersion()) {
		t.Errorf("version footer missing, texts: %v", tt.Texts())
	}
	for _, unwanted := range []string{"个已托管", "安装目录："} {
		if tt.HasText(unwanted) {
			t.Errorf("status bar should not show %q, texts: %v", unwanted, tt.Texts())
		}
	}
}

func TestInstallThroughDropFlow(t *testing.T) {
	m := testGUI(t)
	tt := ui.NewTester(m.view, 680, 520)

	// The drop handler is what installFiles drives; call it the way
	// OnFileDrop would.
	src := m.writeDrop(t, "Demo-1.2.3-x86_64.AppImage")
	m.installFiles([]string{src})
	settle(tt, m)

	// Nothing installed yet: the confirm dialog shows the basics.
	if len(m.apps.Peek()) != 0 {
		t.Fatal("install must wait for confirmation")
	}
	if _, err := os.Stat(src); err != nil {
		t.Fatal("source must stay until confirmed")
	}
	for _, want := range []string{"Demo App", "安装到", "同时创建桌面快捷方式"} {
		if !tt.HasText(want) {
			t.Errorf("dialog missing %q, texts: %v", want, tt.Texts())
		}
	}

	// Confirm: the app installs and keeps the original; the delete
	// question appears.
	if err := tt.Click("确认安装"); err != nil {
		t.Fatal(err)
	}
	settle(tt, m)
	if !tt.HasText("安装完成") {
		t.Fatalf("delete question missing, texts: %v", tt.Texts())
	}
	if _, err := os.Stat(src); err != nil {
		t.Fatal("original must stay before answering")
	}

	// Keep: the original stays and the row shows.
	if err := tt.Click("好的"); err != nil {
		t.Fatal(err)
	}
	settle(tt, m)
	if m.busy.Peek() != "" {
		t.Errorf("busy should clear after install, is %q", m.busy.Peek())
	}
	if len(m.apps.Peek()) != 1 {
		t.Fatalf("apps = %d, want 1", len(m.apps.Peek()))
	}
	if _, err := os.Stat(src); err != nil {
		t.Error("original should survive the keep answer")
	}
	rec := m.apps.Peek()[0].rec
	if rec.ID != "demo-app" || rec.Version != "1.2.3" {
		t.Errorf("rec = %s %s", rec.ID, rec.Version)
	}
	if !tt.HasExactText("Demo App  1.2.3") {
		t.Errorf("row not shown, texts: %v", tt.Texts())
	}

	// Search filters rows.
	if err := tt.Click("搜索"); err != nil {
		t.Fatal(err)
	}
	tt.Type("zzz")
	settle(tt, m)
	if tt.HasExactText("Demo App  1.2.3") {
		t.Error("row should be filtered out")
	}
	// Escape clears the search field.
	tt.Key(0, ui.KeyEscape)
	settle(tt, m)
	if !tt.HasExactText("Demo App  1.2.3") {
		t.Errorf("row should return after clearing, texts: %v", tt.Texts())
	}
}

func TestDropInstallThenDeleteOriginal(t *testing.T) {
	m := testGUI(t)
	tt := ui.NewTester(m.view, 680, 520)

	src := m.writeDrop(t, "Demo-1.0.0.AppImage")
	m.installFiles([]string{src})
	settle(tt, m)
	if err := tt.Click("确认安装"); err != nil {
		t.Fatal(err)
	}
	settle(tt, m)

	// Choose "delete the original": the source goes away, the installed
	// copy stays.
	if err := tt.Click("删除原文件"); err != nil {
		t.Fatal(err)
	}
	settle(tt, m)

	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Error("original should be deleted")
	}
	if len(m.apps.Peek()) != 1 {
		t.Fatalf("installed app should remain, apps: %d", len(m.apps.Peek()))
	}
	if _, err := os.Stat(m.apps.Peek()[0].rec.AppImage); err != nil {
		t.Error("installed copy should stay")
	}
}

func TestDropCancelInstallsNothing(t *testing.T) {
	m := testGUI(t)
	tt := ui.NewTester(m.view, 680, 520)

	src := m.writeDrop(t, "Demo-1.0.0.AppImage")
	m.installFiles([]string{src})
	settle(tt, m)

	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	settle(tt, m)

	if len(m.apps.Peek()) != 0 {
		t.Errorf("canceled install should not add rows, apps: %d", len(m.apps.Peek()))
	}
	if _, err := os.Stat(src); err != nil {
		t.Error("source must stay after cancel")
	}
	if len(m.reg.List()) != 0 {
		t.Error("registry should stay empty")
	}
	if _, err := os.Stat(filepath.Join(m.cfg.InstallDir, "Demo App")); !os.IsNotExist(err) {
		t.Error("no target dir should be created")
	}
}

func TestDeleteDialogFlow(t *testing.T) {
	m := testGUI(t)
	tt := ui.NewTester(m.view, 680, 520)

	src := m.writeDrop(t, "Demo-1.0.0.AppImage")
	m.installFiles([]string{src})
	settle(tt, m)
	if err := tt.Click("确认安装"); err != nil {
		t.Fatal(err)
	}
	settle(tt, m)
	// Answer the delete question with "keep" first.
	if err := tt.Click("好的"); err != nil {
		t.Fatal(err)
	}
	settle(tt, m)

	rec := m.apps.Peek()[0].rec
	appImage, dir, menu := rec.AppImage, rec.Dir, rec.DesktopFiles[0]

	// Open the uninstall dialog from the row button.
	if err := tt.Click("卸载"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("卸载 Demo App？") {
		t.Errorf("dialog missing, texts: %v", tt.Texts())
	}
	if err := tt.Click("确认卸载"); err != nil {
		t.Fatal(err)
	}
	settle(tt, m)

	if _, err := os.Stat(appImage); !os.IsNotExist(err) {
		t.Error("appimage should be gone")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Error("app dir should be gone")
	}
	if _, err := os.Stat(menu); !os.IsNotExist(err) {
		t.Error("menu entry should be gone")
	}
	if _, err := os.Stat(src); err != nil {
		t.Error("kept original should survive the uninstall")
	}
	if len(m.reg.List()) != 0 {
		t.Error("registry should be empty")
	}
	if !tt.HasText("还没有已安装的应用") {
		t.Errorf("empty state should return, texts: %v", tt.Texts())
	}
}

func TestSettingsDialogSaves(t *testing.T) {
	m := testGUI(t)
	tt := ui.NewTester(m.view, 680, 520)

	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("安装目录") {
		t.Errorf("settings dialog missing, texts: %v", tt.Texts())
	}
	m.saveSettings("/tmp/new-apps", false)
	if m.cfg.InstallDir != "/tmp/new-apps" {
		t.Errorf("cfg not saved: %s", m.cfg.InstallDir)
	}
	if m.cfg.DesktopShortcut {
		t.Error("desktop shortcut should be off")
	}
	// Persisted to disk.
	saved, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if saved.InstallDir != "/tmp/new-apps" {
		t.Errorf("config on disk: %+v", saved)
	}
}

func TestStartupShowsInstalledApps(t *testing.T) {
	m := testGUI(t)
	tt := ui.NewTester(m.view, 680, 520)

	// Install an app in this session.
	src := m.writeDrop(t, "Demo-1.0.0.AppImage")
	m.installFiles([]string{src})
	settle(tt, m)
	if err := tt.Click("确认安装"); err != nil {
		t.Fatal(err)
	}
	settle(tt, m)
	if err := tt.Click("好的"); err != nil {
		t.Fatal(err)
	}
	settle(tt, m)

	// "Restart": a fresh model reads the same registry; the list must
	// show the installed app without any new install or migration.
	m2, err := newAppModel()
	if err != nil {
		t.Fatal(err)
	}
	m2.cfg.InstallDir = m.cfg.InstallDir
	tt2 := ui.NewTester(m2.view, 680, 520)
	settle(tt2, m2)
	if len(m2.apps.Peek()) != 1 {
		t.Fatalf("registry should render at startup, apps: %d", len(m2.apps.Peek()))
	}
	if !tt2.HasExactText("Demo App  1.0.0") {
		t.Errorf("row missing after restart, texts: %v", tt2.Texts())
	}
}

func TestScanShowsForeignWithoutProcessing(t *testing.T) {
	m := testGUI(t)
	tt := ui.NewTester(m.view, 680, 520)

	// A foreign AppImage inside the install directory.
	foreign := filepath.Join(m.cfg.InstallDir, "Foreign", "Foreign-1.0.AppImage")
	if err := os.MkdirAll(filepath.Dir(foreign), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(foreign, []byte("payload"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Scanning only displays it.
	m.scanImport()
	settle(tt, m)
	if len(m.apps.Peek()) != 1 || !m.apps.Peek()[0].foreign {
		t.Fatalf("foreign row missing: %+v", m.apps.Peek())
	}
	if !tt.HasText("未托管") {
		t.Errorf("badge missing, texts: %v", tt.Texts())
	}

	// Nothing was processed: file untouched, no registry entry, no
	// install directory, no launchers or icons anywhere.
	if _, err := os.Stat(foreign); err != nil {
		t.Errorf("foreign file modified: %v", err)
	}
	if len(m.reg.List()) != 0 {
		t.Error("registry should stay empty")
	}
	if _, err := os.Stat(filepath.Join(m.cfg.InstallDir, "Demo App")); !os.IsNotExist(err) {
		t.Error("no install directory should be created")
	}
	xdgData := filepath.Join(filepath.Dir(m.cfg.InstallDir), "xdg", "data")
	if _, err := os.Stat(filepath.Join(xdgData, "applications")); !os.IsNotExist(err) {
		t.Error("no launchers should be written")
	}

	// Installing happens only through the explicit row action.
	if err := tt.Click("安装"); err != nil {
		t.Fatal(err)
	}
	settle(tt, m)
	if !tt.HasText("卸载 Demo App？") && !tt.HasText("安装应用") {
		t.Fatalf("confirm dialog missing, texts: %v", tt.Texts())
	}
	if err := tt.Click("确认安装"); err != nil {
		t.Fatal(err)
	}
	settle(tt, m)
	if err := tt.Click("好的"); err != nil {
		t.Fatal(err)
	}
	settle(tt, m)

	if len(m.apps.Peek()) != 1 || m.apps.Peek()[0].foreign {
		t.Fatalf("row should now be managed: %+v", m.apps.Peek())
	}
}

func TestStartupDoesNotProcessForeign(t *testing.T) {
	m := testGUI(t)

	// Foreign file present before launch.
	foreign := filepath.Join(m.cfg.InstallDir, "Stray-2.0.AppImage")
	if err := os.MkdirAll(m.cfg.InstallDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(foreign, []byte("payload"), 0o644); err != nil {
		t.Fatal(err)
	}

	tt := ui.NewTester(m.view, 680, 520)
	settle(tt, m)

	if len(m.apps.Peek()) != 1 || !m.apps.Peek()[0].foreign {
		t.Fatalf("foreign file should be displayed only: %+v", m.apps.Peek())
	}
	if _, err := os.Stat(foreign); err != nil {
		t.Error("startup must not move or modify the foreign file")
	}
	if len(m.reg.List()) != 0 {
		t.Error("startup must not register foreign files")
	}
}

func TestScanImportRedisplayOnly(t *testing.T) {
	// After installs, an explicit scan re-displays foreign images without
	// duplicating managed rows.
	m := testGUI(t)
	tt := ui.NewTester(m.view, 680, 520)

	in := filepath.Join(m.cfg.InstallDir, "Existing", "Existing.AppImage")
	if err := os.MkdirAll(filepath.Dir(in), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(in, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	m.scanImport()
	settle(tt, m)
	// The scan goes through the same confirm dialog.
	if err := tt.Click("安装"); err != nil {
		t.Fatal(err)
	}
	settle(tt, m)
	if err := tt.Click("确认安装"); err != nil {
		t.Fatal(err)
	}
	settle(tt, m)
	if len(m.apps.Peek()) != 1 || m.apps.Peek()[0].foreign {
		t.Fatalf("scan should import the app, apps: %+v", m.apps.Peek())
	}
	// The file is organized into its per-app subdirectory.
	rec := m.apps.Peek()[0].rec
	wantDir := filepath.Join(m.cfg.InstallDir, "Demo App")
	if rec.Dir != wantDir || rec.AppImage != filepath.Join(wantDir, "Existing.AppImage") {
		t.Errorf("dir = %q path = %q, want under %q", rec.Dir, rec.AppImage, wantDir)
	}
	if _, err := os.Stat(filepath.Join(m.cfg.InstallDir, "Existing")); !os.IsNotExist(err) {
		t.Error("emptied stray dir should be removed")
	}
	// A second scan finds nothing foreign and does not duplicate.
	m.scanImport()
	settle(tt, m)
	if len(m.apps.Peek()) != 1 {
		t.Errorf("duplicate import, apps: %d", len(m.apps.Peek()))
	}
}
