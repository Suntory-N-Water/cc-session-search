#!/bin/sh
# cc-session-searchのバイナリをGitHub Releasesからダウンロードして配置する。
#
# 環境変数:
#   VERSION      インストールするバージョン(例: v0.1.0)。省略時は最新版
#   INSTALL_DIR  配置先のディレクトリ。省略時は~/.local/bin
set -eu

BINARY="cc-session-search"
RELEASES_URL="https://github.com/Suntory-N-Water/cc-session-search/releases"

fail() {
  echo "error: $*" >&2
  exit 1
}

detect_os() {
  case "$(uname -s)" in
    Darwin) echo darwin ;;
    Linux) echo linux ;;
    *) fail "unsupported OS: $(uname -s) (macOS and Linux are supported)" ;;
  esac
}

detect_arch() {
  case "$(uname -m)" in
    x86_64 | amd64) echo amd64 ;;
    arm64 | aarch64) echo arm64 ;;
    *) fail "unsupported architecture: $(uname -m) (x86_64 and arm64 are supported)" ;;
  esac
}

download() {
  curl -fsSL --proto '=https' --proto-redir '=https' --retry 3 -o "$2" "$1" || fail "failed to download $1"
}

sha256() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | cut -d ' ' -f 1
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | cut -d ' ' -f 1
  else
    fail "sha256sum or shasum is required"
  fi
}

# ダウンロードが途中で切れたときに一部だけ実行されないよう、処理を関数にまとめて最後の行で呼び出す。
main() {
  command -v curl >/dev/null 2>&1 || fail "curl is required"

  os=$(detect_os)
  arch=$(detect_arch)
  archive="${BINARY}_${os}_${arch}.tar.gz"
  install_dir="${INSTALL_DIR:-$HOME/.local/bin}"

  if [ -n "${VERSION:-}" ]; then
    base_url="$RELEASES_URL/download/v${VERSION#v}"
  else
    base_url="$RELEASES_URL/latest/download"
  fi

  tmp_dir=$(mktemp -d)
  staged=""
  trap 'rm -rf "$tmp_dir"; [ -z "$staged" ] || rm -f "$staged"' EXIT
  trap 'exit 1' HUP INT TERM

  echo "Downloading $base_url/$archive"
  download "$base_url/$archive" "$tmp_dir/$archive"
  download "$base_url/checksums.txt" "$tmp_dir/checksums.txt"

  expected=$(awk -v name="$archive" '$2 == name { print $1 }' "$tmp_dir/checksums.txt")
  [ -n "$expected" ] || fail "no checksum found for $archive"
  actual=$(sha256 "$tmp_dir/$archive")
  [ "$actual" = "$expected" ] || fail "checksum mismatch for $archive"

  tar -xzf "$tmp_dir/$archive" -C "$tmp_dir" "$BINARY"

  # 実行中のバイナリも置き換えられるよう、同じディレクトリに書いてからmvで差し替える。
  mkdir -p "$install_dir"
  staged=$(mktemp "$install_dir/.$BINARY.XXXXXX")
  cp "$tmp_dir/$BINARY" "$staged"
  chmod 755 "$staged"
  mv -f "$staged" "$install_dir/$BINARY"
  staged=""

  echo "Installed $("$install_dir/$BINARY" version) to $install_dir/$BINARY"

  case ":$PATH:" in
    *":$install_dir:"*) ;;
    *)
      echo
      echo "$install_dir is not in your PATH. Add this line to your shell profile:"
      echo "  export PATH=\"$install_dir:\$PATH\""
      ;;
  esac
}

main "$@"
