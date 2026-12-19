package appimage

import (
	"regexp"
	"strings"
)

var versionRe = regexp.MustCompile(`^\d+(\.\d+)*([+~-].*)?$`)

// archTokens are filename tokens that describe the build, not the product.
var archTokens = map[string]bool{
	"x86": true, "x64": true, "x86_64": true, "amd64": true, "arm64": true,
	"aarch64": true, "linux": true, "win": true, "mac": true, "osx": true,
	"32bit": true, "64bit": true, "i386": true, "portable": true,
}

// SplitNameVersion derives a product name and version from an AppImage file
// name such as "LocalSend-1.19.0-linux-x86-64" or "WeChatLinux_x86_64".
func SplitNameVersion(base string) (name, version string) {
	// Strip only a trailing .AppImage suffix; filepath.Ext would also cut
	// at the last dot inside a version number ("1.19.0" -> ".0").
	s := base
	if strings.HasSuffix(strings.ToLower(s), ".appimage") {
		s = s[:len(s)-len(".appimage")]
	}
	if s == "" {
		return "", ""
	}
	tokens := splitTokens(s)

	ver := ""
	stop := len(tokens)
	arch := make([]bool, len(tokens))
	prevArch := false
	for i, t := range tokens {
		lower := strings.ToLower(t)
		// Build-architecture tokens never count as versions; neither does
		// a bare digit count ("x86_64" splits into "x86" + "64").
		arch[i] = archTokens[lower] || (prevArch && isAllDigits(t))
		if arch[i] {
			prevArch = true
			continue
		}
		prevArch = false
		if versionRe.MatchString(t) && strings.ContainsAny(t, "0123456789") {
			ver = tokens[i]
			stop = i
			break
		}
	}
	nameTokens := tokens[:stop]
	for len(nameTokens) > 1 && arch[len(nameTokens)-1] {
		nameTokens = nameTokens[:len(nameTokens)-1]
	}
	name = strings.Join(nameTokens, " ")
	if name == "" {
		name = strings.Join(tokens, " ")
	}
	return name, ver
}

// splitTokens splits on dashes, underscores and spaces but keeps dotted
// version tokens together ("1.19.0" stays one token).
func splitTokens(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return r == '-' || r == '_' || r == ' ' || r == '+'
	})
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// SanitizeDirName turns a display name into a safe directory name.
func SanitizeDirName(name string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(name) {
		switch {
		case r == '/' || r == '\\' || r < 0x20:
			b.WriteRune('-')
		default:
			b.WriteRune(r)
		}
	}
	out := strings.Join(strings.Fields(b.String()), " ")
	out = strings.Trim(out, ". ")
	if out == "" {
		out = "App"
	}
	if len(out) > 64 {
		out = out[:64]
	}
	return out
}

// SanitizeID turns a name into a lowercase desktop-file style id.
func SanitizeID(name string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
			lastDash = false
		default:
			if !lastDash && b.Len() > 0 {
				b.WriteRune('-')
				lastDash = true
			}
		}
	}
	return strings.Trim(b.String(), "-")
}
