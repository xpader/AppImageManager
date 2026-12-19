package appimage

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func writePNG(t *testing.T, path string, w, h int) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for x := 0; x < w; x++ {
		for y := 0; y < h; y++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 0, 255})
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func TestCollectIconsThemeLookup(t *testing.T) {
	root := t.TempDir()
	writePNG(t, filepath.Join(root, "usr/share/icons/hicolor/16x16/apps/myapp.png"), 16, 16)
	writePNG(t, filepath.Join(root, "usr/share/icons/hicolor/64x64/apps/myapp.png"), 64, 64)
	writePNG(t, filepath.Join(root, "usr/share/icons/hicolor/256x256/apps/myapp.png"), 256, 256)

	icons := CollectIcons(root, "myapp")
	if len(icons) != 3 {
		t.Fatalf("icons = %d, want 3: %+v", len(icons), icons)
	}
	main := PickMainIcon(icons)
	if main == nil || main.Size != 256 {
		t.Errorf("main = %+v, want 256px", main)
	}
}

func TestCollectIconsPathAndDirIcon(t *testing.T) {
	root := t.TempDir()
	writePNG(t, filepath.Join(root, "usr/share/pixmaps/tool.png"), 48, 48)
	writePNG(t, filepath.Join(root, "fallback.png"), 128, 128)
	if err := os.Symlink("fallback.png", filepath.Join(root, ".DirIcon")); err != nil {
		t.Fatal(err)
	}

	// Relative path style Icon=
	icons := CollectIcons(root, "share/pixmaps/tool.png")
	if len(icons) != 1 || icons[0].Size != 48 {
		t.Fatalf("path lookup: %+v", icons)
	}

	// Absolute path style
	icons = CollectIcons(root, "/usr/share/pixmaps/tool.png")
	if len(icons) != 1 {
		t.Fatalf("abs lookup: %+v", icons)
	}

	// Unknown name falls back to .DirIcon
	icons = CollectIcons(root, "nothing-matches")
	if len(icons) != 1 || icons[0].Size != 128 {
		t.Fatalf("DirIcon fallback: %+v", icons)
	}
}

func TestPickMainIconPrefersVector(t *testing.T) {
	root := t.TempDir()
	writePNG(t, filepath.Join(root, "big.png"), 256, 256)
	svg := filepath.Join(root, "icon.svg")
	os.WriteFile(svg, []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`), 0o644)

	icons := []IconInfo{
		{Path: filepath.Join(root, "big.png"), Size: 256},
		{Path: svg, IsVector: true},
	}
	main := PickMainIcon(icons)
	if main == nil || !main.IsVector {
		t.Errorf("main should be svg, got %+v", main)
	}
}

func TestSizeFromThemePath(t *testing.T) {
	if got := sizeFromThemePath("/r/usr/share/icons/hicolor/128x128/apps/a.png"); got != 128 {
		t.Errorf("size = %d", got)
	}
	if got := sizeFromThemePath("/r/apps/a.png"); got != 0 {
		t.Errorf("no theme dir: %d", got)
	}
}

func TestSplitAndIDSanity(t *testing.T) {
	name, ver := SplitNameVersion("Krita-5.2.2-x86_64.AppImage")
	if name != "Krita" || ver != "5.2.2" {
		t.Errorf("got %q, %q", name, ver)
	}
}
