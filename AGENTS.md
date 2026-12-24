# AGENTS.md

给在本仓库工作的 AI 编码代理的指南。

## 项目概述

AppImageManager：基于 [MyGo](https://github.com/egoist/mygo) 原生 UI 的 Linux AppImage 管理器（纯 Go、无 cgo、无 WebView）。

核心承诺：**拖入即装好**（复制到安装目录、图标入主题、生成启动器），**卸载即清干净**（按 registry 精确反向删除）。目标桌面环境：Cinnamon/X11（中文 locale，桌面目录为 `~/桌面`）。

## 协作红线

- **用户没有主动提出提交/推送时，坚决不要自行 `git commit` 或 `git push`（包括顺手打 tag / 推 tag）。** 即使改动完成、测试全绿，也只停在本地工作区，等用户明确指示。
- **提交与推送各自独立，严格按用户说的做**：用户只说「提交」就只 `git commit`，没提推送就不要 `git push`；只有用户明确说「推送」（或「提交并推送」）才执行推送。
- **提交/推送是一次性的**：即使用户之前提过并已执行，之后的修改也不要自动提交/推送；每次都必须等用户对当前这批改动重新明确要求。

## 常用命令

```sh
export PATH=$HOME/.local/go/bin:$HOME/go/bin:$PATH   # 本机 Go 安装位置

go run .                        # 运行
go tool mygo dev                # 开发模式（热重载）
CGO_ENABLED=0 go test ./... -count=1   # 全量测试（必须全绿才能交付）
go tool mygo vet .              # MyGo UI 静态检查（信号误用等）
gofmt -w .                      # 格式化

# 真实 AppImage 端到端（复制 → 安装 → 卸载，全部在临时目录）
AIM_E2E_APPIMAGE=~/Apps/LocalSend/LocalSend-1.19.0-linux-x86-64.AppImage \
  go test ./internal/manager/ -run E2E -v

# GUI 自动化驱动（真实窗口）
go build -tags e2e -o /tmp/appimagemanager-e2e .
MYGO_AUTOMATION=/tmp/aim.sock /tmp/appimagemanager-e2e &
go install github.com/egoist/mygo/plugins/automation/cmd/mygo-automation
mygo-automation open --socket /tmp/aim.sock && mygo-automation snapshot

# 发布打包（AppImage，唯一发行格式）
./scripts/build-appimage.sh     # 产物: build/linux-amd64/AppImageManager-<版本>-<架构>.AppImage
                                # 需 squashfs-tools；GitHub 不可达时 AIM_PROXY=http://127.0.0.1:7890

# 发布流程
# 1. 改 mygo.json 的 version → ./scripts/build-appimage.sh
# 2. git tag vX.Y.Z && git push --tags
# 3. 在 GitHub Release 页面上传唯一的 AppImage 产物（二进制不进 git 仓库）
```

改 UI 前先读 MyGo 自带代理指南：`go tool mygo skills`（`maintenance` / `automation`）。

## 架构

```
main.go / model.go / view.go / icons.go   UI 层：信号驱动视图 + 命令编排
internal/xdg/        XDG 目录（DesktopDir 解析 ~/.config/user-dirs.dirs）
internal/config/     设置（~/.config/AppImageManager/config.json，MyGo PathUserData）
internal/appimage/   检测/定向提取/内嵌 .desktop 解析/图标收集
internal/desktop/    .desktop 生成、hicolor 图标安装、缓存刷新
internal/registry/   已装清单（~/.config/AppImageManager/registry.json）
internal/manager/    Prepare/Commit 安装流水线、卸载、扫描、启动、迁移
```

数据流：拖入/点选/行内「安装」 → `Installer.Prepare`（只提取元数据，不动文件）→ 确认框 → `Commit`（复制/归位 + 图标 + 启动器 + registry）→ 安装完成对话框（可选「删除原文件」）→ `refreshRows`。外来 AppImage 只经 `ScanNew` 扫描展示，永不进入安装流水线。

manager 包不 import UI；进度通过 `ProgressFunc` 回调。测试通过注入 `ExtractFn` / `Running` 替换真实提取与进程检测。

## 不可破坏的设计决策

1. **严禁向 `~/.local/share/icons/hicolor/` 写 `index.theme`，严禁对其运行 `gtk-update-icon-cache`**。用户级目录与系统级 hicolor 主题按名称合并，用户侧 index.theme 会遮蔽系统主题声明，导致全系统托盘/任务栏图标失效（本项目发生过真实事故）；在存在该文件的系统上强制重建缓存（`-f`）会把"GTK 宽松目录扫描"切换为"严格按遮蔽声明查找"，同样引发大面积图标失效（其他系统上踩过）。图标缓存只在系统目录由包管理器维护；用户级 hicolor 只作为主题回退，不依赖其即时刷新（启动器用绝对路径图标，见下条）。`update-desktop-database` 仅作用于用户菜单目录，安全，保留。
2. **启动器 `Icon=` 使用图标文件的绝对路径**（优先 AppImage 旁的 `icon.*` 侧拷贝，无侧拷贝时用已安装的 hicolor 主图标），使桌面图标/菜单不依赖图标主题缓存、装完立即正确显示；图标仍按多尺寸装入 hicolor 作为主题回退，**大于 256px 的图标必须同时复制一份到 256x256 槽位**（部分系统主题不声明更大目录）。
3. **安装语义**：源文件在安装目录外 → 复制、保留原件，装完弹「安装完成」对话框（主按钮「好的」关闭，可选的纯文字小按钮「删除原文件」点击后原地显示「删除中」→「原文件已删除」）（`Pending.SourceKept`）；源文件在安装目录内 → 移动归位，无「原件」概念、不弹该对话框。已在规范子目录 `~/Apps/<Name>/` 的文件原地采纳。
4. 目录名 = `SanitizeDirName(Name)`；启动器 ID = `SanitizeID(Name)`，冲突加 `-2` 后缀；同 ID 再安装视为更新（保留目录、清理旧受管文件）。
5. **显示名一律走 `displayName()`**：中文 locale（`LC_ALL`/`LC_MESSAGES`/`LANG` 以 zh 开头）用 `Name[zh_CN]`，与桌面快捷方式的取舍一致；搜索需同时匹配中英文名。
6. **桌面目录必须用 `xdg.DesktopDir()`**（解析 user-dirs.dirs，中文系统是 `~/桌面`），禁止硬编码 `~/Desktop`。
7. 启动顺序不可变：`refreshRows()`（渲染 registry 已知内容 + 安装目录扫描展示）→ `EnsureLayout`（**仅作用于已注册应用**：迁移布局 + 修复其启动器）。
8. **外来（非本工具安装的）AppImage 只扫描展示**：列表中标「未托管」徽标，提供启动/打开目录/显式安装入口；**绝不静默安装、注册、移动或修改**。纳入管理的唯一途径是用户显式动作（拖入、点选文件、行内「安装」按钮）并经确认框确认。
9. 提取一律用 AppImage 自带 `--appimage-extract` **定向**拉取（`.DirIcon`、悬空符号链接目标、`*.desktop`、图标），不得整包解压；临时目录用完必须清理。
10. **发行格式仅 AppImage**。`mygo.json` 设 `linux.formats: []`（mygo 的 tar.gz 仍会生成但不发布）。AppImage 由 `scripts/build-appimage.sh` 手动组装：**Type 2 = runtime 前缀 + squashfs 镜像直接拼接**，不用 `appimagetool`（continuous 版在本机会卡死在内部 poll、永远到不了 mksquashfs）。runtime 已 vendor 到 `tools/runtime-x86_64`，`tools/AppRun` 是 AppDir 启动脚本模板。
11. **绘制 PNG 用 `image.NRGBA`（非预乘）**。`image.RGBA` 是预乘格式，把非预乘值写进去再经 PNG 编码"去预乘"会除出 >255 溢出 `uint8` 回绕成暗色（本项目踩过：白色 92% 透明度方块渲染成黑色）。应用图标渲染器在 `tools/genicon`（改配色/构图直接改它重新生成）。

## MyGo UI 易错点

- 视图/组件函数只运行一次；可变状态放 `ui.Signal`；条件与循环结构用 `ui.Show` / `ui.For` / `ui.Dynamic`，不用裸 `if`/`for`。
- 信号只能在主线程写（事件 handler 或 `c.Post` 的回调）。goroutine 里先取 `c := ui.Current()` 再 `c.Post`；`m.ctx` 在 view 里赋值，测试/启动前为 nil，`post`/`toast` 需判空。
- Effect 体内**只读不写**；要依据信号变化写状态，用 `ui.Watch(compute, apply)`。
- handler 内一次性读状态用 `Peek`；绑定/属性函数内用 `Get` 建立追踪。读错位置 `mygo vet` 会报。
- 长列表用 `ui.List`（虚拟化）；行内可变字段放独立 signal。
- 依赖 `mygo v1.0.0-beta.14`（beta，API 会变）：升级前跑 `go tool mygo migrate-ui`。

## 测试约定

- 一切触碰文件系统的测试必须 `t.TempDir()` + `t.Setenv` 隔离 `HOME` / `XDG_DATA_HOME` / `XDG_CONFIG_HOME` / `XDG_DESKTOP_DIR`（`HOME` 必须设，否则 `$HOME` 展开会逃逸到真实用户目录），**绝不读写真实用户目录**。
- UI 测试模式：`ui.NewTester(view, w, h)` + `settle()` 泵帧等待后台安装（见 `main_test.go`）；断言前先 `tt.Frame()`。
- 中文 locale 相关测试固定 `t.Setenv("LANG", "C")` 保证断言确定性。
- 改行为先改/加测试；提交前：`gofmt -l .` 无输出、全量测试绿、`go tool mygo vet .` 静默。

## 环境备注

- `GOPROXY=https://goproxy.cn,direct`（proxy.golang.org 在本机不可达）
- **GitHub 直连缓慢/超时**：本机 127.0.0.1:7890 有 HTTP 代理，curl 加 `--proxy http://127.0.0.1:7890`，打包脚本用 `AIM_PROXY` 环境变量传入
- git 已安装但未配置全局身份：本仓库使用仓库级身份 `xpader <xpader@users.noreply.github.com>`（如需修改自行 `git config`）
- 系统细节：Linux Mint 27 / Cinnamon / X11，中文用户目录（`~/桌面`、`~/下载`）
- Shell 操作：`pkill -f "模式"` 会匹配到自身所在的包装 shell 并误杀整条命令，模式里用一个字符类规避（如 `pkill -f "max-time [5]00"`），或直接按 PID kill
