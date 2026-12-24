package main

import (
	"appimagemanager/internal/manager"
	"appimagemanager/internal/registry"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	pageStyle = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Padding(16), s.Gap(12))

	dropZoneStyle = s.Of(
		s.Width(s.Fill), s.Padding(18), s.Radius(12),
		s.Align(s.Center), s.Justify(s.Center), s.Gap(6),
		s.BorderWidth(1.5), s.BorderStyle(s.Dashed), s.BorderColor(s.Palette.Border),
	)
	dropZoneHot = s.Of(
		s.Width(s.Fill), s.Padding(18), s.Radius(12),
		s.Align(s.Center), s.Justify(s.Center), s.Gap(6),
		s.BorderWidth(2), s.BorderStyle(s.Dashed), s.BorderColor(s.Palette.Accent),
		s.Background(s.Palette.SurfaceHover),
	)

	muted      = s.TextColor(s.Palette.TextMuted)
	mutedSmall = s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
	rowStyle   = s.Of(s.Align(s.Center), s.Gap(10), s.Padding(6, 8), s.Radius(8))
	titleStyle = s.Of(s.FontSize(20), s.FontWeight(s.Bold))

	smallButton = s.Height(30)
)

const repoURL = "https://github.com/xpader/AppImageManager"

// view makes the window's interface. It runs once, as the window opens.
func (m *appModel) view() {
	m.ctx = ui.Current()
	ui.Column().Style(pageStyle).Children(func() {
		m.dropZone()
		m.toolbar()
		m.list()
		m.statusBar()
	})
	m.deleteDialog()
	m.settingsDialog()
	m.installConfirmDialog()
	m.deleteOriginalDialog()

	// First run: open settings once; migrate + scan in the background.
	// Writes belong in a Watch's apply, not an effect body.
	ui.Watch(func() bool { return m.firstRun.Get() }, func(first bool, _ bool) {
		if first {
			m.firstRun.Set(false)
			m.settingsOpen.Set(true)
		}
		if !m.scanStarted {
			m.scanStarted = true
			m.refreshRows() // show what the registry already knows
			go m.startupScan()
		}
	})
}

// dropZone is the area users drag AppImages onto, or click to pick files.
func (m *appModel) dropZone() {
	ui.Column().Style(s.Dynamic(func() s.Attr {
		if m.dropHot.Get() {
			return dropZoneHot
		}
		return dropZoneStyle
	})).
		OnFileDragOver(m.dropHot.Set).
		OnFileDrop(func(files []string) { m.installFiles(files) }).
		OnClick(func() { m.chooseFiles() }).
		Children(func() {
			ui.Icon(glyphDownload).Style(s.Width(22), s.Height(22), s.TextColor(s.Palette.TextMuted))
			ui.Text("安装 AppImage").Style(s.Of(s.FontSize(15), s.FontWeight(s.Medium)))
			ui.Text("拖入文件，或点击选择").Style(mutedSmall)
		})
}

// toolbar holds the search field and the scan / settings buttons.
func (m *appModel) toolbar() {
	ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Align(s.Center))).Children(func() {
		ui.SearchField(m.query).Placeholder("搜索应用").Label("搜索").Style(s.Grow(1))
		ui.Button("").Label("扫描").Children(func() {
			ui.Icon(glyphRefresh)
			ui.Text("扫描").Style(s.NoWrap(true))
		}).OnClick(func() { m.scanImport() })
		ui.Button("").Label("设置").Children(func() {
			ui.Icon(glyphSettings)
			ui.Text("设置").Style(s.NoWrap(true))
		}).OnClick(func() { m.settingsOpen.Set(true) })
	})
}

// list shows the installed apps, or an empty state.
func (m *appModel) list() {
	ui.Show(func() bool { return len(m.apps.Get()) == 0 },
		func() {
			ui.Column().Style(s.Of(s.Width(s.Fill), s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(6))).Children(func() {
				ui.Icon(glyphApp).Style(s.Width(40), s.Height(40), s.TextColor(s.Palette.TextMuted))
				ui.Text("还没有已安装的应用").Style(muted)
				ui.Text("把 .AppImage 文件拖到上方即可安装").Style(mutedSmall)
			})
		},
		func() {
			ui.List(func() []*appRow { return m.filtered() },
				func(r *appRow) string { return r.rowKey() },
				func(r *appRow, _ ui.ListRow) { m.appRowView(r) },
			).RowLabel(func(r *appRow) string { return r.rowLabel() }).
				OnActivate(func(r *appRow) {
					if r.foreign {
						m.launchForeign(r)
						return
					}
					m.launch(r.rec)
				}).
				Style(s.Grow(1))
		})
}

