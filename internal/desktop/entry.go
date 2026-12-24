// Package desktop writes freedesktop .desktop launcher files and installs
// icons into the user's hicolor icon theme, so installed AppImages appear
// in application menus and show their icons everywhere.
package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"appimagemanager/internal/atomicfile"
	"appimagemanager/internal/xdg"
)

// EntryParams describes the launcher to generate.
type EntryParams struct {
	// ID is the launcher file stem (e.g. "localsend").
	ID          string
	Name        string
	NameZhCN    string
	Comment     string
	CommentZhCN string
	// ExecPath is the absolute AppImage path (%U passes URLs through).
	ExecPath string
	// IconPath is the absolute icon file path for Icon=. When empty, ID is
	// used as a themed icon name fallback.
	IconPath string
	// WorkDir is the directory launchers start in (the app directory).
	WorkDir        string
	Categories     []string
	StartupWMClass string
}

// WriteEntries writes the launcher into the applications menu directory and,
// when desktop is true, a copy into the user's Desktop directory. It returns
// the written paths.
func WriteEntries(p EntryParams, desktop bool) ([]string, error) {
	content := Render(p)

	menuPath := filepath.Join(xdg.AppsMenuDir(), p.ID+".desktop")
	if err := writeLauncher(menuPath, content); err != nil {
		return nil, err
	}
	paths := []string{menuPath}

	if desktop {
		desktopPath := filepath.Join(xdg.DesktopDir(), p.ID+".desktop")
		if err := writeLauncher(desktopPath, content); err != nil {
			return paths, fmt.Errorf("menu entry written but desktop copy failed: %w", err)
		}
		paths = append(paths, desktopPath)
	}
	return paths, nil
}

// Render produces the .desktop file content.
func Render(p EntryParams) string {
	var b strings.Builder
	b.WriteString("[Desktop Entry]\n")
	b.WriteString("Type=Application\n")
	fmt.Fprintf(&b, "Name=%s\n", p.Name)
	if p.NameZhCN != "" {
		fmt.Fprintf(&b, "Name[zh_CN]=%s\n", p.NameZhCN)
	}
	if p.Comment != "" {
		fmt.Fprintf(&b, "Comment=%s\n", p.Comment)
	}
	if p.CommentZhCN != "" {
		fmt.Fprintf(&b, "Comment[zh_CN]=%s\n", p.CommentZhCN)
	}
	fmt.Fprintf(&b, "Exec=%s %%U\n", shellQuote(escapeFieldCodes(p.ExecPath)))
	// TryExec must be a plain path; skip it when quoting would be needed.
	if !strings.ContainsAny(p.ExecPath, " \t") {
		fmt.Fprintf(&b, "TryExec=%s\n", p.ExecPath)
	}
	if p.WorkDir != "" {
		fmt.Fprintf(&b, "Path=%s\n", p.WorkDir)
	}
	icon := p.IconPath
	if icon == "" {
		icon = p.ID
	}
	fmt.Fprintf(&b, "Icon=%s\n", icon)
	if p.StartupWMClass != "" {
		fmt.Fprintf(&b, "StartupWMClass=%s\n", p.StartupWMClass)
	}
	cats := p.Categories
	if len(cats) == 0 {
		cats = []string{"Utility"}
	}
	fmt.Fprintf(&b, "Categories=%s\n", strings.Join(cats, ";")+";")
	b.WriteString("Terminal=false\n")
	b.WriteString("StartupNotify=true\n")
	return b.String()
}

// writeLauncher atomically writes content and marks it executable, as
// desktop environments require launchers to be executable. Replacing via
// rename also makes desktop file monitors notice updates.
func writeLauncher(path, content string) error {
	return atomicfile.Write(path, []byte(content), 0o755)
}

// RemoveEntries deletes the launchers with the given id (menu entry and,
// when desktop is true, the desktop copy). Missing files are not an error.
func RemoveEntries(id string, desktop bool) error {
	paths := []string{filepath.Join(xdg.AppsMenuDir(), id+".desktop")}
	if desktop {
		paths = append(paths, filepath.Join(xdg.DesktopDir(), id+".desktop"))
	}
	for _, p := range paths {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

// shellQuote quotes a value for use in Exec= per the desktop entry spec.
func shellQuote(s string) string {
	if s == "" {
		return `""`
	}
	if !strings.ContainsAny(s, " \t\n\"'\\<>=|&;$*?()[]{}#~") {
		return s
	}
	return `"` + strings.NewReplacer(
		`\`, `\\`, `"`, `\"`, "$", `\$`,
	).Replace(s) + `"`
}

// escapeFieldCodes doubles percent signs so a literal % in a path is not
// read as an Exec field code.
func escapeFieldCodes(s string) string {
	return strings.ReplaceAll(s, "%", "%%")
}
