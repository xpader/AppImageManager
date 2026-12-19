package main

import "testing"

func TestDisplayName(t *testing.T) {
	// Chinese locale: the localized name wins, like the launcher shows.
	t.Setenv("LC_ALL", "zh_CN.UTF-8")
	t.Setenv("LANG", "zh_CN.UTF-8")
	if got := displayName("wechat", "微信"); got != "微信" {
		t.Errorf("zh locale: %q", got)
	}
	if got := displayName("LocalSend", ""); got != "LocalSend" {
		t.Errorf("zh locale, no zh name: %q", got)
	}

	// Non-Chinese locale: the plain name, like the launcher shows.
	t.Setenv("LC_ALL", "C")
	if got := displayName("wechat", "微信"); got != "wechat" {
		t.Errorf("C locale: %q", got)
	}

	// Empty plain name falls back to the zh name.
	if got := displayName("", "微信"); got != "微信" {
		t.Errorf("empty name: %q", got)
	}
}
