package desktop

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"appimagemanager/internal/appimage"
)

func TestRenderEntry(t *testing.T) {
	out := Render(EntryParams{
		ID: "localsend", Name: "本地发送", NameZhCN: "本地发送",
		Comment: "Share", CommentZhCN: "分享",
		ExecPath:   "/home/u/Apps/LocalSend/LocalSend-1.19.0.AppImage",
		IconPath:   "/home/u/Apps/LocalSend/icon.png",
		WorkDir:    "/home/u/Apps/LocalSend",
		Categories: []string{"Network", "Utility"},
	})
	for _, want := range []string{
		"Name=本地发送",
		"Name[zh_CN]=本地发送",
		"Comment[zh_CN]=分享",
		`Exec=/home/u/Apps/LocalSend/LocalSend-1.19.0.AppImage %U`,
		"Icon=/home/u/Apps/LocalSend/icon.png",
		"Categories=Network;Utility;",
		"Terminal=false",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestRenderIconFallsBackToID(t *testing.T) {
	out := Render(EntryParams{
		ID: "demo", Name: "Demo",
		ExecPath: "/opt/demo.AppImage",
	})
	if !strings.Contains(out, "Icon=demo\n") {
		t.Errorf("Icon fallback missing:\n%s", out)
	}
}

func TestRenderQuotesSpaces(t *testing.T) {
	out := Render(EntryParams{
		ID: "my app", Name: "My App",
		ExecPath: "/home/u/My Apps/app 1.0.AppImage",
	})
	if !strings.Contains(out, `Exec="/home/u/My Apps/app 1.0.AppImage" %U`) {
		t.Errorf("Exec not quoted:\n%s", out)
	}
	if strings.Contains(out, "TryExec") {
		t.Error("TryExec should be skipped for spaced paths")
	}
}

func TestWriteAndRemoveEntries(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))
	t.Setenv("XDG_DESKTOP_DIR", filepath.Join(tmp, "Desktop"))

	paths, err := WriteEntries(EntryParams{
		ID: "demo", Name: "Demo",
		ExecPath: "/opt/demo.AppImage",
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 2 {
		t.Fatalf("paths = %v", paths)
	}
	for _, p := range paths {
		st, err := os.Stat(p)
		if err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		if st.Mode().Perm()&0o100 == 0 {
			t.Errorf("%s not executable", p)
		}
	}
	if err := RemoveEntries("demo", true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(paths[0]); !os.IsNotExist(err) {
		t.Error("menu entry should be gone")
	}
	if _, err := os.Stat(paths[1]); !os.IsNotExist(err) {
		t.Error("desktop entry should be gone")
	}
}

func TestSizeDirName(t *testing.T) {
	cases := map[int]string{1: "16x16", 16: "16x16", 20: "24x24", 48: "48x48", 100: "128x128", 300: "512x512", 9999: "512x512"}
	for size, want := range cases {
		if got := sizeDirName(size); got != want {
			t.Errorf("sizeDirName(%d) = %q, want %q", size, got, want)
		}
	}
}

func TestInstallAndRemoveIcons(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	root := t.TempDir()
	writePNG := func(p string) {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("fakepng"), 0o644)
	}
	svg := filepath.Join(root, "icon.svg")
	os.WriteFile(svg, []byte("<svg/>"), 0o644)
	p64 := filepath.Join(root, "i64.png")
	writePNG(p64)
	p32 := filepath.Join(root, "i32.png")
	writePNG(p32)

	icons := []appimage.IconInfo{
		{Path: p32, Size: 32},
		{Path: p64, Size: 64},
		{Path: svg, IsVector: true},
	}
	written, err := InstallIcons("demoapp", icons, &icons[1])
	if err != nil {
		t.Fatal(err)
	}
	if len(written) != 3 {
		t.Fatalf("written = %v", written)
	}
	theme := filepath.Join(tmp, "data", "icons", "hicolor")
	for _, p := range []string{
		filepath.Join(theme, "64x64", "apps", "demoapp.png"),
		filepath.Join(theme, "32x32", "apps", "demoapp.png"),
		filepath.Join(theme, "scalable", "apps", "demoapp.svg"),
	} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("missing %s", p)
		}
	}
	// The user hicolor dir must not carry its own index.theme: it would
	// shadow the system-wide theme and break every other icon.
	if _, err := os.Stat(filepath.Join(theme, "index.theme")); !os.IsNotExist(err) {
		t.Error("install must not write an index.theme into the user theme")
	}

	removed, err := RemoveIcons("demoapp")
	if err != nil || len(removed) != 3 {
		t.Fatalf("removed = %v, err = %v", removed, err)
	}
	if _, err := os.Stat(filepath.Join(theme, "64x64", "apps", "demoapp.png")); !os.IsNotExist(err) {
		t.Error("icon should be gone")
	}
}

func TestInstallIconsScalesToSlot(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))
	dir := t.TempDir()

	writePNG := func(name string, w, h int) string {
		p := filepath.Join(dir, name)
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				img.SetNRGBA(x, y, color.NRGBA{R: 0x10, G: 0x80, B: 0xC0, A: 0xFF})
			}
		}
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, img); err != nil {
			f.Close()
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		return p
	}
	decodeSize := func(p string) (int, int) {
		f, err := os.Open(p)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		cfg, _, err := image.DecodeConfig(f)
		if err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		return cfg.Width, cfg.Height
	}

	theme := filepath.Join(tmp, "data", "icons", "hicolor")
	big := writePNG("big.png", 1024, 1024)
	main := appimage.IconInfo{Path: big, Size: 1024}
	written, err := InstallIcons("bigapp", []appimage.IconInfo{main}, &main)
	if err != nil {
		t.Fatal(err)
	}
	at256 := filepath.Join(theme, "256x256", "apps", "bigapp.png")
	at512 := filepath.Join(theme, "512x512", "apps", "bigapp.png")
	if len(written) != 2 || written[0] != at256 || written[1] != at512 {
		t.Fatalf("written = %v", written)
	}
	if w, h := decodeSize(at256); w != 256 || h != 256 {
		t.Errorf("256 slot is %dx%d, want 256x256", w, h)
	}
	if w, h := decodeSize(at512); w != 512 || h != 512 {
		t.Errorf("512 slot is %dx%d, want 512x512", w, h)
	}

	// A source already at its slot's size is copied verbatim.
	small := writePNG("small.png", 32, 32)
	sm := appimage.IconInfo{Path: small, Size: 32}
	written, err = InstallIcons("smallapp", []appimage.IconInfo{sm}, &sm)
	if err != nil {
		t.Fatal(err)
	}
	if len(written) != 1 || written[0] != filepath.Join(theme, "32x32", "apps", "smallapp.png") {
		t.Fatalf("small written = %v", written)
	}
	if w, h := decodeSize(written[0]); w != 32 || h != 32 {
		t.Errorf("32 slot is %dx%d, want 32x32", w, h)
	}
}
