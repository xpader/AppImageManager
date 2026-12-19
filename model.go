package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"appimagemanager/internal/appimage"
	"appimagemanager/internal/config"
	"appimagemanager/internal/desktop"
	"appimagemanager/internal/manager"
	"appimagemanager/internal/registry"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// appRow is one list row: an installed app plus its decoded icon.
type appRow struct {
	rec    *registry.App
	visual iconVisual
}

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

	// ctx is the window context, captured when the view runs; nil in
	// tests that do not need toasts. All UI updates go through post.
	ctx       *ui.Context
	iconCache map[string]iconVisual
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
	_, cfgErr := os.Stat(config.Path())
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
		query:          ui.NewSignal(""),
		busy:           ui.NewSignal(""),
		dropHot:        ui.NewSignal(false),
		settingsOpen:   ui.NewSignal(false),
		deleteTarget:   ui.NewSignal[*registry.App](nil),
		firstRun:       ui.NewSignal(os.IsNotExist(cfgErr)),
		pendingSignal:  ui.NewSignal[*manager.Pending](nil),
		deleteOriginal: ui.NewSignal[*string](nil),
		iconCache:      map[string]iconVisual{},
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

// refreshRows rebuilds the list rows from the registry, reusing cached
// icon decodings. Main thread only.
func (m *appModel) refreshRows() {
	recs := m.reg.List()
	rows := make([]*appRow, len(recs))
	for i, rec := range recs {
		rows[i] = &appRow{rec: rec}
		key := iconCacheKey(rec.IconFile)
		if v, ok := m.iconCache[key]; ok {
			rows[i].visual = v
			continue
		}
		v := decodeIcon(rec.IconFile)
		m.iconCache[key] = v
		rows[i].visual = v
	}
	m.apps.Set(rows)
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
		hay := strings.ToLower(r.rec.Name + " " + r.rec.NameZhCN + " " + r.rec.ID + " " + r.rec.Dir)
		if strings.Contains(hay, q) {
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
				m.deleteOriginal.Set(&src)
				return // ask before the next pending dialog appears
			}
			m.showNextPending()
		})
	}()
}

// keepOriginal answers the delete question with "keep".
func (m *appModel) keepOriginal() {
	m.deleteOriginal.Set(nil)
	m.showNextPending()
}

// deleteOriginalConfirm answers the delete question with "delete".
func (m *appModel) deleteOriginalConfirm() {
	if p := m.deleteOriginal.Peek(); p != nil {
		path := *p
		if err := os.Remove(path); err != nil {
			m.toast("删除原文件失败：" + err.Error())
		} else {
			m.toast("已删除原文件")
		}
	}
	m.deleteOriginal.Set(nil)
	m.showNextPending()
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

// autoInstall installs without confirmation, for the startup scan.
// autoInstall installs without confirmation dialogs (still one toast per
// install), for imports the user explicitly requested. The desktop/icon
// cache refresh runs once after the whole batch instead of per install —
// a forced cache rebuild at startup makes desktops flicker.
func (m *appModel) autoInstall(paths []string) {
	if len(paths) == 0 {
		return
	}
	prev := m.inst.CacheRefresher
	m.inst.CacheRefresher = func() {}
	c := m.ctx
	go func() {
		for _, p := range paths {
			base := filepath.Base(p)
			c.Post(func() { m.busy.Set("正在安装 " + base + "…") })
			rec, err := m.inst.Install(p)
			c.Post(func() {
				m.busy.Set("")
				if err != nil {
					m.toast("安装失败：" + base + "\n" + err.Error())
				} else {
					m.refreshRows()
					m.toast("已安装 " + rec.Name)
				}
			})
		}
		m.inst.CacheRefresher = prev
		c.Post(func() {
			m.busy.Set("")
			m.refreshRows()
			desktop.RefreshCaches()
		})
	}()
}

// scanImport imports AppImages already sitting in the install directory,
// with a confirmation dialog per app (it is an explicit action).
func (m *appModel) scanImport() {
	items := manager.ScanNew(m.cfg.InstallDir, m.reg)
	if len(items) == 0 {
		m.toast("安装目录里没有发现新的 AppImage")
		return
	}
	paths := make([]string, len(items))
	for i, it := range items {
		paths[i] = it.Path
	}
	m.installFiles(paths)
}

// startupScan migrates root-level installs into the per-app layout, then
// reports unmanaged AppImages for import. It deliberately does not install
// anything by itself: on a fresh system a first launch would otherwise
// rewrite launchers, install icons and rebuild caches unprompted.
func (m *appModel) startupScan() {
	if moved, err := manager.EnsureLayout(m.cfg.InstallDir, m.reg); err == nil && len(moved) > 0 {
		m.post(func() {
			m.refreshRows()
			m.toast(fmt.Sprintf("已将 %d 个应用整理到各自子目录", len(moved)))
		})
	}
	items := manager.ScanNew(m.cfg.InstallDir, m.reg)
	if len(items) == 0 {
		return
	}
	paths := make([]string, len(items))
	for i, it := range items {
		paths[i] = it.Path
	}
	m.post(func() {
		m.ctx.ToastAction(
			fmt.Sprintf("发现 %d 个未管理的 AppImage", len(items)),
			"导入",
			func() { m.autoInstall(paths) },
		)
	})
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
