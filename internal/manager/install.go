package manager

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"appimagemanager/internal/appimage"
	"appimagemanager/internal/config"
	"appimagemanager/internal/desktop"
	"appimagemanager/internal/registry"
)

var (
	// ErrTargetExists means a non-managed directory blocks the install.
	ErrTargetExists = errors.New("target directory already exists and is not managed")
	// ErrNotAnAppImage means the dropped file has no AppImage extension.
	ErrNotAnAppImage = errors.New("not an AppImage file")
)

// Installer runs the install pipeline.
type Installer struct {
	Config   *config.Config
	Registry *registry.Registry
	Progress ProgressFunc
	// ExtractFn extracts metadata and icons; tests inject a fake.
	// nil uses the real appimage.Extract.
	ExtractFn func(string) (*appimage.Extracted, error)
	// CacheRefresher refreshes desktop/icon caches; nil uses the real
	// desktop.RefreshCaches. Batches set it to a no-op and refresh once
	// at the end.
	CacheRefresher func()
}

func (in *Installer) report(p Progress) {
	if in.Progress != nil {
		in.Progress(p)
	}
}

func (in *Installer) refreshCaches() {
	if in.CacheRefresher != nil {
		in.CacheRefresher()
		return
	}
	desktop.RefreshCaches()
}

// Pending is a prepared install awaiting user confirmation: metadata and
// icons are extracted, but nothing has been moved or installed yet.
type Pending struct {
	// Source is where the AppImage file is now.
	Source string
	// App carries the fields the confirm dialog shows: name, version,
	// target directory and size.
	App   *registry.App
	Icons []appimage.IconInfo
	Main  *appimage.IconInfo
	// SourceKept is set by Commit: the original file was copied (not
	// moved), so the UI can ask whether to delete it.
	SourceKept bool

	ext *appimage.Extracted
}

// Discard frees the temporary extraction data of a pending install the
// user canceled (or that commit finished with).
func (p *Pending) Discard() {
	if p.ext != nil {
		p.ext.Cleanup()
		p.ext = nil
	}
}

// Prepare validates an AppImage and extracts its metadata and icons
// without installing anything, so the UI can ask for confirmation first.
// Call Commit to install, or Pending.Discard to bail out.
func (in *Installer) Prepare(sourcePath string) (*Pending, error) {
	sourcePath, err := filepath.Abs(sourcePath)
	if err != nil {
		return nil, err
	}
	if !appimage.LooksLikeAppImage(sourcePath) {
		return nil, fmt.Errorf("%w: %s", ErrNotAnAppImage, filepath.Base(sourcePath))
	}
	in.report(Progress{Stage: StageValidate, Detail: filepath.Base(sourcePath)})

	if err := appimage.EnsureExecutable(sourcePath); err != nil {
		return nil, err
	}
	st, err := os.Stat(sourcePath)
	if err != nil {
		return nil, err
	}

	// Extract metadata and icons from the image itself.
	in.report(Progress{Stage: StageExtract})
	extractFn := in.ExtractFn
	if extractFn == nil {
		extractFn = appimage.Extract
	}
	ext, extractErr := extractFn(sourcePath)
	var entry *appimage.Entry
	if ext != nil {
		entry = ext.Entry
	} else if extractErr != nil && !errors.Is(extractErr, appimage.ErrNotExtractable) {
		return nil, extractErr
	}

	app := &registry.App{
		InstalledAt: time.Now(),
		SizeBytes:   st.Size(),
	}
	if entry != nil {
		app.Name = entry.Name
		app.NameZhCN = entry.NameZhCN
		app.Comment = entry.Comment
		app.CommentZhCN = entry.CommentZhCN
		app.Categories = entry.Categories
		if entry.AppImageVersion != "" {
			app.Version = entry.AppImageVersion
		}
	}
	// Fall back to filename heuristics where the entry lacks information.
	fallbackName, fallbackVersion := appimage.SplitNameVersion(filepath.Base(sourcePath))
	if app.Name == "" {
		app.Name = fallbackName
	}
	if app.Name == "" && app.NameZhCN != "" {
		app.Name = app.NameZhCN
	}
	if app.Version == "" {
		app.Version = fallbackVersion
	}
	if app.Name == "" {
		app.Name = strings.TrimSuffix(filepath.Base(sourcePath), ".AppImage")
	}
	// The directory and launcher id derive from the (usually English) name;
	// the zh_CN name stays display-only.
	app.ID = appimage.SanitizeID(app.Name)
	if app.ID == "" {
		app.ID = "app"
	}
	if old := in.Registry.ByID(app.ID); old != nil {
		// Same app (update): keep its id and directory.
		app.Dir = old.Dir
	} else {
		app.ID = uniqueID(in.Registry, app.ID)
	}
	app.IconName = app.ID
	if app.Dir == "" {
		app.Dir = filepath.Join(in.Config.InstallDir, appimage.SanitizeDirName(app.Name))
	}
	app.DataDirs = DetectDataDirs(app.Name, app.ID, entryStartupWMClass(entry))

	pending := &Pending{Source: sourcePath, App: app, ext: ext}
	if ext != nil {
		pending.Icons = ext.Icons
		pending.Main = ext.Main
	}
	return pending, nil
}

