#!/bin/bash
# Installs the latest CleanBro from GitHub Releases.
#   curl -fsSL https://raw.githubusercontent.com/jetorbitdev/cleanbro/main/install.sh | bash
#   curl -fsSL https://raw.githubusercontent.com/jetorbitdev/cleanbro/main/install.sh | bash -s -- cli
#
# macOS: installs CleanBro.app, or with `cli` the cleanbro command to
#        /usr/local/bin. Files downloaded with curl aren't quarantined,
#        so they open without the Gatekeeper "Open Anyway" step.
#        Override the target with INSTALL_DIR=...
# Linux: installs the cleanbro CLI as a .deb (Debian, Ubuntu, Mint, ...) or
#        .rpm (RHEL, Rocky, Alma, Fedora, openSUSE, ...). Elsewhere, or with
#        CLEANBRO_FORMAT=tar, the binary goes to INSTALL_DIR (default /usr/local/bin).
#        Linux always gets the CLI; `cli` is accepted there too.
set -euo pipefail

REPO="jetorbitdev/cleanbro"
BASE="${CLEANBRO_BASE_URL:-https://github.com/$REPO/releases/latest/download}"

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

# download <asset>: fetches an asset and verifies it against SHA256SUMS.txt
download() {
  local asset="$1"
  echo "⬇️  Downloading ${asset}…"
  curl -fsSL -o "$TMP/$asset" "$BASE/$asset"
  [[ -f "$TMP/SHA256SUMS.txt" ]] || curl -fsSL -o "$TMP/SHA256SUMS.txt" "$BASE/SHA256SUMS.txt"
  echo "🔐 Verifying checksum…"
  local sha="shasum -a 256"
  command -v sha256sum >/dev/null 2>&1 && sha="sha256sum"
  (cd "$TMP" && grep " $asset\$" SHA256SUMS.txt | $sha -c - >/dev/null) \
    || { echo "Checksum mismatch for $asset, aborting." >&2; exit 1; }
}

sudo_if_needed() {
  if [[ $EUID -eq 0 ]]; then
    "$@"
  elif command -v sudo >/dev/null 2>&1; then
    sudo "$@"
  else
    echo "Root rights are needed to run: $*" >&2
    exit 1
  fi
}

install_macos() {
  local dest="${INSTALL_DIR:-/Applications}"
  local app="$dest/CleanBro.app"

  download CleanBro.zip
  ditto -x -k "$TMP/CleanBro.zip" "$TMP"

  # /Applications may need admin rights on some Macs
  mkdir -p "$dest" 2>/dev/null || true
  local sudo=""
  if [[ ! -w "$dest" ]] || { [[ -e "$app" ]] && [[ ! -w "$app" ]]; }; then
    sudo="sudo"
    echo "🔑 Admin password needed to write to $dest"
  fi

  osascript -e 'quit app "CleanBro"' >/dev/null 2>&1 || true
  $sudo mkdir -p "$dest"
  $sudo rm -rf "$app"
  $sudo ditto "$TMP/CleanBro.app" "$app"
  $sudo xattr -dr com.apple.quarantine "$app" 2>/dev/null || true

  echo "✅ Installed to $app"
  open "$app"
}

install_macos_cli() {
  local dest="${INSTALL_DIR:-/usr/local/bin}"
  download cleanbro-cli-macos-universal.tar.gz
  tar -xzf "$TMP/cleanbro-cli-macos-universal.tar.gz" -C "$TMP"
  xattr -d com.apple.quarantine "$TMP/cleanbro" 2>/dev/null || true

  # /usr/local/bin doesn't exist on a fresh Apple Silicon Mac
  mkdir -p "$dest" 2>/dev/null || true
  local sudo=""
  if [[ ! -d "$dest" || ! -w "$dest" ]]; then
    sudo="sudo"
    echo "🔑 Admin password needed to write to $dest"
  fi
  $sudo mkdir -p "$dest"
  $sudo install -m 0755 "$TMP/cleanbro" "$dest/cleanbro"

  echo "✅ $("$dest/cleanbro" version) installed to $dest/cleanbro. Try: cleanbro -h"
  case ":$PATH:" in *":$dest:"*) ;; *) echo "ℹ️  $dest isn't in your PATH yet." ;; esac
}

install_linux() {
  local arch
  case "$(uname -m)" in
    x86_64 | amd64) arch=amd64 ;;
    aarch64 | arm64) arch=arm64 ;;
    *) echo "Unsupported CPU architecture: $(uname -m) (amd64 and arm64 are available)." >&2; exit 1 ;;
  esac

  local format="${CLEANBRO_FORMAT:-}"
  if [[ -z "$format" ]]; then
    if command -v dpkg >/dev/null 2>&1 && command -v apt-get >/dev/null 2>&1; then
      format=deb
    elif command -v rpm >/dev/null 2>&1 && { command -v dnf >/dev/null 2>&1 || command -v yum >/dev/null 2>&1 || command -v zypper >/dev/null 2>&1; }; then
      format=rpm
    else
      format=tar
    fi
  fi

  case "$format" in
    deb)
      download "cleanbro-linux-$arch.deb"
      echo "📦 Installing package (dpkg)…"
      sudo_if_needed dpkg -i "$TMP/cleanbro-linux-$arch.deb"
      ;;
    rpm)
      download "cleanbro-linux-$arch.rpm"
      echo "📦 Installing package (rpm)…"
      sudo_if_needed rpm -U --replacepkgs --oldpackage "$TMP/cleanbro-linux-$arch.rpm"
      ;;
    tar)
      local dest="${INSTALL_DIR:-/usr/local/bin}"
      download "cleanbro-cli-linux-$arch.tar.gz"
      tar -xzf "$TMP/cleanbro-cli-linux-$arch.tar.gz" -C "$TMP"
      if [[ -w "$dest" ]]; then
        install -m 0755 "$TMP/cleanbro" "$dest/cleanbro"
      else
        sudo_if_needed install -m 0755 "$TMP/cleanbro" "$dest/cleanbro"
      fi
      ;;
    *) echo "Unknown CLEANBRO_FORMAT=$format (use deb, rpm or tar)." >&2; exit 1 ;;
  esac

  echo "✅ $(cleanbro version 2>/dev/null || echo cleanbro) installed. Try: cleanbro -h"
}

WHAT="${1:-app}"
case "$WHAT" in
  app | cli) ;;
  *) echo "Unknown argument: $WHAT (use: app, cli)" >&2; exit 1 ;;
esac

case "$(uname -s)" in
  Darwin) if [[ "$WHAT" == cli ]]; then install_macos_cli; else install_macos; fi ;;
  Linux) install_linux ;;
  *) echo "CleanBro runs on macOS and Linux. For Windows, use install.ps1." >&2; exit 1 ;;
esac
