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
    local output=$1 candidate=$2 base=$3 file name dir all=false
    new_dir "$output"
    if [[ "$candidate" == true ]]; then
        for dir in candidate/packages/*/; do
            [[ -f "$dir/PKGBUILD" ]] || continue
            name=$(basename "$dir")
            if ! diff -qr "$dir" "packages/$name" >/dev/null 2>&1; then
                cp -a -- "$dir" "$output/$name"
            fi
        done
    elif [[ -n "$base" ]]; then
        git cat-file -e "$base^{commit}"
        local changes
        changes=$(mktemp)
        git diff --name-only -z "$base" HEAD > "$changes"
        while IFS= read -r -d '' file; do
            case "$file" in
                packages/*/*)
                    name=${file#packages/}
                    name=${name%%/*}
                    if [[ -f "packages/$name/PKGBUILD" && ! -d "$output/$name" ]]; then
                        cp -a -- "packages/$name" "$output/$name"
                    fi
                    ;;
                *) all=true ;;
            esac
        done < "$changes"
        rm -- "$changes"
        if [[ "$all" == true ]]; then cp -a -- packages/. "$output/"; fi
    else
        cp -a -- packages/. "$output/"
    fi
}

build_packages() {
    local recipes output
    recipes=$(realpath "$1")
    new_dir "$2"
    output=$(realpath "$2")
    # The only writable host mount is the package output. No secrets or
    # checkout credentials are passed to package build/install code.
    docker run --rm -v "$recipes:/recipes:ro" -v "$output:/out" "$image" bash -euo pipefail -c '
        shopt -s nullglob
        recipes=(/recipes/*/PKGBUILD)
        (( ${#recipes[@]} )) || exit 0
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
        for recipe in "${recipes[@]}"; do
            work=$(mktemp -d)
            cp -a "$(dirname "$recipe")/." "$work/"
            chown -R builder:builder "$work"
            cd "$work"
            lint PKGBUILD
            runuser -u builder -- makepkg --printsrcinfo > /tmp/arch-srcinfo
            if [[ -f .SRCINFO ]]; then diff -u .SRCINFO /tmp/arch-srcinfo; fi
            runuser -u builder -- makepkg --syncdeps --noconfirm
            packages=(*.pkg.tar.zst)
            (( ${#packages[@]} )) || exit 1
            lint "${packages[@]}"
            pacman -U --noconfirm --needed "${packages[@]}"
            for package in "${packages[@]}"; do
                [[ -f "$package" && ! -L "$package" && ! -e "/out/$package" ]] || exit 1
                install -m 0644 -- "$package" "/out/$package"
            done
            cd /
            rm -rf -- "$work"
        done
    '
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