// appRowView renders one list row: a managed app or a foreign,
// display-only AppImage.
func (m *appModel) appRowView(r *appRow) {
	ui.Row().Style(rowStyle).Children(func() {
		if r.foreign {
			m.foreignRowView(r)
			return
		}

		m.iconView(r, 36)

		title := displayName(r.rec.Name, r.rec.NameZhCN)
		if r.rec.Version != "" {
			title += "  " + r.rec.Version
		}
		ui.Column().Style(s.Of(s.Grow(1), s.Gap(2))).Children(func() {
			ui.Text(title).Style(s.Of(s.NoWrap(true), s.MaxLines(1)))
			ui.Text(r.rec.Dir).Style(s.Of(mutedSmall, s.NoWrap(true), s.MaxLines(1)))
		})

		ui.Row().Style(s.Of(s.Gap(6), s.Align(s.Center))).Children(func() {
			ui.Button("").Label("启动").Children(func() { ui.Icon(glyphPlay) }).
				Style(smallButton).
				OnClick(func() { m.launch(r.rec) })
			ui.Button("").Label("目录").Children(func() { ui.Icon(glyphFolder) }).
				Style(smallButton).
				OnClick(func() { m.revealDir(r.rec) })
			ui.Button("").Label("卸载").Children(func() { ui.Icon(glyphTrash) }).
				Style(s.Of(smallButton, s.TextColor(s.Palette.Danger))).
				OnClick(func() { m.requestDelete(r.rec) })
		})
	})
}

// foreignRowView renders an AppImage found in the install directory that
// AppImageManager did not install: display-only, with an explicit install
// button. Launching never modifies the file.
func (m *appModel) foreignRowView(r *appRow) {
	m.iconView(r, 36)

	ui.Column().Style(s.Of(s.Grow(1), s.Gap(2))).Children(func() {
		ui.Row().Style(s.Of(s.Gap(8), s.Align(s.Center))).Children(func() {
			ui.Text(r.name).Style(s.Of(s.NoWrap(true), s.MaxLines(1)))
			ui.Badge("未托管")
		})
		ui.Text(r.path).Style(s.Of(mutedSmall, s.NoWrap(true), s.MaxLines(1)))
	})

	ui.Row().Style(s.Of(s.Gap(6), s.Align(s.Center))).Children(func() {
		ui.PrimaryButton("安装").Style(smallButton).
			OnClick(func() { m.installForeign(r) })
		ui.Button("").Label("启动").Children(func() { ui.Icon(glyphPlay) }).
			Style(smallButton).
			OnClick(func() { m.launchForeign(r) })
		ui.Button("").Label("目录").Children(func() { ui.Icon(glyphFolder) }).
			Style(smallButton).
			OnClick(func() { m.revealForeign(r) })
	})
}

// rowKey is the ui.List identity: managed apps by id, foreign images by
// file path (prefixed so a foreign row can never collide with a managed
// one).
func (r *appRow) rowKey() string {
	if r.foreign {
		return "foreign:" + r.path
	}
	return "app:" + r.rec.ID
}

// rowLabel is the accessibility label of a row.
func (r *appRow) rowLabel() string {
	if r.foreign {
		return r.name + "（未托管）"
	}
	return displayName(r.rec.Name, r.rec.NameZhCN)
}

// iconView shows the app icon or the fallback glyph.
func (m *appModel) iconView(r *appRow, size float32) {
	switch {
	case r.visual.svg != nil:
		ui.Image(r.visual.svg).Style(s.Width(size), s.Height(size))
	case r.visual.bitmap != nil:
		ui.Image(r.visual.bitmap).Fit(ui.Contain).Style(s.Width(size), s.Height(size))
	default:
		ui.Icon(glyphApp).Style(s.Width(size), s.Height(size), s.TextColor(s.Palette.TextMuted))
	}
}

