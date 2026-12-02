<p align="center"><img src="CleanBro/Icon/AppIcon.png?v=2" width="128" alt="CleanBro icon"></p>

# CleanBro

Tools for inspecting and tidying up disk usage:

- **`cleanbro`**: a Go CLI for macOS and Linux that scans folder sizes quickly and in parallel, similar to `du`, with a tree view and a list of the largest files. On Linux it also cleans caches, old logs and package caches, and ships as `.deb` and `.rpm` packages.
- **CleanBro**: a native SwiftUI app for cleaning junk files, uninstalling apps, and analyzing your disk on macOS (with an early Windows port).

![CleanBro](docs/screenshots/clean.png?v=2)

## Table of contents

- [Install the app](#install-the-app)
- [CleanBro for Windows](#cleanbro-for-windows)
- [cleanbro for Linux](#cleanbro-for-linux)
- [cleanbro (CLI)](#cleanbro-cli)
  - [Install on Linux (deb/rpm)](#install-on-linux-debrpm)
  - [Install on macOS](#install-on-macos)
  - [Build](#build)
  - [Usage](#usage)
  - [Cleaning on Linux](#cleaning-on-linux)
- [CleanBro (macOS app)](#cleanbro-macos-app)
  - [Features](#features)
  - [Build](#build-1)
  - [Permissions](#permissions)
- [CI/CD](#cicd)
- [Changelog](#changelog)
- [Project structure](#project-structure)
- [License](#license)

## Install the app

Requires macOS 14 (Sonoma) or later, on Apple Silicon or Intel. Pick the easiest option that works for you:

**1. One-line install (easiest)**

Paste this into Terminal:

```sh
curl -fsSL https://raw.githubusercontent.com/jetorbitdev/cleanbro/main/install.sh | bash
```

It downloads the latest release, verifies its checksum, installs it to `/Applications`, and opens it. No Gatekeeper prompt, because files downloaded with `curl` aren't quarantined. It may ask for your password if `/Applications` needs admin rights.

**2. Download the zip**

1. Download `CleanBro.zip` from the [latest release](https://github.com/jetorbitdev/cleanbro/releases/latest).
2. Double-click it to extract, then drag `CleanBro.app` into **Applications**.
3. Open it. macOS will refuse with *"can't be opened"* because the app isn't notarized.
4. Go to **System Settings → Privacy & Security**, scroll down, and click **Open Anyway**.

**3. Build from source**: see [Build](#build-1) below.

On first launch, CleanBro asks for **Full Disk Access**. Click **Buka Pengaturan** (Open Settings), turn on CleanBro in the list (or drag it in from the Finder window that opens), then reopen the app.

## CleanBro for Windows

> Early preview: Cleanup, Uninstall Apps, Disk Usage, Large Files, Stale Files and Duplicates work so far. See [windows/README.md](windows/README.md) for progress.

Requires Windows 10 or later (64-bit). Paste this into PowerShell:

```powershell
irm https://raw.githubusercontent.com/jetorbitdev/cleanbro/main/install.ps1 | iex
```

It downloads the latest release, verifies it against the SHA-256 digest GitHub records, and installs CleanBro for the current user (no admin rights needed). Or download `CleanBro-windows-setup.exe` from the [latest release](https://github.com/jetorbitdev/cleanbro/releases/latest); the installer isn't code-signed yet, so SmartScreen may warn: click **More info → Run anyway**.

## cleanbro for Linux

On Linux, CleanBro is the `cleanbro` command-line tool: disk usage tree, large/stale/duplicate files, cleanup of caches, logs and package caches, and a package size report. It runs on Debian, Ubuntu, RHEL, Rocky, AlmaLinux, Fedora and openSUSE (`amd64` and `arm64`). Paste this into a terminal:

```sh
curl -fsSL https://raw.githubusercontent.com/jetorbitdev/cleanbro/main/install.sh | bash
cleanbro clean -n      # see what can be cleaned
```

See [Install on Linux](#install-on-linux-debrpm), [Usage](#usage) and [Cleaning on Linux](#cleaning-on-linux) below.

## cleanbro (CLI)

### Install on Linux (deb/rpm)

Works on 64-bit x86 (`amd64`) and ARM (`arm64`). The binary is static, so the packages have no dependencies. The one-line installer picks the `.deb` on Debian, Ubuntu, Mint and other apt-based systems, and the `.rpm` on RHEL, Rocky, AlmaLinux, Fedora, CentOS Stream and openSUSE:

```sh
curl -fsSL https://raw.githubusercontent.com/jetorbitdev/cleanbro/main/install.sh | bash
```

It verifies the download against `SHA256SUMS.txt` and asks for `sudo` to install the package. Set `CLEANBRO_FORMAT=tar` to just copy the binary to `/usr/local/bin` (or `INSTALL_DIR`) instead.

Or download a package from the [latest release](https://github.com/jetorbitdev/cleanbro/releases/latest) and install it yourself:

```sh
# Debian / Ubuntu
sudo apt install ./cleanbro-linux-amd64.deb
# RHEL / Rocky / Alma / Fedora
sudo dnf install ./cleanbro-linux-amd64.rpm
# openSUSE
sudo zypper install ./cleanbro-linux-amd64.rpm
```

Use the `arm64` files on ARM servers (Graviton, Ampere, Raspberry Pi 64-bit). The packages install `/usr/bin/cleanbro` and a man page (`man cleanbro`). Remove with `sudo apt remove cleanbro` or `sudo dnf remove cleanbro`.

### Install on macOS

The same one-line installer as the app, with `cli` added (the app itself is installed without it, see [Install the app](#install-the-app)):

```sh
curl -fsSL https://raw.githubusercontent.com/jetorbitdev/cleanbro/main/install.sh | bash -s -- cli
```

It downloads the latest universal (Apple Silicon + Intel) build, verifies its checksum, and installs it to `/usr/local/bin/cleanbro` (set `INSTALL_DIR` to change that). It may ask for your password if `/usr/local/bin` needs admin rights.

Or download `cleanbro-cli-macos-universal.tar.gz` from the [latest release](https://github.com/jetorbitdev/cleanbro/releases/latest) and install it by hand:

```sh
tar -xzf cleanbro-cli-macos-universal.tar.gz
xattr -d com.apple.quarantine cleanbro
sudo mv cleanbro /usr/local/bin/
```

### Build

Requires Go (see the version in `go.mod`).

```sh
go build -o bin/cleanbro .
```

The output goes to `bin/` because a plain `-o cleanbro` would collide with the `CleanBro/` folder on case-insensitive filesystems.

### Usage

```sh
cleanbro [options] [path]          # folder size tree, default path: ~
cleanbro <command> [options] [path]
```

| Command | Description |
|---------|-------------|
| `du` | Folder size tree (the default when no command is given) |
| `large` | Largest files (`-min 100M`) |
| `stale` | Big files not modified in a long time (`-days 365`, `-min 10M`) |
| `dupes` | Duplicate files: same size, then same SHA-256 (`-min 1M`). Hard links aren't duplicates |
| `clean` | Linux only: remove caches, old logs, package caches and other junk (see below) |
| `pkgs` | Linux only: installed deb/rpm packages by size, plus leftovers worth removing |
| `version` | Print the version |

Options for `du`:

| Option | Default | Description |
|--------|---------|-------------|
| `-d` | `1` | Tree depth to display |
| `-n` | `20` | Number of top folders per level (`0` = all) |
| `-f` | `15` | Show the N largest files (`0` = off) |
| `-x` | `false` | Don't cross into other filesystems/volumes |
| `-j` | `CPU × 4` | Number of parallel goroutines |

`large`, `stale` and `dupes` also take `-n` (number of results, `0` = all), `-x` and `-j`. Sizes accept `K`, `M`, `G` and `T` (binary units). Options can come before or after the path. Output is in Bahasa Indonesia when your locale starts with `id` (for example `LANG=id_ID.UTF-8`).

Examples:

```sh
cleanbro ~
cleanbro -d 2 -n 10 ~/Library
sudo cleanbro -x -d 1 /
cleanbro large / -min 1G
cleanbro stale ~ -days 730
cleanbro dupes ~/Downloads
```

Sample output:

```
📁 ~/Library  —  total 35.9 GiB, 279216 file, 77335 folder  (5.33s)

  24.8 GiB  ██████████████░░░░░░  69.0%  Application Support/
   3.8 GiB  ██░░░░░░░░░░░░░░░░░░  10.6%  Containers/
   3.7 GiB  ██░░░░░░░░░░░░░░░░░░  10.2%  Developer/
   3.2 GiB  ██░░░░░░░░░░░░░░░░░░   9.1%  Caches/
 154.6 MiB  ░░░░░░░░░░░░░░░░░░░░   0.4%  HTTPStorages/
 285.3 MiB                               … 108 more folders

💾 Volume: 202.6 GiB used of 228.3 GiB, 25.7 GiB free
```

Notes:

- Sizes are the disk blocks actually allocated (like `du`), not the logical file size.
- Hard links are counted only once.
- macOS: `/Volumes`, `/System/Volumes`, and `/dev` are skipped to avoid double counting, unless that path itself is being scanned.
- Linux: virtual and in-memory filesystems (`/proc`, `/sys`, `/dev`, `/run`, tmpfs, snap squashfs images, overlay mounts of running containers) are skipped. Use `-x` to stay on the filesystem of the path.
- If you see a "permission denied" warning, run with `sudo`. On macOS, also grant **Full Disk Access** to Terminal (System Settings → Privacy & Security).

### Cleaning on Linux

`cleanbro clean` measures every category, shows the biggest items, asks before removing anything, and then reports what was actually freed:

```sh
cleanbro clean -n                          # only show what would be removed
cleanbro clean                             # your own caches, trash, dev caches, old tmp files
sudo cleanbro clean                        # plus the system categories
sudo cleanbro clean -y pkgcache journal    # pick categories, don't ask
```

| Category | What gets removed |
|----------|-------------------|
| `cache` | Everything in `~/.cache` |
| `trash` | `~/.local/share/Trash` |
| `dev` | npm, Gradle, Cargo, Yarn and Bun download caches |
| `tmp` | Files in `/tmp` and `/var/tmp` not modified, read or changed for 10 days (`-tmp-days`). Without root, only your own files. Session entries (`.X11-unix`, `systemd-private-*`, `tmux-*`, `ssh-*`, ...) are left alone |
| `pkgcache` | sudo: `apt-get clean`, `dnf clean all` / `yum clean all`, `zypper clean --all` |
| `journal` | sudo: `journalctl --vacuum-size`, down to 100M (`-journal-keep`) |
| `logs` | sudo: rotated and compressed logs in `/var/log` (`syslog.1`, `messages-20261101`, `*.gz`, ...). Current logs are kept |
| `crash` | sudo: `/var/crash`, systemd core dumps, ABRT problem directories |
| `snap` | sudo: disabled old snap revisions |

Under `sudo`, the user categories apply to the home folder of the user who ran `sudo`, not `/root`. Removal never follows symlinks and never crosses into another mounted filesystem. Files are deleted permanently, not moved to the trash.

`cleanbro pkgs` lists installed packages by size and points out removed packages that left config files behind (`apt purge`), packages `apt autoremove` would remove, and old kernels.

## CleanBro (macOS app)

Requires macOS 14 (Sonoma) or later and the Swift 6 toolchain (Xcode 16+).

### Features

**Tools**
- **Home**: start screen with a disk-usage map (including a breakdown of *Other* space), stat cards, and a collect-and-trash bar.
- **Cleanup**: scans and removes app caches, logs and crash reports, developer data (Xcode DerivedData, DeviceSupport, simulator caches, npm, Gradle, `~/.cache`), incomplete downloads, leftovers from Chromium browsers and their updaters (Chrome, Edge, Brave: crash clones, old update payloads, unfinished update unpacks), and the Trash.
- **Uninstall Apps**: removes an app together with its support files. Apps installed from a Homebrew cask can be removed through Homebrew.
- **Homebrew**: lists installed formulae and casks with their sizes, uninstalls them (optionally with zap), and runs `brew cleanup`.

**Analysis**
- **Disk Usage**: folder size tree.
- **Large Files**: files of 100 MB or more.
- **Stale Files**: files that haven't been modified in a long time.
- **Duplicate Files**: finds duplicates by size, then by SHA-256 hash.

Files can be moved to the Trash or deleted permanently. Folders you don't want scanned can be excluded in Settings (⌘,).

**Appearance and language**: System, Light or Dark mode (sidebar button, View menu, or Settings › General), and an English or Bahasa Indonesia interface (Settings › General).

### Build

```sh
cd CleanBro
./build.sh
open build/CleanBro.app
```

`build.sh` builds a universal (Apple Silicon + Intel) release with SwiftPM, assembles the `CleanBro.app` bundle (with `Icon/AppIcon.icns`) in `CleanBro/build/`, signs it ad-hoc, and creates `CleanBro.zip` for sharing.

To use it on another Mac, share `CleanBro.zip` (don't copy the `.app` folder directly). Because the app isn't notarized by Apple, macOS blocks it when it was downloaded or received through a browser, AirDrop, or a chat app. On macOS 26 this shows up as *"The application “CleanBro.app” can't be opened."* (running the binary from Terminal reports `operation not permitted`). To allow it, open **System Settings → Privacy & Security** and click **Open Anyway**, or from Terminal:

```sh
xattr -dr com.apple.quarantine /Applications/CleanBro.app
```

If it still won't open, the bundle may have been damaged in transit (the executable permission was lost, or `._*` files ended up inside it). Re-extract the zip with Archive Utility (double-click it), or repair it from Terminal:

```sh
APP=/Applications/CleanBro.app
find "$APP" -name '._*' -delete
chmod +x "$APP/Contents/MacOS/CleanBro"
xattr -cr "$APP"
codesign --force --deep --sign - "$APP"
```

To regenerate the app icon, run `swift Icon/make-icon.swift` from the `CleanBro/` folder.

For development:

```sh
cd CleanBro
swift run
```

### Permissions

To read the Trash and some folders in `~/Library`, grant CleanBro **Full Disk Access** in System Settings → Privacy & Security → Full Disk Access. The app shows a reminder if this permission hasn't been granted yet.

## CI/CD

GitHub Actions ([`.github/workflows/build.yml`](.github/workflows/build.yml)) builds `CleanBro.app`, the universal `cleanbro` CLI for macOS, and the Linux `.deb`, `.rpm` and `.tar.gz` for `amd64` and `arm64` on every push to `main` and on pull requests. The Linux packages are built with [nfpm](https://nfpm.goreleaser.com) from [`linux/nfpm.yaml`](linux/nfpm.yaml) and smoke-tested on Ubuntu (deb) and AlmaLinux 9 (rpm). Build outputs can be downloaded as artifacts from the **Actions** tab.

To release, push a version tag. The workflow creates a GitHub Release containing `CleanBro.zip`, `cleanbro-cli-macos-universal.tar.gz`, `cleanbro-linux-{amd64,arm64}.{deb,rpm}`, `cleanbro-cli-linux-{amd64,arm64}.tar.gz`, and `SHA256SUMS.txt`, with the app version taken from the tag name:

```sh
git tag v1.0.0
git push origin v1.0.0
```

## Changelog

### v1.3.0 (2026-12-02)

- **Linux CLI**: `cleanbro` now builds for Linux (`amd64`, `arm64`) and ships as `.deb` and `.rpm` packages with a man page. `install.sh` installs the right package on Debian- and RHEL-based systems.
- New commands: `large`, `stale` and `dupes` (macOS and Linux), and on Linux `clean` (caches, trash, dev caches, old tmp files, package caches, systemd journal, rotated logs, crash dumps, old snaps) and `pkgs`.
- `install.sh` installs the macOS CLI with `bash -s -- cli`.
- The CLI now prints English by default and Bahasa Indonesia when the locale starts with `id`. `cleanbro version` prints the version.

### v1.2.0 (2026-12-01)

- **CleanBro for Windows** (early preview): a Tauri app with Cleanup, Uninstall Apps, Disk Usage, Large Files, Stale Files and Duplicates, installed with `install.ps1` or `CleanBro-windows-setup.exe`.
- **App leftovers** in Cleanup: code-sign clones that Chrome, Edge, Brave and other Chromium browsers leave behind after a crash, old app payloads and versions kept by their updaters, and unfinished update unpacks.
- **Show in Finder** button on the Home folder panel.
- Modified dates now show the time as well.
- Fix: files inside app bundles, frameworks, plug-ins and media libraries (Photos, Music, iMovie, Final Cut, Logic, Lightroom) can no longer be removed one by one, which could make an app unlaunchable or corrupt a library. The bundle or library as a whole can still be removed.

### v1.1.1 (2026-11-05)

- Fix: the DIR / file-type badge is now readable on selected rows in both light and dark themes.

### v1.1.0 (2026-11-04)

- **Home dashboard**: new default start screen with a disk-usage map, stat cards, and a collect-and-trash bar.
- **Other space breakdown**: the *Other* block on the map can be opened to show other APFS volumes in the startup container (Preboot, Recovery, VM/swap, Update), skipped folders with their measured size, and what couldn't be read, with the reason (permission errors, local snapshots, cloud folders). A Full Disk Access button appears when items couldn't be read.
- **Homebrew tool**: list installed formulae and casks with sizes, uninstall (optionally zap), and run `brew cleanup`. Uninstall Apps tags cask-installed apps and offers to remove them through Homebrew so brew's records stay in sync.
- **Light/dark mode**: System, Light or Dark, from the sidebar, the View menu, or Settings › General.
- **Language**: English (default) or Bahasa Indonesia; dates and numbers follow the choice.
- New theme, refreshed sidebar, and a matching split divider.
- Build: the development region is now `en`, so AppKit's own menus no longer default to Indonesian.

### v1.0.2 (2026-11-03)

- New broom app icon.
- One-line installer (`install.sh`) and an easiest-first install guide.
- The app asks for Full Disk Access on first launch.

### v1.0.1 (2026-11-03)

- The CLI was renamed from `cekdisk` to `cleanbro`.

### v1.0.0 (2026-11-03)

- First release: the `cleanbro` CLI and the CleanBro app (Cleanup, Uninstall Apps, Disk Usage, Large Files, Stale Files, Duplicate Files), universal builds, and GitHub Releases from version tags.

## Project structure

```
.
├── main.go            # cleanbro CLI: commands, helpers
├── du.go, find.go     # folder tree, large/stale/dupes (macOS and Linux)
├── clean_linux.go     # `clean` (Linux)
├── pkgs_linux.go      # `pkgs` (Linux)
├── platform_*.go      # per-OS filesystem details
├── go.mod
├── linux/             # nfpm.yaml (deb/rpm) and the man page
├── install.sh         # one-line installer: macOS app, Linux deb/rpm
├── install.ps1        # one-line installer for the Windows app
├── windows/           # Windows app (Tauri: Rust backend + web UI)
├── CleanBro/
│   ├── Package.swift
│   ├── build.sh       # build & bundle the .app
│   ├── Icon/          # AppIcon.icns + make-icon.swift generator
│   └── Sources/CleanBro/
├── docs/screenshots/  # README images
└── template/          # UI design mockup (HTML)
```

## License

Copyright (C) 2026 gilang

This program is free software: you can redistribute it and/or modify it under the terms of the [GNU General Public License version 3](LICENSE) as published by the Free Software Foundation.

This program is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY. See the [LICENSE](LICENSE) file for details.
