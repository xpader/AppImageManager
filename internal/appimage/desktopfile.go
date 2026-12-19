package appimage

import (
	"os"
	"strings"
)

// Entry is the subset of a freedesktop .desktop file AppImageManager uses.
type Entry struct {
	Type           string
	Name           string
	NameZhCN       string
	GenericName    string
	Comment        string
	CommentZhCN    string
	Icon           string
	Exec           string
	Path           string
	StartupWMClass string
	Categories     []string
	NoDisplay      bool
	Terminal       bool
	// AppImageVersion is X-AppImage-Version, when the image provides it.
	AppImageVersion string
	// Source is the path the entry was parsed from.
	Source string
}

// ParseEntry parses .desktop content and returns the [Desktop Entry] group.
// It never fails on malformed files; missing fields stay empty.
func ParseEntry(data []byte) *Entry {
	var cur map[string]string
	groups := map[string]map[string]string{}
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			name := line[1 : len(line)-1]
			cur = map[string]string{}
			groups[name] = cur
			continue
		}
		if cur == nil {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		cur[strings.TrimSpace(k)] = strings.TrimSpace(v)
	}

	g := groups["Desktop Entry"]
	if g == nil {
		return &Entry{}
	}
	return &Entry{
		Type:            g["Type"],
		Name:            g["Name"],
		NameZhCN:        locale(g, "Name"),
		GenericName:     g["GenericName"],
		Comment:         g["Comment"],
		CommentZhCN:     locale(g, "Comment"),
		Icon:            g["Icon"],
		Exec:            g["Exec"],
		Path:            g["Path"],
		StartupWMClass:  g["StartupWMClass"],
		Categories:      splitList(g["Categories"]),
		NoDisplay:       g["NoDisplay"] == "true",
		Terminal:        g["Terminal"] == "true",
		AppImageVersion: g["X-AppImage-Version"],
	}
}

// ParseEntryFile parses a .desktop file from disk.
func ParseEntryFile(path string) (*Entry, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	e := ParseEntry(data)
	e.Source = path
	return e, nil
}

// locale returns the value of key for zh_CN, falling back through the
// common spellings desktop files use for the locale suffix.
func locale(g map[string]string, key string) string {
	for _, suffix := range []string{"[zh_CN]", "[zh_CN.utf8]", "[zh_CN.UTF-8]", "[zh]"} {
		if v, ok := g[key+suffix]; ok && v != "" {
			return v
		}
	}
	return ""
}

func splitList(s string) []string {
	if s == "" {
		return nil
	}
	var out []string
	for _, part := range strings.Split(s, ";") {
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

// BestName is the display name to use, preferring the localized one.
func (e *Entry) BestName() string {
	if e.NameZhCN != "" {
		return e.NameZhCN
	}
	return e.Name
}

// Usable reports whether the entry describes a launchable application.
func (e *Entry) Usable() bool {
	return e.Type == "Application" && e.Exec != "" && !e.NoDisplay
}
