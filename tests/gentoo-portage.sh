#!/usr/bin/env bash
set -euo pipefail
overlay="$RUNNER_TEMP/overlay"
distfiles="$RUNNER_TEMP/distfiles"
mkdir -p "$overlay" "$distfiles"
candidate_version=${1:-}
cache_test_mount=()
if [[ -n "$candidate_version" ]]; then
  [[ "$candidate_version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]
  candidate_dir=$(realpath "${2:?candidate release asset directory}")
fi
if [[ -z "$candidate_version" ]]; then
  cli="$RUNNER_TEMP/pull-packager-cli"
  go build -o "$cli" ./cmd/pull-packager
  "$cli" bootstrap gentoo-overlay --output "$overlay" --name pull-packager-smoke --masters gentoo
  test -z "$(find "$overlay" -mindepth 1 -print -quit)"
  "$cli" bootstrap gentoo-overlay --output "$overlay" --name pull-packager-smoke --masters gentoo --apply
  fixture="$RUNNER_TEMP/bundle-fixture"
  for transport in txtar tar; do
    pkg="bundle-${transport}-smoke"
    recipe="app-misc/$pkg/$pkg-1.ebuild"
    aux="app-misc/$pkg/files/payload.txt"
    mkdir -p "$fixture/$(dirname "$aux")"
    cat > "$fixture/$recipe" <<'EBUILD'
EAPI=8
DESCRIPTION="Overlay bundle smoke"
HOMEPAGE="https://example.invalid/"
LICENSE="MIT"
SLOT="0"
KEYWORDS="~amd64"
S="${WORKDIR}"
src_install() {
  insinto /usr/share/${PN}
  doins "${FILESDIR}/payload.txt"
}
EBUILD
    format="$transport"
    [[ "$transport" != tar ]] || format=tar.gz
    printf '%s\n' "$format" > "$fixture/$aux"
    bundle="$RUNNER_TEMP/gentoo-overlay.$format"
    if [[ "$transport" == txtar ]]; then
      { printf -- '-- %s --\n' "$recipe"; cat "$fixture/$recipe"; printf -- '-- %s --\n' "$aux"; cat "$fixture/$aux"; } > "$bundle"
    else
      tar --format=ustar --blocking-factor=1 -czf "$bundle" -C "$fixture" "$recipe" "$aux"
    fi
    args=(unpack gentoo-overlay --bundle "$bundle" --format "$format" --output "$overlay")
    "$cli" "${args[@]}"
    test ! -e "$overlay/$recipe"
    mkdir -p "$overlay/$(dirname "$aux")"
    printf '%s\n' conflict > "$overlay/$aux"
    if "$cli" "${args[@]}" --apply; then exit 1; fi
    test ! -e "$overlay/$recipe"
    grep -Fx conflict "$overlay/$aux"
    rm "$overlay/$aux"
    "$cli" "${args[@]}" --apply
    "$cli" "${args[@]}" --apply | grep -Fx 'No files to add.'
  done
else
  mkdir -p "$overlay"/{metadata,profiles}
  printf '%s\n' pull-packager-smoke > "$overlay/profiles/repo_name"
  printf '%s\n' 'masters = gentoo' 'thin-manifests = true' > "$overlay/metadata/layout.conf"
fi
printf '%s\n' 8 > "$overlay/profiles/eapi"
printf '%s\n' app-misc > "$overlay/profiles/categories"
printf '%s\n' 'manifest-hashes = BLAKE2B SHA512' 'manifest-required-hashes = BLAKE2B SHA512' >> "$overlay/metadata/layout.conf"
if [[ -n "$candidate_version" ]]; then
  pkg="pull-packager-bin-$candidate_version"
  mkdir -p "$overlay/app-misc/pull-packager-bin"
  cp -- "$candidate_dir/$pkg.ebuild" "$overlay/app-misc/pull-packager-bin/"
  for arch in amd64 arm64; do
    asset="pull-packager_${candidate_version}_linux_${arch}.tar.gz"
    # Shared publisher preserves already-versioned names; older templates
    # use the literal ${P} prefix. Read the actual mapping without sourcing
    # the ebuild, and only accept the two known safe destinations.
    uri="https://github.com/arran4/pull-packager/releases/download/v$candidate_version/$asset"
    dest=$(awk -v arch="$arch" -v uri="$uri" '$1 == arch "?" && $2 == "(" && $3 == uri && $4 == "->" && $6 == ")" && NF == 6 {print $5}' "$candidate_dir/$pkg.ebuild")
    case "$dest" in
      "$asset"|"$pkg-$asset") ;;
      "\${P}-$asset") dest="$pkg-$asset";;
      *) echo "Unexpected SRC_URI destination for $asset: $dest" >&2; exit 1;;
    esac
    cp -- "$candidate_dir/$asset" "$distfiles/$dest"
  done
else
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
  # Exercise complete thick Manifest staging in the receiver smoke.
  sed -i 's/thin-manifests = true/thin-manifests = false/' "$overlay/metadata/layout.conf"
  src="$RUNNER_TEMP/source"
  mkdir -p "$src/pull-packager-source-smoke-1.0.0"
  printf '%s\n' '#include <stdio.h>' '#ifdef SMOKE_REVISION' '#define SMOKE_OUTPUT "source smoke revision"' '#else' '#define SMOKE_OUTPUT "source smoke"' '#endif' 'int main(void) { puts(SMOKE_OUTPUT); return 0; }' > "$src/pull-packager-source-smoke-1.0.0/main.c"
  cat > "$src/pull-packager-source-smoke-1.0.0/CMakeLists.txt" <<'CMAKE'
