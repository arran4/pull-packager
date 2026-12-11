#!/usr/bin/env bash
set -euo pipefail
overlay="$RUNNER_TEMP/overlay"
distfiles="$RUNNER_TEMP/distfiles"
mkdir -p "$overlay"/{metadata,profiles} "$distfiles"
printf '%s\n' pull-packager-smoke > "$overlay/profiles/repo_name"
printf '%s\n' 8 > "$overlay/profiles/eapi"
printf '%s\n' app-misc > "$overlay/profiles/categories"
printf '%s\n' 'masters = gentoo' 'thin-manifests = true' 'manifest-hashes = BLAKE2B SHA512' 'manifest-required-hashes = BLAKE2B SHA512' > "$overlay/metadata/layout.conf"
for version in 0.0.8 0.0.9; do
  asset="pull-packager_${version}_linux_amd64.tar.gz"
  gh release download "v$version" --repo arran4/pull-packager --pattern "$asset" --output "$distfiles/$asset"
done
binary="$RUNNER_TEMP/binary"
mkdir -p "$binary"
printf '%s\n' '#include <stdio.h>' 'int main(void) { puts("binary smoke"); return 0; }' > "$binary/binary-smoke.c"
cc -o "$binary/binary-smoke" "$binary/binary-smoke.c"
printf '%s\n' 'all:' $'\tfalse' > "$binary/Makefile"
tar -C "$binary" -czf "$distfiles/binary-smoke_1.0.0_linux_amd64.tar.gz" binary-smoke Makefile
PULL_PACKAGER_GENTOO_ARCHIVE="$distfiles/binary-smoke_1.0.0_linux_amd64.tar.gz" PULL_PACKAGER_GENTOO_FIXTURE_DIR="$overlay" go test -count=1 -run '^TestGentooPortagePilot$' -v .
src="$RUNNER_TEMP/source"
mkdir -p "$src/pull-packager-source-smoke-1.0.0"
printf '%s\n' '#include <stdio.h>' 'int main(void) { puts("source smoke"); return 0; }' > "$src/pull-packager-source-smoke-1.0.0/main.c"
printf '%s\n' 'all: pull-packager-source-smoke' 'pull-packager-source-smoke: main.c' $'\t$(CC) $(CFLAGS) $(LDFLAGS) -o $@ $<' > "$src/pull-packager-source-smoke-1.0.0/Makefile"
tar -C "$src" -czf "$distfiles/pull-packager-source-smoke-1.0.0.tar.gz" pull-packager-source-smoke-1.0.0
# Use the same pinned images as the existing Gentoo smoke overlay.
stage3=gentoo/stage3@sha256:b49a69efcf22e141a2cc5e6a08fe75d651463d8ecec0ec055c2da4b97056ec89
portage=gentoo/portage@sha256:ba123797c5c0f8b5c3de0af4cddbaf5878e9d277161dbdb45e740c7d449f7058
container="pull-packager-portage-$GITHUB_RUN_ID-$GITHUB_RUN_ATTEMPT"
trap 'docker rm -v "$container" >/dev/null 2>&1 || true' EXIT
docker create --name "$container" -v /var/db/repos/gentoo "$portage" /bin/true >/dev/null
docker run --rm --volumes-from "$container:ro" \
  --mount "type=bind,src=$overlay,dst=/var/db/repos/smoke" \
  --mount "type=bind,src=$distfiles,dst=/var/cache/distfiles" \
  "$stage3" /bin/bash -euc '
    mkdir -p /etc/portage/repos.conf /etc/portage/package.accept_keywords
    printf "%s\n" "[gentoo]" "location = /var/db/repos/gentoo" "auto-sync = no" > /etc/portage/repos.conf/gentoo.conf
    printf "%s\n" "[pull-packager-smoke]" "location = /var/db/repos/smoke" "masters = gentoo" "auto-sync = no" > /etc/portage/repos.conf/smoke.conf
    printf "%s\n" "app-misc/pull-packager-bin ~amd64" "app-misc/pull-packager-source-smoke ~amd64" "app-misc/binary-smoke-bin ~amd64" > /etc/portage/package.accept_keywords/smoke
    chown -R portage:portage /var/cache/distfiles
    # Portage creates the test-only Manifests. The production reconciler is a separate milestone.
    for ebuild in /var/db/repos/smoke/app-misc/*/*.ebuild; do
      bash -n "$ebuild"
      ebuild "$ebuild" manifest
    done
    for version in 0.0.8 0.0.9; do
      emerge --color=n --ask=n --oneshot "=app-misc/pull-packager-bin-$version::pull-packager-smoke"
      test -d "/var/db/pkg/app-misc/pull-packager-bin-$version"
      /usr/bin/pull-packager help
    done
    emerge --color=n --ask=n --oneshot "=app-misc/binary-smoke-bin-1.0.0::pull-packager-smoke"
    /usr/bin/binary-smoke | grep -Fx "binary smoke"
    emerge --color=n --ask=n --oneshot "=app-misc/pull-packager-source-smoke-1.0.0::pull-packager-smoke"
    /usr/bin/pull-packager-source-smoke | grep -Fx "source smoke"
  '
 -v .
src="$RUNNER_TEMP/source"
mkdir -p "$src/pull-packager-source-smoke-1.0.0"
printf '%s\n' '#include <stdio.h>' 'int main(void) { puts("source smoke"); return 0; }' > "$src/pull-packager-source-smoke-1.0.0/main.c"
printf '%s\n' 'all: pull-packager-source-smoke' 'pull-packager-source-smoke: main.c' $'\t$(CC) $(CFLAGS) $(LDFLAGS) -o $@ $<' > "$src/pull-packager-source-smoke-1.0.0/Makefile"
tar -C "$src" -czf "$distfiles/pull-packager-source-smoke-1.0.0.tar.gz" pull-packager-source-smoke-1.0.0
# Use the same pinned images as the existing Gentoo smoke overlay.
stage3=gentoo/stage3@sha256:b49a69efcf22e141a2cc5e6a08fe75d651463d8ecec0ec055c2da4b97056ec89
portage=gentoo/portage@sha256:ba123797c5c0f8b5c3de0af4cddbaf5878e9d277161dbdb45e740c7d449f7058
container="pull-packager-portage-$GITHUB_RUN_ID-$GITHUB_RUN_ATTEMPT"
trap 'docker rm -v "$container" >/dev/null 2>&1 || true' EXIT
docker create --name "$container" -v /var/db/repos/gentoo "$portage" /bin/true >/dev/null
docker run --rm --volumes-from "$container:ro" \
  --mount "type=bind,src=$overlay,dst=/var/db/repos/smoke" \
  --mount "type=bind,src=$distfiles,dst=/var/cache/distfiles" \
  "$stage3" /bin/bash -euc '
    mkdir -p /etc/portage/repos.conf /etc/portage/package.accept_keywords
    printf "%s\n" "[gentoo]" "location = /var/db/repos/gentoo" "auto-sync = no" > /etc/portage/repos.conf/gentoo.conf
    printf "%s\n" "[pull-packager-smoke]" "location = /var/db/repos/smoke" "masters = gentoo" "auto-sync = no" > /etc/portage/repos.conf/smoke.conf
    printf "%s\n" "app-misc/pull-packager-bin ~amd64" "app-misc/pull-packager-source-smoke ~amd64" "app-misc/binary-smoke-bin ~amd64" > /etc/portage/package.accept_keywords/smoke
    chown -R portage:portage /var/cache/distfiles
    # Portage creates the test-only Manifests. The production reconciler is a separate milestone.
    for ebuild in /var/db/repos/smoke/app-misc/*/*.ebuild; do
      bash -n "$ebuild"
      ebuild "$ebuild" manifest
    done
    for version in 0.0.8 0.0.9; do
      emerge --color=n --ask=n --oneshot "=app-misc/pull-packager-bin-$version::pull-packager-smoke"
      test -d "/var/db/pkg/app-misc/pull-packager-bin-$version"
      /usr/bin/pull-packager help
    done
    emerge --color=n --ask=n --oneshot "=app-misc/binary-smoke-bin-1.0.0::pull-packager-smoke"
    /usr/bin/binary-smoke | grep -Fx "binary smoke"
    emerge --color=n --ask=n --oneshot "=app-misc/pull-packager-source-smoke-1.0.0::pull-packager-smoke"
    /usr/bin/pull-packager-source-smoke | grep -Fx "source smoke"
  '
