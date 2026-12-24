# AppImageManager

A Linux AppImage manager built on [MyGo](https://github.com/egoist/mygo)'s native UI (pure Go, no cgo, no WebView). It installs AppImages into a conventional directory, handles icon theme integration and desktop entry generation automatically, and reclaims every related file on uninstall.

English | [简体中文](README.zh-CN.md)

## Background

An AppImage is a self-contained, single-file application image: it installs without a package manager and writes no metadata into the system, so the desktop environment knows nothing about it. Making it behave like a locally installed application requires a series of manual integration steps — exactly what this tool automates:

- **No storage convention.** AppImages are distributed as single files that end up in `~/Downloads`, on the desktop, or wherever. The system keeps no inventory of installed applications, so once files accumulate there is no way to answer "which apps are installed, and which files can be cleaned up".
- **Icons stay outside the theme search path.** Icons are packed inside the squashfs image, so XDG icon themes cannot resolve `Icon=` references and the desktop falls back to a generic placeholder icon — the well-known "AppImage icon missing" problem. AppImageManager extracts the icon and points the launcher's `Icon=` at its absolute path (allowed by the Desktop Entry Specification), so it shows immediately without waiting for icon-theme caches; icons are also installed in multiple sizes to `~/.local/share/icons/hicolor/<size>/apps/` as a themed fallback, which involves image extraction and `.DirIcon` symlink resolution.
- **Desktop entries must be built by hand.** A `.desktop` file has to follow the Desktop Entry Specification: `Exec` requires an absolute path, the file needs the executable bit, and changes require running `update-desktop-database` to refresh caches. Moving the image invalidates the entry.
- **No uninstall path.** Deleting the image reclaims nothing: menu entries, installed theme icons, and application data under `XDG_CONFIG_HOME` and `XDG_CACHE_HOME` all linger, with no tool to enumerate them.
- **Environment differences.** The desktop directory is defined by `~/.config/user-dirs.dirs` (e.g. `~/桌面` on Chinese systems), not `~/Desktop`; icon themes declare size directories inconsistently (not all of them declare 512x512); AppImage has two format generations, and only Type 2 runtimes support `--appimage-extract`.

AppImageManager automates these steps: installs take care of file placement, icon theme integration and desktop entry generation; uninstalls reclaim files precisely based on the install record; existing images inside the install directory are adopted and migrated to the unified layout at startup.

## Features

- **Drag-and-drop or file-picker install**: drop an `.AppImage` onto the window or click the install area to pick files. A confirmation dialog (icon, name, target location, size, desktop shortcut) precedes the install:
  - Copies the image into the install directory (one subdirectory per app, e.g. `~/Apps/LocalSend/`), keeping the source file; once installed, a completion dialog offers deleting the original as an optional text button (the primary "OK" button just closes it)
  - Extracts embedded icons, installs them to `~/.local/share/icons/hicolor/` in multiple sizes, and points the launcher at the absolute icon path
  - Generates a `.desktop` entry (including the localized `Name[zh_CN]` field)
  - Refreshes the desktop database and the icon cache
- **Installed apps list**: icon, name, version and size; launch (detached process), open directory, uninstall
- **Uninstall**: removes the AppImage, desktop entries and theme icons based on the install record; detected data directories under `~/.config` etc. can be cleaned optionally; refuses to uninstall while the app is running
- **Foreign images are display-only**: AppImages in the install directory that were not installed by the manager are listed with an "unmanaged" badge (launch and open-directory only); nothing is ever processed silently — installing them requires the explicit row action plus confirmation
- **Startup repair**: migrates installs made by the manager itself that do not follow the per-app subdirectory layout and fixes desktop shortcuts written to the wrong location (the desktop directory is resolved from `~/.config/user-dirs.dirs`)
- **Settings**: install directory (native directory picker), whether to also create desktop shortcuts

## Build & Run

Requires Go 1.27.3+ (no cgo).

```sh
# Development mode (live reload)
go tool mygo dev

# Run directly
go run .

# Build a release package (AppImage)
./scripts/build-appimage.sh        # output: build/linux-amd64/AppImageManager-<version>-<arch>.AppImage
                                   # requires squashfs-tools; set AIM_PROXY=http://127.0.0.1:7890 when GitHub is unreachable
```

Tests:

```sh
CGO_ENABLED=0 go test ./...
go tool mygo vet .

# End-to-end install/uninstall with a real AppImage
AIM_E2E_APPIMAGE=~/Apps/LocalSend/LocalSend-1.19.0-linux-x86-64.AppImage \
  go test ./internal/manager/ -run E2E -v
```

## Directory layout

```
~/Apps/<app>/
├── <app>-<version>.AppImage   # the installed AppImage
└── icon.png                   # copy of the main icon
~/.local/share/icons/hicolor/{16x16…256x256,512x512,scalable}/apps/<id>.png|svg
~/.local/share/applications/<id>.desktop
~/.config/AppImageManager/config.json        # settings
~/.config/AppImageManager/registry.json      # install record (uninstall reclaims based on it)
~/.config/AppImageManager/window-state.json  # window size/position (MyGo); logs/ goes here too
```

## Architecture

```
main.go / model.go / view.go / icons.go   # MyGo native UI (signal-driven)
internal/xdg/        # XDG directory resolution (env overrides for test isolation)
internal/config/     # settings persistence
internal/appimage/   # format detection, targeted extraction, .desktop parsing, icon collection
internal/desktop/    # .desktop generation, hicolor icon installation, cache refresh
internal/registry/   # install record
internal/manager/    # install/uninstall/scan/launch orchestration (no UI imports)
```

Metadata and icon extraction uses the AppImage runtime's own `--appimage-extract` to pull only `.DirIcon`, `*.desktop` and icon files, without unpacking the whole image — the cost is independent of the image size.