// appVersion is the version shown in the footer.
func appVersion() string {
	if v := mygo.App.Version(); v != "" {
		return v
	}
	return "dev"
}

// statusBar shows progress while busy, otherwise the centered version footer
// whose app name links to the project's GitHub page.
func (m *appModel) statusBar() {
	ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(6), s.Align(s.Center), s.Justify(s.Center), s.Padding(4, 2))).Children(func() {
		ui.Show(func() bool { return m.busy.Get() != "" },
			func() {
				ui.Spinner()
				ui.Text(func() string { return m.busy.Get() }).Style(muted)
			},
			func() {
				ui.Link("AppImageManager", repoURL).Style(s.FontSize(11))
				ui.Text("v" + appVersion()).Style(mutedSmall)
			})
	})
}

// deleteDialog confirms an uninstall, offering data cleanup when the
// manager detected config/cache directories for the app.
func (m *appModel) deleteDialog() {
	ui.DialogFor(m.deleteTarget, func(rec *registry.App, panel ui.Element) {
		panel.Label("卸载")
		deleteData := ui.NewSignal(false)
		ui.Column().Style(s.Of(s.Gap(12))).Children(func() {
			ui.Textf("卸载 %s？", displayName(rec.Name, rec.NameZhCN)).Style(s.FontWeight(s.Bold))
			ui.Text(rec.Dir).Style(mutedSmall)
			ui.Show(func() bool { return len(rec.DataDirs) > 0 },
				func() {
					ui.Column().Style(s.Of(s.Gap(4))).Children(func() {
						ui.Text("检测到应用数据目录：").Style(muted)
						for _, d := range rec.DataDirs {
							ui.Text("• " + d).Style(mutedSmall)
						}
						ui.Checkbox(deleteData, "同时删除应用数据（配置、缓存）").Style(s.Padding(4, 0, 0, 0))
					})
				},
				func() {
					ui.Text("将删除 AppImage、启动器和图标。").Style(muted)
				})
			ui.Row().Style(s.Of(s.Gap(8), s.Justify(s.End))).Children(func() {
				ui.Button("取消").OnClick(func() { m.deleteTarget.Set(nil) })
				ui.PrimaryButton("确认卸载").OnClick(func() { m.doDelete(rec, deleteData.Peek()) })
			})
		})
	})
}

// installConfirmDialog asks for confirmation before an AppImage dropped in
// (or imported by the scan button) is installed: icon and name on top,
// details in a card below.
func (m *appModel) installConfirmDialog() {
	ui.DialogFor(m.pendingSignal, func(p *manager.Pending, panel ui.Element) {
		panel.Label("安装应用")
		app := p.App
		desktop := ui.NewSignal(m.cfg.DesktopShortcut)

		infoCard := s.Of(s.Width(s.Fill), s.Gap(7), s.Padding(12, 14),
			s.Radius(10), s.Background(s.Palette.SurfaceHover), s.Overflow(s.Clip))
		infoRowStyle := s.Of(s.Gap(12), s.Align(s.Start), s.Width(s.Fill))
		infoLabel := s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Width(58))
		infoValue := s.Of(s.FontSize(12), s.Grow(1))
		infoRow := func(label, value string) {
			ui.Row().Style(infoRowStyle).Children(func() {
				ui.Text(label).Style(infoLabel)
				ui.Text(value).Style(infoValue)
			})
		}

		ui.Column().Style(s.Of(s.Width(400), s.Gap(16), s.Align(s.Center))).Children(func() {
			ui.Text("安装").Style(s.Of(s.FontSize(15), s.FontWeight(s.Bold), s.TextAlign(s.Center)))
			m.pendingIconView(p, 72)
			ui.Text(displayName(app.Name, app.NameZhCN)).Style(s.Of(s.FontSize(17), s.FontWeight(s.Bold), s.TextAlign(s.Center)))

			ui.Column().Style(infoCard).Children(func() {
				if app.Version != "" {
					infoRow("版本", app.Version)
				}
				infoRow("大小", fmtBytes(app.SizeBytes))
				infoRow("来源", p.Source)
				infoRow("安装到", app.Dir)
			})

			ui.Row().Style(s.Of(s.Width(s.Fill))).Children(func() {
				ui.Checkbox(desktop, "同时创建桌面快捷方式")
			})

			ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Justify(s.End))).Children(func() {
				ui.Button("取消").OnClick(func() { m.cancelPending() })
				ui.PrimaryButton("确认安装").OnClick(func() { m.confirmPending(desktop.Peek()) })
			})
		})
	})
}

