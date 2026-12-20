package appimage

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Extracted holds everything Install needs from inside an AppImage. The
// caller must call Cleanup when done.
type Extracted struct {
	// Root is the extracted squashfs-root directory.
	Root string
	// Entry is the best embedded .desktop entry, nil when the image has none.
	Entry *Entry
	// EntryPath is Root-relative path of Entry's source file.
	EntryPath string
	// Icons are all usable icons found for Entry's Icon= value.
	Icons []IconInfo
	// Main is the icon to show in lists, nil when none was found.
	Main *IconInfo

	tmpDir string
}

// Cleanup removes temporary extraction data.
func (x *Extracted) Cleanup() {
	if x.tmpDir != "" {
		_ = os.RemoveAll(x.tmpDir)
		x.tmpDir = ""
	}
}

const extractTimeout = 2 * time.Minute

// Extract runs the AppImage's own --appimage-extract in a temp directory,
// pulling only .DirIcon and .desktop files (not the whole image), then
// parses metadata and collects icons.
func Extract(appImagePath string) (*Extracted, error) {
	if err := EnsureExecutable(appImagePath); err != nil {
		return nil, err
	}
	tmpDir, err := os.MkdirTemp("", "aim-extract-")
	if err != nil {
		return nil, err
	}
	x := &Extracted{tmpDir: tmpDir, Root: filepath.Join(tmpDir, "squashfs-root")}

	if err := extractPattern(appImagePath, tmpDir, ".DirIcon"); err != nil {
		// Some runtimes fail on .DirIcon; .desktop files may still exist.
		if err2 := extractPattern(appImagePath, tmpDir, "*.desktop"); err2 != nil {
			x.Cleanup()
			return nil, fmt.Errorf("%w: %v", ErrNotExtractable, err)
		}
	}
	// .DirIcon is often a symlink to the real icon, which was not in the
	// first pattern; pull that file in too.
	followDirIcon(appImagePath, tmpDir, x.Root)
	_ = extractPattern(appImagePath, tmpDir, "*.desktop")

	if st, err := os.Stat(x.Root); err != nil || !st.IsDir() {
		x.Cleanup()
		return nil, ErrNotExtractable
	}

	x.Entry, x.EntryPath = bestEntry(x.Root)
	x.Icons = CollectIcons(x.Root, x.IconValue())
	x.Main = PickMainIcon(x.Icons)
	return x, nil
}

// ExtractedIcon is a single icon pulled out of an AppImage for display.
type ExtractedIcon struct {
	// Path is the icon file inside a temporary directory; decode it before
	// Cleanup.
	Path string
	tmp  string
}

// Cleanup removes the temporary extraction directory.
func (x *ExtractedIcon) Cleanup() {
	if x.tmp != "" {
		_ = os.RemoveAll(x.tmp)
		x.tmp = ""
	}
}

// ExtractIcon pulls only an AppImage's icon (.DirIcon, following its
// symlink) into a temp directory, without touching the AppImage itself: it
// never sets the executable bit, so a non-executable image simply reports
// an error. The caller owns the result and must call Cleanup.
func ExtractIcon(appImagePath string) (*ExtractedIcon, error) {
	tmp, err := os.MkdirTemp("", "aim-icon-")
	if err != nil {
		return nil, err
	}
	x := &ExtractedIcon{tmp: tmp}
	root := filepath.Join(tmp, "squashfs-root")

	if err := extractPattern(appImagePath, tmp, ".DirIcon"); err != nil {
		x.Cleanup()
		return nil, err
	}
	followDirIcon(appImagePath, tmp, root)

	main := PickMainIcon(CollectIcons(root, ""))
	if main == nil {
		x.Cleanup()
		return nil, ErrNotExtractable
	}
	x.Path = main.Path
	return x, nil
}

// IconValue is the raw Icon= value of the embedded entry, if any.
func (x *Extracted) IconValue() string {
	if x.Entry != nil {
		return x.Entry.Icon
	}
	return ""
}

func extractPattern(appImage, dir, pattern string) error {
	ctx, cancel := context.WithTimeout(context.Background(), extractTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, appImage, "--appimage-extract", pattern)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := string(out)
		if len(msg) > 200 {
			msg = msg[len(msg)-200:]
		}
		return fmt.Errorf("%s: %w: %s", pattern, err, strings.TrimSpace(msg))
	}
	return nil
}

// followDirIcon extracts the file .DirIcon points at when the symlink is
// dangling (the common AppImage layout: .DirIcon -> <app>.png).
func followDirIcon(appImage, tmpDir, root string) {
	link := filepath.Join(root, ".DirIcon")
	target, err := os.Readlink(link)
	if err != nil {
		return // not a symlink
	}
	if _, err := os.Stat(link); err == nil {
		return // target already extracted
	}
	if target == "" || strings.Contains(target, "/../") {
		return
	}
	_ = extractPattern(appImage, tmpDir, target)
}

// bestEntry picks the most plausible launchable entry among extracted
// .desktop files, preferring root-level entries (AppImage convention).
func bestEntry(root string) (*Entry, string) {
	var best *Entry
	var bestPath string
	bestScore := -1

	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".desktop") {
			return nil
		}
		e, err := ParseEntryFile(path)
		if err != nil || !e.Usable() {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		score := 0
		if !strings.Contains(rel, "/") {
			score += 3 // top-level .desktop is the AppImage convention
		}
		if strings.Contains(rel, "applications/") {
			score += 2
		}
		if e.Icon != "" {
			score++
		}
		if score > bestScore {
			best, bestPath, bestScore = e, path, score
		}
		return nil
	})
	if best != nil {
		best.Source = bestPath
		if rel, err := filepath.Rel(root, bestPath); err == nil {
			return best, filepath.ToSlash(rel)
		}
	}
	return best, bestPath
}
