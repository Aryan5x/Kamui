#!/usr/bin/env bash
# Update the external Homebrew tap and Scoop bucket after a versioned release.
#
# Usage:
#   PACKAGING_TOKEN=<token with contents:write on both repos> \
#     scripts/update-packaging.sh v0.5.0 path/to/sha256sums.txt
set -euo pipefail

tag="${1:?usage: update-packaging.sh <tag> <sha256sums.txt>}"
sums="${2:?usage: update-packaging.sh <tag> <sha256sums.txt>}"
version="${tag#v}"
token="${PACKAGING_TOKEN:?PACKAGING_TOKEN is required}"
owner="${PACKAGING_OWNER:-Sakshamcozykun}"

if [ ! -f "$sums" ]; then
  echo "update-packaging: checksums file not found: $sums" >&2
  exit 1
fi

sha_for() {
  local asset="$1" sum
  sum="$(awk -v name="$asset" '$2 == name || $2 == "*" name { print tolower($1); exit }' "$sums")"
  if [ -z "$sum" ]; then
    echo "update-packaging: no checksum for ${asset}" >&2
    exit 1
  fi
  if [[ ! "$sum" =~ ^[0-9a-f]{64}$ ]]; then
    echo "update-packaging: invalid checksum for ${asset}" >&2
    exit 1
  fi
  printf '%s' "$sum"
}

darwin_arm64="$(sha_for kamui-darwin-arm64.tar.gz)"
darwin_amd64="$(sha_for kamui-darwin-amd64.tar.gz)"
linux_arm64="$(sha_for kamui-linux-arm64.tar.gz)"
linux_amd64="$(sha_for kamui-linux-amd64.tar.gz)"
windows_amd64="$(sha_for kamui-windows-amd64.zip)"

workdir="$(mktemp -d)"
trap 'rm -rf "$workdir"' EXIT

export GIT_CONFIG_COUNT=1
export GIT_CONFIG_KEY_0="http.https://github.com/.extraheader"
export GIT_CONFIG_VALUE_0="AUTHORIZATION: basic $(printf 'x-access-token:%s' "$token" | base64 | tr -d '\n')"

clone_repo() {
  local name="$1" target="${workdir}/${1}"
  git clone --quiet --depth 1 "https://github.com/${owner}/${name}.git" "$target"
  git -C "$target" config user.name "Sakshamcozykun"
  git -C "$target" config user.email "sakshamofficialwork@gmail.com"
}

push_if_changed() {
  local dir="$1" message="$2"
  if [ -z "$(git -C "$dir" status --porcelain)" ]; then
    echo "update-packaging: ${dir##*/} is already up to date"
    return 0
  fi
  git -C "$dir" add -A
  git -C "$dir" commit --quiet -m "$message"
  git -C "$dir" push --quiet origin HEAD:main
  echo "update-packaging: updated ${dir##*/}"
}

# Homebrew tap
clone_repo homebrew-kamui
cat > "${workdir}/homebrew-kamui/Formula/kamui.rb" <<EOF
class Kamui < Formula
  desc "Movies, anime, manga, music and books from your terminal"
  homepage "https://github.com/Sakshamcozykun/Kamui"
  version "${version}"
  license "MIT"

  on_macos do
    on_arm do
      url "https://github.com/Sakshamcozykun/Kamui/releases/download/${tag}/kamui-darwin-arm64.tar.gz"
      sha256 "${darwin_arm64}"
    end

    on_intel do
      url "https://github.com/Sakshamcozykun/Kamui/releases/download/${tag}/kamui-darwin-amd64.tar.gz"
      sha256 "${darwin_amd64}"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/Sakshamcozykun/Kamui/releases/download/${tag}/kamui-linux-arm64.tar.gz"
      sha256 "${linux_arm64}"
    end

    on_intel do
      url "https://github.com/Sakshamcozykun/Kamui/releases/download/${tag}/kamui-linux-amd64.tar.gz"
      sha256 "${linux_amd64}"
    end
  end

  def install
    bin.install "kamui"
  end

  test do
    ENV["KAMUI_NO_UPDATE"] = "1"
    assert_match "kamui", shell_output("#{bin}/kamui --help").downcase
  end
end
EOF
push_if_changed "${workdir}/homebrew-kamui" "chore: update Kamui to ${tag}"

# Scoop bucket
clone_repo scoop-kamui
cat > "${workdir}/scoop-kamui/bucket/kamui.json" <<EOF
{
    "version": "${version}",
    "description": "Movies, anime, manga, music and books from your terminal.",
    "homepage": "https://github.com/Sakshamcozykun/Kamui",
    "license": "MIT",
    "architecture": {
        "64bit": {
            "url": "https://github.com/Sakshamcozykun/Kamui/releases/download/${tag}/kamui-windows-amd64.zip",
            "hash": "${windows_amd64}"
        }
    },
    "bin": "kamui.exe"
}
EOF
push_if_changed "${workdir}/scoop-kamui" "chore: update Kamui to ${tag}"
