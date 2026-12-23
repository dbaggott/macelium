#!/usr/bin/env bash
# Downloads chezmoi's Linux build into a folder, as chezmoi and its license,
# LICENSE-chezmoi, having checked it against its checksum.
#
# By default it is the version macelium for Linux is released with, which
# .github/chezmoi.sha256 pins: the lines of that chezmoi release's checksums
# file for the archives used. To move to another version, replace them with its
# own. With --latest it is chezmoi's latest release, checked against the
# checksums published with it.
#
# For amd64 it takes the build for musl, which is static, so it runs whatever C
# library the system has. The plain one needs glibc. arm64 has one build, static
# too.
#
# Usage: .github/fetch-chezmoi.sh [--latest] <amd64|arm64> <folder>
set -euo pipefail

pinned=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/chezmoi.sha256
releases=https://github.com/twpayne/chezmoi/releases

latest=
if [[ ${1:-} == --latest ]]; then
  latest=1
  shift
fi
if (($# != 2)) || [[ $1 != amd64 && $1 != arm64 ]]; then
  echo "usage: .github/fetch-chezmoi.sh [--latest] <amd64|arm64> <folder>" >&2
  exit 2
fi
arch=$1 folder=$2
case $arch in
  amd64) build=linux-musl_amd64 ;;
  arm64) build=linux_arm64 ;;
esac

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
fetch() { curl -fsSL --retry 3 -o "$work/$2" "$1/$2"; }

if [[ -n $latest ]]; then
  # GitHub redirects to the release's tag.
  tag=$(curl -fsSL --retry 3 -o /dev/null -w '%{url_effective}' "$releases/latest")
  version=${tag##*/v}
  sums=chezmoi_${version}_checksums.txt
  fetch "$releases/download/v$version" "$sums"
  sums=$work/$sums
else
  version=$(sed -nE "s/.* chezmoi_(.+)_$build\.tar\.gz\$/\1/p" "$pinned")
  sums=$pinned
fi

archive=chezmoi_${version}_$build.tar.gz
fetch "$releases/download/v$version" "$archive"
want=$(awk -v name="$archive" '$2 == name { print $1 }' "$sums")
# Linux has sha256sum, and every macOS has shasum.
if command -v sha256sum >/dev/null; then got=$(sha256sum "$work/$archive"); else got=$(shasum -a 256 "$work/$archive"); fi
if [[ -z $want || ${got%% *} != "$want" ]]; then
  echo "$archive doesn't match its checksum" >&2
  exit 1
fi

mkdir -p "$folder"
tar -xzf "$work/$archive" -C "$work" chezmoi LICENSE
mv -f "$work/chezmoi" "$folder/chezmoi"
mv -f "$work/LICENSE" "$folder/LICENSE-chezmoi"
echo "chezmoi $version for linux/$arch: $folder/chezmoi"
