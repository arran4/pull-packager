#!/usr/bin/env bash
set -euo pipefail
manifest=${1:?manifest path}
out=${2:?output bundle directory}
mkdir -p "$out"
flatpak remote-add --user --if-not-exists flathub https://dl.flathub.org/repo/flathub.flatpakrepo
flatpak-builder --user --install-deps-from=flathub --force-clean --repo=build-repo build-dir "$manifest"
flatpak build-bundle build-repo "$out/pull-packager.flatpak" io.github.arran4.PullPackager master
flatpak install --user --noninteractive "$out/pull-packager.flatpak"
flatpak run io.github.arran4.PullPackager help
flatpak run --command=gh io.github.arran4.PullPackager --version
flatpak uninstall --user --noninteractive io.github.arran4.PullPackager
