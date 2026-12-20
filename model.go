package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"appimagemanager/internal/appimage"
	"appimagemanager/internal/config"
	"appimagemanager/internal/manager"
	"appimagemanager/internal/registry"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// appRow is one list row: an app managed by AppImageManager (rec set) or
// a foreign AppImage found in the install directory (foreign set) that is
// display-only until the user explicitly installs it.
type appRow struct {
	rec     *registry.App // managed app; nil for foreign images
	path    string        // foreign image file path
	dir     string        // foreign image's directory
	name    string        // display name (foreign: filename heuristic)
	version string
	size    int64
	foreign bool
	visual  iconVisual
}

// deletePhase is the state of the optional "delete original file" action
// in the post-install dialog.
type deletePhase int

const (
	deleteReady deletePhase = iota // shows "删除原文件"
	deleteBusy                     // "删除中"
	deleteDone                     // "原文件已删除"
)

// appModel is the state the window shows, in signals, plus the services it
// drives. Signals change only on the main thread (handlers and posts).
type appModel struct {
	cfg *config.Config
	reg *registry.Registry

	inst *manager.Installer
	unin *manager.Uninstaller

	apps         *ui.Signal[[]*appRow]
	query        *ui.Signal[string]
	busy         *ui.Signal[string]
	dropHot      *ui.Signal[bool]
	settingsOpen *ui.Signal[bool]
	deleteTarget *ui.Signal[*registry.App]
	firstRun     *ui.Signal[bool]
	// pendingSignal shows the confirm dialog for the head of pendingQueue.
	pendingSignal *ui.Signal[*manager.Pending]
	// deleteOriginal asks whether to delete the original AppImage after a
	// copy-based install; nil while no question is open.
	deleteOriginal *ui.Signal[*string]
	// deletePhase tracks the optional delete action inside the
	// post-install dialog.
	deletePhase *ui.Signal[deletePhase]

	// ctx is the window context, captured when the view runs; nil in
	// tests that do not need toasts. All UI updates go through post.
	ctx       *ui.Context
	iconCache map[string]iconVisual
	// foreignIcons caches lazily-extracted icons for foreign AppImages,
	// keyed by file path; foreignIconSeen marks paths already attempted.
	foreignIcons    map[string]iconVisual
	foreignIconSeen map[string]bool
	// scanStarted guards startupScan against the watch re-running it.
	scanStarted bool
	// pendingQueue holds prepared installs waiting for the dialog.
	pendingQueue []*manager.Pending
}

// newAppModel loads config and registry and prepares the model. Icon files
// are decoded lazily by refreshRows.
func newAppModel() (*appModel, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	reg, err := registry.Load()
	if err != nil {
		return nil, err
	}
	cfgPath, err := config.Path()
	if err != nil {
		return nil, err
	}
	_, cfgErr := os.Stat(cfgPath)
	m := &appModel{
		cfg: cfg,
		reg: reg,
		apps: ui.NewSignalFunc([]*appRow{}, func(a, b []*appRow) bool {
			if len(a) != len(b) {
				return false
			}
			for i := range a {
				if a[i] != b[i] {
					return false
				}
			}
			return true
		}),
		query:           ui.NewSignal(""),
		busy:            ui.NewSignal(""),
		dropHot:         ui.NewSignal(false),
		settingsOpen:    ui.NewSignal(false),
		deleteTarget:    ui.NewSignal[*registry.App](nil),
		firstRun:        ui.NewSignal(os.IsNotExist(cfgErr)),
		pendingSignal:   ui.NewSignal[*manager.Pending](nil),
		deleteOriginal:  ui.NewSignal[*string](nil),
		deletePhase:     ui.NewSignal(deleteReady),
		iconCache:       map[string]iconVisual{},
		foreignIcons:    map[string]iconVisual{},
		foreignIconSeen: map[string]bool{},
	}
	m.inst = &manager.Installer{Config: cfg, Registry: reg}
	m.unin = &manager.Uninstaller{Registry: reg, InstallDir: cfg.InstallDir}
	return m, nil
}

// post runs fn on the main thread; a no-op before the view has run.
func (m *appModel) post(fn func()) {
	if m.ctx != nil {
		m.ctx.Post(fn)
	}
}

