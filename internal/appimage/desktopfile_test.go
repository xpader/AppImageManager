package appimage

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseEntry(t *testing.T) {
	data := []byte(`[Desktop Entry]
Type=Application
Name=LocalSend
Name[zh_CN]=本地发送
Comment=Share files
Comment[zh_CN]=共享文件
Exec=localsend %U
Icon=localsend
Categories=Network;Utility;
Terminal=false
NoDisplay=false
X-AppImage-Version=1.19.0
`)
	e := ParseEntry(data)
	if e.Type != "Application" || e.Name != "LocalSend" {
		t.Fatalf("basic fields: %+v", e)
	}
	if e.NameZhCN != "本地发送" {
		t.Errorf("NameZhCN = %q", e.NameZhCN)
	}
	if e.CommentZhCN != "共享文件" {
		t.Errorf("CommentZhCN = %q", e.CommentZhCN)
	}
	if e.AppImageVersion != "1.19.0" {
		t.Errorf("AppImageVersion = %q", e.AppImageVersion)
	}
	if len(e.Categories) != 2 {
		t.Errorf("Categories = %v", e.Categories)
	}
	if !e.Usable() {
		t.Error("entry should be usable")
	}
}

func TestParseEntryMalformed(t *testing.T) {
	e := ParseEntry([]byte("garbage\nno section\n[Desktop Entry]\nName=X\nbroken line"))
	if e.Name != "X" {
		t.Errorf("Name = %q", e.Name)
	}
	if ParseEntry(nil).Usable() {
		t.Error("empty entry should not be usable")
	}
}

func TestBestEntryPrefersRoot(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) {
		p := filepath.Join(root, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(content), 0o644)
	}
	write("app.desktop", "[Desktop Entry]\nType=Application\nName=App\nExec=app\nIcon=appicon\n")
	write("usr/share/applications/helper.desktop", "[Desktop Entry]\nType=Application\nName=Helper\nExec=helper\nIcon=helpericon\n")

	e, _ := bestEntry(root)
	if e == nil || e.Name != "App" {
		t.Fatalf("expected root entry App, got %+v", e)
	}
}

func TestDetectMagic(t *testing.T) {
	dir := t.TempDir()
	mk := func(name string, head []byte) string {
		p := filepath.Join(dir, name)
		os.WriteFile(p, head, 0o755)
		return p
	}
	elf := append([]byte{0x7f, 'E', 'L', 'F', 2, 1, 1, 0}, 'A', 'I', 2, 0)

	if k, err := Detect(mk("t2.AppImage", elf)); err != nil || k != KindType2 {
		t.Errorf("type2 = %v, %v", k, err)
	}
	elf1 := append([]byte{0x7f, 'E', 'L', 'F', 2, 1, 1, 0}, 'A', 'I', 1, 0)
	if k, _ := Detect(mk("t1.AppImage", elf1)); k != KindType1 {
		t.Errorf("type1 = %v", k)
	}
	if k, err := Detect(mk("plain.AppImage", []byte{0x7f, 'E', 'L', 'F', 2, 1, 1, 0, 0, 0, 0, 0})); err != nil || k != KindUnknown {
		t.Errorf("no magic = %v, %v", k, err)
	}
	if _, err := Detect(mk("text.AppImage", []byte("hello world"))); err == nil {
		t.Error("non-ELF should error")
	}
}

func TestLooksLikeAppImage(t *testing.T) {
	for _, ok := range []string{"a.AppImage", "a.appimage", "a.APPIMAGE"} {
		if !LooksLikeAppImage(ok) {
			t.Errorf("%s should match", ok)
		}
	}
	for _, no := range []string{"a.png", "AppImage", "a.appimage.bak"} {
		if LooksLikeAppImage(no) {
			t.Errorf("%s should not match", no)
		}
	}
}