// pendingIconView shows the extracted icon of a pending install.
func (m *appModel) pendingIconView(p *manager.Pending, size float32) {
	if p.Main == nil {
		ui.Icon(glyphApp).Style(s.Width(size), s.Height(size), s.TextColor(s.Palette.TextMuted))
		return
	}
	key := iconCacheKey(p.Main.Path)
	v, ok := m.iconCache[key]
	if !ok {
		v = decodeIcon(p.Main.Path)
		m.iconCache[key] = v
	}
	switch {
	case v.svg != nil:
		ui.Image(v.svg).Style(s.Width(size), s.Height(size))
	case v.bitmap != nil:
		ui.Image(v.bitmap).Fit(ui.Contain).Style(s.Width(size), s.Height(size))
	default:
		ui.Icon(glyphApp).Style(s.Width(size), s.Height(size), s.TextColor(s.Palette.TextMuted))
	}
}

// deleteOriginalDialog acknowledges a completed install and offers to
// delete the kept original as an optional, subtle action.
func (m *appModel) deleteOriginalDialog() {
	ui.DialogFor(m.deleteOriginal, func(src *string, panel ui.Element) {
		panel.Label("安装完成")
		if src == nil {
			return
		}
		ui.Column().Style(s.Of(s.Gap(12), s.Width(440))).Children(func() {
			ui.Text("安装完成").Style(s.Of(s.FontSize(16), s.FontWeight(s.Bold)))
			ui.Text(*src).Style(mutedSmall)
			ui.Row().Style(s.Of(s.Gap(8), s.Justify(s.End), s.Align(s.Center))).Children(func() {
				m.deleteOriginalAction()
				ui.PrimaryButton("好的").OnClick(func() { m.dismissInstalled() })
			})
		})
	})
}

// deleteOriginalAction is the optional "delete the kept original" button: a
// plain-text link that tints on hover, turning into "删除中" then
// "原文件已删除" once clicked.
func (m *appModel) deleteOriginalAction() ui.Element {
	return ui.Button(func() string {
		switch m.deletePhase.Get() {
		case deleteBusy:
			return "删除中"
		case deleteDone:
			return "原文件已删除"
		default:
			return "删除原文件"
		}
	}).Style(s.Of(
		s.Background(s.Transparent),
		s.BorderWidth(0),
		s.Padding(6, 10),
		s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
	)).OnClick(func() { m.deleteOriginalNow() })
}

// settingsDialog edits the install directory and shortcut behavior.
func (m *appModel) settingsDialog() {
	ui.Dialog(m.settingsOpen, func(panel ui.Element) {
		panel.Label("设置")
		dir := ui.NewSignal(m.cfg.InstallDir)
		desktop := ui.NewSignal(m.cfg.DesktopShortcut)
		c := ui.Current()

		ui.Column().Style(s.Of(s.Gap(12), s.Width(420))).Children(func() {
			ui.Text("设置").Style(titleStyle)
			ui.Row().Style(s.Of(s.Gap(8), s.Align(s.Center))).Children(func() {
				ui.TextInput(dir).Label("安装目录").Style(s.Grow(1))
				ui.Button("选择…").OnClick(func() {
					go func() {
						paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
							Title:       "选择安装目录",
							DefaultPath: dir.Peek(),
							Directory:   true,
						})
						if err != nil || len(paths) == 0 {
							return
						}
						chosen := paths[0]
						c.Post(func() { dir.Set(chosen) })
					}()
				})
			})
			ui.Checkbox(desktop, "安装时同时创建桌面快捷方式")
			ui.Row().Style(s.Of(s.Gap(8), s.Justify(s.End))).Children(func() {
				ui.Button("取消").OnClick(func() { m.settingsOpen.Set(false) })
				ui.PrimaryButton("保存").OnClick(func() { m.saveSettings(dir.Peek(), desktop.Peek()) })
			})
		})
	})
}
