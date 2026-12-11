#!/usr/bin/env bash
# Test unsigned build artifacts ONLY inside disposable containers.
set -euo pipefail
dir=$(realpath "${1:?directory containing native packages and checksums.txt}")
arch=${2:-amd64}
for format in deb rpm apk pkg.tar.zst; do
  mapfile -t files < <(find "$dir" -maxdepth 1 -type f -name "*_linux_${arch}.$format")
  [[ ${#files[@]} == 1 ]] || { echo "Expected one $arch $format package" >&2; exit 1; }
  file=$(basename "${files[0]}")
  (cd "$dir"; awk -v name="$file" '$2 == name {print}' checksums.txt | sha256sum -c --strict)
  case "$format" in
    deb) image=debian:stable-slim; install='dpkg -i "/packages/$1"'; remove='dpkg -r pull-packager';;
    rpm) image=fedora:latest; install='rpm -i --nosignature "/packages/$1"'; remove='rpm -e pull-packager';;
    apk) image=alpine:latest; install='apk add --allow-untrusted "/packages/$1"'; remove='apk del pull-packager';;
    pkg.tar.zst)
      if [[ "$arch" != amd64 ]]; then echo "Arch Linux official container only tested on AMD64"; continue; fi
      image=archlinux:base; install='pacman -U --noconfirm "/packages/$1"'; remove='pacman -R --noconfirm pull-packager';;
  esac
  docker run --rm --network none -v "$dir:/packages:ro" "$image" sh -euc "$install; pull-packager help; $remove; hash -r; test ! -e /usr/bin/pull-packager; ! command -v pull-packager" sh "$file"
done