cmake_minimum_required(VERSION 3.20)
project(pull-packager-source-smoke C)
add_executable(pull-packager-source-smoke main.c)
if(SMOKE_REVISION)
  target_compile_definitions(pull-packager-source-smoke PRIVATE SMOKE_REVISION)
endif()
install(TARGETS pull-packager-source-smoke DESTINATION bin)
CMAKE
  tar -C "$src" -czf "$distfiles/pull-packager-source-smoke-1.0.0.tar.gz" pull-packager-source-smoke-1.0.0
  PULL_PACKAGER_GENTOO_ARCHIVE="$distfiles/binary-smoke_1.0.0_linux_amd64.tar.gz" PULL_PACKAGER_GENTOO_FIXTURE_DIR="$overlay" PULL_PACKAGER_GENTOO_DISTFILES="$distfiles" go test -count=1 -run '^TestGentooPortagePilot$' -v .
  CGO_ENABLED=0 go test -c -o "$RUNNER_TEMP/gentoo-native-cache.test" .
  cache_test_mount=(--mount "type=bind,src=$RUNNER_TEMP/gentoo-native-cache.test,dst=/tmp/gentoo-native-cache.test,readonly")
fi
# Use the same pinned images as the existing Gentoo smoke overlay.
stage3=gentoo/stage3@sha256:b49a69efcf22e141a2cc5e6a08fe75d651463d8ecec0ec055c2da4b97056ec89
portage=gentoo/portage@sha256:ba123797c5c0f8b5c3de0af4cddbaf5878e9d277161dbdb45e740c7d449f7058
container="pull-packager-portage-$GITHUB_RUN_ID-$GITHUB_RUN_ATTEMPT"
trap 'docker rm -v "$container" >/dev/null 2>&1 || true' EXIT
docker create --name "$container" -v /var/db/repos/gentoo "$portage" /bin/true >/dev/null
docker run --rm --volumes-from "$container:ro" \
  --mount "type=bind,src=$overlay,dst=/var/db/repos/smoke" \
  --mount "type=bind,src=$distfiles,dst=/var/cache/distfiles" \
  -e "CANDIDATE_VERSION=$candidate_version" \
  "${cache_test_mount[@]}" \
  "$stage3" /bin/bash -euc '
    mkdir -p /etc/portage/repos.conf /etc/portage/package.accept_keywords
    printf "%s\n" "[gentoo]" "location = /var/db/repos/gentoo" "auto-sync = no" > /etc/portage/repos.conf/gentoo.conf
    printf "%s\n" "[pull-packager-smoke]" "location = /var/db/repos/smoke" "masters = gentoo" "auto-sync = no" > /etc/portage/repos.conf/smoke.conf
    printf "%s\n" "app-misc/pull-packager-bin ~amd64" "app-misc/pull-packager-source-smoke ~amd64" "app-misc/binary-smoke-bin ~amd64" "app-misc/bundle-txtar-smoke ~amd64" "app-misc/bundle-tar-smoke ~amd64" > /etc/portage/package.accept_keywords/smoke
    chown -R portage:portage /var/cache/distfiles
    if [[ -n "$CANDIDATE_VERSION" ]]; then
      # The producer-only release gate receives an ebuild, not a receiver candidate.
      ebuild "/var/db/repos/smoke/app-misc/pull-packager-bin/pull-packager-bin-$CANDIDATE_VERSION.ebuild" manifest
      emerge --color=n --ask=n --oneshot "=app-misc/pull-packager-bin-$CANDIDATE_VERSION::pull-packager-smoke"
      test -d "/var/db/pkg/app-misc/pull-packager-bin-$CANDIDATE_VERSION"
      command -v gh
      /usr/bin/pull-packager help
      exit 0
    fi
    emerge --color=n --ask=n --oneshot --getbinpkg app-portage/gentoolkit
    PULL_PACKAGER_GENTOO_NATIVE_MASTER=/var/db/repos/gentoo PULL_PACKAGER_GENTOO_REQUIRE_EUSE=1 \
      /tmp/gentoo-native-cache.test -test.run "^TestGentooReceiverNativeCache$" -test.v
    for transport in txtar tar; do
      pkg="bundle-${transport}-smoke"
      ebuild "/var/db/repos/smoke/app-misc/$pkg/$pkg-1.ebuild" manifest
      emerge --color=n --ask=n --oneshot "=app-misc/$pkg-1::pull-packager-smoke"
      expected="$transport"
      [[ "$transport" != tar ]] || expected=tar.gz
      grep -Fx "$expected" "/usr/share/$pkg/payload.txt"
    done
    emerge --color=n --ask=n --oneshot --getbinpkg dev-build/cmake
    for version in 0.0.8 0.0.9; do
      emerge --color=n --ask=n --oneshot "=app-misc/pull-packager-bin-$version::pull-packager-smoke"
      test -d "/var/db/pkg/app-misc/pull-packager-bin-$version"
      /usr/bin/pull-packager help
    done
    emerge --color=n --ask=n --oneshot "=app-misc/binary-smoke-bin-1.0.0::pull-packager-smoke"
    /usr/bin/binary-smoke | grep -Fx "binary smoke"
    for version in 1.0.0 1.0.0-r1; do
      emerge --color=n --ask=n --oneshot "=app-misc/pull-packager-source-smoke-$version::pull-packager-smoke"
      test -d "/var/db/pkg/app-misc/pull-packager-source-smoke-$version"
      expected="source smoke"
      if [[ "$version" == *-r1 ]]; then expected+=" revision"; fi
      /usr/bin/pull-packager-source-smoke | grep -Fx "$expected"
    done
  '
