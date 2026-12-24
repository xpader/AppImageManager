# AppImageManager

基于 [MyGo](https://github.com/egoist/mygo) 原生 UI 的 Linux AppImage 管理器（纯 Go，无 cgo、无 WebView）。将 AppImage 统一安装到约定目录，自动完成图标主题集成与桌面入口生成，卸载时按安装记录回收全部相关文件。

[English](README.md) | 简体中文

## 背景

AppImage 是自包含的单文件应用镜像：不经包管理器安装，不向系统写入任何元数据，桌面环境对其一无所知。要让它表现得知同本地安装的应用，需要手动完成一系列集成步骤，而这些步骤正是本工具自动化的对象：

- **存放位置缺乏约定。** AppImage 以单文件形式分发，通常落在 `~/下载`、桌面或任意目录。系统不维护已安装应用清单，文件累积后无法回答"安装了哪些应用、哪些文件可以清理"。
- **图标资源不在主题搜索路径内。** 图标封装在 squashfs 镜像内部，XDG 图标主题无法解析 `Icon=` 引用，桌面环境回退到通用占位图标——即常见的"AppImage 图标不显示"问题。本工具提取图标后，按 Desktop Entry Specification 允许的方式让启动器 `Icon=` 指向图标文件的绝对路径，使其无需等待图标主题缓存即可立即显示；同时仍将图标以多尺寸安装至 `~/.local/share/icons/hicolor/<size>/apps/` 作为主题回退，其中涉及镜像提取与 `.DirIcon` 符号链接解析。
- **桌面入口需按规范手工构建。** `.desktop` 文件须符合 Desktop Entry Specification：`Exec` 字段要求绝对路径，文件需具备可执行权限，变更后须调用 `update-desktop-database` 刷新缓存；文件移动后入口即失效。
- **卸载路径缺失。** 直接删除镜像文件不会回收任何关联资源：应用菜单入口、已安装的主题图标、`XDG_CONFIG_HOME` 与 `XDG_CACHE_HOME` 下的应用数据全部残留，且无工具可以枚举。
- **环境差异。** 桌面目录由 `~/.config/user-dirs.dirs` 决定（如中文环境为 `~/桌面`），并非 `~/Desktop`；图标主题对尺寸目录的声明不一致（并非所有主题都声明 512x512）；AppImage 存在 Type 1 / Type 2 两代格式，仅 Type 2 的运行时支持 `--appimage-extract`。

AppImageManager 针对以上问题提供自动化：安装时完成文件归位、图标主题集成与桌面入口生成；卸载时依据安装记录精确回收；对已存在于安装目录的存量文件，启动时自动接管并迁移至统一布局。

## 功能

- **拖入或点选安装**：将 `.AppImage` 拖入窗口，或点击安装区通过文件选择器选取；弹出确认框（图标、名称、目标位置、大小、是否创建桌面快捷方式），确认后执行：
  - 复制至安装目录（每应用一个子目录，如 `~/Apps/LocalSend/`），保留源文件；安装完成后弹出「安装完成」对话框，可选的「删除原文件」为小号文字按钮（主按钮「好的」直接关闭）
  - 提取内嵌图标，按多尺寸安装至 `~/.local/share/icons/hicolor/`，并让启动器 `Icon=` 指向图标的绝对路径
  - 生成 `.desktop` 桌面入口（含 `Name[zh_CN]` 本地化字段）
  - 刷新桌面数据库与图标缓存
- **已安装列表**：展示图标、名称、版本、大小；支持启动（独立进程）、打开目录、卸载
- **卸载**：依据安装记录删除 AppImage、桌面入口与主题图标；检测到 `~/.config` 等数据目录时可选择一并清理；应用运行中拒绝卸载
- **外来应用仅展示**：安装目录中非本工具安装的 AppImage 以「未托管」状态列出（可启动、打开目录），**不做任何静默处理**；点行内「安装」并确认后才纳入管理
- **启动时修复**：自动迁移不符合「每应用一个子目录」布局的自有安装，修正写入错误位置的桌面入口（桌面目录依据 `~/.config/user-dirs.dirs` 解析）
- **设置**：安装目录（原生目录选择器）、是否同时创建桌面快捷方式

## 构建与运行

依赖：Go 1.27.3+（无需 cgo）。

```sh
# 开发模式（热重载）
go tool mygo dev

# 直接运行
go run .

# 构建发布包（AppImage）
./scripts/build-appimage.sh        # 产物: build/linux-amd64/AppImageManager-<版本>-<架构>.AppImage
                                   # 需 squashfs-tools；GitHub 不可达时设 AIM_PROXY=http://127.0.0.1:7890
```

测试：

```sh
CGO_ENABLED=0 go test ./...
go tool mygo vet .

# 以真实 AppImage 执行端到端安装/卸载
AIM_E2E_APPIMAGE=~/Apps/LocalSend/LocalSend-1.19.0-linux-x86-64.AppImage \
  go test ./internal/manager/ -run E2E -v
```

## 目录布局

```
~/Apps/<应用名>/
├── <应用名>-<版本>.AppImage   # 已安装的 AppImage
└── icon.png                   # 主图标副本
~/.local/share/icons/hicolor/{16x16…256x256,512x512,scalable}/apps/<id>.png|svg
~/.local/share/applications/<id>.desktop
~/.config/AppImageManager/config.json        # 设置
~/.config/AppImageManager/registry.json      # 安装清单（卸载依据其精确回收）
~/.config/AppImageManager/window-state.json  # 窗口尺寸/位置（MyGo 框架）；logs/ 也在这里
```

## 架构

```
main.go / model.go / view.go / icons.go   # MyGo 原生 UI（信号驱动）
internal/xdg/        # XDG 目录解析（支持环境变量覆盖，便于测试隔离）
internal/config/     # 设置读写
internal/appimage/   # 格式检测、定向提取、内嵌 .desktop 解析、图标收集
internal/desktop/    # .desktop 生成、hicolor 图标安装、缓存刷新
internal/registry/   # 安装清单
internal/manager/    # 安装/卸载/扫描/启动编排（不依赖 UI）
```

元数据与图标提取基于 AppImage 运行时自带的 `--appimage-extract` 定向拉取 `.DirIcon`、`*.desktop` 与图标文件，不解压完整镜像，开销与镜像体积无关。