// Commit finishes the install of a prepared app: move into the install
// directory, install icons and launchers, record in the registry.
func (in *Installer) Commit(p *Pending, desktopShortcut bool) (*registry.App, error) {
	defer p.Discard()
	app := p.App

	// Move (or copy) the AppImage into place before writing launcher
	// files, so the recorded Exec path is the final one.
	in.report(Progress{Stage: StageMove, Detail: app.Name})
	kept, err := in.placeFile(p.Source, app)
	if err != nil {
		return nil, err
	}
	p.SourceKept = kept
	finalPath := app.AppImage
	if st2, err := os.Stat(finalPath); err == nil {
		app.SizeBytes = st2.Size()
	}
	if err := appimage.EnsureExecutable(finalPath); err != nil {
		return nil, err
	}

	// Icons: theme install + a copy next to the AppImage. Apps adopted
	// directly in the install root get no side copy, so the shared
	// directory stays clean.
	in.report(Progress{Stage: StageIcons, Detail: app.Name})
	if p.Main != nil {
		installed, err := desktop.InstallIcons(app.ID, p.Icons, p.Main)
		if err != nil {
			return nil, err
		}
		app.IconsInstalled = installed

		if app.Dir != in.Config.InstallDir {
			extName := filepath.Ext(p.Main.Path)
			app.IconFile = filepath.Join(app.Dir, "icon"+extName)
			if err := appimage.CopyIcon(p.Main.Path, app.IconFile); err != nil {
				app.IconFile = ""
			}
		}
	}

	// Launchers.
	in.report(Progress{Stage: StageEntry, Detail: app.Name})
	entries, err := desktop.WriteEntries(desktop.EntryParams{
		ID:          app.ID,
		Name:        app.Name,
		NameZhCN:    app.NameZhCN,
		Comment:     app.Comment,
		CommentZhCN: app.CommentZhCN,
		ExecPath:    finalPath,
		IconPath:    launcherIcon(app),
		WorkDir:     app.Dir,
		Categories:  app.Categories,
	}, desktopShortcut)
	if err != nil {
		return nil, err
	}
	app.DesktopFiles = entries

	if err := in.Registry.Upsert(app); err != nil {
		return nil, err
	}
	in.refreshCaches()
	in.report(Progress{Stage: StageDone, Detail: app.Name})
	return app, nil
}

// Install runs the full pipeline without confirmation, for automatic
// imports (startup scan of the install directory).
func (in *Installer) Install(sourcePath string) (*registry.App, error) {
	p, err := in.Prepare(sourcePath)
	if err != nil {
		return nil, err
	}
	app, err := in.Commit(p, in.Config.DesktopShortcut)
	if err != nil {
		p.Discard()
		return nil, err
	}
	return app, nil
}

func entryStartupWMClass(e *appimage.Entry) string {
	if e == nil {
		return ""
	}
	return e.StartupWMClass
}

// placeFile puts the source AppImage into its final place: one
// subdirectory of the install dir per app.
//
// Files already inside the install dir are moved (they live in the managed
// area, so there is no "original" to preserve). Files from outside are
// copied and the original is kept — the caller reports SourceKept so the
// UI can ask whether to delete it. The bool result tells whether the
// original file was kept.
func (in *Installer) placeFile(sourcePath string, app *registry.App) (bool, error) {
	// Update flow: the id is already registered, reuse its directory.
	old := in.Registry.ByID(app.ID)
	if old != nil {
		app.Dir = old.Dir
		if sameDir(sourcePath, old.Dir) {
			app.AppImage = sourcePath
			return false, nil // adopt: this file is the installed one
		}
	}

	// Already in the canonical per-app directory: adopt in place.
	if underDir(sourcePath, in.Config.InstallDir) && sameDir(sourcePath, app.Dir) {
		app.AppImage = sourcePath
		return false, nil
	}

	// Refuse to dump an app into an unrelated non-empty directory.
	if old == nil || old.Dir != app.Dir {
		if st, err := os.Stat(app.Dir); err == nil && st.IsDir() && !isEmptyDir(app.Dir) {
			return false, fmt.Errorf("%w: %s", ErrTargetExists, app.Dir)
		}
	}

	if err := os.MkdirAll(app.Dir, 0o755); err != nil {
		return false, err
	}
	dst := filepath.Join(app.Dir, filepath.Base(sourcePath))
	if _, err := os.Stat(dst); err == nil && dst != sourcePath {
		// A file with the same name is already in the target: replace it.
		if err := os.Remove(dst); err != nil {
			return false, err
		}
	}

	if underDir(sourcePath, in.Config.InstallDir) {
		// Inside the managed area: move into place and tidy the emptied
		// per-app subdirectory (never the install root itself).
		if err := moveFile(sourcePath, dst, in.Progress); err != nil {
			return false, err
		}
		app.AppImage = dst
		if oldDir := filepath.Dir(sourcePath); underDir(oldDir, in.Config.InstallDir) &&
			oldDir != in.Config.InstallDir && oldDir != app.Dir {
			removeDirIfEmpty(oldDir)
		}
	} else {
		// Outside: copy and keep the original; the UI asks about deleting
		// it once the install has succeeded.
		if err := copyFile(sourcePath, dst, in.Progress); err != nil {
			return false, err
		}
		app.AppImage = dst
	}

	// Update flow cleanup: drop the previous AppImage if it had another
	// name (it is the app's own managed file, not the user's original).
	if old != nil && old.AppImage != dst && filepath.Dir(old.AppImage) == old.Dir {
		_ = os.Remove(old.AppImage)
	}
	return app.AppImage != sourcePath, nil
}

