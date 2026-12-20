package appimage

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"

	_ "image/gif"
	_ "image/jpeg"

	xdraw "golang.org/x/image/draw"
)

// IconInfo describes one usable icon file found inside an AppImage.
type IconInfo struct {
	// Path is the absolute path inside the extracted squashfs-root.
	Path string
	// Size is the icon's pixel size; 0 means scalable or unknown.
	Size int
	// IsVector marks SVG icons, which scale to any size.
	IsVector bool
}

// CollectIcons finds icon files for an embedded .desktop Icon= value inside
// an extracted squashfs-root. It resolves absolute and relative paths as
// well as theme-style icon names, and always considers .DirIcon as a
// fallback.
func CollectIcons(root, iconValue string) []IconInfo {
	seen := map[string]bool{}
	var out []IconInfo

	add := func(path string) {
		resolved, ok := resolveIn(root, path)
		if !ok || seen[resolved] {
			return
		}
		info, ok := iconInfo(resolved)
		if !ok {
			return
		}
		seen[resolved] = true
		out = append(out, info)
	}

	for _, c := range iconCandidates(root, iconValue) {
		add(c)
	}
	if len(out) == 0 {
		add(filepath.Join(root, ".DirIcon"))
	}
	return out
}

// iconCandidates lists paths that may exist for the given Icon= value.
func iconCandidates(root, iconValue string) []string {
	if iconValue == "" {
		return nil
	}
	rel := iconValue
	if filepath.IsAbs(rel) {
		rel = strings.TrimPrefix(rel, "/")
	}

	var out []string
	if strings.ContainsRune(rel, '/') || filepath.IsAbs(iconValue) {
		// A path into the image; absolute paths map under the root.
		for _, prefix := range []string{"", "usr/", "usr/local/", "app/"} {
			out = append(out, filepath.Join(root, prefix+rel))
		}
		return out
	}

	// A theme-style name: search the bundled icon theme directories and
	// the squashfs root (AppImage convention puts <app>.png beside .DirIcon).
	quoted := globQuoted(rel)
	patterns := []string{
		filepath.Join(root, quoted+".*"),
		filepath.Join(root, "usr", "share", "icons", "*", "*", "*", quoted+".*"),
		filepath.Join(root, "usr", "share", "icons", "*", "*", quoted+".*"),
		filepath.Join(root, "usr", "share", "pixmaps", quoted+".*"),
		filepath.Join(root, "share", "icons", "*", "*", "*", quoted+".*"),
		filepath.Join(root, "usr", "local", "share", "icons", "*", "*", "*", quoted+".*"),
	}
	for _, p := range patterns {
		matches, _ := filepath.Glob(p)
		out = append(out, matches...)
	}
	return out
}

// globQuoted escapes glob metacharacters so an icon name like "app[1]" is
// matched literally.
func globQuoted(name string) string {
	replacer := strings.NewReplacer(
		"*", "[*]", "?", "[?]", "[", "[[]", "\\\\", "\\\\",
	)
	return replacer.Replace(name)
}

// resolveIn resolves symlinks and verifies the file exists.
func resolveIn(root, path string) (string, bool) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", false
	}
	st, err := os.Stat(resolved)
	if err != nil || st.IsDir() {
		return "", false
	}
	return resolved, true
}

// iconInfo builds metadata for an icon file, deriving the pixel size from
// image decoding or the hicolor theme directory name.
func iconInfo(path string) (IconInfo, bool) {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".gif":
		size := decodeSize(path)
		if size == 0 {
			size = sizeFromThemePath(path)
		}
		return IconInfo{Path: path, Size: size}, true
	case ".svg":
		return IconInfo{Path: path, IsVector: true}, true
	case ".xpm":
		return IconInfo{Path: path, Size: sizeFromThemePath(path)}, true
	default:
		return IconInfo{}, false
	}
}

func decodeSize(path string) int {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return 0
	}
	if cfg.Width <= 0 {
		return 0
	}
	return cfg.Width
}

// sizeFromThemePath reads the pixel size from a ".../64x64/apps/x.png" path.
func sizeFromThemePath(path string) int {
	for _, seg := range strings.Split(filepath.ToSlash(path), "/") {
		if i := strings.IndexByte(seg, 'x'); i > 0 {
			if n, ok := parseDigits(seg[:i]); ok && n > 0 && n <= 1024 {
				if len(seg) > i+1 {
					if m, ok := parseDigits(seg[i+1:]); ok && m > 0 && m <= 1024 {
						return n
					}
				}
			}
		}
	}
	return 0
}

func parseDigits(s string) (int, bool) {
	n := 0
	if s == "" {
		return 0, false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, false
		}
		n = n*10 + int(r-'0')
	}
	return n, true
}

// PickMainIcon selects the icon to use for launchers: SVG if available
// (scales crisply), otherwise the largest raster image.
func PickMainIcon(icons []IconInfo) *IconInfo {
	var svg *IconInfo
	var best *IconInfo
	for i := range icons {
		ic := &icons[i]
		if ic.IsVector {
			if svg == nil || fileSize(ic.Path) > fileSize(svg.Path) {
				svg = ic
			}
			continue
		}
		if best == nil || ic.Size > best.Size ||
			(ic.Size == best.Size && fileSize(ic.Path) > fileSize(best.Path)) {
			best = ic
		}
	}
	if svg != nil {
		return svg
	}
	return best
}

func fileSize(path string) int64 {
	st, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return st.Size()
}

// CopyIcon copies an icon file to dst, creating parent directories.
func CopyIcon(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0o644)
}

// WriteIconPng writes the raster icon at src to dst as a size×size PNG,
// scaling to fit while preserving aspect ratio (centered on a transparent
// canvas). It reports false, writing nothing, when src is not a decodable
// raster image (e.g. XPM) or is already exactly size×size, so the caller
// can copy it verbatim instead.
func WriteIconPng(src, dst string, size int) (bool, error) {
	f, err := os.Open(src)
	if err != nil {
		return false, err
	}
	img, _, err := image.Decode(f)
	f.Close()
	if err != nil {
		return false, nil
	}

	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 || (w == size && h == size) {
		return false, nil
	}

	out := image.NewNRGBA(image.Rect(0, 0, size, size))
	scale := float64(size) / float64(max(w, h))
	dw := max(int(float64(w)*scale+0.5), 1)
	dh := max(int(float64(h)*scale+0.5), 1)
	dx := (size - dw) / 2
	dy := (size - dh) / 2
	xdraw.CatmullRom.Scale(out, image.Rect(dx, dy, dx+dw, dy+dh), img, b, xdraw.Over, nil)

	var buf bytes.Buffer
	if err := png.Encode(&buf, out); err != nil {
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return false, err
	}
	if err := os.WriteFile(dst, buf.Bytes(), 0o644); err != nil {
		return false, err
	}
	return true, nil
}