// toast shows a transient message; a no-op without a window context.
func (m *appModel) toast(msg string) {
	if m.ctx != nil {
		m.ctx.Toast(msg)
	}
}

// refreshRows rebuilds the list rows from the registry (managed apps,
// with decoded icons) plus the install directory scan (foreign AppImages,
// display-only, filename-derived metadata). Main thread only.
func (m *appModel) refreshRows() {
	recs := m.reg.List()
	rows := make([]*appRow, 0, len(recs)+4)
	for _, rec := range recs {
		row := &appRow{rec: rec, name: rec.Name, dir: rec.Dir, size: rec.SizeBytes}
		key := iconCacheKey(rec.IconFile)
		if v, ok := m.iconCache[key]; ok {
			row.visual = v
		} else {
			v := decodeIcon(rec.IconFile)
			m.iconCache[key] = v
			row.visual = v
		}
		rows = append(rows, row)
	}
	for _, it := range manager.ScanNew(m.cfg.InstallDir, m.reg) {
		name, version := appimage.SplitNameVersion(filepath.Base(it.Path))
		row := &appRow{
			foreign: true,
			path:    it.Path,
			dir:     filepath.Dir(it.Path),
			name:    name,
			version: version,
			size:    it.Size,
		}
		if v, ok := m.foreignIcons[it.Path]; ok {
			row.visual = v
		} else {
			m.requestForeignIcon(it.Path)
		}
		rows = append(rows, row)
	}
	m.apps.Set(rows)
}

// requestForeignIcon lazily extracts a foreign AppImage's icon in the
// background and refreshes the list when done. It never modifies the
// foreign file (no executable bit is set), so a non-executable image keeps
// the placeholder. Each path is attempted once per run.
func (m *appModel) requestForeignIcon(path string) {
	if m.ctx == nil || m.foreignIconSeen[path] {
		return
	}
	m.foreignIconSeen[path] = true
	c := m.ctx
	go func() {
		icon, err := appimage.ExtractIcon(path)
		if err != nil {
			return
		}
		v := decodeIcon(icon.Path)
		icon.Cleanup()
		c.Post(func() {
			m.foreignIcons[path] = v
			m.refreshRows()
		})
	}()
}

// filtered applies the search query to the current rows.
func (m *appModel) filtered() []*appRow {
	rows := m.apps.Get()
	q := strings.ToLower(strings.TrimSpace(m.query.Get()))
	if q == "" {
		return rows
	}
	var out []*appRow
	for _, r := range rows {
		var hay string
		if r.rec != nil {
			hay = r.rec.Name + " " + r.rec.NameZhCN + " " + r.rec.ID + " " + r.rec.Dir
		} else {
			hay = r.name + " " + r.path
		}
		if strings.Contains(strings.ToLower(hay), q) {
			out = append(out, r)
		}
	}
	return out
}

// installFiles prepares every AppImage among the given paths and opens the
// confirmation dialog for them, one after another. Runs on a goroutine.
func (m *appModel) installFiles(paths []string) {
	var targets []string
	for _, p := range paths {
		if appimage.LooksLikeAppImage(p) {
			targets = append(targets, p)
		}
	}
	if len(targets) == 0 {
		m.toast("没有可安装的 .AppImage 文件")
		return
	}
	if m.busy.Peek() != "" {
		m.toast("已有任务进行中，请稍候")
		return
	}

	c := m.ctx
	go func() {
		var queue []*manager.Pending
		for _, p := range targets {
			base := filepath.Base(p)
			c.Post(func() { m.busy.Set("正在读取 " + base + "…") })
			pend, err := m.inst.Prepare(p)
			c.Post(func() {
				m.busy.Set("")
				if err != nil {
					m.toast("无法安装 " + base + "：" + err.Error())
					return
				}
				queue = append(queue, pend)
			})
		}
		c.Post(func() {
			m.busy.Set("")
			m.pendingQueue = append(m.pendingQueue, queue...)
			if m.pendingSignal.Peek() == nil {
				m.showNextPending()
			}
		})
	}()
}

