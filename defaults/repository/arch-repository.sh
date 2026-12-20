#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-only
# Native Arch repository staging. No network publication occurs here.
set -euo pipefail
shopt -s nullglob
image=archlinux:base-devel

fail() { printf '%s\n' "$*" >&2; exit 1; }
new_dir() {
    [[ ! -e "$1" ]] || fail "Output must not exist: $1"
    mkdir -p -- "$1"
}
check_name() {
    [[ "$1" =~ ^[a-zA-Z0-9][a-zA-Z0-9._-]*$ ]] || fail "Invalid repository name"
    case "$1" in core|extra|multilib|core-testing|extra-testing|multilib-testing) fail "Repository name conflicts with Arch" ;; esac
}

select_recipes() {
    local output=$1 candidate=$2 base=$3 file name dir rc
    local count=0 deleted=0 full=false
    new_dir "$output"
    case "$candidate" in
        true)
            [[ -d candidate/packages ]] || fail "Candidate artifact has no packages directory"
            # Candidates are sparse overlays, not full snapshots; absence is not a deletion.
            for dir in candidate/packages/*; do
                [[ -d "$dir" && ! -L "$dir" && -f "$dir/PKGBUILD" && ! -L "$dir/PKGBUILD" ]] ||
                    fail "Candidate does not contain a regular recipe: $dir"
                name=${dir##*/}
                if [[ -d "packages/$name" ]]; then
                    rc=0
                    diff -qr --no-dereference -- "$dir" "packages/$name" >/dev/null || rc=$?
                    [[ "$rc" != 0 ]] || continue
                    [[ "$rc" == 1 ]] || fail "Cannot compare candidate recipe: $name"
                fi
                cp -a -- "$dir" "$output/$name"
                printf 'Selected recipe: %s\n' "$name"
                count=$((count + 1))
            done
            (( count )) || fail "Candidate was marked changed but selected no recipes"
            ;;
        false)
            if [[ -n "$base" ]]; then
                git cat-file -e "$base^{commit}" || fail "Cannot resolve PR base: $base"
                local changes
                local -A seen=()
                changes=$(mktemp)
                git diff --name-only --no-renames -z "$base" HEAD -- packages/ > "$changes" ||
                    { rm -- "$changes"; fail "Cannot enumerate recipe changes"; }
                while IFS= read -r -d '' file; do
                    name=${file#packages/}
                    [[ "$name" == */* ]] || continue
                    name=${name%%/*}
                    [[ ! -v 'seen[$name]' ]] || continue
                    seen[$name]=1
                    dir="packages/$name"
                    if [[ -f "$dir/PKGBUILD" && ! -L "$dir" && ! -L "$dir/PKGBUILD" ]]; then
                        cp -a -- "$dir" "$output/$name"
                        printf 'Selected recipe: %s\n' "$name"
                        count=$((count + 1))
                    elif [[ ! -e "$dir/PKGBUILD" && ! -L "$dir/PKGBUILD" ]] &&
                         git cat-file -e "$base:$dir/PKGBUILD" 2>/dev/null; then
                        printf 'Deleted recipe (no artifact to build): %s\n' "$name"
                        deleted=$((deleted + 1))
                    else
                        rm -- "$changes"
                        fail "Changed package directory has no regular recipe: $name"
                    fi
                done < "$changes"
                rm -- "$changes"
                rc=0
                git diff --quiet "$base" HEAD -- scripts/arch-repository.sh .github/workflows/verify.yml \
                    .github/workflows/arch-repository.yml || rc=$?
                case "$rc" in
                    0) ;;
                    1) full=true; printf 'Shared Arch verifier changed; checking every current recipe.\n' ;;
                    *) fail "Cannot detect shared Arch verifier changes" ;;
                esac
            else
                full=true
            fi
            if [[ "$full" == true ]]; then
                [[ -d packages ]] || fail "No packages directory for full verification"
                for dir in packages/*/PKGBUILD; do
                    [[ -f "$dir" && ! -L "$dir" && ! -L "${dir%/*}" ]] ||
                        fail "Not a regular recipe: $dir"
                    dir=${dir%/*}
                    name=${dir##*/}
                    [[ ! -e "$output/$name" ]] || continue
                    cp -a -- "$dir" "$output/$name"
                    printf 'Selected recipe (full verification): %s\n' "$name"
                    count=$((count + 1))
                done
                (( count )) || fail "Full verification selected no recipes"
            fi
            ;;
        *) fail "Invalid candidate flag: $candidate" ;;
    esac
    if (( count == 0 )); then
        printf 'No Arch recipes to build (%s deletion(s)); unchanged packages were not rebuilt.\n' "$deleted"
    else
        printf 'Arch recipe selection: %s build(s), %s deletion(s).\n' "$count" "$deleted"
    fi
}

build_packages() {
    local recipes output dir name scratch package filename
    local -a packages
    recipes=$(realpath -e "$1")
    [[ -d "$recipes" ]] || fail "Missing Arch recipe directory: $1"
    new_dir "$2"
    output=$(realpath "$2")
    local -a selected=("$recipes"/*/PKGBUILD)
    if (( ${#selected[@]} == 0 )); then
        printf 'No selected Arch recipes; skipping build and runtime install.\n'
        return
    fi
    scratch=$(mktemp -d)
    # shellcheck disable=SC2064
    trap "rm -rf -- $(printf '%q' "$scratch")" EXIT
    for dir in "${selected[@]}"; do
        [[ -f "$dir" && ! -L "$dir" && ! -L "${dir%/*}" ]] ||
            fail "Not a regular recipe: $dir"
        dir=${dir%/*}
        name=${dir##*/}
        mkdir -- "$scratch/$name"
        printf 'Building Arch recipe: %s\n' "$name"
        # Each build has a fresh toolchain and package DB. Only this recipe and
        # its initially empty output directory are mounted; no credentials.
        docker run --rm -v "$dir:/recipe:ro" -v "$scratch/$name:/out" "$image" bash -euo pipefail -c '
            shopt -s nullglob
            export LC_ALL=C
            pacman -Syu --noconfirm --needed sudo namcap
            useradd -m builder
            install -d -m 0750 /etc/sudoers.d
            echo "builder ALL=(root) NOPASSWD: /usr/bin/pacman" > /etc/sudoers.d/90-package-builder
            chmod 0440 /etc/sudoers.d/90-package-builder
            visudo -cf /etc/sudoers.d/90-package-builder
            lint() {
                local log
                log=$(mktemp)
                namcap "$@" 2>&1 | tee "$log"
                if grep -Eq "(^|[[:space:]])E:" "$log"; then
                    echo "namcap reported packaging errors" >&2
                    exit 1
                fi
                rm -- "$log"
            }
            work=$(mktemp -d)
            cp -a /recipe/. "$work/"
            install -d -o builder -g builder /tmp/built
            chown -R builder:builder "$work"
            cd "$work"
            lint PKGBUILD
            runuser -u builder -- makepkg --printsrcinfo > /tmp/arch-srcinfo
            if [[ -f .SRCINFO ]]; then diff -u .SRCINFO /tmp/arch-srcinfo; fi
            if grep -Eq "^[[:space:]]*[[:alnum:]_]+sums(_[[:alnum:]_]+)? = SKIP$" /tmp/arch-srcinfo; then
                echo "Source checksum SKIP declared; makepkg will still check configured signatures." >&2
            fi
            stale=(*.pkg.tar.zst)
            (( ${#stale[@]} == 0 )) || { echo "Stale package archives in recipe directory: ${stale[*]}" >&2; exit 1; }
            # Force rebuilding even if the recipe directory contains old archives.
            export PKGDEST=/tmp/built
            runuser -u builder -- makepkg --syncdeps --noconfirm --force
            # Ask after the build: VCS pkgver() may have updated PKGBUILD.
            runuser -u builder -- makepkg --packagelist > /tmp/arch-packagelist
            runuser -u builder -- makepkg --printsrcinfo > /tmp/arch-built-srcinfo
            pkgbase=$(sed -n "s/^pkgbase = //p" /tmp/arch-built-srcinfo)
            pkgver=$(sed -n "s/^[[:space:]]*pkgver = //p" /tmp/arch-built-srcinfo)
            pkgrel=$(sed -n "s/^[[:space:]]*pkgrel = //p" /tmp/arch-built-srcinfo)
            [[ -n "$pkgbase" && -n "$pkgver" && -n "$pkgrel" ]] ||
                { echo "Missing package base or version in built source metadata" >&2; exit 1; }
            debug_is_declared=false
            while IFS= read -r pkg; do
                if [[ "$pkg" == "$pkgbase-debug" ]]; then debug_is_declared=true; fi
            done < <(sed -n "s/^pkgname = //p" /tmp/arch-built-srcinfo)
            debug_prefix="/tmp/built/$pkgbase-debug-$pkgver-$pkgrel-"
            declare -A expected=() seen_archive=()
            expected_count=0
            while IFS= read -r file; do
                [[ "$file" == /tmp/built/*.pkg.tar.zst && ! -L "$file" && ! -v "seen_archive[$file]" ]] ||
                    { echo "Unexpected, symlinked or duplicate makepkg archive: $file" >&2; exit 1; }
                seen_archive[$file]=1
                # makepkg predicts the generated debug package when debug and
                # strip are on, but does not build it if there are no symbols.
                if [[ ! -e "$file" && "$debug_is_declared" == false &&
                      ( "$file" == "${debug_prefix}any.pkg.tar.zst" ||
                        "$file" == "${debug_prefix}$(uname -m).pkg.tar.zst" ) ]]; then
                    printf "No generated debug archive (no packaged symbols): %s\n" "$file"
                    continue
                fi
                [[ -f "$file" ]] || { echo "Missing makepkg archive: $file" >&2; exit 1; }
                expected[$file]=1
                expected_count=$((expected_count + 1))
            done < /tmp/arch-packagelist
            got=(/tmp/built/*)
            (( expected_count > 0 && expected_count == ${#got[@]} )) ||
                { echo "Produced archives do not match makepkg --packagelist" >&2; exit 1; }
            for file in "${got[@]}"; do
                [[ -v "expected[$file]" ]] || { echo "Unexpected build output: $file" >&2; exit 1; }
            done
            lint "${got[@]}"
            install -m 0644 -- "${got[@]}" /out/
        ' || fail "Arch build or archive verification failed: $name"

        printf 'Installing Arch recipe in fresh runtime: %s\n' "$name"
        docker run --rm -v "$scratch/$name:/input:ro" archlinux:base bash -euo pipefail -c '
            shopt -s nullglob
            export LC_ALL=C
            packages=(/input/*.pkg.tar.zst)
            (( ${#packages[@]} )) || { echo "No package archives" >&2; exit 1; }
            declare -A versions=()
            for file in "${packages[@]}"; do
                [[ -f "$file" && ! -L "$file" ]] ||
                    { echo "Not a regular package archive: $file" >&2; exit 1; }
                info=$(bsdtar -xOf "$file" .PKGINFO)
                pkg=$(sed -n "s/^pkgname = //p" <<< "$info")
                version=$(sed -n "s/^pkgver = //p" <<< "$info")
                arch=$(sed -n "s/^arch = //p" <<< "$info")
                # makepkg omits the epoch from filenames but pacman retains it.
                [[ "$pkg" =~ ^[a-zA-Z0-9][a-zA-Z0-9@._+-]*$ &&
                   "$version" =~ ^([0-9]+:)?[^[:space:]:-]+-[0-9]+([.][0-9]+)?$ &&
                   ( "$arch" == any || "$arch" == "$(uname -m)" ) &&
                   "${file##*/}" == "$pkg-${version#*:}-$arch.pkg.tar.zst" &&
                   ! -v "versions[$pkg]" ]] ||
                    { echo "Invalid or duplicate package metadata: $file" >&2; exit 1; }
                versions[$pkg]=$version
            done
            pacman -Syu --noconfirm
            # One operation for all outputs so split siblings can satisfy each
            # other. Do not use --needed: it could skip the actual candidate.
            pacman -U --noconfirm "${packages[@]}"
            for pkg in "${!versions[@]}"; do
                [[ "$(pacman -Q "$pkg")" == "$pkg ${versions[$pkg]}" ]] ||
                    { echo "Installed package identity/version mismatch: $pkg" >&2; exit 1; }
                pacman -Qk "$pkg"
            done
        ' || fail "Arch runtime installation or file verification failed: $name"

        packages=("$scratch/$name"/*.pkg.tar.zst)
        for package in "${packages[@]}"; do
            filename=${package##*/}
            [[ ! -e "$output/$filename" ]] || fail "Duplicate native package output from $name: $filename"
            install -m 0644 -- "$package" "$output/$filename"
        done
    done
}

index_packages() {
    local input=$1 output=$2 repo=$3
    local mode=${ARCH_SIGNING_MODE:-auto}
    local key=${ARCH_SIGNING_KEY:-}
    local passphrase=${ARCH_SIGNING_PASSPHRASE:-}
    local requested=${ARCH_SIGNING_FINGERPRINT:-}
    unset ARCH_SIGNING_KEY ARCH_SIGNING_PASSPHRASE ARCH_SIGNING_FINGERPRINT
    check_name "$repo"
    case "$mode" in auto|required) ;; *) fail "Expected auto or required signing mode" ;; esac
    if [[ -z "$key" ]]; then
        [[ "$mode" == auto && -z "$passphrase" && -z "$requested" ]] || fail "Signing key required or incomplete signing configuration"
    fi
    if [[ "$mode" == required && -z "$requested" ]]; then
        fail "Required signing needs the expected primary fingerprint"
    fi
    new_dir "$output"
    output=$(realpath "$output")
    local packages=("$input"/*.pkg.tar.zst)
    (( ${#packages[@]} )) || fail "No native packages to index"
    local package name
    for package in "${packages[@]}"; do
        name=$(basename "$package")
        [[ -f "$package" && ! -L "$package" && "$name" =~ ^[a-zA-Z0-9][a-zA-Z0-9@._+-]*[.]pkg[.]tar[.]zst$ ]] || fail "Invalid package artifact"
        install -m 0644 -- "$package" "$output/$name"
    done
    local signed=false fingerprint=""
    if [[ -n "$key" ]]; then
        GNUPGHOME=$(mktemp -d)
        export GNUPGHOME
        chmod 700 "$GNUPGHOME"
        # The trap is evaluated on exit, including any signing failure.
        trap 'gpgconf --kill all || true; rm -rf -- "$GNUPGHOME"' EXIT
        printf '%s\n' "$key" | gpg --batch --import
        unset key
        local fingerprints
        fingerprints=$(gpg --batch --with-colons --list-secret-keys | awk -F: '$1=="sec"{next_fpr=1} $1=="fpr" && next_fpr{print $10;next_fpr=0}')
        [[ "$fingerprints" =~ ^[A-F0-9]{40}([A-F0-9]{24})?$ ]] || fail "Supply exactly one OpenPGP primary identity with a signing key"
        fingerprint=$fingerprints
        if [[ -n "$requested" && "${requested^^}" != "$fingerprint" ]]; then
            fail "Signing fingerprint does not match"
        fi
        sign_file() {
            local file=$1
            printf '%s\n' "$passphrase" | gpg --batch --yes --pinentry-mode loopback --passphrase-fd 0 --local-user "$fingerprint" --detach-sign --output "$file.sig" -- "$file"
            gpg --batch --verify "$file.sig" "$file"
        }
        for package in "$output"/*.pkg.tar.zst; do sign_file "$package"; done
        signed=true
    fi
    # repo-add only reads the built files. The private key directory is not
    # mounted or passed into the container. Package signatures are embedded.
    docker run --rm -v "$output:/repo" "$image" bash -euo pipefail -c '
        cd /repo
        repo-add --include-sigs "$1.db.tar.gz" ./*.pkg.tar.zst
    ' bash "$repo"
    # GitHub release assets and object stores need ordinary files, not symlinks.
    for suffix in db files; do
        [[ -f "$output/$repo.$suffix.tar.gz" ]] || fail "Missing repo-add database"
        rm -f -- "$output/$repo.$suffix"
        cp -- "$output/$repo.$suffix.tar.gz" "$output/$repo.$suffix"
        if [[ "$signed" == true ]]; then
            sign_file "$output/$repo.$suffix"
            cp -- "$output/$repo.$suffix.sig" "$output/$repo.$suffix.tar.gz.sig"
        fi
    done
    if [[ "$signed" == true ]]; then
        gpg --batch --armor --export "$fingerprint" > "$output/signing-key.asc"
        printf '%s\n' "$fingerprint" > "$output/signing-key.fingerprint"
        unset passphrase
        gpgconf --kill all
        rm -rf -- "$GNUPGHOME"
        trap - EXIT
        unset GNUPGHOME
    fi
    printf '%s\n' "$signed" > "$output/signed"
}

verify_repository() {
    local directory=$1 repo=$2 expected=$3 previous=${4:-}
    check_name "$repo"
    [[ "$expected" == unsigned || "$expected" =~ ^[A-F0-9]{40}([A-F0-9]{24})?$ ]] || fail "Expected unsigned or a verified signing fingerprint"
    directory=$(realpath "$directory")
    local mounts=(-v "$directory:/repo:ro")
    if [[ -n "$previous" ]]; then mounts+=(-v "$(realpath "$previous"):/previous:ro"); fi
    # Install through the native repository, not pacman -U. Unsigned mode is
    # allowed only for this disposable local test, never public instructions.
    docker run --rm "${mounts[@]}" "$image" bash -euo pipefail -c '
        repo=$1
        expected=$2
        pacman -Syu --noconfirm
        level=Required
        if [[ "$expected" == unsigned ]]; then
            [[ "$(cat /repo/signed)" == false ]]
            level=Never
        else
            [[ "$(cat /repo/signed)" == true ]]
            [[ "$(cat /repo/signing-key.fingerprint)" == "$expected" ]]
            actual=$(gpg --batch --with-colons --show-keys /repo/signing-key.asc | awk -F: '"'"'$1=="pub"{primary=1} $1=="fpr" && primary{print $10;primary=0}'"'"')
            [[ "$actual" == "$expected" ]]
            pacman-key --init
            pacman-key --add /repo/signing-key.asc
            pacman-key --lsign-key "$expected"
        fi
        setup_repo() {
            cp /tmp/pacman-original /etc/pacman.conf
            printf "\n[%s]\nSigLevel = %s\nServer = file:///%s\n" "$repo" "$level" "$1" >> /etc/pacman.conf
            pacman -Syy --noconfirm
        }
        cp /etc/pacman.conf /tmp/pacman-original
        if [[ -d /previous ]]; then
            setup_repo previous
            mapfile -t old < <(pacman -Slq "$repo")
            (( ${#old[@]} ))
            for pkg in "${old[@]}"; do pacman -S --noconfirm "$repo/$pkg"; done
        fi
        setup_repo repo
        # Materialize the package list separately so query failures are fatal.
        pacman -Slq "$repo" > /tmp/package-list
        mapfile -t packages < /tmp/package-list
        (( ${#packages[@]} ))
        if [[ -d /previous ]]; then pacman -Syu --noconfirm; fi
        for pkg in "${packages[@]}"; do
            if [[ ! -d /previous ]] || ! pacman -Q "$pkg" >/dev/null 2>&1; then
                pacman -S --noconfirm "$repo/$pkg"
            fi
            expected_version=$(pacman -Sl "$repo" | awk -v name="$pkg" '"'"'$2==name{print $3}'"'"')
            [[ "$(pacman -Q "$pkg")" == "$pkg $expected_version" ]]
        done
    ' bash "$repo" "$expected"
}

case "${1:-}" in
    select) [[ $# == 4 ]] || fail "select OUTPUT CANDIDATE BASE"; select_recipes "$2" "$3" "$4" ;;
    build) [[ $# == 3 ]] || fail "build RECIPES OUTPUT"; build_packages "$2" "$3" ;;
    index) [[ $# == 4 ]] || fail "index PACKAGES OUTPUT REPO"; index_packages "$2" "$3" "$4" ;;
    verify) [[ $# == 4 || $# == 5 ]] || fail "verify REPOSITORY NAME FINGERPRINT_OR_UNSIGNED [PREVIOUS]"; verify_repository "$2" "$3" "$4" "${5:-}" ;;
    *) fail "Expected select, build, index, or verify" ;;
esac
