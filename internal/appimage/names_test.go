package appimage

import "testing"

func TestSplitNameVersion(t *testing.T) {
	cases := []struct{ in, name, ver string }{
		{"LocalSend-1.19.0-linux-x86-64", "LocalSend", "1.19.0"},
		{"Chatbox-1.19.1-x86_64", "Chatbox", "1.19.1"},
		{"WeChatLinux_x86_64", "WeChatLinux", ""},
		{"SomeApp-2.0.0", "SomeApp", "2.0.0"},
		{"Obsidian-1.5.3.AppImage", "Obsidian", "1.5.3"},
		{"mytool", "mytool", ""},
		{"app-2024.01.15", "app", "2024.01.15"},
	}
	for _, c := range cases {
		name, ver := SplitNameVersion(c.in)
		if name != c.name || ver != c.ver {
			t.Errorf("SplitNameVersion(%q) = %q, %q; want %q, %q", c.in, name, ver, c.name, c.ver)
		}
	}
}

func TestSanitizeDirName(t *testing.T) {
	if got := SanitizeDirName("My  App"); got != "My App" {
		t.Errorf("spaces: %q", got)
	}
	if got := SanitizeDirName("a/b\\c"); got != "a-b-c" {
		t.Errorf("separators: %q", got)
	}
	if got := SanitizeDirName("  ..x..  "); got != "x" {
		t.Errorf("dots: %q", got)
	}
	if SanitizeDirName("") != "App" {
		t.Error("empty should become App")
	}
}

func TestSanitizeID(t *testing.T) {
	cases := map[string]string{
		"LocalSend":   "localsend",
		"My Cool App": "my-cool-app",
		"  --odd--  ": "odd",
		"ÜberÄpp 1.0": "ber-pp-1-0",
		"":            "",
		"中文App":       "app",
	}
	for in, want := range cases {
		if got := SanitizeID(in); got != want {
			t.Errorf("SanitizeID(%q) = %q, want %q", in, got, want)
		}
	}
}
