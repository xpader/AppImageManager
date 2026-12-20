package registry

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRegistryRoundtrip(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "config"))

	r, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(r.List()) != 0 {
		t.Fatal("fresh registry should be empty")
	}

	app := &App{
		ID: "demo", Name: "Demo",
		AppImage: "/x/demo.AppImage", Dir: "/x/demo",
		IconsInstalled: []string{"/i/a.png"}, DesktopFiles: []string{"/d/a.desktop"},
		DataDirs:    []string{"/cfg/demo"},
		InstalledAt: time.Now(),
	}
	if err := r.Upsert(app); err != nil {
		t.Fatal(err)
	}

	r2, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	got := r2.ByID("demo")
	if got == nil || got.Name != "Demo" || len(got.IconsInstalled) != 1 {
		t.Fatalf("roundtrip failed: %+v", got)
	}
	if r2.ByPath("/x/demo.AppImage") == nil {
		t.Error("ByPath should find the app")
	}

	ok, err := r2.Remove("demo")
	if err != nil || !ok {
		t.Fatalf("remove: %v %v", ok, err)
	}
	if r2.ByID("demo") != nil {
		t.Error("should be gone")
	}
}

func TestUpsertReplaces(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "config"))
	r, _ := Load()
	r.Upsert(&App{ID: "a", Name: "A", InstalledAt: time.Now()})
	r.Upsert(&App{ID: "a", Name: "A2", InstalledAt: time.Now()})
	if got := r.ByID("a"); got.Name != "A2" || len(r.List()) != 1 {
		t.Errorf("upsert should replace, got %+v", got)
	}
	p, err := Path()
	if err != nil {
		t.Fatalf("Path: %v", err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Errorf("registry file should exist: %v", err)
	}
}