// chooseFiles opens the native file picker and queues what was chosen.
func (m *appModel) chooseFiles() {
	if m.ctx == nil {
		return
	}
	if m.busy.Peek() != "" {
		m.toast("已有任务进行中，请稍候")
		return
	}
	c := m.ctx
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Title: "选择 AppImage",
			Filters: []mygo.FileFilter{{
				Name:       "AppImage",
				Extensions: []string{"appimage"},
			}},
			Multiple: true,
		})
		if err != nil || len(paths) == 0 {
			return
		}
		c.Post(func() { m.installFiles(paths) })
	}()
}

// showNextPending opens the confirm dialog for the next queued install.
func (m *appModel) showNextPending() {
	if len(m.pendingQueue) == 0 {
		m.pendingSignal.Set(nil)
		return
	}
	m.pendingSignal.Set(m.pendingQueue[0])
}

// confirmPending installs the pending app the dialog showed. When the
// original file was copied (kept), the delete question is asked before any
// further pending install shows.
func (m *appModel) confirmPending(desktopShortcut bool) {
	if len(m.pendingQueue) == 0 {
		return
	}
	p := m.pendingQueue[0]
	m.pendingQueue = m.pendingQueue[1:]
	m.pendingSignal.Set(nil)

	c := m.ctx
	go func() {
		c.Post(func() { m.busy.Set("正在安装 " + p.App.Name + "…") })
		rec, err := m.inst.Commit(p, desktopShortcut)
		c.Post(func() {
			m.busy.Set("")
			if err != nil {
				p.Discard()
				m.toast("安装失败：" + err.Error())
				m.showNextPending()
				return
			}
			m.refreshRows()
			m.toast("已安装 " + rec.Name)
			if p.SourceKept && p.Source != "" {
				src := p.Source
				m.deletePhase.Set(deleteReady)
				m.deleteOriginal.Set(&src)
				return // ask before the next pending dialog appears
			}
			m.showNextPending()
		})
	}()
}

// dismissInstalled closes the post-install dialog and shows the next
// pending install (if any).
func (m *appModel) dismissInstalled() {
	m.deleteOriginal.Set(nil)
	m.deletePhase.Set(deleteReady)
	m.showNextPending()
}

// deleteOriginalNow deletes the kept original AppImage asynchronously,
// moving the dialog's action through "删除中" then "原文件已删除".
func (m *appModel) deleteOriginalNow() {
	p := m.deleteOriginal.Peek()
	if p == nil || *p == "" || m.deletePhase.Peek() != deleteReady {
		return
	}
	path := *p
	m.deletePhase.Set(deleteBusy)
	if m.ctx == nil {
		// No window (tests without a view): delete synchronously.
		if err := os.Remove(path); err != nil {
			m.deletePhase.Set(deleteReady)
		} else {
			m.deletePhase.Set(deleteDone)
		}
		return
	}
	c := m.ctx
	go func() {
		err := os.Remove(path)
		c.Post(func() {
			if err != nil {
				m.deletePhase.Set(deleteReady)
				m.toast("删除原文件失败：" + err.Error())
				return
			}
			m.deletePhase.Set(deleteDone)
		})
	}()
}

// cancelPending drops the pending app the dialog showed.
func (m *appModel) cancelPending() {
	if len(m.pendingQueue) == 0 {
		return
	}
	p := m.pendingQueue[0]
	m.pendingQueue = m.pendingQueue[1:]
	p.Discard()
	m.pendingSignal.Set(nil)
	m.showNextPending()
}

// scanImport re-scans the install directory and refreshes the list.
// Foreign AppImages appear display-only with a badge; scanning never
// installs or modifies anything.
func (m *appModel) scanImport() {
	m.refreshRows()
	foreign := len(manager.ScanNew(m.cfg.InstallDir, m.reg))
	if foreign > 0 {
		m.toast(fmt.Sprintf("发现 %d 个未托管的 AppImage（仅展示；拖入或点“安装”可纳入管理）", foreign))
		return
	}
	m.toast("安装目录里没有未托管的 AppImage")
}