// copyFile copies src to dst through a .part staging file, reporting
// progress. The source is left untouched.
func copyFile(src, dst string, progress ProgressFunc) error {
	sst, err := os.Stat(src)
	if err != nil {
		return err
	}
	staging := dst + ".part"
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(staging, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, sst.Mode().Perm())
	if err != nil {
		return err
	}
	total := sst.Size()
	done := int64(0)
	buf := make([]byte, 1<<20)
	for {
		n, rerr := in.Read(buf)
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				out.Close()
				os.Remove(staging)
				return werr
			}
			done += int64(n)
			if progress != nil {
				progress(Progress{Stage: StageMove, BytesDone: done, BytesTotal: total})
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			out.Close()
			os.Remove(staging)
			return rerr
		}
	}
	if err := out.Close(); err != nil {
		os.Remove(staging)
		return err
	}
	return os.Rename(staging, dst)
}

func isEmptyDir(dir string) bool {
	entries, err := os.ReadDir(dir)
	return err != nil || len(entries) == 0
}

func removeDirIfEmpty(dir string) {
	if isEmptyDir(dir) {
		_ = os.Remove(dir)
	}
}

// underDir reports whether path is dir or lives inside it.
func underDir(path, dir string) bool {
	if dir == "" {
		return false
	}
	rel, err := filepath.Rel(dir, path)
	if err != nil {
		return false
	}
	return rel == "." || (!strings.HasPrefix(rel, "..") && rel != "")
}

// uniqueID appends -2, -3, ... until the id is free in the registry.
func uniqueID(reg *registry.Registry, base string) string {
	if base == "" {
		base = "app"
	}
	id := base
	for i := 2; reg.ByID(id) != nil; i++ {
		id = fmt.Sprintf("%s-%d", base, i)
	}
	return id
}

func sameDir(path, dir string) bool {
	return filepath.Dir(path) == dir
}

// moveFile renames when possible, falling back to a byte-for-byte copy with
// progress (and a .part staging file) across devices.
func moveFile(src, dst string, progress ProgressFunc) error {
	sst, err := os.Stat(src)
	if err != nil {
		return err
	}
	if sst.IsDir() {
		return fmt.Errorf("cannot move a directory: %s", src)
	}

	if dev(src) == dev(dst) && dev(src) != 0 {
		return os.Rename(src, dst)
	}

	staging := dst + ".part"
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(staging, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, sst.Mode().Perm())
	if err != nil {
		return err
	}
	total := sst.Size()
	done := int64(0)
	buf := make([]byte, 1<<20)
	for {
		n, rerr := in.Read(buf)
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				out.Close()
				os.Remove(staging)
				return werr
			}
			done += int64(n)
			if progress != nil {
				progress(Progress{Stage: StageMove, BytesDone: done, BytesTotal: total})
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			out.Close()
			os.Remove(staging)
			return rerr
		}
	}
	if err := out.Close(); err != nil {
		os.Remove(staging)
		return err
	}
	if err := os.Rename(staging, dst); err != nil {
		os.Remove(staging)
		return err
	}
	return os.Remove(src)
}

// dev returns the device id of the path's containing filesystem (0 when
// unavailable, which skips the fast rename path).
func dev(path string) uint64 {
	dir := path
	if st, err := os.Stat(dir); err == nil && !st.IsDir() {
		dir = filepath.Dir(dir)
	}
	st, err := os.Stat(dir)
	if err != nil {
		return 0
	}
	return statDev(st.Sys())
}
