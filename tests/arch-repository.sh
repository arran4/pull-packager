#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-only
set -euo pipefail
unset ARCH_SIGNING_KEY ARCH_SIGNING_PASSPHRASE ARCH_SIGNING_FINGERPRINT ARCH_SIGNING_MODE
root=$(mktemp -d)
export GNUPGHOME="$root/test-gnupg"
mkdir -m 700 "$GNUPGHOME"
trap 'gpgconf --kill all || true; rm -rf -- "$root"' EXIT
script=defaults/repository/arch-repository.sh
for version in 1 2; do
    dir="$root/recipes-$version/fixture"
    mkdir -p "$dir"
    cp LICENSE "$dir/LICENSE"
    checksum=$(sha256sum "$dir/LICENSE" | cut -d' ' -f1)
    cat > "$dir/PKGBUILD" <<EOF
pkgbase=pull-packager-arch-ci-fixture
pkgname=(pull-packager-arch-ci-fixture pull-packager-arch-ci-fixture-data)
pkgver=$version
pkgrel=1
pkgdesc='Native repository verification fixture'
arch=('any')
url='https://github.com/arran4/pull-packager'
license=('AGPL-3.0-only')
depends=('bash')
source=('LICENSE')
sha256sums=('$checksum')
package_pull-packager-arch-ci-fixture() {
    depends=(bash "pull-packager-arch-ci-fixture-data=\$pkgver-\$pkgrel")
    install -Dm644 "\$srcdir/LICENSE" "\$pkgdir/usr/share/licenses/\$pkgname/LICENSE"
    install -d "\$pkgdir/usr/bin"
    printf '%s\n' '#!/bin/bash' 'echo $version' > "\$pkgdir/usr/bin/\$pkgname"
    chmod 755 "\$pkgdir/usr/bin/\$pkgname"
}
package_pull-packager-arch-ci-fixture-data() {
    depends=()
    install -Dm644 "\$srcdir/LICENSE" "\$pkgdir/usr/share/licenses/\$pkgname/LICENSE"
    install -Dm644 "\$srcdir/LICENSE" "\$pkgdir/usr/share/\$pkgname/fixture.txt"
}
EOF
    bash "$script" build "$root/recipes-$version" "$root/built-$version"
    # The architecture-independent split can predict a debug artifact in
    # makepkg --packagelist, but neither package contains detached symbols.
    test -f "$root/built-$version/pull-packager-arch-ci-fixture-$version-1-any.pkg.tar.zst"
    test -f "$root/built-$version/pull-packager-arch-ci-fixture-data-$version-1-any.pkg.tar.zst"
    test ! -e "$root/built-$version/pull-packager-arch-ci-fixture-debug-$version-1-any.pkg.tar.zst"
done
cp -a "$root/recipes-1" "$root/stale-recipes"
cp -- "$root/built-1/"*.pkg.tar.zst "$root/stale-recipes/fixture/"
if bash "$script" build "$root/stale-recipes" "$root/stale-output" > "$root/stale.log" 2>&1; then
    echo "Stale recipe archives were accepted" >&2
    exit 1
fi
grep -F "Stale package archives in recipe directory" "$root/stale.log"
bash "$script" index "$root/built-1" "$root/unsigned" fixture
bash "$script" verify "$root/unsigned" fixture unsigned
if ARCH_SIGNING_MODE=required bash "$script" index "$root/built-1" "$root/missing-key" fixture; then
    echo "Required signing accepted absent key" >&2
    exit 1
fi
if ARCH_SIGNING_PASSPHRASE=fixture bash "$script" index "$root/built-1" "$root/partial" fixture; then
    echo "Partial signing configuration accepted" >&2
    exit 1
fi
if ARCH_SIGNING_KEY=invalid bash "$script" index "$root/built-1" "$root/invalid" fixture; then
    echo "Invalid signing key accepted" >&2
    exit 1
fi
passphrase=ephemeral-ci-test
gpg --batch --pinentry-mode loopback --passphrase "$passphrase" --quick-generate-key 'Arch CI <arch-ci@example.invalid>' rsa2048 cert 1d
fingerprint=$(gpg --batch --with-colons --list-secret-keys | awk -F: '$1=="fpr"{print $10; exit}')
gpg --batch --pinentry-mode loopback --passphrase "$passphrase" --quick-add-key "$fingerprint" rsa2048 sign 1d
key=$(gpg --batch --pinentry-mode loopback --passphrase "$passphrase" --armor --export-secret-subkeys "$fingerprint")
if ARCH_SIGNING_MODE=required ARCH_SIGNING_KEY="$key" ARCH_SIGNING_PASSPHRASE="$passphrase" bash "$script" index "$root/built-1" "$root/missing-fingerprint" fixture; then
    echo "Required signing accepted missing fingerprint" >&2
    exit 1
fi
if ARCH_SIGNING_KEY="$key" ARCH_SIGNING_PASSPHRASE="$passphrase" ARCH_SIGNING_FINGERPRINT=0000000000000000000000000000000000000000 bash "$script" index "$root/built-1" "$root/wrong-fingerprint" fixture; then
    echo "Incorrect fingerprint accepted" >&2
    exit 1
fi
for version in 1 2; do
    ARCH_SIGNING_MODE=required ARCH_SIGNING_KEY="$key" ARCH_SIGNING_PASSPHRASE="$passphrase" ARCH_SIGNING_FINGERPRINT="$fingerprint" bash "$script" index "$root/built-$version" "$root/signed-$version" fixture
done
unset key passphrase
bash "$script" verify "$root/signed-2" fixture "$fingerprint" "$root/signed-1"
cp -a "$root/signed-2" "$root/tampered"
printf 'invalid\n' > "$root/tampered/fixture.db.sig"
if bash "$script" verify "$root/tampered" fixture "$fingerprint"; then
    echo "Tampered database signature accepted" >&2
    exit 1
fi