// startupScan migrates installs made by AppImageManager itself into the
// unified layout, then refreshes the list. Foreign AppImages are
// display-only: nothing outside the registry is ever installed, modified
// or processed at startup.
func (m *appModel) startupScan() {
	if moved, err := manager.EnsureLayout(m.cfg.InstallDir, m.reg); err == nil && len(moved) > 0 {
		m.post(func() {
			m.refreshRows()
			m.toast(fmt.Sprintf("已将 %d 个应用整理到各自子目录", len(moved)))
		})
		return
	}
	m.post(func() { m.refreshRows() })
}

// requestDelete opens the uninstall confirmation for an app.
func (m *appModel) requestDelete(rec *registry.App) {
	if pids := manager.RunningPIDs(rec.AppImage); len(pids) > 0 {
		m.toast(fmt.Sprintf("%s 正在运行（pid %d），请先退出再卸载", rec.Name, pids[0]))
		return
	}
	m.deleteTarget.Set(rec)
}

// doDelete uninstalls the app on a goroutine.
func (m *appModel) doDelete(rec *registry.App, deleteData bool) {
	m.deleteTarget.Set(nil)
	if m.busy.Peek() != "" {
		m.toast("已有任务进行中，请稍候")
		return
	}
	c := m.ctx
	go func() {
		c.Post(func() { m.busy.Set("正在卸载 " + rec.Name + "…") })
		removed, err := m.unin.Uninstall(rec, deleteData)
		c.Post(func() {
			m.busy.Set("")
			if err != nil {
				m.toast("卸载失败：" + err.Error())
				return
			}
			m.refreshRows()
			msg := "已卸载 " + rec.Name
			if len(removed) > 0 {
				msg += "（含应用数据）"
			}
			m.toast(msg)
		})
	}()
}

// launch starts the app detached from the manager.
// launchForeign starts a foreign (unmanaged) AppImage directly. The file
// is never modified.
func (m *appModel) launchForeign(r *appRow) {
	if err := manager.LaunchFile(r.path); err != nil {
		m.toast("启动失败：" + err.Error())
	}
}

// installForeign runs the explicit install flow (Prepare → confirm
// dialog → Commit) for a foreign AppImage shown in the list.
func (m *appModel) installForeign(r *appRow) {
	m.installFiles([]string{r.path})
}

// revealForeign opens a foreign image's directory in the file manager.
func (m *appModel) revealForeign(r *appRow) {
	if m.ctx != nil {
		m.ctx.OpenURL("file://" + r.dir)
	}
}

func (m *appModel) launch(rec *registry.App) {
	if err := manager.Launch(rec); err != nil {
		m.toast("启动失败：" + err.Error())
	}
}

// revealDir opens the app directory in the file manager.
func (m *appModel) revealDir(rec *registry.App) {
	if m.ctx != nil {
		m.ctx.OpenURL("file://" + rec.Dir)
	}
}

// saveSettings persists the settings dialog values.
func (m *appModel) saveSettings(dir string, desktopShortcut bool) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		m.toast("安装目录不能为空")
		return
	}
	m.cfg.InstallDir = dir
	m.cfg.DesktopShortcut = desktopShortcut
	if err := m.cfg.Save(); err != nil {
		m.toast("保存设置失败：" + err.Error())
		return
	}
	m.unin.InstallDir = dir
	m.settingsOpen.Set(false)
	m.refreshRows()
	m.toast("设置已保存")
}

// displayName picks the name the desktop environment will show for the
// app: launchers carry Name and Name[zh_CN], and a Chinese-locale desktop
// shows the latter — so the UI shows it too, keeping every surface
// consistent with the shortcut.
func displayName(name, nameZh string) string {
	if localeIsChinese() && nameZh != "" {
		return nameZh
	}
	if name != "" {
		return name
	}
	return nameZh
}

// localeIsChinese reports whether the session language is Chinese, by the
// same environment variables the desktop uses to pick Name[zh_CN].
func localeIsChinese() bool {
	for _, v := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if s := os.Getenv(v); s != "" {
			return strings.HasPrefix(strings.ToLower(s), "zh")
		}
	}
	return false
}

// fmtBytes renders a byte count for the confirm dialog.
func fmtBytes(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
